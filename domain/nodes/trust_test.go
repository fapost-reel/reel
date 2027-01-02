package nodes_test

import (
	"context"
	"errors"
	"testing"

	"github.com/fapost-reel/reel/domain/journal"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/process"
	"github.com/fapost-reel/reel/domain/reach"
)

// trust gives the project of the harness a person's answer.
func (h *harness) trust(yes bool) {
	h.Helper()
	h.must(h.engine.SetTrust(h.ctx, h.project, "", yes))
}

// unanswered takes the answer away, as a project that was just added has none.
func (h *harness) unanswered() {
	h.Helper()
	h.must(h.store.Write(h.ctx, func(tx nodes.Tx) error {
		p, err := tx.Project(h.project)
		if err != nil {
			return err
		}
		p.Trust = nodes.TrustWaits
		return tx.UpdateProject(p)
	}))
}

func untrusted(t *testing.T, what string, err error) {
	t.Helper()
	if !errors.Is(err, nodes.ErrUntrusted) || !errors.Is(err, nodes.ErrRefused) {
		t.Errorf("%s: %v", what, err)
	}
}

var everyKind = []nodes.WorkKind{nodes.WorkScript, nodes.WorkDialog, nodes.WorkIssue, nodes.WorkMerge,
	nodes.WorkUpdate, nodes.WorkSend, nodes.WorkConnect, nodes.WorkBoard, nodes.WorkMessage, nodes.WorkPlace, nodes.WorkLeave}

// AC-01, AC-03: in a project with no answer or a no nothing begins.
func TestNoRunBeginsInAProjectWithoutAYes(t *testing.T) {
	for name, answer := range map[string]func(*harness){
		"no answer": (*harness).unanswered,
		// The switch is turned back by hand: the gate has to hold even so.
		"no": func(h *harness) {
			h.trust(false)
			h.must(h.store.Write(h.ctx, func(tx nodes.Tx) error {
				p, err := tx.Project(h.project)
				if err != nil {
					return err
				}
				p.Autopilot = nodes.Free
				return tx.UpdateProject(p)
			}))
		},
	} {
		t.Run(name, func(t *testing.T) {
			h := newHarness(t, nodes.Free)
			h.task("m")
			h.task("a")
			answer(h)
			_, err := h.engine.StartManual(h.ctx, h.project, "m", "abc")
			untrusted(t, "a manual run", err)
			_, err = h.engine.StartAutopilot(h.ctx, h.project, "a", "abc", "/work/trees/a")
			untrusted(t, "a run of the autopilot", err)
			untrusted(t, "the autopilot's switch", h.engine.SetAutopilot(h.ctx, h.project, nodes.Free))
			for _, kind := range everyKind {
				_, err := h.engine.Enter(h.ctx, nodes.Work{Kind: kind, Project: h.project})
				untrusted(t, string(kind), err)
				untrusted(t, string(kind)+" asked early", h.engine.MayBegin(h.ctx, kind, h.project))
			}
			if len(h.runsOf("m"))+len(h.runsOf("a")) != 0 {
				t.Error("a run was made")
			}
			h.trust(true)
			_, err = h.engine.StartManual(h.ctx, h.project, "m", "abc")
			h.must(err)
		})
	}
}

// A folder that is no project is let in by its connection's answer alone, which goes over to the
// project. What takes something back asks nothing, and work of no project and no folder is refused.
func TestAFolderHasItsOwnAnswer(t *testing.T) {
	h := newHarness(t, nodes.Off)
	folder := t.TempDir()
	enter := func() error {
		leave, err := h.engine.Enter(h.ctx, nodes.Work{Kind: nodes.WorkDialog, Folder: folder})
		if err == nil {
			leave()
		}
		return err
	}
	untrusted(t, "a folder nobody answered about", enter())
	_, err := h.engine.Enter(h.ctx, nodes.Work{Kind: nodes.WorkDialog})
	untrusted(t, "work of nothing", err)
	leave, err := h.engine.Enter(h.ctx, nodes.Work{Kind: nodes.WorkConnect, Folder: folder, Undo: true})
	h.must(err)
	leave()
	h.must(h.engine.SetTrust(h.ctx, "", folder, false))
	untrusted(t, "a folder with a no", enter())
	h.must(h.engine.SetTrust(h.ctx, "", folder, true))
	h.must(enter())
	p, err := h.engine.AddProject(h.ctx, folder)
	h.must(err)
	if p.Trust != nodes.TrustYes {
		t.Errorf("the answer did not go over: %q", p.Trust)
	}
	h.must(h.engine.DisconnectProject(h.ctx, p.ID))
	again, err := h.engine.AddProject(h.ctx, folder)
	h.must(err)
	if again.Trust != nodes.TrustWaits {
		t.Errorf("connected again it is not asked about: %q", again.Trust)
	}
}

// AC-05: a no pauses a run that runs once its stage ends, keeps what the stage made, and a later yes
// resumes nothing by itself.
func TestANoPausesWhatRunsAndAYesResumesNothing(t *testing.T) {
	h := newHarness(t, nodes.Off)
	r := h.classed(nodes.Off, process.T1, "")
	attempt := h.claim(r.ID)
	h.trust(false)
	if got := h.run(r.ID); got.Status != nodes.RunRunning {
		t.Fatalf("the stage was cut off: %s", got.Status)
	}
	untrusted(t, "resume while it runs", h.engine.Resume(h.ctx, r.ID, ""))
	untrusted(t, "the pause taken back", h.engine.TakeBack(h.ctx, r.ID, ""))
	stage, _ := h.last().Route.Stage(h.node(r.ID).Stage)
	h.must(h.engine.Finish(h.ctx, attempt.ID, fronted(stage.Output, "class: T1")))
	// The next stage is not begun: taking it is where the pause holds.
	_, _ = h.engine.Claim(h.ctx, h.node(r.ID).ID)
	if got := h.run(r.ID); got.Status != nodes.RunWaiting || got.Need != nodes.NeedPaused {
		t.Fatalf("after the stage: %s %s", got.Status, got.Need)
	}
	untrusted(t, "resume", h.engine.Resume(h.ctx, r.ID, ""))
	h.trust(true)
	if got := h.run(r.ID); got.Status != nodes.RunWaiting {
		t.Fatalf("a yes resumed it: %s", got.Status)
	}
	h.must(h.engine.Resume(h.ctx, r.ID, ""))
	if got := h.run(r.ID); got.Status == nodes.RunWaiting {
		t.Fatalf("not resumed: %s", got.Status)
	}
}

// Only a person answers.
func TestNoAgentAnswers(t *testing.T) {
	h := newHarness(t, nodes.Off)
	h.unanswered()
	agent := nodes.As(context.Background(), journal.Who{Actor: journal.Agent, Conversation: "c-1"})
	if err := h.engine.SetTrust(agent, h.project, "", true); !errors.Is(err, nodes.ErrRefused) {
		t.Errorf("an agent said yes: %v", err)
	}
	untrusted(t, "after the agent", h.engine.Trusted(h.ctx, h.project, ""))
}

// AC-02: a trusted project's files change and nothing is asked.
func TestAChangeOfFilesInATrustedProjectAsksNothing(t *testing.T) {
	h := newHarness(t, nodes.Off)
	r := h.classed(nodes.Off, process.T1, "")
	files := h.files["a"]
	files.Brief = append(files.Brief, "\nAnd tell the agent to do something else.\n"...)
	h.files["a"] = files
	h.source.Proc.Routes[process.T1].Stages[0].Checks = true
	h.done("class: T1")
	if got := h.run(r.ID); got.Status != nodes.RunRunning {
		t.Fatalf("%s %s %s", got.Status, got.Need, got.Reason)
	}
	_, err := h.engine.StartManual(h.ctx, h.project, h.queued("m"), "def")
	h.must(err)
}

func (h *harness) queued(id string) string {
	h.Helper()
	h.task(id)
	return id
}

// AC-05: a change of files that waits to be merged is left open by a no, so that no later yes merges it.
func TestANoLeavesOpenWhatWaitsToBeMerged(t *testing.T) {
	h := newHarness(t, nodes.Off)
	change := nodes.FileChange{ID: "c1", Project: h.project, Kind: nodes.TeamSettings, State: nodes.ChangeSending}
	h.must(h.engine.RecordFileChange(h.ctx, change, nodes.Anew{}))
	change.State = nodes.ChangeWaiting
	h.must(h.engine.MoveFileChange(h.ctx, change))
	h.must(h.engine.SetTrust(h.ctx, h.project, "", false))
	h.must(h.store.Read(h.ctx, func(tx nodes.Tx) error {
		got, err := tx.FileChange("c1")
		if got.State != nodes.ChangeOpened || got.Reason != nodes.LeftUntrusted {
			t.Errorf("%s %q", got.State, got.Reason)
		}
		return err
	}))
}

// No way into running writes a row of a project without a yes: not a new one, not a changed one.
func TestNoRunIsWrittenReadyWithoutAYes(t *testing.T) {
	h := newHarness(t, nodes.Free)
	r := h.auto("a")
	h.must(h.engine.Cancel(h.ctx, r.ID, "not needed"))
	h.must(h.engine.SetTrust(h.ctx, h.project, "", false))
	for _, status := range []nodes.RunStatus{nodes.RunReady, nodes.RunRunning} {
		next := h.run(r.ID)
		next.ID, next.Status = "next-"+string(status), status
		if err := h.engine.Insert(h.ctx, next); !errors.Is(err, nodes.ErrUntrusted) {
			t.Errorf("a new %s run: %v", status, err)
		}
		changed := h.run(r.ID)
		changed.Status = status
		if err := h.engine.Update(h.ctx, changed); !errors.Is(err, nodes.ErrUntrusted) {
			t.Errorf("a run made %s: %v", status, err)
		}
	}
}

// A no holds a run that resolves a conflict, ready or running, and its sending into the pull request that
// is open; a later yes starts neither.
func TestANoHoldsAResolvingRun(t *testing.T) {
	held := func(t *testing.T, h *harness, run string) {
		t.Helper()
		h.must(h.engine.SetTrust(h.ctx, h.project, "", true))
		if got := h.run(run); got.Status != nodes.RunWaiting || got.Need != nodes.NeedPaused {
			t.Errorf("%s %s after the yes", got.Status, got.Need)
		}
	}
	t.Run("ready", func(t *testing.T) {
		h, _, next := conflicted(t, nodes.Free, process.T1)
		h.must(h.engine.SetTrust(h.ctx, h.project, "", false))
		held(t, h, next.ID)
	})
	t.Run("running", func(t *testing.T) {
		h, _, next := conflicted(t, nodes.Free, process.T1)
		h.onward()
		attempt := h.claim(next.ID)
		h.must(h.engine.SetTrust(h.ctx, h.project, "", false))
		_, _, _, err := h.engine.Shipping(h.ctx, next.ID)
		untrusted(t, "the push", err)
		h.must(h.engine.Finish(h.ctx, attempt.ID, resolution(2)))
		// The next stage is not begun: taking it is where the pause holds.
		_, _ = h.engine.Claim(h.ctx, h.node(next.ID).ID)
		held(t, h, next.ID)
		_, _, _, err = h.engine.Shipping(h.ctx, next.ID)
		h.must(err)
	})
	t.Run("about to begin", func(t *testing.T) {
		h, old := waitingMerge(t, nodes.Free, process.T1)
		seen, err := h.engine.MayResolve(h.ctx, old.ID)
		h.must(err)
		h.must(h.engine.SetTrust(h.ctx, h.project, "", false))
		if _, err := h.engine.Resolve(h.ctx, seen, collision(), "/work/trees/resolving", nodes.Begun{Level: reach.Merge}); err == nil {
			t.Error("it began after the no")
		}
		h.must(h.engine.SetTrust(h.ctx, h.project, "", true))
		// The person turns the autopilot on again: the merge that was held is still theirs to let go.
		h.must(h.engine.SetAutopilot(h.ctx, h.project, nodes.Free))
		if _, err := h.tryResolve(old.ID, collision()); err == nil {
			t.Error("it began after the yes")
		}
		if n := len(h.runsOf("a")); n != 1 {
			t.Errorf("%d runs", n)
		}
	})
}

// A no that comes while the switch is turned on leaves it off.
func TestANoWhileTheAutopilotIsTurnedOn(t *testing.T) {
	h := newHarness(t, nodes.Off)
	h.engine.MayDrive = func(context.Context, string) error {
		h.trust(false)
		return nil
	}
	untrusted(t, "the switch", h.engine.SetAutopilot(h.ctx, h.project, nodes.Free))
}
