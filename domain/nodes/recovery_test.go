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
)

func TestDecideOnAnUnknownOutcome(t *testing.T) {
	all := nodes.Situation{Need: nodes.NeedUnknown, ProcessStopped: true, CleanTree: true, OwnTreeOnly: true, AttemptsLeft: true}
	if got := nodes.Decide(nodes.AutopilotFree, all); got != nodes.Retry {
		t.Fatalf("every condition met: %s, want one repeat", got)
	}
	for name, c := range map[string]struct {
		without func(*nodes.Situation)
		want    nodes.Action
	}{
		"the old process may run": {func(s *nodes.Situation) { s.ProcessStopped = false }, nodes.Wait},
		"the tree is not clean":   {func(s *nodes.Situation) { s.CleanTree = false }, nodes.Wait},
		"the stage acts outside":  {func(s *nodes.Situation) { s.OwnTreeOnly = false }, nodes.Wait},
		"no attempt left":         {func(s *nodes.Situation) { s.AttemptsLeft = false }, nodes.Fail},
		"a reader with none left": {func(s *nodes.Situation) { s.AttemptsLeft, s.Reader = false, true }, nodes.GoOn},
		// A run that is closed would lose an unfinished change that nothing kept.
		"none left, dirty":   {func(s *nodes.Situation) { s.AttemptsLeft, s.CleanTree = false, false }, nodes.Wait},
		"none left, may run": {func(s *nodes.Situation) { s.AttemptsLeft, s.ProcessStopped = false, false }, nodes.Wait},
		"none left, outside": {func(s *nodes.Situation) { s.AttemptsLeft, s.OwnTreeOnly = false, false }, nodes.Wait},
	} {
		s := all
		c.without(&s)
		if got := nodes.Decide(nodes.AutopilotFree, s); got != c.want {
			t.Errorf("%s: %s, want %s", name, got, c.want)
		}
	}
	for _, mode := range []nodes.Mode{nodes.Manual, nodes.AutopilotStop} {
		if got := nodes.Decide(mode, all); got != nodes.Wait {
			t.Errorf("%s: %s, want a person", mode, got)
		}
	}
}

func proven(nodes.Run, nodes.Attempt) nodes.Proof {
	return nodes.Proof{ProcessStopped: true, CleanTree: true}
}

func TestRecover(t *testing.T) {
	for name, c := range map[string]struct {
		position nodes.Switch
		probe    func(nodes.Run, nodes.Attempt) nodes.Proof
		want     nodes.RunStatus
	}{
		"manual":               {nodes.Off, proven, nodes.RunWaiting},
		"with stops":           {nodes.Stops, proven, nodes.RunWaiting},
		"free, proven":         {nodes.Free, proven, nodes.RunRunning},
		"free, nothing proven": {nodes.Free, nil, nodes.RunWaiting},
	} {
		t.Run(name, func(t *testing.T) {
			h := newHarness(t, c.position)
			start := h.auto
			if c.position == nodes.Off {
				start = h.manual
			}
			r := start("a")
			// Only scheduled: the process may have started before anybody wrote that down.
			a, err := h.engine.Claim(h.ctx, h.node(r.ID).ID)
			h.must(err)
			h.must(h.engine.Recover(h.ctx, c.probe))
			var got nodes.Attempt
			h.must(h.store.Read(h.ctx, func(tx nodes.Tx) (err error) { got, err = tx.Attempt(a.ID); return err }))
			if got.Status != nodes.AttemptUnknown || h.run(r.ID).Status != c.want {
				t.Fatalf("attempt %s, run %s, want unknown and %s", got.Status, h.run(r.ID).Status, c.want)
			}
			_, err = h.engine.Claim(h.ctx, h.node(r.ID).ID)
			if c.want == nodes.RunWaiting {
				if !refused(err) {
					t.Errorf("an attempt while a person is awaited: %v", err)
				}
				h.must(h.engine.Repeat(h.ctx, r.ID))
				if r.Mode.Autopilot() {
					_, _, err := h.engine.Activate(h.ctx, h.project)
					h.must(err)
				}
				h.claim(r.ID)
				return
			}
			h.must(err)
			// The repeats break too: the first break-off was one over the limit, and then the run is closed.
			h.must(h.engine.Recover(h.ctx, c.probe))
			h.claim(r.ID)
			h.must(h.engine.Recover(h.ctx, c.probe))
			if got := h.run(r.ID); got.Status != nodes.RunFailed {
				t.Errorf("no attempt left: %s %s, want it closed", got.Status, got.Need)
			}
		})
	}
}

func TestRecoverNeverRepeatsAStageThatActsOutside(t *testing.T) {
	h := newHarness(t, nodes.Free)
	route := h.source.Proc.Routes["T1"]
	route.Stages[0].ActsOutside = true
	r := h.auto("a")
	h.claim(r.ID)
	h.must(h.engine.Recover(h.ctx, proven))
	if got := h.run(r.ID).Status; got != nodes.RunWaiting {
		t.Errorf("run %s, want waiting", got)
	}
}

// crashing is a task folder whose write never returns, as when the daemon dies on it.
type crashing struct {
	tasks
	wrote bool
}

var died = errors.New("the daemon died")

func (c crashing) SetClass(root, id string, class process.Class, reason, digest string) error {
	if c.wrote {
		if err := c.tasks.SetClass(root, id, class, reason, digest); err != nil {
			return err
		}
	}
	panic(died)
}

// classEvents are what the journal says about writing the class of a run.
func (h *harness) classEvents(run string) (types []string) {
	h.Helper()
	for _, e := range h.events() {
		if e.Run == run && strings.HasPrefix(e.Type, "task.class") {
			types = append(types, e.Type)
		}
	}
	return types
}

func TestARaisedClassAfterACrash(t *testing.T) {
	raisedSpec := executors.Result{Status: executors.Completed, Kind: artifacts.Specification, Artifact: []byte("---\nclass: T2\n---\n# Spec\n")}
	for name, c := range map[string]struct {
		// wrote says that the file was written before the crash, meanwhile is what a person set.
		wrote     bool
		meanwhile process.Class
		class     process.Class
		event     string
	}{
		"before the write": {false, "", process.T2, "task.class_written"},
		"after the write":  {true, "", process.T2, "task.class_written"},
		"a person's class": {false, process.T3, process.T3, "task.class_not_written"},
	} {
		t.Run(name, func(t *testing.T) {
			h := newHarness(t, nodes.Free)
			h.source.Proc = processtest.Process(process.T1, process.T2)
			r := h.auto("a")
			a := h.claim(r.ID)
			h.engine.Tasks = crashing{h.files, c.wrote}
			func() {
				defer func() {
					if got := recover(); got != died {
						t.Fatalf("recovered %v", got)
					}
				}()
				_ = h.engine.Finish(h.ctx, a.ID, raisedSpec)
				t.Fatal("the daemon did not die")
			}()
			h.engine.Tasks = h.files
			if c.meanwhile != "" {
				f := h.files["a"]
				f.Class = c.meanwhile
				h.files["a"] = f
			}
			var next nodes.Run
			h.must(h.store.Read(h.ctx, func(tx nodes.Tx) error {
				runs, err := tx.Runs(nodes.RunFilter{Project: h.project})
				next = runs[len(runs)-1]
				return err
			}))
			if next.Previous != r.ID || len(h.classEvents(next.ID)) != 0 {
				t.Fatalf("%+v %v", next, h.classEvents(next.ID))
			}
			// Once: a second start of the daemon finds it done.
			h.must(h.engine.Recover(h.ctx, nil))
			h.must(h.engine.Recover(h.ctx, nil))
			if got := h.classEvents(next.ID); h.files["a"].Class != c.class || !slices.Equal(got, []string{c.event}) {
				t.Errorf("state %s, events %v, want %s and %s", h.files["a"].Class, got, c.class, c.event)
			}
		})
	}
}

// The question asked before the files of a lost attempt are touched and the decision made after it
// read the same records, whatever stands in them.
func TestWouldDoAgreesWithRecover(t *testing.T) {
	facts := []string{"acts outside", "one attempt", "repeated once", "cancelled", "stopped", "paused", "with stops"}
	for _, position := range []nodes.Switch{nodes.Off, nodes.Stops, nodes.Free} {
		for mask := range 1 << len(facts) {
			var name []string
			has := map[string]bool{}
			for i, f := range facts {
				if mask&(1<<i) != 0 {
					has[f], name = true, append(name, f)
				}
			}
			h := newHarness(t, position)
			route := h.source.Proc.Routes["T1"]
			route.Stages[0].ActsOutside = has["acts outside"]
			if has["one attempt"] {
				route.Stages[0].MaxAttempts = 1
			}
			start := h.auto
			if position == nodes.Off {
				start = h.manual
			}
			r := start("a")
			a := h.claim(r.ID)
			if has["repeated once"] {
				h.must(h.engine.Recover(h.ctx, proven))
				if h.run(r.ID).Status != nodes.RunRunning {
					continue // nothing repeated it, so there is no second attempt
				}
				a = h.claim(r.ID)
			}
			if has["with stops"] {
				if position != nodes.Free {
					continue
				}
				h.must(h.engine.SetRunMode(h.ctx, r.ID, nodes.AutopilotStop))
			}
			if has["paused"] {
				h.must(h.engine.Pause(h.ctx, r.ID, "later"))
			}
			if has["stopped"] {
				h.must(h.engine.Stop(h.ctx, r.ID, a.ID, "wrong way"))
			}
			if has["cancelled"] {
				h.must(h.engine.Cancel(h.ctx, r.ID, "not wanted"))
			}
			does, err := h.engine.WouldDo(h.ctx, a.ID)
			would := does == nodes.Retry
			h.must(err)
			before := h.retries(r.ID)
			h.must(h.engine.Recover(h.ctx, proven))
			if did := h.retries(r.ID) > before; did != would {
				t.Errorf("%s %v: the question says %t, the recovery %t", position, name, would, did)
			}
			if again, err := h.engine.WouldDo(h.ctx, a.ID); err != nil || again != nodes.Wait {
				t.Errorf("%s %v: a finished attempt: %s %v", position, name, again, err)
			}
		}
	}
}

// retries counts the repeats the records decided on for a run.
func (h *harness) retries(run string) (n int) {
	h.Helper()
	h.must(h.store.Read(h.ctx, func(tx nodes.Tx) error {
		list, err := tx.Decisions(run)
		for _, d := range list {
			if d.Kind == "retry" {
				n++
			}
		}
		return err
	}))
	return n
}

func (h *harness) kept(run, attempt string) (digest, tree string, found bool) {
	h.Helper()
	h.must(h.store.Read(h.ctx, func(tx nodes.Tx) (err error) {
		digest, tree, found, err = nodes.KeptChange(tx, run, attempt)
		return err
	}))
	return digest, tree, found
}

func TestKeepChange(t *testing.T) {
	h := newHarness(t, nodes.Free)
	r := h.auto("a")
	a := h.claim(r.ID)
	if _, _, found := h.kept(r.ID, a.ID); found {
		t.Fatal("kept before anything was")
	}
	h.must(h.engine.KeepChange(h.ctx, a.ID, "sha256:first", "tree-one"))
	// A tree that is half put back is not the change any more.
	h.must(h.engine.KeepChange(h.ctx, a.ID, "sha256:second", "tree-two"))
	digest, tree, found := h.kept(r.ID, a.ID)
	if !found || digest != "sha256:first" || tree != "tree-one" {
		t.Fatalf("%q %q %t", digest, tree, found)
	}
	// It is no output of the stage.
	if n := h.node(r.ID); n.Output != "" {
		t.Errorf("the node has an output: %s", n.Output)
	}
	h.must(h.engine.Recover(h.ctx, proven))
	if _, _, found := h.kept(r.ID, h.claim(r.ID).ID); found {
		t.Error("the next attempt has the change of the last one")
	}
	// A stage that gave everything back has a tree and no change.
	h = newHarness(t, nodes.Free)
	r = h.auto("a")
	a = h.claim(r.ID)
	h.must(h.engine.KeepChange(h.ctx, a.ID, "", "tree-one"))
	if digest, tree, found := h.kept(r.ID, a.ID); !found || digest != "" || tree != "tree-one" {
		t.Errorf("%q %q %t", digest, tree, found)
	}
}

// Between the question and the record a person may have stopped, cancelled or changed the mode: then
// nothing is kept and the files stay.
func TestKeepChangeAsksAgain(t *testing.T) {
	for name, meanwhile := range map[string]func(*harness, nodes.Run, nodes.Attempt){
		"stopped":   func(h *harness, r nodes.Run, a nodes.Attempt) { h.must(h.engine.Stop(h.ctx, r.ID, a.ID, "no")) },
		"cancelled": func(h *harness, r nodes.Run, _ nodes.Attempt) { h.must(h.engine.Cancel(h.ctx, r.ID, "no")) },
		"with stops": func(h *harness, r nodes.Run, _ nodes.Attempt) {
			h.must(h.engine.SetRunMode(h.ctx, r.ID, nodes.AutopilotStop))
		},
		"over": func(h *harness, _ nodes.Run, _ nodes.Attempt) { h.must(h.engine.Recover(h.ctx, proven)) },
	} {
		t.Run(name, func(t *testing.T) {
			h := newHarness(t, nodes.Free)
			r := h.auto("a")
			a := h.claim(r.ID)
			meanwhile(h, r, a)
			if err := h.engine.KeepChange(h.ctx, a.ID, "sha256:x", "tree"); !refused(err) {
				t.Errorf("%v", err)
			}
			if _, _, found := h.kept(r.ID, a.ID); found {
				t.Error("kept all the same")
			}
		})
	}
}

// The wait says what the probe found, and a daemon that stops while it asks leaves the attempt for
// the next start.
func TestRecoverTellsWhyAndStopsWithTheDaemon(t *testing.T) {
	h := newHarness(t, nodes.Free)
	r := h.auto("a")
	a := h.claim(r.ID)
	ctx, cancel := context.WithCancel(h.ctx)
	err := h.engine.Recover(ctx, func(nodes.Run, nodes.Attempt) nodes.Proof {
		cancel()
		return nodes.Proof{ProcessStopped: true}
	})
	var got nodes.Attempt
	h.must(h.store.Read(h.ctx, func(tx nodes.Tx) (err error) { got, err = tx.Attempt(a.ID); return err }))
	if !errors.Is(err, context.Canceled) || got.Status.Finished() {
		t.Fatalf("%v, the attempt is %s", err, got.Status)
	}
	h.must(h.engine.Recover(h.ctx, func(nodes.Run, nodes.Attempt) nodes.Proof {
		return nodes.Proof{ProcessStopped: true, Why: "The files could not be put back."}
	}))
	if run := h.run(r.ID); run.Need != nodes.NeedUnknown || run.Reason != "The files could not be put back." {
		t.Errorf("%s %q", run.Need, run.Reason)
	}
}

// A second cut says that it was Reel that stopped and that the stage was repeated already, not only that
// the outcome is unknown.
func TestLostWhySaysThatReelStopped(t *testing.T) {
	why := func(h *harness, run string) (said string) {
		h.Helper()
		h.must(h.store.Read(h.ctx, func(tx nodes.Tx) (err error) {
			r, err := tx.Run(run)
			if err != nil {
				return err
			}
			said, err = nodes.LostWhy(tx, r)
			return err
		}))
		return said
	}
	h := newHarness(t, nodes.Free)
	r := h.auto("a")
	h.claim(r.ID)
	h.must(h.engine.Recover(h.ctx, proven))
	if said := why(h, r.ID); h.run(r.ID).Status != nodes.RunRunning || said != "" {
		t.Errorf("a run that goes on: %q", said)
	}
	h.claim(r.ID)
	h.must(h.engine.Recover(h.ctx, proven))
	h.claim(r.ID)
	h.must(h.engine.Recover(h.ctx, func(nodes.Run, nodes.Attempt) nodes.Proof { return nodes.Proof{ProcessStopped: true} }))
	stopped := "Reel itself stopped while " + h.node(r.ID).Stage + " was under way."
	want := stopped + " The stage had already been repeated 2 times after attempts whose end nobody knows."
	if said := why(h, r.ID); said != want {
		t.Errorf("the third cut: %q", said)
	}

	// A person's press is not Reel's repeat.
	m := newHarness(t, nodes.Off)
	byHand := m.manual("a")
	m.claim(byHand.ID)
	m.must(m.engine.Recover(m.ctx, proven))
	stopped = "Reel itself stopped while " + m.node(byHand.ID).Stage + " was under way."
	if said := why(m, byHand.ID); said != stopped {
		t.Errorf("a run by hand: %q", said)
	}

	// An attempt that the agent's own program lost is not Reel's stop.
	o := newHarness(t, nodes.Off)
	own := o.manual("a")
	o.end(own.ID, executors.Result{Status: executors.Undetermined})
	if said := why(o, own.ID); o.run(own.ID).Need != nodes.NeedUnknown || said != "" {
		t.Errorf("the agent's own loss (%s): %q", o.run(own.ID).Need, said)
	}
}

// Without stops an attempt that Reel broke off is one over the limit, and only one.
func TestTheFirstBreakOffIsOneOverTheLimit(t *testing.T) {
	for name, broken := range map[string]func(h *harness, run string){
		"lost with the daemon": func(h *harness, _ string) { h.must(h.engine.Recover(h.ctx, proven)) },
		"stopped with the daemon": func(h *harness, run string) {
			list := h.attempts(run)
			h.must(h.engine.Finish(h.ctx, list[len(list)-1].ID, executors.Result{Status: executors.Stopped, Usage: executors.Unused()}))
		},
	} {
		for _, mode := range []nodes.Switch{nodes.Free, nodes.Stops} {
			h := newHarness(t, mode)
			h.source.Proc.Routes["T1"].Stages[0].MaxAttempts = 1
			r := h.auto("a")
			h.claim(r.ID)
			broken(h, r.ID)
			got := h.run(r.ID)
			if mode == nodes.Stops {
				if got.Status != nodes.RunWaiting {
					t.Errorf("%s, with stops: %s %s", name, got.Status, got.Need)
				}
				continue
			}
			if got.Status != nodes.RunRunning {
				t.Fatalf("%s: %s %s", name, got.Status, got.Need)
			}
			h.claim(r.ID)
			broken(h, r.ID)
			want := nodes.RunFailed // a lost one is closed, a stopped one is the person's, as before
			if name == "stopped with the daemon" {
				want = nodes.RunWaiting
			}
			if got := h.run(r.ID); got.Status != want {
				t.Errorf("%s, the second: %s %s, want %s", name, got.Status, got.Need, want)
			}
		}
	}
}

func (h *harness) attempts(run string) (list []nodes.Attempt) {
	h.Helper()
	node := h.node(run).ID
	h.must(h.store.Read(h.ctx, func(tx nodes.Tx) (err error) { list, err = tx.Attempts(node); return err }))
	return list
}

// A break-off that was forgiven stays forgiven for the claim when a person changes the run's mode.
func TestAForgivenBreakOffDoesNotHangARunWhoseModeChanges(t *testing.T) {
	h := newHarness(t, nodes.Free)
	h.source.Proc.Routes["T1"].Stages[0].MaxAttempts = 1
	r := h.auto("a")
	h.claim(r.ID)
	h.must(h.engine.Recover(h.ctx, proven))
	h.must(h.engine.SetRunMode(h.ctx, r.ID, nodes.AutopilotStop))
	h.claim(r.ID)
}
