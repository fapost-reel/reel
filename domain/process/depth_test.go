package process_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/process"
)

func names(r process.Route) (out []string) {
	for _, s := range r.Stages {
		out = append(out, s.Name)
	}
	return out
}

func route(t *testing.T, p process.Process, class process.Class, depth process.Depth) process.Route {
	t.Helper()
	r, ok := p.Route(class, depth)
	if !ok {
		t.Fatalf("no route %s %s", class, depth)
	}
	return r
}

func inputs(t *testing.T, r process.Route, stage string) []artifacts.Kind {
	t.Helper()
	s, at := r.Stage(stage)
	if at < 0 {
		t.Fatalf("no stage %s in %v", stage, names(r))
	}
	return s.Inputs
}

func TestDepthFor(t *testing.T) {
	for _, c := range []struct {
		task, person process.Depth
		class        process.Class
		want         process.Depth
	}{
		{"", "", process.T2, process.Full},
		{"", process.Lean, process.T2, process.Lean},
		{process.Full, process.Lean, process.T2, process.Full},
		{process.Lean, process.Full, process.T4, process.Lean},
		{"deep", process.Lean, process.T2, process.Lean},
		{"", "deep", process.T2, process.Full},
		{"", process.Hotfix, process.T2, process.Full},
		{process.Hotfix, "", process.T2, process.Hotfix},
		{process.Hotfix, "", process.T0, process.Hotfix},
		{process.Hotfix, process.Lean, process.T3, process.Full},
		{process.Hotfix, "", process.T4, process.Full},
	} {
		if got := process.DepthFor(c.task, c.person, c.class); got != c.want {
			t.Errorf("%+v: %s", c, got)
		}
	}
}

func TestTheRoutesOfTheClasses(t *testing.T) {
	p := build(t, nil, nil)
	t0 := []string{"implement", "verify", "consolidate", "ship"}
	t1 := []string{"analyze", "implement", "verify", "consolidate", "ship"}
	for _, c := range []struct {
		class process.Class
		depth process.Depth
		want  []string
	}{
		{process.T0, process.Full, t0}, {process.T0, process.Lean, t0}, {process.T0, process.Hotfix, t0},
		{process.T1, process.Full, t1}, {process.T1, process.Lean, t1}, {process.T1, process.Hotfix, t1},
		{process.T2, process.Full, []string{"analyze", "plan", "plan-check", "implement", "review-behaviour", "review-standards", "verify", "consolidate", "ship"}},
		{process.T2, process.Lean, []string{"analyze", "implement", "review-behaviour", "review-standards", "verify", "consolidate", "ship"}},
		{process.T2, process.Hotfix, t1},
	} {
		r := route(t, p, c.class, c.depth)
		if !slices.Equal(names(r), c.want) {
			t.Errorf("%s %s: %v", c.class, c.depth, names(r))
		}
		want := c.depth
		if want == process.Full {
			want = ""
		}
		if r.Depth != want || r.Class != c.class {
			t.Errorf("%s %s: the route says %q %q", c.class, c.depth, r.Class, r.Depth)
		}
		if err := r.Validate(); err != nil {
			t.Error(err)
		}
		for _, s := range r.Stages {
			if s.Name != process.Ship && len(p.Instructions[s.InstructionVersion]) == 0 {
				t.Errorf("%s %s: %s has no text", c.class, c.depth, s.Name)
			}
		}
	}
	for _, class := range []process.Class{"", process.T3} {
		if _, ok := p.Route(class, process.Full); ok {
			t.Errorf("there is a route for %q", class)
		}
	}

	// An input no stage of the route writes is left out of it, as in Jig.
	full := route(t, p, process.T2, process.Full)
	if got := inputs(t, full, "implement"); !slices.Equal(got, []artifacts.Kind{artifacts.Brief, artifacts.Specification, artifacts.Plan}) {
		t.Errorf("T2 implement reads %v", got)
	}
	if got := inputs(t, full, "review-standards"); slices.Contains(got, artifacts.Review) {
		t.Errorf("the second review reads the first: %v", got)
	}
	if got := inputs(t, route(t, p, process.T2, process.Lean), "implement"); !slices.Equal(got, []artifacts.Kind{artifacts.Brief, artifacts.Specification}) {
		t.Errorf("lean T2 implement reads %v", got)
	}
	if got := inputs(t, route(t, p, process.T0, process.Full), "implement"); !slices.Equal(got, []artifacts.Kind{artifacts.Brief}) {
		t.Errorf("T0 implement reads %v", got)
	}
}

func TestTheWordsOfADepth(t *testing.T) {
	p := build(t, nil, nil)
	said := func(class process.Class, depth process.Depth, stage string) string {
		s, at := route(t, p, class, depth).Stage(stage)
		if at < 0 {
			t.Fatalf("no stage %s", stage)
		}
		text := string(p.Instructions[s.InstructionVersion])
		if s.InstructionVersion != artifacts.Digest([]byte(text)) {
			t.Errorf("%s: the version does not name the text", stage)
		}
		return text
	}
	// lean shortens the analysis of T1 and nothing else.
	plain, short := said(process.T1, process.Full, "analyze"), said(process.T1, process.Lean, "analyze")
	if !strings.HasPrefix(short, plain) || short == plain || !strings.Contains(short[len(plain):], "few lines") {
		t.Errorf("lean analysis of T1:\n%s", short)
	}
	for _, c := range [][2]string{{"T1", "implement"}, {"T2", "analyze"}} {
		if said(process.Class(c[0]), process.Lean, c[1]) != said(process.Class(c[0]), process.Full, c[1]) {
			t.Errorf("lean changes %v", c)
		}
	}
	// hotfix asks every agent for the one test that reproduces the bug.
	for _, class := range []process.Class{process.T0, process.T1, process.T2} {
		for _, s := range route(t, p, class, process.Hotfix).Stages {
			if s.Name == process.Ship {
				continue
			}
			if text := said(class, process.Hotfix, s.Name); !strings.Contains(text, "`What can break`") {
				t.Errorf("%s %s does not name the test:\n%s", class, s.Name, text)
			}
		}
	}
	if a, b := route(t, p, process.T1, process.Lean).Version, route(t, p, process.T1, process.Full).Version; a == b {
		t.Error("another text kept the version of the route")
	}
}

// A class a project made itself loses nothing at a depth Jig trims T2 at.
func TestADepthLeavesT3AndT4Whole(t *testing.T) {
	p := build(t, &process.File{Schema: ptr(1), Routes: map[string][]string{
		"T3": {"analyze", "plan", "plan-check", "implement", "review-behaviour", "verify", "consolidate", "ship"},
	}}, nil)
	want := names(route(t, p, process.T3, process.Full))
	for _, depth := range []process.Depth{process.Lean, process.Hotfix} {
		if r := route(t, p, process.T3, depth); !slices.Equal(names(r), want) {
			t.Errorf("%s: %v", depth, names(r))
		}
	}
	if r := route(t, p, process.T3, process.Hotfix); r.Depth != "" {
		t.Errorf("a T3 hotfix is %q", r.Depth)
	}
}

// A project's file from before T0 had a route: its verify reads a specification.
func TestAProjectsOwnInputsStillBuildBesideT0(t *testing.T) {
	p, err := process.Build(base(), &process.File{Schema: ptr(1),
		Stages: map[string]process.StageFile{"verify": {Inputs: []string{"brief", "specification", "change"}}},
		Routes: map[string][]string{"T0": {"implement", "verify", "consolidate", "ship"}},
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := inputs(t, route(t, p, process.T0, process.Full), "verify"); !slices.Equal(got, []artifacts.Kind{artifacts.Brief, artifacts.Change}) {
		t.Errorf("T0 verify reads %v", got)
	}
	if got := inputs(t, route(t, p, process.T1, process.Full), "verify"); !slices.Contains(got, artifacts.Specification) {
		t.Errorf("T1 verify reads %v", got)
	}
}
