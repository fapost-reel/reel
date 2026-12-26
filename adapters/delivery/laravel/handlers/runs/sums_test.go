package runs

import (
	"testing"

	"github.com/fapost-reel/reel/domain/journal"
)

// The one figure of tokens is what went in and what came out. The cache is left out: a runtime
// that reports none would turn the whole figure into "no data". An attempt that lacks one of the
// two counts with what it has and says that it lacks.
func TestTokensOfAttempts(t *testing.T) {
	t.Parallel()
	n := func(v float64) *float64 { return &v }
	obs := func(attempt, metric string, value *float64, availability journal.Availability) journal.Observation {
		return journal.Observation{
			Scope:       journal.Scope{Attempt: attempt},
			Measurement: journal.Measurement{Metric: metric, Unit: "token", Value: value, Availability: availability},
		}
	}
	all := []journal.Observation{
		obs("both", "tokens.input", n(100), journal.Measured),
		obs("both", "tokens.output", n(20), journal.Estimated),
		obs("half", "tokens.input", n(5), journal.Measured),
		obs("none", "tokens.input", nil, journal.Unavailable),
		obs("not", "tokens.input", nil, journal.NotApplicable),
		obs("not", "tokens.output", nil, journal.NotApplicable),
		obs("both", "tokens.cache_read", n(9000), journal.Measured),
	}
	got := tokens([]string{"both", "half", "none", "not"}, all)
	if got.Metric != "tokens" || got.Value == nil || *got.Value != 125 || got.Missing != 2 || got.Attempts != 4 || !got.Estimated {
		t.Errorf("%+v, value %v", got, got.Value)
	}
	if got := tokens([]string{"none"}, all); got.Value != nil || got.Missing != 1 {
		t.Errorf("nothing known: %+v", got)
	}
}
