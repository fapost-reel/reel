package nodes_test

import (
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/fapost-reel/reel/domain/forge"
	"github.com/fapost-reel/reel/domain/journal"
	"github.com/fapost-reel/reel/domain/nodes"
)

// checksOf are the records of a run's checks: what they say, and the measurements of the time.
func (h *harness) checksOf(run string) (said []string, times []journal.Observation) {
	h.Helper()
	h.must(h.store.Read(h.ctx, func(tx nodes.Tx) error {
		events, err := tx.RunEvents(nodes.EventFilter{Run: run, Types: []string{nodes.PullChecks}})
		if err != nil {
			return err
		}
		for _, e := range events {
			said = append(said, nodes.ChecksSaid(e))
		}
		all, err := tx.Observations(run)
		for _, o := range all {
			if o.Metric == "ci.time" {
				times = append(times, o)
			}
		}
		return err
	}))
	return said, times
}

// The time of CI is measured, estimated while a check is not over and unavailable where the forge
// gives none; the same as the last record is not written twice.
func TestTheChecksOfARunAreRecorded(t *testing.T) {
	h := newHarness(t, nodes.Off)
	r := h.manual("a")
	began := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	took := forge.Span{Began: began, Done: began.Add(90 * time.Second)}
	many := make([]string, 30)
	for i := range many {
		many[i] = "job " + strconv.Itoa(100+i)
	}
	long := strings.Repeat("x", 100)
	for i, c := range []struct {
		seen forge.State
		said string
		how  journal.Availability
	}{
		{forge.State{Head: "one", Passed: 1, Pending: 1, Took: took}, "no check failed; 1 not ended; took 1m30s so far, estimated", journal.Estimated},
		{forge.State{Head: "one", Passed: 2, Took: took}, "no check failed; took 1m30s", journal.Measured},
		{forge.State{Head: "two", Failed: 3, Red: []string{"a"}, Unnamed: 2}, "failed: a, 2 more; time: no data", journal.Unavailable},
		// Two checks of one name are both named by it: nothing is left untold.
		{forge.State{Head: "twice", Failed: 2, Red: []string{"test"}}, "failed: test; time: no data", journal.Unavailable},
		{forge.State{Head: "three", Failed: 1, Unnamed: 1}, "1 failed; time: no data", journal.Unavailable},
		// A forge may count in larger parts than it names.
		{forge.State{Head: "four", Failed: 1, Red: many}, "failed: " + strings.Join(many[:20], ", ") + ", 10 more; time: no data", journal.Unavailable},
		// Two names that are one once cut are two checks: the one not named is counted.
		{forge.State{Head: "five", Failed: 2, Red: []string{long + "a", long + "b"}}, "failed: " + long + ", 1 more; time: no data", journal.Unavailable},
	} {
		h.must(h.engine.SawChecks(h.ctx, r.ID, c.seen))
		h.must(h.engine.SawChecks(h.ctx, r.ID, c.seen))
		said, times := h.checksOf(r.ID)
		if len(said) != i+1 || len(times) != i+1 || said[i] != c.said || times[i].Availability != c.how || times[i].Unit != "s" || times[i].Source != "forge" {
			t.Fatalf("%d: %q %+v", i, said, times)
		}
	}
	// A reading is no move of the run, or it would hold a release's project longer.
	h.must(h.store.Read(h.ctx, func(tx nodes.Tx) error {
		last, err := nodes.LastMove(tx, r.ID)
		if err == nil && (len(last) != 1 || last[0].Type == nodes.PullChecks) {
			t.Errorf("the last move is %+v", last)
		}
		return err
	}))
}

// A name of a check is a word of somebody else: one line, nothing that hides text, no secret, short.
func TestTheNameOfACheckIsKeptHarmless(t *testing.T) {
	h := newHarness(t, nodes.Off)
	r := h.manual("a")
	// Put together here, so that the file holds no key.
	secret := "ghp_" + strings.Repeat("a1B2", 9)
	h.must(h.engine.SawChecks(h.ctx, r.ID, forge.State{Failed: 4, Red: []string{
		"li\u202ene\n\x1bone", strings.Repeat("я", 300), "deploy " + secret, "\u200b",
	}}))
	said, _ := h.checksOf(r.ID)
	got := said[0]
	if strings.ContainsAny(got, "\n\x1b\u202e\u200b") || strings.Contains(got, secret) ||
		!strings.Contains(got, "line one") || !strings.HasSuffix(got, ", 1 more; time: no data") || !strings.Contains(got, strings.Repeat("я", 100)) || strings.Contains(got, strings.Repeat("я", 101)) {
		t.Errorf("%q", got)
	}
}
