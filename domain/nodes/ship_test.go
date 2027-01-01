package nodes_test

import (
	"testing"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/process"
)

// What a stage that acts outside did cannot be taken back, so no mode repeats it by itself.
func TestShipIsNeverRepeatedByItself(t *testing.T) {
	ends := map[string]func(h *harness, run string){
		"network": func(h *harness, run string) { h.end(run, failure(executors.Network)) },
		"crash":   func(h *harness, run string) { h.end(run, failure(executors.Crash)) },
		// Stopped with the daemon, not by a person's cancel.
		"stopped with the daemon": func(h *harness, run string) { h.end(run, executors.Result{Status: executors.Stopped}) },
		"no access":               func(h *harness, run string) { h.end(run, failure(executors.Authentication)) },
		"unknown":                 func(h *harness, run string) { h.end(run, executors.Result{Status: executors.Undetermined}) },
		"lost in a crash":         func(h *harness, run string) { h.claim(run); h.must(h.engine.Recover(h.ctx, proven)) },
	}
	for _, position := range []nodes.Switch{nodes.Off, nodes.Stops, nodes.Free} {
		for name, end := range ends {
			t.Run(string(position)+" "+name, func(t *testing.T) {
				h := newHarness(t, position)
				h.shipping()
				// Attempts left or not, it waits.
				h.source.Proc.Routes[process.T1].Stages[4].MaxAttempts = 3
				start := h.auto
				if position == nodes.Off {
					start = h.manual
				}
				r := start("a")
				for _, kind := range []artifacts.Kind{artifacts.Specification, artifacts.Change, artifacts.Verification, artifacts.Knowledge} {
					h.end(r.ID, output(kind))
				}
				if h.node(r.ID).Stage != process.Ship {
					t.Fatalf("at %s", h.node(r.ID).Stage)
				}
				end(h, r.ID)
				got := h.run(r.ID)
				if got.Status != nodes.RunWaiting {
					t.Fatalf("%s %s, want a person", got.Status, got.Need)
				}
				if _, err := h.engine.Claim(h.ctx, h.node(r.ID).ID); !refused(err) {
					t.Errorf("claimed again: %v", err)
				}
				if _, again, err := h.engine.Activate(h.ctx, h.project); err != nil || again {
					t.Errorf("activated: %v %v", again, err)
				}
				if position == nodes.Stops {
					h.must(h.engine.SetRunMode(h.ctx, r.ID, nodes.AutopilotFree))
					if got := h.run(r.ID); got.Status != nodes.RunWaiting {
						t.Errorf("turned free: %s %s", got.Status, got.Need)
					}
				}
				h.must(h.engine.Repeat(h.ctx, r.ID))
				if r.Mode.Autopilot() {
					_, _, err := h.engine.Activate(h.ctx, h.project)
					h.must(err)
				}
				h.end(r.ID, output(artifacts.PullRequest))
				if got := h.run(r.ID).Status; got != nodes.RunCompleted {
					t.Errorf("after the person's repeat: %s", got)
				}
			})
		}
	}
}

// An agent's stage stopped with the daemon goes on; with no attempt left it waits, in every mode.
func TestStoppedWithTheDaemon(t *testing.T) {
	stopped := executors.Result{Status: executors.Stopped}
	for _, position := range []nodes.Switch{nodes.Off, nodes.Stops, nodes.Free} {
		h := newHarness(t, position)
		start := h.auto
		if position == nodes.Off {
			start = h.manual
		}
		r := start("a")
		h.end(r.ID, stopped)
		if got := h.run(r.ID); got.Status != nodes.RunRunning {
			t.Fatalf("%s: %s %s", position, got.Status, got.Need)
		}
		// Without stops the first break-off is one over the limit.
		if position == nodes.Free {
			h.end(r.ID, stopped)
		}
		h.end(r.ID, stopped)
		if got := h.run(r.ID); got.Status != nodes.RunWaiting || got.Need != nodes.NeedAttempts {
			t.Errorf("%s: %s %s, want a person", position, got.Status, got.Need)
		}
	}
}
