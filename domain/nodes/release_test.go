package nodes_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/process"
	"github.com/fapost-reel/reel/domain/process/processtest"
	"github.com/fapost-reel/reel/domain/reach"
)

// releasing starts a run that prepares a release whose last number is 0.9.0.
func (h *harness) releasing() nodes.Run {
	h.Helper()
	h.source.Proc.Release = processtest.Shipping(process.T2)
	for _, s := range h.source.Proc.Release.Stages {
		h.source.Proc.Instructions[s.InstructionVersion] = processtest.Instruction(s.Name)
	}
	h.must(h.engine.CreateTask(h.ctx, h.project, nodes.NewTask{ID: "release-notes-1", Title: "Release", Class: process.T2, Depth: process.Hotfix}))
	chosen, err := h.engine.PrepareRelease(h.ctx, h.project, "release-notes-1", "abc")
	h.must(err)
	h.engine.Files = releaseTree{now: map[string]string{"VERSION": "1.0.0\n"}, base: map[string]string{"VERSION": "0.9.0\n"}}
	content, err := artifacts.EncodeRelease(artifacts.ReleaseContent{Last: artifacts.ReleaseLast{Number: "0.9.0"},
		Changes: []artifacts.ReleaseInputChange{{Commit: oneChange, Title: "Export"}}, Rules: artifacts.ReleaseRules{Number: "VERSION"}})
	h.must(err)
	r, err := h.engine.StartRelease(h.ctx, h.project, "release-notes-1", chosen, "/work/trees/release", nodes.Begun{Level: h.projectNow().Reach}, content)
	h.must(err)
	return r
}

func asks() executors.Result {
	return executors.Result{Status: executors.Completed, Kind: artifacts.Questions, Artifact: []byte(
		`{"questions":[{"id":"release_number","text":"Which number?","options":["0.10.0","1.0.0"],"recommended":"0.10.0","reason":"a new command"}]}`)}
}

func number(choice string) []artifacts.Answer {
	return []artifacts.Answer{{ID: "release_number", Choice: choice}}
}

// toldOfRelease reports whether the run's node is given the release.
func (h *harness) toldOfRelease(run string) bool {
	h.Helper()
	all := h.artifacts("release-notes-1")
	return slices.ContainsFunc(h.node(run).Inputs, func(id string) bool {
		return slices.ContainsFunc(all, func(a artifacts.Envelope) bool { return a.ID == id && a.Kind == artifacts.Release })
	})
}

func TestEveryStageOfAReleaseIsToldWhatItReleases(t *testing.T) {
	h := newHarness(t, nodes.Off)
	r := h.releasing()
	if got := h.run(r.ID); !got.Release || got.Fix || got.Mode != nodes.Manual || got.Route.Depth != "" || len(got.Route.Stages) != 5 {
		t.Fatalf("%+v", got)
	}
	if !h.toldOfRelease(r.ID) {
		t.Error("the first stage is not given the release")
	}
	h.end(r.ID, asks())
	h.must(h.engine.Answer(h.ctx, r.ID, number("0.10.0")))
	if !h.toldOfRelease(r.ID) {
		t.Error("the repeated stage is not given the release")
	}
	h.end(r.ID, output(artifacts.Specification))
	if !h.toldOfRelease(r.ID) {
		t.Error("the next stage is not given the release")
	}
}

// No mode takes the recommended number: a person answers.
func TestTheNumberOfAReleaseIsAPersons(t *testing.T) {
	h := newHarness(t, nodes.Free)
	r := h.releasing()
	h.end(r.ID, asks())
	got := h.run(r.ID)
	if got.Status != nodes.RunWaiting || got.Need != nodes.NeedAnswer {
		t.Fatalf("%s %s", got.Status, got.Need)
	}
}

// An analysis that says what to do without that answer is refused, in every attempt.
func TestAnAnalysisWithoutTheNumberIsRefused(t *testing.T) {
	h := newHarness(t, nodes.Off)
	r := h.releasing()
	before := h.node(r.ID).ID
	h.end(r.ID, output(artifacts.Specification))
	if n := h.node(r.ID); n.ID != before || n.Stage != "analyze" || n.Output != "" {
		t.Fatalf("%+v", n)
	}
	var a nodes.Attempt
	h.must(h.store.Read(h.ctx, func(tx nodes.Tx) error {
		list, err := tx.Attempts(before)
		a = list[0]
		return err
	}))
	if a.Status != nodes.AttemptFailed {
		t.Errorf("%+v", a)
	}
}

// The number has to be later than the last one.
func TestANumberThatIsNotLaterIsRefused(t *testing.T) {
	h := newHarness(t, nodes.Off)
	r := h.releasing()
	h.end(r.ID, asks())
	for _, choice := range []string{"0.9.0", "0.8.0", "soon", "v1.0.0"} {
		if err := h.engine.Answer(h.ctx, r.ID, number(choice)); !refused(err) || !strings.Contains(err.Error(), "0.9.0") {
			t.Errorf("%s: %v", choice, err)
		}
	}
	h.must(h.engine.Answer(h.ctx, r.ID, number("0.10.0")))
}

// Another class is no other route for a release.
func TestAClassCountsForNothingInARelease(t *testing.T) {
	h := newHarness(t, nodes.Off)
	r := h.releasing()
	h.end(r.ID, asks())
	h.must(h.engine.Answer(h.ctx, r.ID, number("1.0.0")))
	res := output(artifacts.Specification)
	res.Artifact = []byte("---\nclass: T3\nclass_reason: it is large\n---\n# Specification\n")
	h.end(r.ID, res)
	got := h.run(r.ID)
	if got.Status != nodes.RunRunning || h.node(r.ID).Stage != "implement" {
		t.Errorf("%s %s %s", got.Status, got.Need, h.node(r.ID).Stage)
	}
	for name, err := range map[string]error{
		"confirm": h.engine.ConfirmClass(context.Background(), r.ID, true),
		"choose":  h.engine.ChooseClass(context.Background(), r.ID, process.T3),
	} {
		if !refused(err) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

var oneChange = strings.Repeat("a", 40)

// releaseTree are the files of the run's tree and of its base; "unreadable" is one that cannot be read.
type releaseTree struct{ now, base map[string]string }

func (f releaseTree) read(from map[string]string, name string) ([]byte, bool, error) {
	text, ok := from[name]
	if text == "unreadable" {
		return nil, false, errors.New("it is a link")
	}
	return []byte(text), ok, nil
}

func (f releaseTree) InTree(_ context.Context, tree, name string) ([]byte, bool, error) {
	if tree != "/work/trees/release" {
		return nil, false, errors.New("another tree")
	}
	return f.read(f.now, name)
}

func (releaseTree) TopFiles(context.Context, string, string) ([]string, error) { return nil, nil }
func (releaseTree) FilesIn(context.Context, string, string, string) ([]string, error) {
	return nil, nil
}

func (f releaseTree) AtCommit(_ context.Context, root, commit, name string) ([]byte, bool, error) {
	if root != "/work/app" || commit != "abc" {
		return nil, false, errors.New("another commit")
	}
	return f.read(f.base, name)
}

func releaseChange(summary string) executors.Result {
	hash := strings.Repeat("c", 40)
	content, err := artifacts.EncodeChange(artifacts.ChangeContent{Summary: summary, Base: hash, Tree: hash, Patch: "p"})
	if err != nil {
		panic(err)
	}
	return executors.Result{Status: executors.Completed, Kind: artifacts.Change, Artifact: content}
}

// The report of a release's change is held to the files: one that does not hold, or that cannot be
// held to them, fails the attempt and says why.
func TestAReportOfAReleaseIsHeldToTheFiles(t *testing.T) {
	good := "## Release\n\n```json\n" + `{"number":"1.0.0","section":"Release 1.0.0","changes":[{"change":"` + oneChange + `","left_out":"unseen"}]}` + "\n```\n"
	for name, c := range map[string]struct {
		summary string
		files   nodes.Files
		says    string
	}{
		"as it is":           {summary: good},
		"no block":           {summary: "done", says: "## Release"},
		"the number missing": {summary: good, files: releaseTree{now: map[string]string{"VERSION": "0.9.0"}}, says: "does not stand"},
		"unreadable":         {summary: good, files: releaseTree{now: map[string]string{"VERSION": "unreadable"}}, says: "cannot be read"},
		"nothing reads":      {summary: good, files: nil, says: "cannot be read"},
	} {
		h := newHarness(t, nodes.Off)
		r := h.releasing()
		h.end(r.ID, asks())
		h.must(h.engine.Answer(h.ctx, r.ID, number("1.0.0")))
		h.end(r.ID, output(artifacts.Specification))
		if c.files != nil || name == "nothing reads" {
			h.engine.Files = c.files
		}
		a := h.claim(r.ID)
		h.must(h.engine.Finish(h.ctx, a.ID, releaseChange(c.summary)))
		h.must(h.store.Read(h.ctx, func(tx nodes.Tx) (err error) { a, err = tx.Attempt(a.ID); return err }))
		if c.says == "" {
			if a.Status != nodes.AttemptCompleted {
				t.Errorf("%s: %+v", name, a)
			}
		} else if a.Status != nodes.AttemptFailed || !strings.Contains(a.Failure.Message, c.says) {
			t.Errorf("%s: %s %q, want %q", name, a.Status, a.Failure.Message, c.says)
		}
	}
}

// A release is started by a person alone, told nothing secret, in a tree of its own and only at the
// level its base was chosen for.
func TestWhatARunOfAReleaseIsNotStartedWith(t *testing.T) {
	h := newHarness(t, nodes.Off)
	h.source.Proc.Release = processtest.Shipping(process.T2)
	for _, s := range h.source.Proc.Release.Stages {
		h.source.Proc.Instructions[s.InstructionVersion] = processtest.Instruction(s.Name)
	}
	h.must(h.engine.CreateTask(h.ctx, h.project, nodes.NewTask{ID: "release-notes-1", Title: "Release", Class: process.T2}))
	chosen, err := h.engine.PrepareRelease(h.ctx, h.project, "release-notes-1", "abc")
	h.must(err)
	plain, err := artifacts.EncodeRelease(artifacts.ReleaseContent{})
	h.must(err)
	secret, err := artifacts.EncodeRelease(artifacts.ReleaseContent{Document: "token ghp_" + strings.Repeat("a1B2", 9)})
	h.must(err)
	level := h.projectNow().Reach
	for name, c := range map[string]struct {
		ctx     context.Context
		tree    string
		level   reach.Level
		content []byte
	}{
		"an agent":      {ctx: h.agentCtx(), tree: "/work/trees/release", level: level, content: plain},
		"a secret":      {ctx: h.ctx, tree: "/work/trees/release", level: level, content: secret},
		"the checkout":  {ctx: h.ctx, tree: "/work/app", level: level, content: plain},
		"a moved level": {ctx: h.ctx, tree: "/work/trees/release", level: reach.Commit, content: plain},
	} {
		if _, err := h.engine.StartRelease(c.ctx, h.project, "release-notes-1", chosen, c.tree, nodes.Begun{Level: c.level}, c.content); !refused(err) {
			t.Errorf("%s: %v", name, err)
		}
	}
	_, err = h.engine.StartRelease(h.ctx, h.project, "release-notes-1", chosen, "/work/trees/release", nodes.Begun{Level: level}, plain)
	h.must(err)
}

// noted are tasks that keep what was written of how far a release's notes go.
type noted struct {
	tasks
	through map[string]string
}

func (n noted) SetNotesThrough(_, id, commit string) error {
	n.through[id] = commit
	return nil
}

// Jig's state of a release's task says how far the notes go: the base of its run.
func TestHowFarTheNotesGoIsWrittenForARelease(t *testing.T) {
	h := newHarness(t, nodes.Off)
	r := h.releasing()
	kept := noted{h.files, map[string]string{}}
	h.engine.Tasks = kept
	h.must(h.engine.NoteThrough(h.ctx, r.ID))
	if got := kept.through["release-notes-1"]; got != "abc" {
		t.Errorf("notes_through %q", got)
	}
}
