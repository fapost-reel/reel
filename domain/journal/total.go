package journal

// Sum is one metric added up over attempts. Value is nil when nothing was counted: missing data is
// never zero.
type Sum struct {
	Metric, Unit string
	Value        *float64
	// Counted are the attempts that gave a number, Missing those of which a number, or a part of
	// it, is not there. An attempt with a part that is not there is in both.
	Counted, Missing int
	// Estimated says that a part of the value is an estimate.
	Estimated bool
}

// Add sums a metric over the given attempts. Observations of other attempts are not looked at. An
// attempt with no observation of the metric is missing, and so is one measured in another unit,
// which cannot be added. What does not apply to an attempt is neither counted nor missing.
func Add(metric, unit string, attempts []string, obs []Observation) Sum {
	type seen struct{ counted, missing, any bool }
	of := map[string]*seen{}
	for _, id := range attempts {
		of[id] = &seen{}
	}
	sum, total := Sum{Metric: metric, Unit: unit}, 0.0
	for _, o := range obs {
		a := of[o.Attempt]
		if a == nil || o.Metric != metric {
			continue
		}
		a.any = true
		switch {
		case o.Availability == NotApplicable:
		case o.Unit != unit || o.Value == nil:
			a.missing = true
		default:
			total += *o.Value
			a.counted = true
			sum.Estimated = sum.Estimated || o.Availability == Estimated
		}
	}
	for _, a := range of {
		if a.counted {
			sum.Counted++
		}
		if a.missing || !a.any {
			sum.Missing++
		}
	}
	if sum.Counted > 0 {
		sum.Value = &total
	}
	return sum
}
