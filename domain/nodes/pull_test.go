package nodes_test

import (
	"errors"
	"strconv"
	"testing"

	"github.com/fapost-reel/reel/domain/nodes"
)

func (h *harness) pullOf(run string) (p nodes.PullStanding) {
	h.Helper()
	h.must(h.store.Read(h.ctx, func(tx nodes.Tx) (err error) {
		p, err = nodes.PullOf(tx, run)
		return err
	}))
	return p
}

// A branch that is brought up to date holds another commit: the question and the yes were about the
// one before.
func TestAnUpdatedPullRequestIsAskedAboutAnew(t *testing.T) {
	h := newHarness(t, nodes.Off)
	r := h.manual("a")
	h.must(h.engine.AskMerge(h.ctx, r.ID, "one"))
	h.must(h.engine.AllowMerge(h.ctx, r.ID, "one"))
	before := h.pullOf(r.ID)
	if before.Commit != "one" || before.Yes.IsZero() || before.Answered != before.Yes {
		t.Fatalf("%+v", before)
	}

	h.must(h.engine.UpdatePull(h.ctx, r.ID, "one", "two", "main1", false))
	got := h.pullOf(r.ID)
	if got.Commit != "" || !got.Yes.IsZero() || got.Answered != before.Answered || got.Waits() ||
		len(got.Updates) != 1 || got.Updates[0].Commit != "two" || got.Updates[0].Base != "main1" || got.Updates[0].Held {
		t.Fatalf("after the update: %+v", got)
	}
	// Only the last commit is asked about, once.
	h.must(h.engine.AskMerge(h.ctx, r.ID, "one"))
	if h.pullOf(r.ID).Waits() {
		t.Fatal("asked about the old commit")
	}
	h.must(h.engine.AskMerge(h.ctx, r.ID, "two"))
	h.must(h.engine.AskMerge(h.ctx, r.ID, "three"))
	if got := h.pullOf(r.ID); got.Commit != "two" || !got.Waits() || !got.Yes.IsZero() {
		t.Fatalf("asked anew: %+v", got)
	}
	if err := h.engine.AllowMerge(h.ctx, r.ID, "one"); !errors.Is(err, nodes.ErrRefused) {
		t.Errorf("a yes to the old commit: %v", err)
	}
	h.must(h.engine.AllowMerge(h.ctx, r.ID, "two"))
	if got := h.pullOf(r.ID); got.Yes.IsZero() {
		t.Errorf("%+v", got)
	}
}

func TestWhatAnUpdateRefuses(t *testing.T) {
	h := newHarness(t, nodes.Off)
	r := h.manual("a")
	h.must(h.engine.UpdatePull(h.ctx, r.ID, "c0", "c1", "m1", true))
	// The same one again, as after a crash, writes nothing.
	h.must(h.engine.UpdatePull(h.ctx, r.ID, "c0", "c1", "m1", true))
	if got := h.pullOf(r.ID); len(got.Updates) != 1 || !got.Updates[0].Held {
		t.Fatalf("%+v", got.Updates)
	}
	for name, err := range map[string]error{
		"from an old commit":   h.engine.UpdatePull(h.ctx, r.ID, "c0", "other", "m1", false),
		"another base":         h.engine.UpdatePull(h.ctx, r.ID, "c0", "c1", "m2", true),
		"no commit":            h.engine.UpdatePull(h.ctx, r.ID, "c1", "", "m2", false),
		"words for one commit": h.engine.UpdatePull(h.ctx, r.ID, "c1", "a b", "m2", false),
	} {
		if !errors.Is(err, nodes.ErrRefused) {
			t.Errorf("%s: %v", name, err)
		}
	}
	for i := 1; i < nodes.MaxPullUpdates; i++ {
		h.must(h.engine.UpdatePull(h.ctx, r.ID, "c"+strconv.Itoa(i), "c"+strconv.Itoa(i+1), "m", false))
	}
	last := "c" + strconv.Itoa(nodes.MaxPullUpdates)
	if err := h.engine.UpdatePull(h.ctx, r.ID, last, "more", "m", false); !errors.Is(err, nodes.ErrRefused) {
		t.Errorf("past the limit: %v", err)
	}
	h.must(h.engine.Pull(h.ctx, r.ID, false, "a check failed"))
	if err := h.engine.UpdatePull(h.ctx, r.ID, "c2", last, "m", false); !errors.Is(err, nodes.ErrRefused) {
		t.Errorf("after the wait ended: %v", err)
	}
}
