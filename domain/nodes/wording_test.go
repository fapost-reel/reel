package nodes_test

import (
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/process"
	"github.com/fapost-reel/reel/domain/reach"
)

// waitingToSend is a manual run that waits to be seen before it sends.
func waitingToSend(h *harness) nodes.Run {
	h.Helper()
	h.shipping()
	r := h.manual("a")
	for _, kind := range []artifacts.Kind{artifacts.Specification, artifacts.Change, artifacts.Verification, artifacts.Knowledge} {
		h.end(r.ID, output(kind))
	}
	_, _, held, err := h.engine.ClaimShip(h.ctx, h.node(r.ID).ID, nodes.Previewed{})
	h.must(err)
	if !held {
		h.Fatal("not held")
	}
	return r
}

// A person writes the text of a pull request only where the run waits to be seen and would open one,
// with a title, within the limit and without a key. The newest word holds, and nothing else moves.
func TestAPersonWritesTheTextOfAPullRequest(t *testing.T) {
	h := newHarness(t, nodes.Off)
	r := waitingToSend(h)
	over := strings.Repeat("a", 64)
	said := func() *executors.Wording {
		t.Helper()
		w, err := h.engine.WordingOf(h.ctx, r.ID)
		h.must(err)
		return w
	}
	first := &executors.Wording{Title: "Mine", Text: "Mine.", Over: over}
	h.must(h.engine.Reword(h.ctx, r.ID, first))
	if got := said(); !reflect.DeepEqual(got, first) {
		t.Fatalf("%+v", got)
	}
	key := "ghp_" + strings.Repeat("a1", 20)
	for name, w := range map[string]executors.Wording{
		"no title":     {Title: " \n", Text: "x", Over: over},
		"a long title": {Title: strings.Repeat("é", 201), Text: "x", Over: over},
		"a long text":  {Title: "t", Text: strings.Repeat("é", 60_001), Over: over},
		"a key":        {Title: "t", Text: "Use " + key, Over: over},
		"a key above":  {Title: key, Text: "x", Over: over},
		"over nothing": {Title: "t", Text: "x", Over: "no"},
	} {
		err := h.engine.Reword(h.ctx, r.ID, &w)
		if !refused(err) || strings.Contains(err.Error(), key) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if got := said(); !reflect.DeepEqual(got, first) {
		t.Errorf("after the refusals: %+v", got)
	}
	second := &executors.Wording{Title: "Again", Text: "", Over: over}
	h.must(h.engine.Reword(h.ctx, r.ID, second))
	if got := said(); !reflect.DeepEqual(got, second) {
		t.Errorf("%+v", got)
	}
	h.must(h.engine.Reword(h.ctx, r.ID, nil))
	if got := said(); got != nil {
		t.Errorf("back to Reel's: %+v", got)
	}
	// The run stands where it stood, and the history holds no digest.
	if got := h.run(r.ID); got.Status != nodes.RunWaiting || got.Need != nodes.NeedSend || h.node(r.ID).Stage != process.Ship {
		t.Errorf("%s %s", got.Status, got.Need)
	}
	var history []nodes.Intervention
	kept := h.run(r.ID)
	h.must(h.store.Read(h.ctx, func(tx nodes.Tx) (err error) { history, err = nodes.History(tx, kept); return err }))
	wrote := slices.DeleteFunc(history, func(i nodes.Intervention) bool { return i.Kind != "wording" })
	if len(wrote) != 3 || wrote[0].Choice != "write" || wrote[2].Choice != "own" || wrote[0].Reason != "" || wrote[0].For != "" || wrote[0].Stage != process.Ship {
		t.Errorf("%+v", wrote)
	}

	t.Run("not where no pull request is opened", func(t *testing.T) {
		for _, level := range []reach.Level{reach.Commit, reach.Branch} {
			h.must(h.engine.SetReach(h.ctx, h.project, level))
			if err := h.engine.Reword(h.ctx, r.ID, first); !refused(err) {
				t.Errorf("%s: %v", level, err)
			}
		}
		h.must(h.engine.SetReach(h.ctx, h.project, reach.Merge))
	})
	t.Run("not after the yes", func(t *testing.T) {
		h.must(h.engine.Send(h.ctx, r.ID, over, false))
		if err := h.engine.Reword(h.ctx, r.ID, first); !refused(err) {
			t.Errorf("%v", err)
		}
	})
}
