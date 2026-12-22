package journal

import "testing"

func TestTotalKeepsWhatIsMissing(t *testing.T) {
	seen := func(attempt, metric, unit string, a Availability, v float64) Observation {
		o := Observation{Scope: Scope{Attempt: attempt}, Measurement: Measurement{Metric: metric, Unit: unit, Availability: a}}
		if a == Measured || a == Estimated {
			o.Value = &v
		}
		return o
	}
	measured := func(attempt string, v float64) Observation { return seen(attempt, "cost", "usd", Measured, v) }
	none := func(attempt string, a Availability) Observation { return seen(attempt, "cost", "usd", a, 0) }
	for name, c := range map[string]struct {
		attempts         []string
		obs              []Observation
		value            float64
		nothing          bool
		counted, missing int
		estimated        bool
	}{
		"all measured":               {attempts: []string{"a", "b"}, obs: []Observation{measured("a", 1), measured("b", 2)}, value: 3, counted: 2},
		"several of one attempt":     {attempts: []string{"a"}, obs: []Observation{measured("a", 1), measured("a", 2)}, value: 3, counted: 1},
		"a measured zero":            {attempts: []string{"a"}, obs: []Observation{measured("a", 0)}, value: 0, counted: 1},
		"one attempt said nothing":   {attempts: []string{"a", "b"}, obs: []Observation{measured("a", 1)}, value: 1, counted: 1, missing: 1},
		"one attempt is unavailable": {attempts: []string{"a", "b"}, obs: []Observation{measured("a", 1), none("b", Unavailable)}, value: 1, counted: 1, missing: 1},
		"a part of an attempt is unavailable": {attempts: []string{"a"}, obs: []Observation{measured("a", 1), none("a", Unavailable)},
			value: 1, counted: 1, missing: 1},
		"all unavailable":             {attempts: []string{"a", "b"}, obs: []Observation{none("a", Unavailable)}, nothing: true, missing: 2},
		"not applicable is no gap":    {attempts: []string{"a", "b"}, obs: []Observation{measured("a", 1), none("b", NotApplicable)}, value: 1, counted: 1},
		"nothing applies":             {attempts: []string{"a"}, obs: []Observation{none("a", NotApplicable)}, nothing: true},
		"no attempts":                 {nothing: true},
		"an estimate marks the total": {attempts: []string{"a", "b"}, obs: []Observation{measured("a", 1), seen("b", "cost", "usd", Estimated, 2)}, value: 3, counted: 2, estimated: true},
		"another metric":              {attempts: []string{"a"}, obs: []Observation{seen("a", "tokens", "usd", Measured, 9)}, nothing: true, missing: 1},
		"another unit is not added": {attempts: []string{"a", "b"}, obs: []Observation{measured("a", 1), seen("b", "cost", "eur", Measured, 9)},
			value: 1, counted: 1, missing: 1},
		"an attempt that was not asked": {attempts: []string{"a"}, obs: []Observation{measured("a", 1), measured("z", 9)}, value: 1, counted: 1},
	} {
		got := Add("cost", "usd", c.attempts, c.obs)
		if got.Metric != "cost" || got.Unit != "usd" || got.Counted != c.counted || got.Missing != c.missing || got.Estimated != c.estimated {
			t.Errorf("%s: got %+v", name, got)
		}
		switch {
		case c.nothing && got.Value != nil:
			t.Errorf("%s: the value is %v, want none", name, *got.Value)
		case !c.nothing && (got.Value == nil || *got.Value != c.value):
			t.Errorf("%s: the value is %v, want %v", name, got.Value, c.value)
		}
	}
}
