package process

import "testing"

func TestT1RouteIsValid(t *testing.T) {
	if err := T1Route().Validate(); err != nil {
		t.Fatal(err)
	}
}

func TestValidateRefusesARouteARunCouldNotFollow(t *testing.T) {
	for name, break_ := range map[string]func(*Route){
		"no stages":               func(r *Route) { r.Stages = nil },
		"no class":                func(r *Route) { r.Class = "" },
		"a repeated stage":        func(r *Route) { r.Stages[1].Name = r.Stages[0].Name },
		"no attempt":              func(r *Route) { r.Stages[0].MaxAttempts = 0 },
		"an input nobody writes":  func(r *Route) { r.Stages = r.Stages[1:] },
		"questions as the output": func(r *Route) { r.Stages[0].Output = "questions" },
	} {
		r := T1Route()
		break_(&r)
		if r.Validate() == nil {
			t.Errorf("%s: Validate accepted it", name)
		}
	}
}
