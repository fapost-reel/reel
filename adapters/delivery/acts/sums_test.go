package acts_test

import (
	"testing"

	"github.com/fapost-reel/reel/adapters/delivery/acts"
	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/journal"
	"github.com/fapost-reel/reel/domain/nodes"
)

// An attempt whose agent never started is no gap in a sum; one whose numbers nobody knows is.
func TestWhatNeverRanIsNotMissingFromASum(t *testing.T) {
	of := func(attempt string, list []journal.Measurement) (out []journal.Observation) {
		for _, m := range list {
			out = append(out, journal.Observation{Scope: journal.Scope{Attempt: attempt}, Measurement: m})
		}
		return out
	}
	unknown := executors.Unused()
	for i := range unknown {
		unknown[i].Availability = journal.Unavailable
	}
	attempts := []nodes.Attempt{{ID: "a", Status: nodes.AttemptFailed}}
	for name, c := range map[string]struct {
		usage   []journal.Measurement
		missing int
	}{"not applicable": {executors.Unused(), 0}, "unknown": {unknown, 1}} {
		for _, sum := range acts.Sums(attempts, of("a", c.usage)) {
			if sum.Missing != c.missing || sum.Value != nil {
				t.Errorf("%s: %+v", name, sum)
			}
		}
	}
}
