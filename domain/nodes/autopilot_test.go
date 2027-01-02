package nodes_test

import (
	"errors"
	"testing"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/journal"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/process"
)

// The table of the design: what happens at each stop, in each mode.
func TestDecide(t *testing.T) {
	for _, c := range []struct {
		need nodes.Need
		free nodes.Action
	}{
		{nodes.NeedAnswer, nodes.TakeRecommended},
		{nodes.NeedCircling, nodes.Fail},
		{nodes.NeedClass, nodes.StartNewRun},
		{nodes.NeedAttempts, nodes.Fail},
		{nodes.NeedUnknown, nodes.Wait},
		{nodes.NeedAccess, nodes.Wait},
		{nodes.NeedVerification, nodes.Fail},
		{nodes.NeedSend, nodes.Wait},
		{nodes.NeedGate, nodes.Approve},
		{nodes.NeedReview, nodes.Wait},
	} {
		s := nodes.Situation{Need: c.need, OwnTreeOnly: true}
		for _, mode := range []nodes.Mode{nodes.Manual, nodes.AutopilotStop} {
			if got := nodes.Decide(mode, s); got != nodes.Wait {
				t.Errorf("%s, %s: %s, want a person", mode, c.need, got)
			}
		}
		if got := nodes.Decide(nodes.AutopilotFree, s); got != c.free {
			t.Errorf("free, %s: %s, want %s", c.need, got, c.free)
		}
	}
	// What needs no person in any mode: a reader that is out of attempts, and a class that is not obeyed.
	for name, s := range map[string]nodes.Situation{
		"a reader":            {Need: nodes.NeedAttempts, Reader: true, OwnTreeOnly: true},
		"no grounds":          {Need: nodes.NeedClass, Lower: true, Unfounded: true},
		"raised before":       {Need: nodes.NeedClass, Lower: true, Raised: true},
		"declined":            {Need: nodes.NeedClass, Declined: true},
		"declined and higher": {Need: nodes.NeedClass, Declined: true, Raised: true},
	} {
		for _, mode := range []nodes.Mode{nodes.Manual, nodes.AutopilotStop, nodes.AutopilotFree} {
			if got := nodes.Decide(mode, s); got != nodes.GoOn {
				t.Errorf("%s, %s: %s, want go on", mode, name, got)
			}
		}
	}
	// A first class raises nothing: the autopilot goes on with it, and a person's own word needs no other.
	for name, c := range map[string]struct {
		s      nodes.Situation
		manual nodes.Action
	}{
		"first":                  {nodes.Situation{Need: nodes.NeedClass, First: true}, nodes.Wait},
		"first, set in the file": {nodes.Situation{Need: nodes.NeedClass, First: true, Given: true}, nodes.StartNewRun},
	} {
		if got := nodes.Decide(nodes.Manual, c.s); got != c.manual {
			t.Errorf("manual, %s: %s, want %s", name, got, c.manual)
		}
		for _, mode := range []nodes.Mode{nodes.AutopilotStop, nodes.AutopilotFree} {
			if got := nodes.Decide(mode, c.s); got != nodes.StartNewRun {
				t.Errorf("%s, %s: %s, want a new run", mode, name, got)
			}
		}
	}
	// A P0 or a P1 with a repair left is repaired in every mode.
	for _, mode := range []nodes.Mode{nodes.Manual, nodes.AutopilotStop, nodes.AutopilotFree} {
		if got := nodes.Decide(mode, nodes.Situation{Need: nodes.NeedReview, RepairsLeft: true, OwnTreeOnly: true}); got != nodes.Repair {
			t.Errorf("%s: %s, want a repair", mode, got)
		}
	}
	// A verification Reel ran is repaired while repairs are left, and then waits in every mode.
	for _, mode := range []nodes.Mode{nodes.Manual, nodes.AutopilotStop, nodes.AutopilotFree} {
		for left, want := range map[bool]nodes.Action{true: nodes.Repair, false: nodes.Wait} {
			s := nodes.Situation{Need: nodes.NeedVerification, Repairable: true, RepairsLeft: left, OwnTreeOnly: true}
			if got := nodes.Decide(mode, s); got != want {
				t.Errorf("%s, a red check with a repair left %v: %s, want %s", mode, left, got, want)
			}
		}
	}
	// A lower class with its reason is a person's to say, and under the gate nobody's without one.
	for name, c := range map[string]struct {
		s    nodes.Situation
		free nodes.Action
	}{
		"lower":                        {nodes.Situation{Need: nodes.NeedClass, Lower: true}, nodes.StartNewRun},
		"under the gate":               {nodes.Situation{Need: nodes.NeedClass, Lower: true, BelowGate: true}, nodes.GoOn},
		"raised after all":             {nodes.Situation{Need: nodes.NeedClass, Raised: true}, nodes.StartNewRun},
		"nothing bears out the result": {nodes.Situation{Need: nodes.NeedAttempts, Ungrounded: true, OwnTreeOnly: true}, nodes.Wait},
		"a reader stopped":             {nodes.Situation{Need: nodes.NeedAttempts, Reader: true, Interrupted: true, OwnTreeOnly: true}, nodes.Wait},
		"a reader unknown":             {nodes.Situation{Need: nodes.NeedUnknown, Reader: true, OwnTreeOnly: true}, nodes.Wait},
		"a reader's access":            {nodes.Situation{Need: nodes.NeedAccess, Reader: true}, nodes.Wait},
		"a paused run":                 {nodes.Situation{Need: nodes.NeedPaused, OwnTreeOnly: true}, nodes.Wait},
		"a stopped stage":              {nodes.Situation{Need: nodes.NeedStopped, OwnTreeOnly: true}, nodes.Wait},
	} {
		for _, mode := range []nodes.Mode{nodes.Manual, nodes.AutopilotStop} {
			if got := nodes.Decide(mode, c.s); got != nodes.Wait {
				t.Errorf("%s, %s: %s, want a person", mode, name, got)
			}
		}
		if got := nodes.Decide(nodes.AutopilotFree, c.s); got != c.free {
			t.Errorf("free, %s: %s, want %s", name, got, c.free)
		}
	}
	// A stage that acts outside, and one stopped with the daemon, are not given up without a person.
	for name, s := range map[string]nodes.Situation{
		"acts outside": {Need: nodes.NeedAttempts},
		"interrupted":  {Need: nodes.NeedAttempts, OwnTreeOnly: true, Interrupted: true},
	} {
		if got := nodes.Decide(nodes.AutopilotFree, s); got != nodes.Wait {
			t.Errorf("free, %s: %s, want a person", name, got)
		}
	}
}

func TestAutopilotWaitsWithStopsAndDecidesWithout(t *testing.T) {
	h := newHarness(t, nodes.Stops)
	stops := h.auto("a")
	h.end(stops.ID, ask)
	if r := h.run(stops.ID); r.Status != nodes.RunWaiting || r.Need != nodes.NeedAnswer {
		t.Errorf("with stops: %s %s, want waiting for an answer", r.Status, r.Need)
	}

	h.must(h.engine.SetAutopilot(h.ctx, h.project, nodes.Free))
	free := h.auto("b")
	h.end(free.ID, ask)
	n := h.node(free.ID)
	if h.run(free.ID).Status != nodes.RunRunning || n.Stage != "analyze" || n.From == "" || len(n.Inputs) != 3 {
		t.Fatalf("without stops: run %s, node %+v; want a new analyze node with the answers", h.run(free.ID).Status, n)
	}
	var made []nodes.Decision
	h.must(h.store.Read(h.ctx, func(tx nodes.Tx) (err error) { made, err = tx.Decisions(free.ID); return err }))
	if len(made) != 1 || made[0].By != journal.Autopilot || made[0].Choice != "sqlite" || made[0].Reason != "one machine" || len(made[0].Options) != 2 || made[0].Question == "" {
		t.Errorf("decisions = %+v, want the recommendation with its question, options and reason", made)
	}
	// The run keeps the mode it started with.
	if h.run(stops.ID).Mode != nodes.AutopilotStop {
		t.Error("the switch changed the mode of a started run")
	}
}

func TestAutopilotNeverAccepts(t *testing.T) {
	h := newHarness(t, nodes.Free)
	r := h.auto("a")
	h.follow(r.ID)
	var acceptance nodes.Acceptance
	h.must(h.store.Read(h.ctx, func(tx nodes.Tx) (err error) { acceptance, err = tx.Acceptance(r.ID); return err }))
	if h.run(r.ID).Status != nodes.RunCompleted || acceptance != nodes.Pending {
		t.Errorf("run %s, acceptance %s", h.run(r.ID).Status, acceptance)
	}
	h.must(h.engine.Accept(h.ctx, r.ID, true, "good"))
	if err := h.engine.Accept(h.ctx, r.ID, false, ""); err == nil {
		t.Error("a second verdict was taken")
	}
}

func TestAutopilotDoesNotAnswerOneStageForEver(t *testing.T) {
	h := newHarness(t, nodes.Free)
	r := h.auto("a")
	h.end(r.ID, ask)
	h.end(r.ID, ask)
	if got := h.run(r.ID).Status; got != nodes.RunRunning {
		t.Fatalf("after two rounds: %s", got)
	}
	h.end(r.ID, ask)
	var made []nodes.Decision
	h.must(h.store.Read(h.ctx, func(tx nodes.Tx) (err error) { made, err = tx.Decisions(r.ID); return err }))
	if last := made[len(made)-1]; len(made) != 3 || last.Kind != "close" || last.By != journal.Autopilot || last.Reason == "" {
		t.Errorf("decisions %+v, want two answers and the closing", made)
	}
	if got := h.run(r.ID); got.Status != nodes.RunFailed || got.Reason == "" {
		t.Errorf("after three rounds: %s %q, want failed with a reason", got.Status, got.Reason)
	}
}

func TestAutopilotDoesNotTakeATaskAgain(t *testing.T) {
	h := newHarness(t, nodes.Free)
	failed := h.auto("failed")
	h.end(failed.ID, failure(executors.Crash))
	h.end(failed.ID, failure(executors.Crash))
	if got := h.run(failed.ID).Status; got != nodes.RunFailed {
		t.Fatalf("attempts used up: %s", got)
	}
	cancelled := h.auto("cancelled")
	h.must(h.engine.Cancel(h.ctx, cancelled.ID, "no"))
	for _, task := range []string{"failed", "cancelled"} {
		if _, err := h.engine.StartAutopilot(h.ctx, h.project, task, "abc", "/work/trees/x"); !refused(err) {
			t.Errorf("%s: StartAutopilot = %v, want a refusal", task, err)
		}
		// A person may.
		_, err := h.engine.StartManual(h.ctx, h.project, task, "abc")
		h.must(err)
		r := h.runsOf(task)
		h.must(h.engine.Cancel(h.ctx, r[len(r)-1].ID, "done"))
	}
}

func (h *harness) runsOf(task string) (list []nodes.Run) {
	h.Helper()
	h.must(h.store.Read(h.ctx, func(tx nodes.Tx) (err error) {
		list, err = tx.Runs(nodes.RunFilter{Project: h.project, Task: task})
		return err
	}))
	return list
}

func TestAutopilotIsSuspended(t *testing.T) {
	refusesTheNext := func(h *harness) {
		h.Helper()
		h.task("next")
		_, err := h.engine.StartAutopilot(h.ctx, h.project, "next", "abc", "/work/trees/next")
		if h.projectNow().Suspended == "" || !refused(err) {
			h.Errorf("suspended %q, StartAutopilot = %v", h.projectNow().Suspended, err)
		}
		h.must(h.engine.ResumeAutopilot(h.ctx, h.project))
		_, err = h.engine.StartAutopilot(h.ctx, h.project, "next", "abc", "/work/trees/next")
		h.must(err)
	}
	t.Run("authentication", func(t *testing.T) {
		h := newHarness(t, nodes.Free)
		h.end(h.auto("a").ID, failure(executors.Authentication))
		refusesTheNext(h)
	})
	t.Run("configuration", func(t *testing.T) {
		h := newHarness(t, nodes.Stops)
		h.end(h.auto("a").ID, failure(executors.Configuration))
		refusesTheNext(h)
	})
	for name, position := range map[string]nodes.Switch{"three failures": nodes.Free, "three runs waiting without attempts": nodes.Stops} {
		t.Run(name, func(t *testing.T) {
			h := newHarness(t, position)
			for _, id := range []string{"a", "b", "c"} {
				if s := h.projectNow().Suspended; s != "" {
					t.Fatalf("suspended early, before %s: %s", id, s)
				}
				r := h.auto(id)
				h.end(r.ID, failure(executors.Timeout))
				h.end(r.ID, failure(executors.Timeout))
			}
			refusesTheNext(h)
		})
	}
	t.Run("a success between starts the count again", func(t *testing.T) {
		h := newHarness(t, nodes.Free)
		for _, id := range []string{"a", "b", "ok", "c", "d"} {
			r := h.auto(id)
			if id == "ok" {
				h.follow(r.ID)
				continue
			}
			h.end(r.ID, failure(executors.Timeout))
			h.end(r.ID, failure(executors.Timeout))
		}
		if s := h.projectNow().Suspended; s != "" {
			t.Errorf("suspended: %s", s)
		}
	})
}

func TestAutopilotOffOrTreeless(t *testing.T) {
	h := newHarness(t, nodes.Off)
	h.task("a")
	if _, err := h.engine.StartAutopilot(h.ctx, h.project, "a", "abc", "/work/trees/a"); !refused(err) {
		t.Errorf("switched off: %v", err)
	}
	h.must(h.engine.SetAutopilot(h.ctx, h.project, nodes.Free))
	if _, err := h.engine.StartAutopilot(h.ctx, h.project, "a", "abc", "/work/app"); !refused(err) {
		t.Errorf("in the main checkout: %v", err)
	}
}

func TestSlotsAndReadyRuns(t *testing.T) {
	h := newHarness(t, nodes.Stops)
	a, b := h.auto("a"), h.auto("b")
	h.task("c")
	if _, err := h.engine.StartAutopilot(h.ctx, h.project, "c", "abc", "/work/trees/c"); !errors.Is(err, nodes.ErrNoSlot) {
		t.Fatalf("a third run: %v", err)
	}
	// A manual run takes no slot.
	h.manual("hand")
	// A waiting run gives its slot up, and takes the next one before a new task.
	h.end(a.ID, ask)
	_, err := h.engine.StartAutopilot(h.ctx, h.project, "c", "abc", "/work/trees/c")
	h.must(err)
	h.must(h.engine.Answer(h.ctx, a.ID, []artifacts.Answer{{ID: "q1", Choice: "postgres"}}))
	if got := h.run(a.ID).Status; got != nodes.RunReady {
		t.Fatalf("answered with no slot free: %s", got)
	}
	if _, _, err := h.engine.Activate(h.ctx, h.project); !errors.Is(err, nodes.ErrNoSlot) {
		t.Errorf("Activate with both slots taken: %v", err)
	}
	h.follow(b.ID)
	h.task("d")
	if _, err := h.engine.StartAutopilot(h.ctx, h.project, "d", "abc", "/work/trees/d"); !refused(err) {
		t.Errorf("a new task before a ready run: %v", err)
	}
	got, ok, err := h.engine.Activate(h.ctx, h.project)
	h.must(err)
	if !ok || got.ID != a.ID {
		t.Errorf("Activate = %v %s, want the ready run", ok, got.Task)
	}
}

func TestModeOfARunChanges(t *testing.T) {
	h := newHarness(t, nodes.Stops)
	r := h.auto("a")
	h.end(r.ID, ask)
	h.must(h.engine.SetRunMode(h.ctx, r.ID, nodes.AutopilotFree))
	if got := h.run(r.ID); got.Status != nodes.RunReady || got.Mode != nodes.AutopilotFree || h.node(r.ID).From == "" {
		t.Errorf("a waiting run turned free: %s %s, node %+v", got.Status, got.Mode, h.node(r.ID))
	}
	m := h.manual("hand")
	if err := h.engine.SetRunMode(h.ctx, m.ID, nodes.AutopilotFree); !refused(err) {
		t.Errorf("a manual run turned free: %v", err)
	}
}

func TestRaisedClass(t *testing.T) {
	raised := executors.Result{Status: executors.Completed, Kind: artifacts.Specification, Artifact: []byte("---\nclass: T2\n---\n# Spec\n")}
	t2 := func(h *harness) {
		r := h.source.Proc.Routes["T1"]
		r.Class, r.Version = "T2", "t2/test"
		h.source.Proc.Routes["T2"] = r
	}

	h := newHarness(t, nodes.Free)
	t2(h)
	old := h.auto("a")
	h.end(old.ID, raised)
	runs := h.runsOf("a")
	if len(runs) != 2 || runs[0].Status != nodes.RunSuperseded || runs[1].Status != nodes.RunRunning || runs[1].Class != "T2" || runs[1].Previous != old.ID {
		t.Fatalf("without stops: %+v", runs)
	}
	if h.files["a"].Class != "T2" {
		t.Errorf("the task's class is %s", h.files["a"].Class)
	}
	if n := h.node(runs[1].ID); len(n.Inputs) != 2 {
		t.Errorf("the new run's first node reads %d artifacts, want the brief and the old specification", len(n.Inputs))
	}

	h = newHarness(t, nodes.Stops)
	t2(h)
	old = h.auto("a")
	h.end(old.ID, raised)
	if got := h.run(old.ID); got.Status != nodes.RunWaiting || got.Need != nodes.NeedClass {
		t.Fatalf("with stops: %s %s", got.Status, got.Need)
	}
	h.must(h.engine.ConfirmClass(h.ctx, old.ID, true))
	if runs = h.runsOf("a"); len(runs) != 2 || runs[1].Status != nodes.RunReady || h.files["a"].Class != "T2" {
		t.Errorf("confirmed: %+v", runs)
	}

	h = newHarness(t, nodes.Stops)
	old = h.auto("a")
	h.end(old.ID, raised)
	if err := h.engine.ConfirmClass(h.ctx, old.ID, true); !refused(err) {
		t.Errorf("a class without a route: %v", err)
	}
	h.must(h.engine.ConfirmClass(h.ctx, old.ID, false))
	if got := h.run(old.ID).Status; got != nodes.RunReady || h.node(old.ID).Stage != "implement" {
		t.Errorf("turned down: %s at %s", got, h.node(old.ID).Stage)
	}

	h = newHarness(t, nodes.Free)
	old = h.auto("a")
	h.end(old.ID, raised)
	if got := h.run(old.ID); got.Status != nodes.RunWaiting {
		t.Errorf("without a route for the class: %s, want a person", got.Status)
	}
}

func TestRepeatAfterNoAttemptIsLeft(t *testing.T) {
	h := newHarness(t, nodes.Off)
	r := h.manual("a")
	first := h.node(r.ID)
	h.end(r.ID, failure(executors.Network))
	if h.run(r.ID).Status != nodes.RunRunning {
		t.Fatal("one attempt left")
	}
	h.end(r.ID, failure(executors.Network))
	if got := h.run(r.ID); got.Status != nodes.RunWaiting || got.Need != nodes.NeedAttempts {
		t.Fatalf("%s %s", got.Status, got.Need)
	}
	if _, err := h.engine.Claim(h.ctx, first.ID); !refused(err) {
		t.Errorf("an attempt past the limit: %v", err)
	}
	h.must(h.engine.Repeat(h.ctx, r.ID))
	n := h.node(r.ID)
	if n.ID == first.ID || n.From != first.ID || h.run(r.ID).Status != nodes.RunRunning || h.nodesOf(r.ID)[0].Status != nodes.NodeFailed {
		t.Errorf("repeat: node %+v, run %s", n, h.run(r.ID).Status)
	}
}

// A runtime that never knows how it ended would otherwise take every task of the queue.
func TestOutcomesNobodyKnowsSuspendTheAutopilot(t *testing.T) {
	lost := executors.Result{Status: executors.Undetermined}
	for _, position := range []nodes.Switch{nodes.Stops, nodes.Free} {
		t.Run(string(position), func(t *testing.T) {
			h := newHarness(t, position)
			for i, id := range []string{"a", "b", "c"} {
				if p := h.projectNow(); p.Suspended != "" || p.Failures != i {
					t.Fatalf("before %s: %d failures, suspended %q", id, p.Failures, p.Suspended)
				}
				r := h.auto(id)
				h.end(r.ID, lost)
				if got := h.run(r.ID); got.Status != nodes.RunWaiting || got.Need != nodes.NeedUnknown {
					t.Fatalf("%s %s", got.Status, got.Need)
				}
			}
			if h.projectNow().Suspended == "" {
				t.Error("three in a row did not suspend")
			}
		})
	}
}

// stopOnce ends the run's node with an outcome nobody knows: the run waits for a person.
func (h *harness) stopOnce(_ nodes.Switch, run string) {
	h.Helper()
	h.end(run, executors.Result{Status: executors.Undetermined})
}

// repeat is what a person's "Repeat" does to an autopilot run: it queues, and takes a slot again.
func (h *harness) repeat(run string) {
	h.Helper()
	h.must(h.engine.Repeat(h.ctx, run))
	got, ok, err := h.engine.Activate(h.ctx, h.project)
	h.must(err)
	if !ok || got.ID != run {
		h.Fatalf("the repeated run is not active: %v %s", ok, got.ID)
	}
}

// A run a person repeats is still one run: it adds one failure, however often it stops.
func TestARepeatedRunIsOneFailure(t *testing.T) {
	for _, position := range []nodes.Switch{nodes.Stops, nodes.Free} {
		t.Run(string(position), func(t *testing.T) {
			h := newHarness(t, position)
			r := h.auto("a")
			for i := range 3 {
				h.stopOnce(position, r.ID)
				if got := h.run(r.ID); got.Status != nodes.RunWaiting {
					t.Fatalf("stop %d: run %s", i+1, got.Status)
				}
				if p := h.projectNow(); p.Failures != 1 || p.Suspended != "" {
					t.Fatalf("stop %d: %d failures, suspended %q", i+1, p.Failures, p.Suspended)
				}
				if i < 2 {
					h.repeat(r.ID)
				}
			}

			h.must(h.engine.Cancel(h.ctx, r.ID, "close"))
			if got := h.projectNow().Failures; got != 1 {
				t.Errorf("it is cancelled: %d failures, want 1", got)
			}
			h.follow(h.auto("b").ID)
			if got := h.projectNow().Failures; got != 0 {
				t.Errorf("a run completes: %d failures", got)
			}
		})
	}

	t.Run("a stop, a repeat and a repeated run that succeeds", func(t *testing.T) {
		h := newHarness(t, nodes.Stops)
		r := h.auto("a")
		h.stopOnce(nodes.Stops, r.ID)
		h.repeat(r.ID)
		h.follow(r.ID)
		if got := h.projectNow().Failures; got != 0 {
			t.Errorf("%d failures, want 0", got)
		}
	})

	t.Run("three runs", func(t *testing.T) {
		h := newHarness(t, nodes.Stops)
		for _, id := range []string{"a", "b", "c"} {
			r := h.auto(id)
			h.stopOnce(nodes.Stops, r.ID)
			h.repeat(r.ID)
			h.stopOnce(nodes.Stops, r.ID)
		}
		if p := h.projectNow(); p.Failures != 3 || p.Suspended == "" {
			t.Errorf("%d failures, suspended %q", p.Failures, p.Suspended)
		}
	})
}

// What is counted is read from the store, not remembered by the engine.
func TestARepeatedRunStaysOneFailureAfterRestart(t *testing.T) {
	h := newHarness(t, nodes.Stops)
	r := h.auto("a")
	h.stopOnce(nodes.Stops, r.ID)
	for range 2 {
		restarted := *h.engine
		h.engine = &restarted
		h.repeat(r.ID)
		h.stopOnce(nodes.Stops, r.ID)
	}
	if p := h.projectNow(); p.Failures != 1 || p.Suspended != "" {
		t.Errorf("%d failures, suspended %q", p.Failures, p.Suspended)
	}
}

func TestAnUnknownStopIsCountedOnce(t *testing.T) {
	failures := func(h *harness, want int, when string) {
		h.Helper()
		if got := h.projectNow().Failures; got != want {
			h.Errorf("%s: %d failures, want %d", when, got, want)
		}
	}
	h := newHarness(t, nodes.Free)
	r := h.auto("a")
	h.claim(r.ID)
	h.must(h.engine.Recover(h.ctx, proven))
	failures(h, 0, "the break-off that is one over the limit")
	h.claim(r.ID)
	h.must(h.engine.Recover(h.ctx, proven))
	failures(h, 0, "the repeat within the limit")
	h.claim(r.ID)
	// A tree that was not put back keeps the run waiting.
	h.must(h.engine.Recover(h.ctx, func(nodes.Run, nodes.Attempt) nodes.Proof { return nodes.Proof{ProcessStopped: true} }))
	failures(h, 1, "the run stops")
	h.must(h.engine.SetRunMode(h.ctx, r.ID, nodes.AutopilotStop))
	h.must(h.engine.SetRunMode(h.ctx, r.ID, nodes.AutopilotFree))
	failures(h, 1, "its mode changes")
	h.must(h.engine.Cancel(h.ctx, r.ID, "close"))
	failures(h, 1, "it is cancelled")

	h.follow(h.auto("ok").ID)
	failures(h, 0, "a run completes")

	cancelled := h.auto("b")
	h.claim(cancelled.ID)
	h.must(h.engine.Cancel(h.ctx, cancelled.ID, "no"))
	h.must(h.engine.Recover(h.ctx, nil))
	if got := h.run(cancelled.ID).Status; got != nodes.RunWaiting {
		t.Fatalf("run %s", got)
	}
	failures(h, 0, "a cancel was requested")
	h.must(h.engine.Cancel(h.ctx, cancelled.ID, "close"))

	hand := h.manual("hand")
	h.end(hand.ID, executors.Result{Status: executors.Undetermined})
	failures(h, 0, "a manual run")
}

// Filing into the queue is a person's action, and the journal says at what priority.
func TestEnqueueWritesTheQueueAndSaysSo(t *testing.T) {
	h := newHarness(t, nodes.Off)
	h.must(h.engine.CreateTask(h.ctx, h.project, nodes.NewTask{ID: "a", Title: "a", Class: process.T1}))
	for _, bad := range []int{-2, 6} {
		if err := h.engine.Enqueue(h.ctx, h.project, "a", bad); !errors.Is(err, nodes.ErrRefused) {
			t.Errorf("%d: %v", bad, err)
		}
	}
	h.must(h.engine.Enqueue(h.ctx, h.project, "a", 2))
	var said []journal.Event
	h.must(h.store.Read(h.ctx, func(tx nodes.Tx) error {
		all, err := tx.Events(0, 0)
		for _, e := range all {
			if e.Type == "task.queued" {
				said = append(said, e)
			}
		}
		return err
	}))
	if len(said) != 1 || said[0].Actor != journal.Person || said[0].Task != "a" || said[0].Reason != "2" {
		t.Errorf("%+v", said)
	}
}

// A pause and a stop are a person's: the autopilot lifts neither, in no mode and after no restart.
func TestAutopilotDoesNotGoOnFromAPauseOrAStop(t *testing.T) {
	h := newHarness(t, nodes.Stops)
	paused, stopped := h.auto("a"), h.auto("b")
	h.must(h.engine.Pause(h.ctx, paused.ID, ""))
	h.must(h.engine.Finish(h.ctx, h.stop(stopped.ID).ID, stoppedBy))
	for _, r := range []nodes.Run{paused, stopped} {
		h.must(h.engine.SetRunMode(h.ctx, r.ID, nodes.AutopilotFree))
	}
	h.must(h.engine.Recover(h.ctx, proven))
	if _, again, err := h.engine.Activate(h.ctx, h.project); err != nil || again {
		t.Errorf("activated: %v %v", again, err)
	}
	h.paused(paused.ID)
	h.isStopped(stopped.ID)
}
