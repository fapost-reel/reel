package nodes_test

import (
	"cmp"
	"strings"
	"testing"
	"time"

	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/process"
	"github.com/fapost-reel/reel/domain/reach"
)

// pressed starts "Run now" of a task as it was shown, seen or else the project as it is, with moves meanwhile.
func (h *harness) pressed(seen string, moves func(*harness)) error {
	h.task("a")
	chosen, err := h.engine.PrepareAside(h.ctx, h.project, "abc", nodes.NewTask{ID: "a", Class: process.T1}, true)
	h.must(err)
	begun := nodes.Begun{Level: h.projectNow().Reach, Seen: cmp.Or(seen, h.projectNow().Goes())}
	moves(h)
	_, err = h.engine.StartFix(h.ctx, h.project, "a", chosen, "/trees/a", begun)
	return err
}

// The press is a yes to what was shown: under any other mode or level no run is written, since the work would
// go further than was agreed.
func TestRunNowGoesOnlyAsItWasShown(t *testing.T) {
	for name, c := range map[string]struct {
		from  reach.Level
		seen  string
		moves func(*harness)
		says  string
	}{
		"to free":  {reach.Merge, "", func(h *harness) { h.must(h.engine.SetAutopilot(h.ctx, h.project, nodes.Free)) }, "changed since this was shown"},
		"to off":   {reach.Merge, "", func(h *harness) { h.must(h.engine.SetAutopilot(h.ctx, h.project, nodes.Off)) }, "is off"},
		"to merge": {reach.PullRequest, "", func(h *harness) { h.must(h.engine.SetReach(h.ctx, h.project, reach.Merge)) }, "changed since this was shown"},
		// The base was chosen for another level than the one that was shown and holds again.
		"to what was shown": {reach.Commit, "stops merge", func(h *harness) { h.must(h.engine.SetReach(h.ctx, h.project, reach.Merge)) }, "the level of the project was changed"},
	} {
		h := newHarness(t, nodes.Stops)
		h.must(h.engine.SetReach(h.ctx, h.project, c.from))
		err := h.pressed(c.seen, c.moves)
		if !refused(err) || !strings.Contains(err.Error(), c.says) {
			t.Errorf("%s: %v", name, err)
		}
		if err := h.engine.MayCopy(h.ctx, h.project, "a"); err != nil {
			t.Errorf("%s: a run was written: %v", name, err)
		}
	}
}

// The try of a suspension is the autopilot's own, also once its time has come.
func TestRunNowIsNoTryOfASuspension(t *testing.T) {
	h := newHarness(t, nodes.Free)
	err := h.pressed("", func(h *harness) {
		h.suspend()
		h.engine.Now = func() time.Time { return time.Date(2027, 1, 22, 12, 0, 0, 0, time.UTC) }
	})
	if !refused(err) || !strings.Contains(err.Error(), "suspended") || h.projectNow().Suspended == "" {
		t.Error(err)
	}
}
