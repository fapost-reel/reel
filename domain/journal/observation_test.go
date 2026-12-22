package journal

import (
	"math"
	"testing"
)

func TestValidateKeepsMissingDataApartFromZero(t *testing.T) {
	zero, nan, inf := 0.0, math.NaN(), math.Inf(1)
	full := func(a Availability, v *float64) Measurement {
		return Measurement{Metric: "tokens.output", Value: v, Unit: "token", Source: "result", Availability: a, MethodVersion: "1"}
	}
	noUnit, noSource, noMethod, noMetric := full(Measured, &zero), full(Measured, &zero), full(Measured, &zero), full(Measured, &zero)
	noUnit.Unit, noSource.Source, noMethod.MethodVersion, noMetric.Metric = "", "", "", ""
	for name, c := range map[string]struct {
		m  Measurement
		ok bool
	}{
		"a measured zero":             {full(Measured, &zero), true},
		"an estimate":                 {full(Estimated, &zero), true},
		"unavailable without a value": {full(Unavailable, nil), true},
		"not applicable":              {full(NotApplicable, nil), true},
		"unavailable written as 0":    {full(Unavailable, &zero), false},
		"not applicable with a value": {full(NotApplicable, &zero), false},
		"measured without a value":    {full(Measured, nil), false},
		"estimated without a value":   {full(Estimated, nil), false},
		"an availability of its own":  {full("guessed", &zero), false},
		"no availability":             {full("", &zero), false},
		"no unit":                     {noUnit, false},
		"no source":                   {noSource, false},
		"no method version":           {noMethod, false},
		"no metric":                   {noMetric, false},
		"not a number":                {full(Measured, &nan), false},
		"an infinity":                 {full(Estimated, &inf), false},
	} {
		if err := c.m.Validate(); (err == nil) != c.ok {
			t.Errorf("%s: Validate = %v, want ok %v", name, err, c.ok)
		}
	}
}
