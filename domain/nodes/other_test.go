package nodes_test

import (
	"context"
	"errors"
	"testing"

	"github.com/fapost-reel/reel/domain/nodes"
)

func TestTheOtherLineKeepsAProject(t *testing.T) {
	h := newHarness(t, nodes.Off)
	h.task("a")
	var asked []string
	taken := func(_ context.Context, path string) error {
		asked = append(asked, path)
		return nodes.Elsewhere("The other Reel has it.")
	}
	kept := func(err error) bool { return errors.Is(err, nodes.ErrElsewhere) && refused(err) }
	h.engine.MayAdd = taken
	if _, err := h.engine.AddProject(h.ctx, "/work/other"); !kept(err) {
		t.Errorf("added: %v", err)
	}
	// Adding alone is asked of the one that carries the work.
	h.must(h.engine.SetAutopilot(h.ctx, h.project, nodes.Free))
	h.engine.MayDrive = taken
	if err := h.engine.SetAutopilot(h.ctx, h.project, nodes.Stops); !kept(err) {
		t.Errorf("switched on: %v", err)
	}
	if _, err := h.engine.StartAutopilot(h.ctx, h.project, "a", "abc", "/work/trees/a"); !kept(err) {
		t.Errorf("started: %v", err)
	}
	before := len(asked)
	// Switching off asks nobody.
	h.must(h.engine.SetAutopilot(h.ctx, h.project, nodes.Off))
	if len(asked) != before || len(h.runsOf("a")) != 0 || asked[0] != "/work/other" {
		t.Errorf("asked %q", asked)
	}
}
