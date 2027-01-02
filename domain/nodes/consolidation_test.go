package nodes_test

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/knowledge"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/process"
	"github.com/fapost-reel/reel/domain/process/processtest"
	"github.com/fapost-reel/reel/domain/reach"
)

// keeper is a repository of knowledge in memory: left as the change left it, after as the stage did.
type keeper struct {
	left, after knowledge.Base
	// base is what a document that is left out goes back to.
	base    knowledge.Base
	outside []string
	sleep   time.Duration
	// stale says that a file of the tree is no longer the judged one, leftErr fails Left.
	stale   bool
	leftErr error
	// deadline is how long the last judging was given, judged how often there was one.
	deadline time.Duration
	judged   int
	// edits are those of the last judging.
	edits knowledge.Edits
	// leaving, where set, is called while a document is left out.
	leaving func()
}

func (k *keeper) Left(context.Context, string, artifacts.ChangeContent) (knowledge.Base, error) {
	return k.left, k.leftErr
}

func (k *keeper) Settle(ctx context.Context, _, _ string, _, written artifacts.ChangeContent,
	judge func(knowledge.Base, []string) (knowledge.Edits, error)) (artifacts.ChangeContent, bool, error) {
	k.judged++
	if deadline, ok := ctx.Deadline(); ok {
		k.deadline = time.Until(deadline)
	}
	time.Sleep(k.sleep)
	edits, err := judge(k.after, k.outside)
	k.edits = edits
	if err != nil || len(edits) == 0 {
		return written, true, err
	}
	written.Tree = strings.Repeat("1", 40)
	written.Patch += "finished\n"
	return written, !k.stale, nil
}

// LeaveOut refuses what the real one does (adapters/runtime/ship/lookbefore_test.go).
func (k *keeper) LeaveOut(_ context.Context, _, _ string, change, written artifacts.ChangeContent, documents []string,
	judge func(knowledge.Base) error) (artifacts.ChangeContent, error) {
	if k.leaving != nil {
		k.leaving()
	}
	verified, wrote := artifacts.ChangedPaths(change.Patch), artifacts.ChangedPaths(written.Patch)
	if k.stale || len(documents) == 0 || slices.ContainsFunc(documents, func(p string) bool {
		return !strings.HasPrefix(p, ".ai/knowledge/") || slices.Contains(verified, p) || !slices.Contains(wrote, p)
	}) {
		return written, fmt.Errorf("%w: not one of them", nodes.ErrRefused)
	}
	after := knowledge.Base{Docs: maps.Clone(k.after.Docs), Tree: maps.Clone(k.after.Tree)}
	byFile, patch := artifacts.ByFile(written.Patch), ""
	for _, p := range documents {
		delete(after.Docs, p)
		delete(after.Tree, p)
		if was, stood := k.base.Docs[p]; stood {
			after.Docs[p], after.Tree[p] = was, k.base.Tree[p]
		}
		delete(byFile, p)
	}
	if err := judge(after); err != nil {
		return written, err
	}
	for _, p := range slices.Sorted(maps.Keys(byFile)) {
		patch += byFile[p]
	}
	k.after, written.Patch, written.Tree = after, patch, strings.Repeat("2", 40)
	return written, nil
}

// knows is a commit of the documents and files, the three global documents among them.
func knows(files map[string]string) knowledge.Base {
	all := map[string]string{".ai/knowledge/GLOSSARY.md": "# G\n", ".ai/knowledge/ARCHITECTURE.md": "# A\n", ".ai/knowledge/RULES.md": "# R\n"}
	for path, content := range files {
		all[path] = content
	}
	b := knowledge.Base{Docs: map[string][]byte{}, Tree: map[string]knowledge.File{}}
	for path, content := range all {
		b.Tree[path] = knowledge.File{Object: artifacts.Digest([]byte(content)), Regular: true}
		if strings.HasPrefix(path, ".ai/knowledge/") {
			b.Docs[path] = []byte(content)
		}
	}
	return b
}

const doc = ".ai/knowledge/features/a.md"

func sound(more string) string {
	return "---\nid: a\ntype: feature\nstatus: active\nsummary: S.\npaths: [code.go]\n" + more + "---\n# a\n"
}

// patchOf is a patch of git that writes a line into each file.
func patchOf(paths ...string) string {
	var out string
	for _, path := range paths {
		out += "diff --git a/" + path + " b/" + path + "\n--- a/" + path + "\n+++ b/" + path + "\n@@ -0,0 +1 @@\n+x\n"
	}
	return out
}

func wrote(t *testing.T, kind artifacts.Kind, summary string, paths ...string) executors.Result {
	t.Helper()
	hash := strings.Repeat("0", 40)
	out, err := artifacts.EncodeChange(artifacts.ChangeContent{Summary: summary, Base: hash, Tree: hash, Patch: patchOf(paths...)})
	if err != nil {
		t.Fatal(err)
	}
	return executors.Result{Status: executors.Completed, Kind: kind, Artifact: out}
}

// consolidating is a harness whose T1 route has its knowledge judged, at its consolidation.
func consolidating(t *testing.T, position nodes.Switch, k *keeper, before map[string]string) (*harness, nodes.Run) {
	t.Helper()
	h := newHarness(t, position)
	h.engine.Keeper = k
	route := h.source.Proc.Routes[process.T1]
	route.Stages = slices.Clone(route.Stages)
	route.Stages[3].Settles = true
	h.source.Proc.Routes[process.T1] = route
	if before != nil {
		h.source.Knows = knows(before)
	}
	k.left = knows(before)
	start := h.auto
	if position == nodes.Off {
		start = h.manual
	}
	r := start("a")
	h.end(r.ID, output(artifacts.Specification))
	h.end(r.ID, wrote(t, artifacts.Change, "Done.", "code.go", "pkg/new.go"))
	h.end(r.ID, output(artifacts.Verification))
	return h, h.run(r.ID)
}

func (h *harness) artifact(id string) (a artifacts.Envelope) {
	h.Helper()
	h.must(h.store.Read(h.ctx, func(tx nodes.Tx) (err error) { a, err = tx.Artifact(id); return err }))
	return a
}

func (h *harness) saidOf(run, kind string) (out []string) {
	h.Helper()
	h.must(h.store.Read(h.ctx, func(tx nodes.Tx) error {
		events, err := tx.RunEvents(nodes.EventFilter{Run: run, Types: []string{kind}})
		for _, e := range events {
			out = append(out, e.Reason)
		}
		return err
	}))
	return out
}

func (h *harness) toldOf(run string) string {
	h.Helper()
	told, err := h.engine.Knowledge(h.ctx, run, "consolidate", nil)
	h.must(err)
	return string(told.Text)
}

func TestAFaultOfTheKnowledgeSendsConsolidationBackWithTheReason(t *testing.T) {
	k := &keeper{after: knows(map[string]string{doc: "---\nid: a\ntype: feature\nstatus: odd\n---\n"})}
	h, r := consolidating(t, nodes.Free, k, map[string]string{doc: sound(""), "code.go": "x"})
	if text := h.toldOf(r.ID); strings.Contains(text, "## Refused before") {
		t.Errorf("before anything was refused: %s", text)
	}
	h.end(r.ID, wrote(t, artifacts.Knowledge, "Written.", doc))
	got := h.run(r.ID)
	if got.Status != nodes.RunRunning || h.node(r.ID).Stage != "consolidate" || h.node(r.ID).Output != "" {
		t.Fatalf("%s at %s", got.Status, h.node(r.ID).Stage)
	}
	if text := h.toldOf(r.ID); !strings.Contains(text, "## Refused before") || !strings.Contains(text, "missing or invalid status") {
		t.Errorf("the next attempt is not told why: %s", text)
	}
	// The same refusal does not go round: the attempts end it.
	h.end(r.ID, wrote(t, artifacts.Knowledge, "Written.", doc))
	if got := h.run(r.ID); got.Status != nodes.RunFailed || len(h.saidOf(r.ID, "knowledge.settled")) != 0 {
		t.Errorf("%s %q", got.Status, got.Reason)
	}

	// A replacement the report names not in the form is refused too.
	k = &keeper{after: knows(map[string]string{doc: sound("")})}
	h, r = consolidating(t, nodes.Stops, k, map[string]string{doc: sound("")})
	h.end(r.ID, wrote(t, artifacts.Knowledge, "## Supersedes\n- one by two\n", doc))
	if h.node(r.ID).Output != "" || !strings.Contains(h.toldOf(r.ID), "Supersedes") {
		t.Error("a replacement that is not in the form passes")
	}
}

func TestTheFinishedKnowledgeIsPublished(t *testing.T) {
	stub := "---\nid: s\ntype: feature\nstatus: active\nsummary: S.\npaths: [code.go]\nsource: docs/x.md\nsource_hash: h\n---\n"
	before := map[string]string{doc: sound(""), ".ai/knowledge/features/s.md": stub, "docs/x.md": "x\n", "code.go": "x"}
	after := map[string]string{doc: sound("") + "more\n", ".ai/knowledge/features/s.md": stub, "docs/x.md": "other\n", "code.go": "x"}
	k := &keeper{after: knows(after)}
	h, r := consolidating(t, nodes.Stops, k, before)
	h.end(r.ID, wrote(t, artifacts.Knowledge, "Written.", doc))
	out := h.artifact(h.nodesOf(r.ID)[3].Output)
	content, err := h.engine.Content.Get(h.ctx, out.Digest)
	h.must(err)
	finished, err := artifacts.ParseChange(content)
	h.must(err)
	// One artifact, the agent's, with the finished patch.
	if out.Producer.Actor != "executor" || !slices.Equal(out.Inputs, h.nodesOf(r.ID)[3].Inputs) || !strings.HasSuffix(finished.Patch, "finished\n") {
		t.Fatalf("%+v %q", out, finished.Patch)
	}
	said := h.saidOf(r.ID, "knowledge.settled")
	if len(said) != 1 || !strings.Contains(said[0], doc) || !strings.Contains(said[0], "docs/x.md") || strings.Contains(said[0], "stay as") {
		t.Fatalf("%q", said)
	}
	for range 2 {
		notes, err := h.engine.Notes(h.ctx, r.ID)
		h.must(err)
		if len(notes) != 1 || !strings.Contains(notes[0], "docs/x.md") {
			t.Fatalf("%q", notes)
		}
	}
	if k.deadline <= 0 || k.deadline > time.Minute {
		t.Errorf("judging was given %v", k.deadline)
	}
}

func TestAnOlderRunAndAProjectWithoutKnowledgeGoAsBefore(t *testing.T) {
	// A project without knowledge.
	k := &keeper{}
	h, r := consolidating(t, nodes.Stops, k, nil)
	h.end(r.ID, wrote(t, artifacts.Knowledge, "Written.", doc))
	out := h.artifact(h.nodesOf(r.ID)[3].Output)
	if h.run(r.ID).Status != nodes.RunCompleted || k.judged != 0 || out.Producer.Actor != "executor" || len(h.saidOf(r.ID, "knowledge.settled")) != 0 {
		t.Errorf("%s, judged %d, %+v", h.run(r.ID).Status, k.judged, out)
	}
	// A run whose route was pinned before the mark.
	h = newHarness(t, nodes.Stops)
	h.engine.Keeper, h.source.Knows = k, knows(map[string]string{doc: sound("")})
	r = h.auto("a")
	h.follow(r.ID)
	if h.run(r.ID).Status != nodes.RunCompleted || k.judged != 0 {
		t.Errorf("%s, judged %d", h.run(r.ID).Status, k.judged)
	}
}

func TestCodeChangedByConsolidationIsRefusedAtOnce(t *testing.T) {
	stub := "---\nid: s\ntype: feature\nstatus: active\nsummary: S.\npaths: [code.go]\nsource: docs/x.md\n---\n"
	files := map[string]string{".ai/knowledge/features/s.md": stub, "docs/x.md": "x\n", "code.go": "x"}
	for name, c := range map[string]struct {
		mode    nodes.Switch
		outside string
		passes  bool
	}{
		"autopilot, code":     {nodes.Stops, "code.go", false},
		"autopilot, a source": {nodes.Stops, "docs/x.md", false},
		"by hand, a source":   {nodes.Off, "docs/x.md", false},
		"by hand, code":       {nodes.Off, "code.go", true},
	} {
		k := &keeper{after: knows(files), outside: []string{c.outside}}
		h, r := consolidating(t, c.mode, k, files)
		h.end(r.ID, wrote(t, artifacts.Knowledge, "Written.", c.outside))
		if passed := h.run(r.ID).Status == nodes.RunCompleted; passed != c.passes {
			t.Errorf("%s: %s", name, h.run(r.ID).Status)
		} else if !passed && !strings.Contains(h.toldOf(r.ID), c.outside) {
			t.Errorf("%s: the refusal names no file", name)
		}
		// By hand a person may have edited it, so the agent undoes only its own.
		if c.outside == "docs/x.md" && strings.Contains(h.toldOf(r.ID), "only what this stage changed") != (c.mode == nodes.Off) {
			t.Errorf("%s: %s", name, h.toldOf(r.ID))
		}
	}
}

// A fix works in a tree of Reel's own, where only its agent wrote.
func TestCodeChangedByAFixsConsolidationIsRefused(t *testing.T) {
	stub := "---\nid: s\ntype: feature\nstatus: active\nsummary: S.\npaths: [code.go]\nsource: docs/x.md\n---\n"
	files := map[string]string{".ai/knowledge/features/s.md": stub, "docs/x.md": "x\n", "code.go": "x"}
	for name, outside := range map[string]string{"code": "code.go", "a source": "docs/x.md"} {
		k := &keeper{after: knows(files), outside: []string{outside}}
		h := newHarness(t, nodes.Off)
		h.engine.Keeper, h.source.Knows, k.left = k, knows(files), knows(files)
		route := h.source.Proc.Routes[process.T1]
		route.Class, route.Stages = process.T0, slices.Clone(route.Stages)
		route.Stages[3].Settles = true
		h.source.Proc.Routes[process.T0] = route
		r := h.fix("a")
		h.end(r.ID, output(artifacts.Specification))
		h.end(r.ID, wrote(t, artifacts.Change, "Done.", "code.go", "pkg/new.go"))
		h.end(r.ID, output(artifacts.Verification))
		h.end(r.ID, wrote(t, artifacts.Knowledge, "Written.", outside))
		if h.run(r.ID).Status == nodes.RunCompleted {
			t.Errorf("%s: passed", name)
		} else if strings.Contains(h.toldOf(r.ID), "only what this stage changed") {
			t.Errorf("%s: told as in a checkout: %s", name, h.toldOf(r.ID))
		}
	}
}

func TestAStageIsToldWhatNoDocumentDescribes(t *testing.T) {
	k := &keeper{}
	h, r := consolidating(t, nodes.Stops, k, map[string]string{doc: sound(""), "code.go": "x"})
	k.left = knows(map[string]string{doc: "---\nid: a\npaths: [gone.go]\n---\n", "code.go": "x", "pkg/new.go": "x"})
	text := h.toldOf(r.ID)
	for _, want := range []string{"uncovered: pkg/  (1 file)", "uncovered: ./  (1 file)", "unmatched: " + doc + "  (gone.go)"} {
		if !strings.Contains(text, want) {
			t.Errorf("no %q in %s", want, text)
		}
	}
}

// The judging is not cut short by the time the result is written in, and takes none of it.
func TestJudgingTakesNoneOfTheTimeOfTheWriting(t *testing.T) {
	k := &keeper{after: knows(map[string]string{doc: sound("")}), sleep: 300 * time.Millisecond}
	h, r := consolidating(t, nodes.Stops, k, map[string]string{doc: sound("")})
	h.engine.Store = strict{h.store}
	a := h.claim(r.ID)
	ctx, cancel := context.WithTimeout(h.ctx, 200*time.Millisecond)
	defer cancel()
	h.must(h.engine.Finish(ctx, a.ID, wrote(t, artifacts.Knowledge, "Written.", doc)))
	if k.judged != 1 || k.deadline < 30*time.Second || h.run(r.ID).Status != nodes.RunCompleted {
		t.Errorf("judged %d with %v: %s", k.judged, k.deadline, h.run(r.ID).Status)
	}
}

// strict refuses to write after the context ended, as a database does.
type strict struct{ nodes.Store }

func (s strict) Write(ctx context.Context, fn func(nodes.Tx) error) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	return s.Store.Write(ctx, fn)
}

func TestADocumentSettlesAMinorFinding(t *testing.T) {
	other := ".ai/knowledge/features/b.md"
	files := map[string]string{doc: sound(""), "code.go": "x"}
	k := &keeper{after: knows(files)}
	h := newHarness(t, nodes.Stops)
	h.engine.Keeper, h.source.Knows, k.left = k, knows(files), knows(files)
	h.source.Proc = processtest.Classes()
	route := h.source.Proc.Routes[process.T2]
	for i := range route.Stages {
		route.Stages[i].Settles = route.Stages[i].Output == artifacts.Knowledge
	}
	h.source.Proc.Routes[process.T2] = route
	h.must(h.engine.CreateTask(h.ctx, h.project, nodes.NewTask{ID: "a", Title: "a", Class: process.T2}))
	r, err := h.engine.StartAutopilot(h.ctx, h.project, "a", "abc", "/work/trees/a")
	h.must(err)
	for range 12 {
		stage := h.node(r.ID).Stage
		switch stage {
		case "implement":
			h.fed(wrote(t, artifacts.Change, "Done.", "code.go"))
		case "review-behaviour":
			h.end(r.ID, executors.Result{Status: executors.Completed, Kind: artifacts.Review, Artifact: []byte("---\nresult: passed\nfindings: 3\n---\n# Review\n## Findings\n" +
				"- P2 | code.go:1 | no document says why\n- P3 | code.go:2 | nor this\n- P2 | code.go:3 | and this\n")})
		case "consolidate":
			h.end(r.ID, wrote(t, artifacts.Knowledge, "## Repairs\n\n- F1 | fixed | "+doc+" says why\n- F2 | fixed | "+other+" says it\n- F3 | dismissed | "+doc+"\n", "code.go", doc))
		default:
			s, _ := route.Stage(stage)
			h.end(r.ID, output(s.Output))
		}
		if h.run(r.ID).Status != nodes.RunRunning {
			break
		}
	}
	var got []string
	run := h.run(r.ID)
	h.must(h.store.Read(h.ctx, func(tx nodes.Tx) error {
		list, err := nodes.CurrentFindings(tx, run)
		for _, f := range list {
			got = append(got, f.ID+" "+string(f.Status))
		}
		return err
	}))
	// A word without a document is no record, and dismissing is not the consolidation's.
	if !slices.Equal(got, []string{"F1 closed", "F2 deferred", "F3 deferred"}) || len(h.saidOf(r.ID, "finding.line_ignored")) != 2 {
		t.Errorf("%s: %v %q", h.run(r.ID).Status, got, h.saidOf(r.ID, "finding.line_ignored"))
	}
}

// Only a reader of its repair closes a P0 or a P1, whatever a document says.
func TestADocumentClosesNoBlockingFinding(t *testing.T) {
	h := newHarness(t, nodes.Stops)
	h.source.Proc = processtest.Classes()
	h.must(h.engine.CreateTask(h.ctx, h.project, nodes.NewTask{ID: "a", Title: "a", Class: process.T2}))
	r, err := h.engine.StartAutopilot(h.ctx, h.project, "a", "abc", "/work/trees/a")
	h.must(err)
	for h.node(r.ID).Stage != "review-behaviour" {
		route := h.run(r.ID).Route
		s, _ := route.Stage(h.node(r.ID).Stage)
		h.end(r.ID, output(s.Output))
	}
	h.end(r.ID, executors.Result{Status: executors.Completed, Kind: artifacts.Review,
		Artifact: []byte("---\nresult: failed\nfindings: 1\n---\n# Review\n## Findings\n- P1 | code.go:1 | it breaks\n")})
	h.must(h.engine.SettleFindings(h.ctx, h.run(r.ID), h.node(r.ID), "## Repairs\n- F1 | fixed | "+doc+" says it\n", doc))
	var got []string
	run := h.run(r.ID)
	h.must(h.store.Read(h.ctx, func(tx nodes.Tx) error {
		list, err := nodes.CurrentFindings(tx, run)
		for _, f := range list {
			got = append(got, f.ID+" "+string(f.Status))
		}
		return err
	}))
	if !slices.Equal(got, []string{"F1 open"}) || len(h.saidOf(r.ID, "finding.line_ignored")) != 1 {
		t.Errorf("%v %q", got, h.saidOf(r.ID, "finding.line_ignored"))
	}
}

// A tree that moved on is left alone, and the record says so.
func TestATreeThatIsNotWrittenIsSaid(t *testing.T) {
	k := &keeper{after: knows(map[string]string{doc: sound("") + "more\n"}), stale: true}
	h, r := consolidating(t, nodes.Stops, k, map[string]string{doc: sound("")})
	h.end(r.ID, wrote(t, artifacts.Knowledge, "Written.", doc))
	said := h.saidOf(r.ID, "knowledge.settled")
	if len(said) != 1 || !strings.HasSuffix(strings.Split(said[0], "\n")[0], "; the files in the tree stay as the agent wrote them") {
		t.Errorf("%q", said)
	}
}

func TestACoverageThatCannotBeWorkedOutIsSaid(t *testing.T) {
	k := &keeper{}
	h, r := consolidating(t, nodes.Stops, k, map[string]string{doc: sound("")})
	k.leftErr = errors.New("no repository")
	if text := h.toldOf(r.ID); !strings.Contains(text, "could not be worked out") {
		t.Errorf("%s", text)
	}
}

// asked records the commits whose knowledge was read.
type readAt struct {
	*processtest.Source
	commits *[]string
}

func (s readAt) Knowledge(ctx context.Context, root, commit string) (knowledge.Base, error) {
	*s.commits = append(*s.commits, commit)
	return s.Source.Knowledge(ctx, root, commit)
}

// The knowledge a resolved run wrote is in the merge, and is judged with it once, on the new base.
func TestTheKnowledgeOfAResolutionIsJudgedOnTheNewBase(t *testing.T) {
	t.Parallel()
	before := knows(nil)
	k := &keeper{left: before, after: before}
	h := newHarness(t, nodes.Free)
	var commits []string
	h.engine.Keeper, h.engine.Source = k, readAt{h.source, &commits}
	h.source.Knows = before
	h.must(h.engine.SetReach(h.ctx, h.project, reach.Merge))
	// Which documents a stage was given is another matter.
	h.started(nodes.Free, process.T1, "", func(p *process.Process) {
		for _, route := range p.Routes {
			for i := range route.Stages {
				route.Stages[i].Knowledge = false
			}
		}
	})
	h.finishes(1)
	old := h.last()
	if old.Status != nodes.RunCompleted {
		t.Fatalf("%s %s %q at %s", old.Status, old.Need, old.Reason, h.stage())
	}
	h.resolveOf(old.ID)
	judged := k.judged
	commits = nil
	h.finishes(2)
	if got := h.last(); got.Status != nodes.RunCompleted || k.judged != judged+1 || !slices.Contains(commits, newBase) || slices.Contains(commits, old.BaseCommit) {
		t.Errorf("%s, judged %d times, knowledge of %v", got.Status, k.judged-judged, commits)
	}
}
