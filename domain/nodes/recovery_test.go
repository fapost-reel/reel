package nodes_test

import (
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
	for name, without := range map[string]func(*nodes.Situation){
		"the old process may run": func(s *nodes.Situation) { s.ProcessStopped = false },
		"the tree is not clean":   func(s *nodes.Situation) { s.CleanTree = false },
		"the stage acts outside":  func(s *nodes.Situation) { s.OwnTreeOnly = false },
		"repeated once already":   func(s *nodes.Situation) { s.RetriedBefore = true },
		"no attempt left":         func(s *nodes.Situation) { s.AttemptsLeft = false },
	} {
		s := all
		without(&s)
		if got := nodes.Decide(nodes.AutopilotFree, s); got != nodes.Wait {
			t.Errorf("%s: %s, want a person", name, got)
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
			// The repeat breaks too: one repeat is all.
			h.must(h.engine.Recover(h.ctx, c.probe))
			if got := h.run(r.ID); got.Status != nodes.RunWaiting || got.Need != nodes.NeedUnknown {
				t.Errorf("lost twice: %s %s, want a person", got.Status, got.Need)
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
