package process_test

import (
	"slices"
	"strings"
	"testing"

	a "github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/process"
)

// The route of T3 adds nothing to those below it: a version is computed from the finished route.
func TestTheRoutesBelowT3ReadNoDesign(t *testing.T) {
	p := build(t, nil, nil)
	for _, class := range []process.Class{process.T0, process.T1, process.T2} {
		for _, depth := range []process.Depth{process.Full, process.Lean, process.Hotfix} {
			r := route(t, p, class, depth)
			for _, s := range append(slices.Clone(r.Stages), r.ReReview) {
				if slices.Contains(s.Inputs, a.Design) || slices.Contains(s.Inputs, a.Discovery) {
					t.Errorf("%s %s: %s reads %v", class, depth, s.Name, s.Inputs)
				}
			}
		}
	}
}

func TestTheRouteOfT3(t *testing.T) {
	p := build(t, nil, nil)
	r := route(t, p, process.T3, process.Full)
	if want := []string{"discover", "design", "plan-check", "implement", "architecture-review", "verify", "consolidate", "ship"}; !slices.Equal(names(r), want) {
		t.Fatalf("T3 is %v", names(r))
	}
	if !r.Gated() || r.Startable() != nil {
		t.Errorf("gated %t, startable %v", r.Gated(), r.Startable())
	}
	for stage, want := range map[string][]a.Kind{
		"discover":            {a.Brief},
		"design":              {a.Brief, a.Discovery},
		"plan-check":          {a.Brief, a.Discovery, a.Design},
		"implement":           {a.Brief, a.Design},
		"architecture-review": {a.Brief, a.Design, a.Change},
		"re-review":           {a.Brief, a.Design, a.Change},
		"verify":              {a.Brief, a.Design, a.Change},
		"consolidate":         {a.Brief, a.Design, a.Change, a.Verification},
		"ship":                {a.Brief, a.Change, a.Verification, a.Knowledge},
	} {
		if got := inputs(t, r, stage); !slices.Equal(got, want) {
			t.Errorf("%s reads %v, want %v", stage, got, want)
		}
	}
	for _, s := range r.Stages {
		if s.Name != process.Ship && len(p.Instructions[s.InstructionVersion]) == 0 {
			t.Errorf("%s has no text", s.Name)
		}
	}
	// No depth takes a stage of T3 away.
	for _, depth := range []process.Depth{process.Lean, process.Hotfix} {
		if got := route(t, p, process.T3, depth); !slices.Equal(names(got), names(r)) || !got.Gated() {
			t.Errorf("%s: %v", depth, names(got))
		}
	}
	for _, class := range []process.Class{process.T0, process.T1, process.T2} {
		if low := route(t, p, class, process.Full); low.Gated() || low.Startable() != nil {
			t.Errorf("%s has a gate", class)
		}
	}
}

// A project's T3 route that would write a change nobody said yes to is not started, and its other
// classes are.
func TestAT3RouteWithoutADesignCannotStart(t *testing.T) {
	for name, file := range map[string]process.File{
		"no design":     {Routes: map[string][]string{"T3": {"analyze", "implement", "verify", "consolidate", "ship"}}},
		"design behind": {Routes: map[string][]string{"T3": {"discover", "implement", "design", "verify", "consolidate"}}},
		"not read":      {Stages: map[string]process.StageFile{"implement": {Inputs: []string{"brief"}}}},
	} {
		file.Schema = ptr(1)
		p := build(t, &file, nil)
		r := route(t, p, process.T3, process.Full)
		err := r.Startable()
		if err == nil || !strings.Contains(err.Error(), "design") {
			t.Errorf("%s: %v", name, err)
		}
		if low := route(t, p, process.T1, process.Full); low.Startable() != nil {
			t.Errorf("%s: T1 cannot start", name)
		}
	}
	// A project's route that writes no change has nothing to hold back.
	p := build(t, &process.File{Schema: ptr(1), Routes: map[string][]string{"T3": {"discover"}}}, nil)
	if err := route(t, p, process.T3, process.Full).Startable(); err != nil {
		t.Error(err)
	}
}
