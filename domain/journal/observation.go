package journal

import (
	"cmp"
	"fmt"
	"math"
	"time"
)

// Availability says how much a value can be trusted, or why there is none
// (adr-20261221-success-is-a-checker-and-numbers-stay-apart).
type Availability string

const (
	Measured      Availability = "measured"
	Estimated     Availability = "estimated"
	Unavailable   Availability = "unavailable"
	NotApplicable Availability = "not_applicable"
)

// Measurement is one number with what it takes to read it. Value is nil when there is none:
// missing data is never zero.
type Measurement struct {
	Metric        string
	Value         *float64
	Unit, Source  string
	Availability  Availability
	MethodVersion string
}

// Observation is a measurement in the journal.
type Observation struct {
	Seq int64
	Scope
	Measurement
	OccurredAt, RecordedAt time.Time
}

// Validate refuses a measurement that cannot be read: an unnamed one, or one whose value and
// availability disagree.
func (m Measurement) Validate() error {
	if m.Metric == "" || m.Unit == "" || m.Source == "" || m.MethodVersion == "" {
		return fmt.Errorf("journal: the measurement %q needs a metric, a unit, a source and a method version", m.Metric)
	}
	switch m.Availability {
	case Measured, Estimated:
		if m.Value == nil || math.IsNaN(*m.Value) || math.IsInf(*m.Value, 0) {
			return fmt.Errorf("journal: %s is %s and has no number", m.Metric, m.Availability)
		}
	case Unavailable, NotApplicable:
		if m.Value != nil {
			return fmt.Errorf("journal: %s is %s and has a value", m.Metric, m.Availability)
		}
	default:
		return fmt.Errorf("journal: %s has the unknown availability %q", m.Metric, m.Availability)
	}
	return nil
}

// Discarded is what is kept of a measurement that cannot be read: that there is no value. A name
// it lacked reads "unknown".
func (m Measurement) Discarded() Measurement {
	name := func(s string) string { return cmp.Or(s, "unknown") }
	return Measurement{
		Metric: name(m.Metric), Unit: name(m.Unit), Source: name(m.Source), MethodVersion: name(m.MethodVersion),
		Availability: Unavailable,
	}
}
