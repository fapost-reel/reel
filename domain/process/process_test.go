package process_test

import (
	"testing"

	"github.com/fapost-reel/reel/domain/process"
	"github.com/fapost-reel/reel/domain/process/processtest"
)

func TestTheFixtureRouteIsValid(t *testing.T) {
	if err := processtest.Route(process.T1).Validate(); err != nil {
		t.Fatal(err)
	}
}

func TestValidateRefusesARouteARunCouldNotFollow(t *testing.T) {
	for name, break_ := range map[string]func(*process.Route){
		"no stages":               func(r *process.Route) { r.Stages = nil },
		"an unknown class":        func(r *process.Route) { r.Class = "T7" },
		"a repeated stage":        func(r *process.Route) { r.Stages[1].Name = r.Stages[0].Name },
		"no attempt":              func(r *process.Route) { r.Stages[0].MaxAttempts = 0 },
		"an input nobody writes":  func(r *process.Route) { r.Stages = r.Stages[1:] },
		"questions as the output": func(r *process.Route) { r.Stages[0].Output = "questions" },
		"a brief as the output":   func(r *process.Route) { r.Stages[3].Output = "brief" },
		"a first stage that does not read the brief": func(r *process.Route) { r.Stages[0].Inputs = nil },
	} {
		r := processtest.Route(process.T1)
		break_(&r)
		if r.Validate() == nil {
			t.Errorf("%s: Validate accepted it", name)
		}
	}
}

// A run whose class nobody has said yet is a state, not a broken record.
func TestARouteWithoutAClassHolds(t *testing.T) {
	r := processtest.Route(process.T1)
	r.Class = ""
	if err := r.Validate(); err != nil {
		t.Fatal(err)
	}
}

func TestTheFixtureClassesAreValid(t *testing.T) {
	p := processtest.Classes()
	for _, class := range []process.Class{process.T0, process.T1, process.T2, process.T3} {
		for _, depth := range []process.Depth{process.Full, process.Lean, process.Hotfix} {
			r, ok := p.Route(class, depth)
			if err := r.Validate(); !ok || err != nil {
				t.Errorf("%s %s: %v", class, depth, err)
			}
		}
	}
}
