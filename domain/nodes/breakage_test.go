package nodes_test

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/fapost-reel/reel/domain/journal"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/reach"
)

// breakageAt is what a form of the run's breakage filled in now is for.
func (h *harness) breakageAt(run nodes.Run) nodes.BreakageAt {
	h.Helper()
	at, _, err := h.engine.MayNameBreakage(h.ctx, run.Project, run.ID)
	h.must(err)
	return at
}

// fileMending makes the task and has the run wait for it, as the page does.
func (h *harness) fileMending(at nodes.BreakageAt, task string) {
	h.Helper()
	h.must(h.engine.CreateTask(h.ctx, h.project, nodes.NewTask{ID: task, Title: "t", Goal: "g"}))
	h.must(h.engine.NameBreakage(h.ctx, at, task))
}

// startMending starts a run of the task beside the one that holds the checkout.
func (h *harness) startMending(task string) nodes.Run {
	h.Helper()
	chosen, err := h.engine.PrepareBreakage(h.ctx, h.project, task, "abc")
	h.must(err)
	r, err := h.engine.StartFix(h.ctx, h.project, task, chosen, "/work/trees/"+task, nodes.Begun{Level: h.projectReach()})
	h.must(err)
	return r
}

func (h *harness) breakageMerged(r nodes.Run) {
	h.Helper()
	h.must(h.engine.Store.Write(h.ctx, func(tx nodes.Tx) error {
		now := time.Now()
		return tx.AppendEvent(journal.Event{Scope: journal.Scope{Project: r.Project, Task: r.Task, Run: r.ID}, Type: nodes.PullMerged,
			Actor: journal.Reel, Version: "reel-test", OccurredAt: now, RecordedAt: now})
	}))
}

// named are the tasks of the breakage records of a run, and the one its stop waits for.
func (h *harness) named(at nodes.BreakageAt) (all []string, now string) {
	h.Helper()
	h.must(h.engine.Store.Read(h.ctx, func(tx nodes.Tx) error {
		said, err := tx.Decisions(at.Run)
		if err != nil {
			return err
		}
		for _, d := range said {
			if d.Kind == "breakage" {
				all = append(all, d.Choice)
			}
		}
		r, err := tx.Run(at.Run)
		if err != nil {
			return err
		}
		b, err := nodes.BreakageOf(tx, r, at.Node)
		if b != nil {
			now = b.Task
		}
		return err
	}))
	return all, now
}

// refusedFor checks that neither the question before a task nor the naming takes the form.
func (h *harness) refusedFor(at nodes.BreakageAt, says ...string) {
	h.Helper()
	before, _ := h.named(at)
	for what, err := range map[string]error{
		"may file": h.engine.MayFileBreakage(h.ctx, h.project, at),
		"name":     h.engine.NameBreakage(h.ctx, at, "second"),
	} {
		if !errors.Is(err, nodes.ErrRefused) {
			h.Errorf("%s: %v", what, err)
			continue
		}
		for _, s := range says {
			if !strings.Contains(err.Error(), s) {
				h.Errorf("%s: %v, want %q", what, err, s)
			}
		}
	}
	if after, _ := h.named(at); len(after) != len(before) {
		h.Errorf("%q, want %q", after, before)
	}
}

func TestABreakageKeepsItsTask(t *testing.T) {
	t.Run("a form that did not see the task", func(t *testing.T) {
		h := newHarness(t, nodes.Off)
		old := h.breakageAt(h.stuck(nodes.Off))
		h.fileMending(old, "first")
		h.refusedFor(old, "first", "since this form was filled in")
		if _, now := h.named(old); now != "first" {
			h.Errorf("%q", now)
		}
	})
	t.Run("the task is under way", func(t *testing.T) {
		h := newHarness(t, nodes.Off)
		r := h.stuck(nodes.Off)
		h.fileMending(h.breakageAt(r), "first")
		at := h.breakageAt(r)
		h.startMending("first")
		h.refusedFor(at, "first", "under way")
		if _, _, err := h.engine.MayNameBreakage(h.ctx, r.Project, r.ID); err == nil || !strings.Contains(err.Error(), "under way") {
			h.Errorf("a form is filled in: %v", err)
		}
	})
	t.Run("the task was merged since", func(t *testing.T) {
		h := newHarness(t, nodes.Off)
		r := h.stuck(nodes.Off)
		h.fileMending(h.breakageAt(r), "first")
		mending := h.startMending("first")
		h.must(h.engine.Cancel(h.ctx, mending.ID, "not now"))
		at := h.breakageAt(r)
		h.breakageMerged(mending)
		h.refusedFor(at, "first", "was merged since")
		if _, now := h.named(at); now != "first" {
			h.Errorf("%q", now)
		}
	})
	t.Run("another stop", func(t *testing.T) {
		h := newHarness(t, nodes.Off)
		at := h.breakageAt(h.stuck(nodes.Off))
		at.Stop--
		h.refusedFor(at, "moved on")
	})
	t.Run("an agent and another project", func(t *testing.T) {
		h := newHarness(t, nodes.Off)
		at := h.breakageAt(h.stuck(nodes.Off))
		agent := nodes.As(h.ctx, journal.Who{Actor: journal.Agent, Conversation: "c", Client: "claude-code"})
		if err := h.engine.MayFileBreakage(agent, h.project, at); !errors.Is(err, nodes.ErrRefused) {
			h.Errorf("an agent asks: %v", err)
		}
		if err := h.engine.NameBreakage(agent, at, "first"); !errors.Is(err, nodes.ErrRefused) {
			h.Errorf("an agent names: %v", err)
		}
		if err := h.engine.MayFileBreakage(h.ctx, "another", at); !errors.Is(err, nodes.ErrNotFound) {
			h.Errorf("another project: %v", err)
		}
	})
}

// A task that is over holds no new one: its run was cancelled, it was merged, or it never had a run.
func TestAnotherTaskOfABreakageAfterTheFirstIsOver(t *testing.T) {
	for name, over := range map[string]func(h *harness){
		"cancelled": func(h *harness) { h.must(h.engine.Cancel(h.ctx, h.startMending("first").ID, "not now")) },
		"merged": func(h *harness) {
			r := h.startMending("first")
			h.must(h.engine.Cancel(h.ctx, r.ID, "merged by hand"))
			h.breakageMerged(r)
		},
		"without a run": func(*harness) {},
	} {
		t.Run(name, func(t *testing.T) {
			h := newHarness(t, nodes.Off)
			r := h.stuck(nodes.Off)
			h.fileMending(h.breakageAt(r), "first")
			over(h)
			at := h.breakageAt(r)
			if at.Mending != "first" || at.Merged != (name == "merged") {
				h.Fatalf("%+v", at)
			}
			h.must(h.engine.MayFileBreakage(h.ctx, h.project, at))
			h.fileMending(at, "second")
			if _, now := h.named(at); now != "second" {
				h.Errorf("%q", now)
			}
		})
	}
}

// What is red at a later verification may be something else, so the task of an earlier one holds nothing.
func TestATaskOfAnEarlierVerificationHoldsNoNewOne(t *testing.T) {
	for _, state := range []string{"under way", "merged after the form was filled in"} {
		t.Run(state, func(t *testing.T) {
			h := newHarness(t, nodes.Off)
			r := h.stuck(nodes.Off)
			earlier := h.breakageAt(r)
			h.fileMending(earlier, "first")
			mending := h.startMending("first")
			if state != "under way" {
				h.must(h.engine.Cancel(h.ctx, mending.ID, "not now"))
			}
			h.redAgain(r)
			at := h.breakageAt(r)
			if at.Node == earlier.Node || at.Mending != "first" {
				h.Fatalf("%+v after %+v", at, earlier)
			}
			if state != "under way" {
				h.breakageMerged(mending)
			}
			h.must(h.engine.MayFileBreakage(h.ctx, h.project, at))
			h.fileMending(at, "second")
		})
	}
}

// redAgain verifies the run that waits once more, red as before.
func (h *harness) redAgain(r nodes.Run) {
	h.Helper()
	h.must(h.engine.Repeat(h.ctx, r.ID))
	h.goTo("verify")
	h.send(redElsewhere())
}

func (h *harness) projectReach() (level reach.Level) {
	h.Helper()
	h.must(h.engine.Store.Read(h.ctx, func(tx nodes.Tx) error {
		p, err := tx.Project(h.project)
		level = p.Reach
		return err
	}))
	return level
}
