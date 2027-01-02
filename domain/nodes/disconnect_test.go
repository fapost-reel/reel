package nodes_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/fapost-reel/reel/domain/external"
	"github.com/fapost-reel/reel/domain/nodes"
)

func (h *harness) connected() (projects, away []nodes.Project) {
	h.Helper()
	h.must(h.store.Read(h.ctx, func(tx nodes.Tx) (err error) {
		if projects, err = tx.Projects(); err != nil {
			return err
		}
		away, err = tx.Disconnected()
		return err
	}))
	return projects, away
}

func TestADisconnectedProjectIsFoundNoMoreAndLosesNothing(t *testing.T) {
	h := newHarness(t, nodes.Free)
	r := h.auto("a")
	h.follow(r.ID)
	h.must(h.engine.DisconnectProject(h.ctx, h.project))

	projects, away := h.connected()
	if len(projects) != 0 || len(away) != 1 || away[0].ID != h.project || away[0].Autopilot != nodes.Off {
		t.Fatalf("%+v, away %+v", projects, away)
	}
	for name, act := range map[string]func() error{
		"disconnect": func() error { return h.engine.DisconnectProject(h.ctx, h.project) },
		"autopilot":  func() error { return h.engine.SetAutopilot(h.ctx, h.project, nodes.Free) },
		"start":      func() error { _, err := h.engine.StartManual(h.ctx, h.project, "a", "abc"); return err },
	} {
		if err := act(); !errors.Is(err, nodes.ErrNotFound) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if runs, err := h.engine.Unclosed(h.ctx); err != nil || len(runs) != 0 {
		t.Errorf("tasks to close %v, %v", runs, err)
	}

	// The folder added again is the same project, with what it had and its autopilot off.
	p, err := h.engine.AddProject(h.ctx, "/work/app")
	h.must(err)
	if projects, away = h.connected(); p.ID != h.project || p.Disconnected || len(projects) != 1 || len(away) != 0 || projects[0].Autopilot != nodes.Off {
		t.Errorf("%+v: %+v, away %+v", p, projects, away)
	}
	if h.run(r.ID).Status != nodes.RunCompleted {
		t.Errorf("%+v", h.run(r.ID))
	}
	var said []string
	for _, e := range h.events() {
		if strings.HasPrefix(e.Type, "project.") && strings.HasSuffix(e.Type, "connected") {
			said = append(said, e.Type+" "+string(e.Actor))
		}
	}
	if got := strings.Join(said, ", "); got != "project.disconnected person, project.connected person" {
		t.Error(got)
	}
}

func TestAProjectAtWorkIsNotDisconnected(t *testing.T) {
	for name, c := range map[string]struct {
		make func(h *harness)
		want string
	}{
		"a running run": {func(h *harness) { h.manual("a") }, "the run of a is not finished"},
		"a waiting run": {func(h *harness) { h.end(h.manual("a").ID, ask) }, "the run of a is not finished"},
		"many runs": {func(h *harness) {
			h.must(h.engine.SetAutopilot(h.ctx, h.project, nodes.Stops))
			h.must(h.engine.SetParallel(h.ctx, h.project, 5))
			for _, id := range []string{"d", "b", "c", "a"} {
				h.auto(id)
			}
		}, "the runs of a, b, c and 1 more are not finished"},
		"a conversation": {func(h *harness) {
			_, err := h.engine.Enter(context.Background(), nodes.Work{Kind: nodes.WorkDialog, Project: h.project})
			h.must(err)
		}, "a conversation is open"},
		"a merge": {func(h *harness) {
			_, err := h.engine.Enter(context.Background(), nodes.Work{Kind: nodes.WorkMerge, Project: h.project})
			h.must(err)
		}, "a pull request is being merged"},
		"a change on its way": {func(h *harness) {
			h.must(h.store.Write(h.ctx, func(tx nodes.Tx) error {
				return tx.InsertFileChange(nodes.FileChange{ID: "c1", Project: h.project, Kind: nodes.TeamSettings, State: nodes.ChangeWaiting})
			}))
		}, "a change of the project's files is on its way"},
	} {
		t.Run(name, func(t *testing.T) {
			h := newHarness(t, nodes.Off)
			c.make(h)
			err := h.engine.DisconnectProject(h.ctx, h.project)
			if !refused(err) || !strings.Contains(err.Error(), c.want) {
				t.Errorf("%v", err)
			}
			if projects, _ := h.connected(); len(projects) != 1 {
				t.Error("it was disconnected")
			}
		})
	}
}

// Another project's work says nothing about this one.
func TestAProjectBesideOneAtWorkIsDisconnected(t *testing.T) {
	h := newHarness(t, nodes.Off)
	other, err := h.engine.AddProject(h.ctx, "/work/other")
	h.must(err)
	h.manual("a")
	h.must(h.engine.DisconnectProject(h.ctx, other.ID))
	if projects, _ := h.connected(); len(projects) != 1 || projects[0].ID != h.project {
		t.Errorf("%+v", projects)
	}
}

// A project whose pull request Reel is to merge, or asks about, stays: back again, it would be merged by itself.
func TestAProjectWithAMergeAheadIsNotDisconnected(t *testing.T) {
	for name, asked := range map[string]bool{"waits for its checks": false, "waits for a yes": true} {
		t.Run(name, func(t *testing.T) {
			h := newHarness(t, nodes.Free)
			r := h.verified(nodes.Free)
			h.follow(r.ID)
			if asked {
				h.must(h.engine.AskMerge(h.ctx, r.ID, "c1"))
			}
			if err := h.engine.DisconnectProject(h.ctx, h.project); !refused(err) || !strings.Contains(err.Error(), "the pull request of "+r.Task+" waits to be merged") {
				t.Fatal(err)
			}
			if !asked {
				h.must(h.engine.AskMerge(h.ctx, r.ID, "c1"))
			}
			h.must(h.engine.LeaveOpen(h.ctx, r.ID, "c1"))
			h.must(h.engine.DisconnectProject(h.ctx, h.project))
		})
	}
}

// What begins with a run or a change, and not with the project, is held off too: a page may still stand open.
func TestNothingIsWrittenOfADisconnectedProject(t *testing.T) {
	h := newHarness(t, nodes.Off)
	r := h.manual("a")
	h.must(h.engine.Cancel(h.ctx, r.ID, "not needed"))
	h.must(h.engine.DisconnectProject(h.ctx, h.project))
	before := len(h.events())
	for name, act := range map[string]func() error{
		"a question about a merge": func() error { return h.engine.AskMerge(h.ctx, r.ID, "c1") },
		"a change of the team's file": func() error {
			return h.engine.RecordFileChange(h.ctx, nodes.FileChange{ID: "c1", Project: h.project, Kind: nodes.TeamSettings, State: nodes.ChangeSending}, nodes.Anew{})
		},
	} {
		if err := act(); err == nil {
			t.Errorf("%s was written", name)
		}
	}
	if got := len(h.events()); got != before {
		t.Errorf("%d events more", got-before)
	}
}

func TestEveryKindOfWorkInTheWayIsNamed(t *testing.T) {
	for _, kind := range []nodes.WorkKind{
		nodes.WorkRun, nodes.WorkScript, nodes.WorkDialog, nodes.WorkIssue, nodes.WorkMerge, nodes.WorkUpdate, nodes.WorkSend, nodes.WorkConnect,
		nodes.WorkBoard, nodes.WorkMessage, nodes.WorkPlace, nodes.WorkLeave,
	} {
		h := newHarness(t, nodes.Off)
		leave, err := h.engine.Enter(context.Background(), nodes.Work{Kind: kind, Project: h.project})
		h.must(err)
		err = h.engine.DisconnectProject(h.ctx, h.project)
		if !errors.Is(err, nodes.ErrRefused) || !strings.Contains(err.Error(), "first") {
			t.Errorf("%s: %v", kind, err)
		}
		leave()
	}
}

// Every kind of change holds the project until it has ended: nobody would see how it did.
func TestAChangeOfEveryKindHoldsTheProject(t *testing.T) {
	kinds := nodes.ChangeKinds()
	if !slices.Contains(kinds, nodes.BoardText) || len(kinds) != 5 {
		t.Errorf("%v", kinds)
	}
	for _, kind := range kinds {
		h := newHarness(t, nodes.Off)
		h.must(h.engine.RecordFileChange(h.ctx, nodes.FileChange{ID: "c1", Project: h.project, Kind: kind, State: nodes.ChangeSending}, nodes.Anew{}))
		if err := h.engine.DisconnectProject(h.ctx, h.project); !refused(err) || !strings.Contains(err.Error(), "a change of the project's files is on its way") {
			t.Errorf("%s: %v", kind, err)
		}
		h.endSet("c1", nodes.ChangeOpened)
		h.must(h.engine.DisconnectProject(h.ctx, h.project))
	}
}

// AC-07: another board may read the same as the one that was allowed, so a project that comes back moves no card until
// a person says yes again.
func TestAProjectThatComesBackHasNoYesToItsBoard(t *testing.T) {
	b := newBoard(t, external.Forward)
	off := func() (n int) {
		for _, e := range b.events() {
			if e.Type == nodes.BoardOff {
				n++
			}
		}
		return n
	}
	again := func() nodes.Project {
		b.must(b.engine.DisconnectProject(b.ctx, b.project))
		p, err := b.engine.AddProject(b.ctx, app)
		b.must(err)
		return p
	}
	if again(); off() != 0 {
		t.Error("a yes that nobody gave was taken back")
	}
	b.allow()
	p := again()
	if p.ID != b.project || p.BoardDigest != "" || p.BoardSince != 0 || p.BoardLeads != "" || off() != 1 {
		t.Errorf("%+v, taken back %d times", p, off())
	}
	if _, err := b.engine.CardRead(b.ctx, nodes.CardLook{Project: b.project, Issue: "FP-1", Setup: b.setup, Column: "Open"}); !refused(err) {
		t.Errorf("a card is moved by the old yes: %v", err)
	}
}
