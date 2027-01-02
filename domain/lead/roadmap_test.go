package lead_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/forge"
	"github.com/fapost-reel/reel/domain/jigformat"
	"github.com/fapost-reel/reel/domain/lead"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/nodes/nodestest"
	"github.com/fapost-reel/reel/domain/process/processtest"
	"github.com/fapost-reel/reel/domain/reach"
)

const (
	reelMap  = ".ai/specs/reel/roadmap.md"
	otherMap = ".ai/specs/other/roadmap.md"
	theMap   = "# Roadmap\n\n## Phase 1 — Build\n" +
		"- [ ] `done` — the parser\n" +
		"- [ ] `open-one` — not merged\n" +
		"- [ ] reader — read it (after: done)\n" +
		"- [ ] page — show it (after: reader)\n" +
		"- [ ] fog: queue — fill it\n" +
		"- [ ] Fixes #12 — ask @bob\n"
)

// mapping reads the specifications of a commit from the publisher's files, and the branches of the
// person's repository: those Reel kept and those of Jig.
type mapping struct {
	*processtest.Source
	w *roadmapping
}

func (m mapping) Specs(_ context.Context, _, commit string) (out []jigformat.SpecFiles, err error) {
	m.w.pub.mu.Lock()
	defer m.w.pub.mu.Unlock()
	for _, id := range []string{"other", "reel"} {
		if roadmap, ok := m.w.pub.docs[commit][".ai/specs/"+id+"/roadmap.md"]; ok {
			out = append(out, jigformat.SpecFiles{ID: id, Spec: []byte("# " + id + "\n"), Roadmap: []byte(roadmap)})
		}
	}
	return out, nil
}

func (m mapping) BranchTaken(_ context.Context, _, name string) (bool, error) {
	m.w.pub.mu.Lock()
	defer m.w.pub.mu.Unlock()
	_, ok := m.w.pub.kept[name]
	return ok, nil
}

func (m mapping) BranchTips(_ context.Context, _, name string) ([]nodes.Tip, error) {
	m.w.pub.mu.Lock()
	defer m.w.pub.mu.Unlock()
	tips := tipsOf(m.w.pub.kept, name)
	for i := range tips {
		tips[i].CheckedOut = tips[i].Name == m.w.pub.checkedOut
	}
	return tips, nil
}

func (m mapping) Contains(_ context.Context, _, _, tip string) (bool, error) {
	m.w.pub.mu.Lock()
	defer m.w.pub.mu.Unlock()
	return m.w.pub.merged[tip], nil
}

// counted counts the writes of the queue and may hold the first back.
type counted struct {
	*nodestest.Tasks
	w *roadmapping
}

func (c counted) EnqueueAll(root string, batch []nodes.Queueing) error {
	c.w.writes++
	if hold := c.w.holding; hold != nil {
		c.w.holding = nil
		c.w.held <- struct{}{}
		<-hold
	}
	return c.Tasks.EnqueueAll(root, batch)
}

// recording runs a step of another beside a build of the commit.
type recording struct {
	*publisher
	beside func()
}

func (r recording) Build(ctx context.Context, root string, c nodes.Commit) (string, error) {
	sha, err := r.publisher.Build(ctx, root, c)
	if r.beside != nil {
		r.beside()
	}
	return sha, err
}

// roadmapping is a world whose default branch holds two roadmaps. The item "done" names a merged
// task and "open-one" one that is not.
type roadmapping struct {
	*publishing
	writes        int
	holding, held chan struct{}
	beside        func()
}

func newRoadmapping(t *testing.T) *roadmapping {
	t.Helper()
	w := &roadmapping{publishing: newPublishing(t), held: make(chan struct{}, 1)}
	w.pub.docs[base] = map[string]string{reelMap: theMap, otherMap: "# Other\n\n## Phase 2\n- [ ] the other thing\n"}
	w.bases = &bases{commit: base}
	w.tasks.SetStanding("done", nodes.TaskStanding{There: true, Status: "consolidated", Merged: true})
	w.tasks.SetStanding("open-one", nodes.TaskStanding{There: true, Status: "active"})
	return w
}

func (w *roadmapping) leader() *lead.Leader {
	l := w.publisherLeader()
	l.Engine.Source = mapping{w.source, w}
	l.Engine.Forge = forgeBranches{w.pub}
	l.Engine.Tasks = counted{w.tasks, w}
	l.Publisher = recording{w.pub, w.beside}
	return l
}

func (w *roadmapping) daemon() (stop func()) { return run(w.world, w.leader()) }

// main moves the default branch: the files given are written over it, and "" removes one.
func (w *roadmapping) main(changes map[string]string) {
	(&deciding{w.publishing}).main(changes)
}

// mark is the item of a roadmap as a person sees it on the page, by its title or its task.
func (w *roadmapping) mark(spec, name string) lead.RoadmapMark {
	w.t.Helper()
	w.pub.mu.Lock()
	commit := w.bases.commit
	roadmap := w.pub.docs[commit][".ai/specs/"+spec+"/roadmap.md"]
	w.pub.mu.Unlock()
	for _, s := range jigformat.ParseRoadmap([]byte(roadmap)).Count(nil) {
		for _, i := range s.Items {
			if title, _, _ := jigformat.Parts(i.Text); title == name || i.Task == name {
				return lead.RoadmapMark{Handle: i.Handle, Text: i.Text, Phase: s.Phase, Checked: i.Checked, Task: i.Task, Action: "check"}
			}
		}
	}
	w.t.Fatalf("no item %s", name)
	return lead.RoadmapMark{}
}

func (w *roadmapping) filing(name, id string, after ...string) lead.RoadmapMark {
	w.t.Helper()
	m := w.mark("reel", name)
	m.Action, m.Priority = "file", 4
	m.New = &nodes.NewTask{ID: id, Title: name, Goal: "Do " + name + "."}
	for _, on := range after {
		m.After = append(m.After, nodes.After{Task: on})
	}
	return m
}

func (w *roadmapping) linking(name, id string) lead.RoadmapMark {
	w.t.Helper()
	m := w.mark("reel", name)
	m.Action, m.Linked, m.Priority = "link", id, 3
	return m
}

func (w *roadmapping) send(marks ...lead.RoadmapMark) (nodes.FileChange, error) {
	w.t.Helper()
	return w.leader().SendRoadmap(w.ctx, w.project, lead.RoadmapSet{Spec: "reel", Items: marks})
}

func (w *roadmapping) edits() (out []nodes.FileChange) {
	w.t.Helper()
	w.read(func(tx nodes.Tx) (err error) {
		out, err = tx.FileChanges(w.project, nodes.RoadmapEdits)
		return err
	})
	return out
}

func (w *roadmapping) specs() lead.Specs {
	w.t.Helper()
	read, err := w.leader().ReadSpecs(w.ctx, w.project)
	w.must(err)
	return read
}

// nothing checks that a sending left no task, no record and no commit.
func (w *roadmapping) nothing(name string, ids ...string) {
	w.t.Helper()
	for _, id := range ids {
		if w.exists(id) {
			w.t.Errorf("%s: %s was made", name, id)
		}
	}
	if len(w.edits()) != 0 || w.writes != 0 || w.queueLen() != 0 {
		w.t.Errorf("%s: %d sets, %d writes of the queue", name, len(w.edits()), w.writes)
	}
}

func movedHandles(err error) []string {
	var m *lead.RoadmapMovedError
	if errors.As(err, &m) {
		return m.Handles
	}
	return nil
}

func heldItems(err error) []string {
	var h *nodes.ItemsHeldError
	if errors.As(err, &h) {
		return h.Handles
	}
	return nil
}

// An item that is another by now than the one the person was shown sends nothing and files nothing:
// its text, its phase, its mark or its task.
func TestOnlyTheItemThatWasShownIsFiled(t *testing.T) {
	for name, after := range map[string]string{
		"the text":  strings.Replace(theMap, "read it (", "read it twice (", 1),
		"the phase": strings.Replace(theMap, "- [ ] reader", "## Phase 2\n- [ ] reader", 1),
		"checked":   strings.Replace(theMap, "- [ ] reader", "- [x] reader", 1),
		"filed":     strings.Replace(theMap, "- [ ] reader", "- [ ] `jigs` — reader", 1),
		"gone":      strings.Replace(theMap, "- [ ] reader — read it (after: done)\n", "", 1),
	} {
		w := newRoadmapping(t)
		m := w.filing("reader", "reader")
		w.main(map[string]string{reelMap: after})
		_, err := w.send(m)
		if !errors.Is(err, nodes.ErrFileChanged) || !slices.Equal(movedHandles(err), []string{m.Handle}) {
			t.Errorf("%s: %v", name, err)
		}
		w.nothing(name, "reader")
		if len(w.pub.built) != 0 {
			t.Errorf("%s: built %d", name, len(w.pub.built))
		}
	}
	// Elsewhere the roadmap may move.
	w := newRoadmapping(t)
	m := w.filing("reader", "reader")
	w.main(map[string]string{reelMap: strings.Replace(theMap, "ask @bob", "ask them", 1)})
	sent, err := w.send(m)
	w.must(err)
	if sent.Base != moved || !strings.Contains(string(sent.Files[0].After), "- [ ] `reader` — reader — read it") || !strings.Contains(string(sent.Files[0].After), "ask them") {
		t.Errorf("%+v", sent)
	}
}

// Tasks are filed before the set is recorded, in one write of the queue with what they wait for. A
// wait that is met or cannot be held is dropped, and every other says where the roadmap says it.
func TestFiledTasksAreQueuedInOneWriteWithTheirWaits(t *testing.T) {
	w := newRoadmapping(t)
	w.tasks.SetStanding("open-one", nodes.TaskStanding{There: true, Status: "active", Started: true})
	w.task("queued")
	w.enqueue("queued", 3)
	writes := w.writes
	sent, err := w.send(w.filing("reader", "reader", "done"), w.filing("page", "page", "reader", "open-one", "queued", "done", "nobody"))
	w.must(err)
	if w.writes-writes != 1 {
		t.Errorf("%d writes of the queue", w.writes-writes)
	}
	want := []nodes.After{{Task: "reader", Reason: "the roadmap says: after reader"}, {Task: "queued", Reason: "the roadmap says: after queued"}}
	if got := w.tasks.Waits("page"); !slices.Equal(got, want) || len(w.tasks.Waits("reader")) != 0 {
		t.Errorf("page waits for %+v, reader for %+v", got, w.tasks.Waits("reader"))
	}
	for _, id := range []string{"reader", "page"} {
		f, err := w.tasks.Read(root, id)
		w.must(err)
		if !strings.Contains(string(f.Brief), "\nSpec: .ai/specs/reel/ — Phase 1\n") {
			t.Errorf("%s: %q", id, f.Brief)
		}
	}
	after := string(sent.Files[0].After)
	want2 := strings.Replace(strings.Replace(theMap, "- [ ] reader", "- [ ] `reader` — reader", 1), "- [ ] page", "- [ ] `page` — page", 1)
	if after != want2 || sent.Files[0].Path != reelMap || len(sent.Files) != 1 || sent.State != nodes.ChangeSending || sent.Kind != nodes.RoadmapEdits {
		t.Errorf("%+v", sent)
	}
	if e := sent.Edits; len(e) != 2 || e[0].Action != nodes.EditFile || e[0].Task != "reader" || e[0].Phase != 1 || e[0].Spec != "reel" || e[1].Task != "page" {
		t.Errorf("%+v", e)
	}
	if w.pub.built[0].Message != "File reader, page from the roadmap of reel\n" {
		t.Errorf("%q", w.pub.built[0].Message)
	}
	if !strings.HasPrefix(sent.Branch, "task/roadmap-") || len(sent.Branch) != len("task/roadmap-")+8 {
		t.Errorf("branch %q", sent.Branch)
	}
}

// A circle of waits files nothing, and keeps no later set from being sent.
func TestACircleOfWaitsSendsNothing(t *testing.T) {
	w := newRoadmapping(t)
	_, err := w.send(w.filing("reader", "reader", "page"), w.filing("page", "page", "reader"))
	if !errors.Is(err, nodes.ErrRefused) {
		t.Errorf("%v", err)
	}
	w.nothing("circle", "reader", "page")
	_, err = w.send(w.filing("reader", "reader"), w.filing("page", "page", "reader"))
	w.must(err)
}

// An id that is taken, and a set that is not one of one specification's items each once, send nothing.
func TestARefusedSetSendsNothing(t *testing.T) {
	w := newRoadmapping(t)
	w.task("reader")
	m := w.filing("reader", "reader")
	if _, err := w.send(m); !errors.Is(err, nodes.ErrTaskExists) {
		t.Errorf("taken: %v", err)
	}
	if _, err := w.send(w.filing("page", "x"), w.filing("reader", "x")); !errors.Is(err, nodes.ErrRefused) {
		t.Errorf("one id twice: %v", err)
	}
	if _, err := w.send(w.filing("page", "x"), w.filing("page", "y")); !errors.Is(err, nodes.ErrRefused) {
		t.Errorf("one item twice: %v", err)
	}
	other := w.filing("page", "x")
	other.Handle, other.Text = w.mark("other", "the other thing").Handle, "the other thing"
	if _, err := w.send(other); !errors.Is(err, nodes.ErrFileChanged) {
		t.Errorf("an item of another specification: %v", err)
	}
	if _, err := w.send(); !errors.Is(err, nodes.ErrRefused) {
		t.Errorf("nothing: %v", err)
	}
	if _, err := w.leader().SendRoadmap(w.ctx, w.project, lead.RoadmapSet{Spec: "none", Items: []lead.RoadmapMark{w.filing("page", "x")}}); !errors.Is(err, nodes.ErrRefused) {
		t.Errorf("no such specification: %v", err)
	}
	if w.exists("x") || w.exists("y") || len(w.edits()) != 0 {
		t.Error("something was made")
	}
}

// While Jig has roadmap edits waiting on spec/<id>, or an epic holds the roadmap, nothing of the
// specification is sent, and the page says why.
func TestAWaitingBranchOfJigStopsItsSpecification(t *testing.T) {
	for name, c := range map[string]struct {
		says  string
		block func(w *roadmapping)
	}{
		"a local branch":               {"spec/reel", func(w *roadmapping) { w.pub.kept["spec/reel"] = "x" }},
		"a branch on origin":           {"spec/reel", func(w *roadmapping) { w.pub.pushed["spec/reel"] = "x" }},
		"an open epic":                 {"epic", func(w *roadmapping) { w.main(map[string]string{reelMap: "Epic: epic/reel\n" + theMap}) }},
		"a forge that does not answer": {"spec/reel", func(w *roadmapping) { w.pub.fails["branches"] = fault{executors.Network} }},
	} {
		w := newRoadmapping(t)
		c.block(w)
		if _, err := w.send(w.filing("reader", "reader")); err == nil || !strings.Contains(err.Error(), c.says) {
			t.Errorf("%s: %v", name, err)
		}
		w.nothing(name, "reader")
		read := w.specs()
		if !strings.Contains(read.Blocked["reel"], c.says) {
			t.Errorf("%s: blocked %q", name, read.Blocked)
		}
		if name != "a forge that does not answer" && read.Blocked["other"] != "" {
			t.Errorf("%s: blocked %q", name, read.Blocked)
		}
	}
}

type counting struct {
	forgeBranches
	lead.Publisher
	listed, asked []string
}

func (c *counting) BranchTipsOnForge(ctx context.Context, root, account, name string) ([]nodes.Tip, error) {
	c.listed = append(c.listed, name)
	return c.forgeBranches.BranchTipsOnForge(ctx, root, account, name)
}

func (c *counting) MergedInto(ctx context.Context, root, account, head, commit, base string) (bool, error) {
	c.asked = append(c.asked, head)
	return c.Publisher.MergedInto(ctx, root, account, head, commit, base)
}

// One listing for all specifications, and a merge the forge has said yes to is not asked again.
func TestAReadingOfSpecificationsAsksTheForgeLittle(t *testing.T) {
	w := newRoadmapping(t)
	w.reach(reach.PullRequest)
	for spec, into := range map[string]string{"spec/reel": "main", "spec/other": "staging"} {
		w.pub.pushed[spec], w.pub.ended[spec], w.pub.into[spec] = "x", true, into
	}
	l := w.leader()
	forge := &counting{forgeBranches: forgeBranches{w.pub}, Publisher: l.Publisher}
	l.Engine.Forge, l.Publisher = forge, forge
	read := func(asked []string, reel, other string) {
		t.Helper()
		forge.listed, forge.asked, w.outbox.basesFor = nil, nil, 0
		got, err := l.ReadSpecs(w.ctx, w.project)
		w.must(err)
		slices.Sort(forge.asked)
		if !slices.Equal(forge.listed, []string{"spec"}) || !slices.Equal(forge.asked, asked) || w.outbox.basesFor > 1 {
			t.Errorf("listed %q, asked %q, %d times the default branch", forge.listed, forge.asked, w.outbox.basesFor)
		}
		for id, says := range map[string]string{"reel": reel, "other": other} {
			if why := got.Blocked[id]; says == "" && why != "" || !strings.Contains(why, says) {
				t.Errorf("%s: %q", id, why)
			}
		}
	}
	read([]string{"spec/other", "spec/reel"}, "", "on the forge")
	read([]string{"spec/other"}, "", "on the forge")
	w.pub.fails["ended"] = fault{executors.Network}
	read([]string{"spec/other"}, "", "cannot be asked")
	delete(w.pub.fails, "ended")
	read([]string{"spec/other"}, "", "on the forge")
	w.pub.fails["branches"] = fault{executors.Network}
	read(nil, "cannot be asked", "cannot be asked")
}

func TestAMergedBranchStopsItsSpecificationNoMore(t *testing.T) {
	for name, c := range map[string]struct {
		level reach.Level
		then  func(p *publisher)
		says  string
	}{
		"merged here and there": {reach.PullRequest, func(p *publisher) {
			p.kept["spec/reel"], p.pushed["spec/reel"], p.merged["in"] = "in", "in", true
		}, ""},
		"merged, but checked out here": {reach.Commit, func(p *publisher) {
			p.kept["spec/reel"], p.merged["in"], p.checkedOut = "in", true, "spec/reel"
		}, "is checked out on this Mac"},
		"squash-merged": {reach.PullRequest, func(p *publisher) {
			p.kept["spec/reel"], p.pushed["spec/reel"] = "squashed", "squashed"
			p.ended["spec/reel"], p.endedAt["spec/reel"], p.into["spec/reel"] = true, "squashed", "main"
		}, ""},
		"merged into another branch": {reach.PullRequest, func(p *publisher) {
			p.pushed["spec/reel"], p.ended["spec/reel"], p.into["spec/reel"] = "x", true, "staging"
		}, "on the forge"},
		"merged into a branch not known": {reach.PullRequest, func(p *publisher) {
			p.pushed["spec/reel"], p.ended["spec/reel"] = "x", true
		}, "on the forge"},
		"merged at the level commit": {reach.Commit, func(p *publisher) {
			p.kept["spec/reel"], p.merged["in"] = "in", true
			p.fails["branches"] = fault{executors.Network}
		}, ""},
		"a commit after the squash": {reach.PullRequest, func(p *publisher) {
			p.pushed["spec/reel"] = "more"
			p.ended["spec/reel"], p.endedAt["spec/reel"] = true, "squashed"
		}, "on the forge"},
		"merged here, ahead on the forge": {reach.PullRequest, func(p *publisher) {
			p.kept["spec/reel"], p.pushed["spec/reel"], p.merged["in"] = "in", "ahead", true
		}, "on the forge"},
		"ahead here": {reach.PullRequest, func(p *publisher) {
			p.kept["spec/reel"], p.pushed["spec/reel"], p.merged["in"] = "ahead", "in", true
		}, "on this Mac"},
		"an open pull request": {reach.PullRequest, func(p *publisher) { p.pushed["spec/reel"] = "open" }, "on the forge"},
		"a forge that cannot say how it ended": {reach.PullRequest, func(p *publisher) {
			p.pushed["spec/reel"], p.fails["ended"] = "x", fault{executors.Network}
		}, "cannot be asked"},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				w := newRoadmapping(t)
				w.reach(c.level)
				c.then(w.pub)
				stop := w.daemon()
				defer stop()
				read, err := w.leader().ReadSpecs(w.ctx, w.project)
				w.must(err)
				why := read.Blocked["reel"]
				_, err = w.leader().SendRoadmap(w.ctx, w.project, lead.RoadmapSet{Spec: "reel", Items: []lead.RoadmapMark{w.mark("reel", "done")}})
				settle()
				switch {
				case c.says == "" && (why != "" || err != nil):
					t.Errorf("blocked %q, %v", why, err)
				case c.says != "" && (!strings.Contains(why, c.says) || !strings.Contains(why, "spec/reel") || err == nil || strings.Contains(why, "Jig")):
					t.Errorf("blocked %q, %v", why, err)
				}
			})
		})
	}
}

// However a set ended without a merge, it holds its items: a second press files nothing. A closed
// pull request and a branch that is gone free them.
func TestAnEndedSetHoldsItsItems(t *testing.T) {
	for name, c := range map[string]struct {
		level reach.Level
		free  func(p *publisher, branch string)
	}{
		"an open pull request": {reach.PullRequest, func(p *publisher, b string) { p.ended[b] = false }},
		"a pushed branch":      {reach.Branch, func(p *publisher, b string) { delete(p.pushed, b) }},
		"a kept branch":        {reach.Commit, func(p *publisher, b string) { delete(p.kept, b) }},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				w := newRoadmapping(t)
				w.reach(c.level)
				stop := w.daemon()
				defer stop()
				first := w.filing("reader", "reader")
				sent, err := w.send(first)
				w.must(err)
				settle()
				if _, err = w.send(w.filing("reader", "again")); !slices.Equal(heldItems(err), []string{first.Handle}) || w.exists("again") {
					t.Errorf("%v", err)
				}
				if read := w.specs(); len(read.Waiting) != 1 || read.Waiting[0].ID != sent.ID || read.Unsendable != "" {
					t.Errorf("%+v %q", read.Waiting, read.Unsendable)
				}
				w.pub.mu.Lock()
				c.free(w.pub, sent.Branch)
				w.pub.mu.Unlock()
				if read := w.specs(); len(read.Waiting) != 0 {
					t.Errorf("freed: %+v", read.Waiting)
				}
				if _, err = w.send(w.filing("reader", "again")); err != nil {
					t.Errorf("freed: %v", err)
				}
			})
		})
	}
}

// A pull request left open and merged by a person has put its edits in place: the item is held no
// longer, and is checked once its task has merged. The page and the sending agree.
func TestAMergedByHandSetLetsItsItemBeChecked(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newRoadmapping(t)
		w.reach(reach.PullRequest)
		stop := w.daemon()
		defer stop()
		sent, err := w.send(w.filing("reader", "reader"))
		w.must(err)
		settle()
		if got := w.change(sent.ID); got.State != nodes.ChangeOpened {
			t.Fatalf("%s: %q", got.State, got.Reason)
		}
		w.pub.mu.Lock()
		w.pub.ended[sent.Branch] = true
		w.pub.mu.Unlock()
		w.main(map[string]string{reelMap: string(sent.Files[0].After)})
		w.tasks.SetStanding("reader", nodes.TaskStanding{There: true, Status: "consolidated", Merged: true})
		if read := w.specs(); len(read.Waiting) != 0 {
			t.Errorf("waiting: %+v", read.Waiting)
		}
		if _, err := w.send(w.mark("reel", "reader")); err != nil {
			t.Errorf("check: %v", err)
		}
	})
}

// One set is under way at a time, and the page says so.
func TestASetUnderWayTakesNoOther(t *testing.T) {
	w := newRoadmapping(t)
	_, err := w.send(w.filing("reader", "reader"))
	w.must(err)
	if _, err := w.send(w.filing("page", "page")); !errors.Is(err, nodes.ErrRefused) || !strings.Contains(err.Error(), "under way") || w.exists("page") {
		t.Errorf("%v", err)
	}
	if read := w.specs(); read.Unsendable == "" || len(read.Waiting) != 1 || read.Level != reach.Merge {
		t.Errorf("%+v", read)
	}
}

// Two presses at once, one of each specification, wait for each other: the second files nothing.
func TestTwoPressesAtOnceFileOneSet(t *testing.T) {
	w := newRoadmapping(t)
	release := make(chan struct{})
	w.holding = release
	l := w.leader()
	other := w.mark("other", "the other thing")
	other.Action, other.New = "file", &nodes.NewTask{ID: "other", Title: "Other", Goal: "Do it."}
	first := w.filing("reader", "reader")
	one, two := make(chan error, 1), make(chan error, 1)
	go func() {
		_, err := l.SendRoadmap(w.ctx, w.project, lead.RoadmapSet{Spec: "reel", Items: []lead.RoadmapMark{first}})
		one <- err
	}()
	<-w.held
	go func() {
		_, err := l.SendRoadmap(w.ctx, w.project, lead.RoadmapSet{Spec: "other", Items: []lead.RoadmapMark{other}})
		two <- err
	}()
	// Time for the second to file its task, were it not held.
	select {
	case err := <-two:
		t.Fatalf("the second did not wait: %v", err)
	case <-time.After(300 * time.Millisecond):
	}
	close(release)
	if err := <-one; err != nil {
		t.Fatal(err)
	}
	if err := <-two; !errors.Is(err, nodes.ErrRefused) {
		t.Errorf("the second: %v", err)
	}
	if w.exists("other") || w.queueLen() != 1 {
		t.Errorf("%d queued", w.queueLen())
	}
}

// A record that is refused after the tasks were made says which are filed: they are not made again.
func TestARefusedRecordNamesTheFiledTasks(t *testing.T) {
	w := newRoadmapping(t)
	w.beside = func() {
		w.must(w.engine(w.store).RecordFileChange(w.ctx, nodes.FileChange{ID: "theirs", Project: w.project,
			Kind: nodes.RoadmapEdits, State: nodes.ChangeSending}, nodes.Anew{}))
	}
	_, err := w.send(w.filing("reader", "reader"), w.filing("page", "page", "reader"))
	var filed *lead.TasksFiledError
	if !errors.As(err, &filed) || !errors.Is(err, nodes.ErrRefused) || !slices.Equal(filed.IDs, []string{"reader", "page"}) {
		t.Fatalf("%v", err)
	}
	if !strings.Contains(err.Error(), "reader, page are filed and in the queue") || !w.exists("reader") || w.queueLen() != 2 || len(w.edits()) != 1 {
		t.Errorf("%v", err)
	}
}

// A checked item is checked once: a second press records nothing and opens nothing.
func TestAnItemIsCheckedOnce(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newRoadmapping(t)
		stop := w.daemon()
		defer stop()
		shown := w.mark("reel", "done")
		sent, err := w.send(shown)
		w.must(err)
		settle()
		if got := w.change(sent.ID); got.State != nodes.ChangeMerged || w.pub.built[0].Message != "Check a roadmap item of reel\n" {
			t.Fatalf("%s %q, %q", got.State, got.Reason, w.pub.built[0].Message)
		}
		for _, event := range []string{"roadmap.sending", "roadmap.merged"} {
			if len(w.events("", event)) != 1 {
				t.Errorf("no event %s", event)
			}
		}
		if want := strings.Replace(theMap, "- [ ] `done`", "- [x] `done`", 1); string(sent.Files[0].After) != want {
			t.Errorf("%q", sent.Files[0].After)
		}
		w.main(map[string]string{reelMap: string(sent.Files[0].After)})
		built, opened := len(w.pub.built), len(w.pub.opened)
		// As the page shows it by now, and as a page left open shows it.
		for _, m := range []lead.RoadmapMark{w.mark("reel", "done"), shown} {
			if _, err := w.send(m); !errors.Is(err, nodes.ErrRefused) || !strings.Contains(err.Error(), "Nothing to send") {
				t.Errorf("%v", err)
			}
		}
		if len(w.edits()) != 1 || len(w.pub.built) != built || len(w.pub.opened) != opened {
			t.Errorf("%d sets, %d commits", len(w.edits()), len(w.pub.built))
		}
	})
}

// Only an item whose task is known to have merged is checked.
func TestOnlyAMergedTaskIsChecked(t *testing.T) {
	w := newRoadmapping(t)
	for _, name := range []string{"open-one", "reader"} {
		if _, err := w.send(w.mark("reel", name)); !errors.Is(err, nodes.ErrRefused) {
			t.Errorf("%s: %v", name, err)
		}
	}
	w.nothing("unmerged")
}

// Right before the merge the default branch is read anew: an item that moved, an epic or Jig's branch
// that came meanwhile and the team's rules leave the pull request open.
func TestAMovedItemIsNotMerged(t *testing.T) {
	for name, c := range map[string]struct {
		then func(w *roadmapping)
		says string
	}{
		"the text": {func(w *roadmapping) {
			w.main(map[string]string{reelMap: strings.Replace(theMap, "read it (", "read it twice (", 1)})
		}, "changed on the default branch since you saw it, so it was not merged"},
		"another task": {func(w *roadmapping) {
			w.main(map[string]string{reelMap: strings.Replace(theMap, "- [ ] reader", "- [ ] `jigs` — reader", 1)})
		}, "since you saw it"},
		"the roadmap gone":   {func(w *roadmapping) { w.main(map[string]string{reelMap: ""}) }, "not merged"},
		"an epic":            {func(w *roadmapping) { w.main(map[string]string{reelMap: "Epic: epic/reel\n" + theMap}) }, "epic"},
		"a local branch":     {func(w *roadmapping) { w.main(nil); w.pub.kept["spec/reel"] = "x" }, "spec/reel"},
		"a branch on origin": {func(w *roadmapping) { w.main(nil); w.pub.pushed["spec/reel"] = "x" }, "spec/reel"},
		"a rule of the team": {func(w *roadmapping) { w.main(map[string]string{".ai/config.yaml": teamFile + "hooks.ship: [a.sh]\n"}) }, "hooks.ship"},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				w := newRoadmapping(t)
				sent, err := w.send(w.filing("reader", "reader"))
				w.must(err)
				c.then(w)
				stop := w.daemon()
				defer stop()
				settle()
				got := w.change(sent.ID)
				if got.State != nodes.ChangeOpened || !strings.Contains(got.Reason, c.says) || len(w.merges()) != 0 {
					t.Errorf("%s: %q, merged %q", got.State, got.Reason, w.merges())
				}
			})
		})
	}
}

// The rest of the roadmap may change, and a set a person merged is found merged though other lines
// changed afterwards.
func TestASetSomebodyMergedIsSaidMergedThoughTheRoadmapMoved(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newRoadmapping(t)
		sent, err := w.send(w.filing("reader", "reader"))
		w.must(err)
		w.main(map[string]string{reelMap: strings.Replace(string(sent.Files[0].After), "ask @bob", "ask them", 1)})
		stop := w.daemon()
		defer stop()
		time.Sleep(5 * time.Minute)
		synctest.Wait()
		if got := w.change(sent.ID); got.State != nodes.ChangeWaiting || len(w.merges()) != 0 {
			t.Fatalf("%s: %q", got.State, got.Reason)
		}
		w.outbox.set(func(o *outbox) { o.state = forge.State{Merged: true} })
		settle()
		if got := w.change(sent.ID); got.State != nodes.ChangeMerged {
			t.Errorf("merged by a person: %s %q", got.State, got.Reason)
		}
	})
	synctest.Test(t, func(t *testing.T) {
		w := newRoadmapping(t)
		sent, err := w.send(w.filing("reader", "reader"))
		w.must(err)
		w.main(map[string]string{reelMap: strings.Replace(theMap, "ask @bob", "ask them", 1)})
		stop := w.daemon()
		defer stop()
		settle()
		if got := w.change(sent.ID); got.State != nodes.ChangeMerged {
			t.Errorf("another line: %s %q", got.State, got.Reason)
		}
	})
}

// The commit and the title carry no text of an item, and an id that is not plain is counted: nothing
// in them closes an issue or calls anybody. The body holds texts in code spans.
func TestARoadmapCommitNamesNobody(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newRoadmapping(t)
		stop := w.daemon()
		defer stop()
		sent, err := w.send(w.filing("Fixes #12", "Fix.ID"), w.mark("reel", "done"))
		w.must(err)
		settle()
		if got := w.pub.built[0].Message; got != "Edit the roadmap of reel: file 1, check 1\n" {
			t.Errorf("%q", got)
		}
		if len(w.pub.opened) != 1 {
			t.Fatalf("%+v %q", w.pub.opened, w.change(sent.ID).Reason)
		}
		pull := w.pub.opened[0]
		for _, want := range []string{"This changes .ai/specs/reel/roadmap.md and no other file.", "- file: `Fix.ID` — `Fixes #12 — ask @bob`", "- check: `done` — "} {
			if !strings.Contains(pull.Body, want) {
				t.Errorf("no %q in %q", want, pull.Body)
			}
		}
	})
	w := newRoadmapping(t)
	_, err := w.send(w.filing("Fixes #12", "Fix.ID"))
	w.must(err)
	if got := w.pub.built[0].Message; got != "File 1 task from the roadmap of reel\n" {
		t.Errorf("%q", got)
	}
}

// The team's rules hold a set of roadmap edits as they hold one of knowledge, and a level lowered on
// the way ends it with its tasks filed.
func TestARoadmapKeepsToTheRulesAndTheLevel(t *testing.T) {
	for file, says := range map[string]string{"hooks.ship: [a.sh]\n": "hooks.ship", "forge: none\n": "forge: none", "git.flow: staging\n": "git.flow"} {
		w := newRoadmapping(t)
		w.pub.files[base] = file
		if _, err := w.send(w.filing("reader", "reader")); !errors.Is(err, nodes.ErrRefused) || !strings.Contains(err.Error(), says) {
			t.Errorf("%s: %v", says, err)
		}
		w.nothing(says, "reader")
		if read := w.specs(); !strings.Contains(read.Unsendable, says) {
			t.Errorf("%s: the page says %q", says, read.Unsendable)
		}
	}
	synctest.Test(t, func(t *testing.T) {
		w := newRoadmapping(t)
		sent, err := w.send(w.filing("reader", "reader"))
		w.must(err)
		w.reach(reach.Commit)
		stop := w.daemon()
		defer stop()
		settle()
		if got := w.change(sent.ID); got.State != nodes.ChangeFailed || len(w.pub.steps()) != 0 || !w.exists("reader") {
			t.Errorf("%s %q, did %q", got.State, got.Reason, w.pub.steps())
		}
	})
}

// A task left behind, made for the specification and named by no item, is offered, and a link queues
// it with the form's priority and waits. A task with no Spec: line gets one and keeps its place.
func TestATaskThatIsThereIsLinked(t *testing.T) {
	w := newRoadmapping(t)
	e := w.engine(w.store)
	w.must(e.CreateTask(w.ctx, w.project, nodes.NewTask{ID: "left", Title: "Left", Goal: "Read it.", Spec: ".ai/specs/reel/ — Phase 1"}))
	w.must(e.CreateTask(w.ctx, w.project, nodes.NewTask{ID: "bare", Title: "Bare", Goal: "Show it."}))
	w.must(e.CreateTask(w.ctx, w.project, nodes.NewTask{ID: "gone", Title: "Gone", Goal: "Gone.", Spec: ".ai/specs/reel/"}))
	w.tasks.SetStatus("gone", "abandoned")
	if got := w.specs().Unnamed["reel"]; !slices.Equal(got, []string{"left"}) {
		t.Errorf("unnamed %q", got)
	}
	linked := w.linking("reader", "left")
	linked.After = []nodes.After{{Task: "done"}}
	sent, err := w.send(linked, w.linking("page", "bare"))
	w.must(err)
	q, err := w.tasks.Queue(root)
	w.must(err)
	if len(q.Items) != 1 || q.Items[0].ID != "left" || q.Items[0].Priority != "3" {
		t.Errorf("%+v", q.Items)
	}
	f, err := w.tasks.Read(root, "bare")
	w.must(err)
	if !strings.Contains(string(f.Brief), "Spec: .ai/specs/reel/ — Phase 1\n") {
		t.Errorf("%q", f.Brief)
	}
	if !strings.Contains(string(sent.Files[0].After), "- [ ] `left` — reader") || !strings.Contains(string(sent.Files[0].After), "- [ ] `bare` — page") {
		t.Errorf("%q", sent.Files[0].After)
	}
}

// A link takes no task another item names, none that is not there, none given up and none that was
// started without naming the specification.
func TestALinkThatIsRefused(t *testing.T) {
	w := newRoadmapping(t)
	e := w.engine(w.store)
	for _, id := range []string{"started", "another", "elsewhere", "gone"} {
		n := nodes.NewTask{ID: id, Title: id, Goal: "Do."}
		if id == "elsewhere" {
			n.Spec = ".ai/specs/other/"
		}
		w.must(e.CreateTask(w.ctx, w.project, n))
	}
	w.task("done")
	w.tasks.SetStanding("started", nodes.TaskStanding{There: true, Status: "active", Started: true})
	w.tasks.SetStatus("gone", "abandoned")
	for name, c := range map[string]struct {
		kind  error
		says  string
		marks []lead.RoadmapMark
	}{
		"named by another item": {nodes.ErrRefused, "named by another item", []lead.RoadmapMark{w.linking("reader", "done")}},
		"twice in the set":      {nodes.ErrRefused, "in the set twice", []lead.RoadmapMark{w.linking("reader", "another"), w.linking("page", "another")}},
		"not there":             {nodes.ErrNotFound, "", []lead.RoadmapMark{w.linking("reader", "nobody")}},
		"started":               {nodes.ErrRefused, "started", []lead.RoadmapMark{w.linking("reader", "started")}},
		"another specification": {nodes.ErrRefused, "another specification", []lead.RoadmapMark{w.linking("reader", "elsewhere")}},
		"given up":              {nodes.ErrRefused, "abandoned", []lead.RoadmapMark{w.linking("reader", "gone")}},
	} {
		if _, err := w.send(c.marks...); !errors.Is(err, c.kind) || !strings.Contains(err.Error(), c.says) {
			t.Errorf("%s: %v", name, err)
		}
	}
	w.nothing("links")
}
