package process_test

import (
	"slices"
	"strings"
	"testing"

	a "github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/process"
)

var t4Stages = []string{"discover", "specify", "alternatives", "design", "plan-check", "implement",
	"review-behaviour", "review-standards", "verify", "consolidate", "ship"}

func TestTheRouteOfT4(t *testing.T) {
	p := build(t, nil, nil)
	r := route(t, p, process.T4, process.Full)
	if !slices.Equal(names(r), t4Stages) {
		t.Fatalf("T4 is %v", names(r))
	}
	if !r.Gated() || r.Startable() != nil {
		t.Errorf("gated %t, startable %v", r.Gated(), r.Startable())
	}
	for stage, want := range map[string][]a.Kind{
		"discover":         {a.Brief},
		"specify":          {a.Brief, a.Discovery},
		"alternatives":     {a.Brief, a.Discovery, a.Specification},
		"design":           {a.Brief, a.Discovery, a.Specification, a.Alternatives},
		"plan-check":       {a.Brief, a.Specification, a.Discovery, a.Design, a.Alternatives},
		"implement":        {a.Brief, a.Specification, a.Design},
		"review-behaviour": {a.Brief, a.Specification, a.Change, a.Design},
		"review-standards": {a.Brief, a.Specification, a.Change, a.Design},
		"re-review":        {a.Brief, a.Specification, a.Design, a.Change},
		"verify":           {a.Brief, a.Specification, a.Design, a.Change},
		"consolidate":      {a.Brief, a.Specification, a.Design, a.Change, a.Verification},
		"ship":             {a.Brief, a.Specification, a.Change, a.Verification, a.Knowledge},
	} {
		if got := inputs(t, r, stage); !slices.Equal(got, want) {
			t.Errorf("%s reads %v, want %v", stage, got, want)
		}
	}
	for _, depth := range []process.Depth{process.Lean, process.Hotfix} {
		got := route(t, p, process.T4, depth)
		if !slices.Equal(names(got), names(r)) || !got.Gated() || got.Startable() != nil {
			t.Errorf("%s: %v", depth, names(got))
		}
	}
}

// A route that would write a change with no yes to all three texts is not started, and the other
// classes of the project are.
func TestAT4RouteWithoutItsTextsCannotStart(t *testing.T) {
	without := func(gone string) []string {
		return slices.DeleteFunc(slices.Clone(t4Stages), func(s string) bool { return s == gone })
	}
	for name, c := range map[string]struct {
		file process.File
		says string
	}{
		"no specification": {process.File{Routes: map[string][]string{"T4": {"discover", "alternatives", "design", "implement", "verify", "consolidate"}}}, "specification"},
		"no alternatives":  {process.File{Routes: map[string][]string{"T4": without("alternatives")}}, "alternatives"},
		"no design":        {process.File{Routes: map[string][]string{"T4": without("design")}}, "design"},
		"alternatives behind": {process.File{Routes: map[string][]string{"T4": {"discover", "specify", "design", "implement", "alternatives", "verify", "consolidate"}},
			Stages: map[string]process.StageFile{"design": {Inputs: []string{"brief", "specification"}}}}, "alternatives"},
		"a route of before": {process.File{Routes: map[string][]string{"T4": {"discover", "design", "analyze", "implement", "verify", "consolidate"}}}, "alternatives"},
		"not read":          {process.File{Stages: map[string]process.StageFile{"implement": {Inputs: []string{"brief", "specification"}}}}, "design"},
	} {
		c.file.Schema = ptr(1)
		p := build(t, &c.file, nil)
		err := route(t, p, process.T4, process.Full).Startable()
		if err == nil || !strings.Contains(err.Error(), c.says) {
			t.Errorf("%s: %v", name, err)
		}
		// The stage that writes the change stands in T3 too.
		others := []process.Class{process.T1, process.T3}
		if name == "not read" {
			others = others[:1]
		}
		for _, class := range others {
			if err := route(t, p, class, process.Full).Startable(); err != nil {
				t.Errorf("%s: %s cannot start: %v", name, class, err)
			}
		}
	}
	p := build(t, &process.File{Schema: ptr(1), Routes: map[string][]string{"T4": {"discover", "specify"}}}, nil)
	if err := route(t, p, process.T4, process.Full).Startable(); err != nil {
		t.Error(err)
	}
}

// before is the default process as it was without a route for T4.
func before() process.File {
	f := base()
	delete(f.Routes, "T4")
	delete(f.Stages, "specify")
	delete(f.Stages, "alternatives")
	return f
}

// What T4 adds to a shared stage or to a text stays out of every other route: a run of another class
// would be of another version.
func TestT4ChangesNoOtherRoute(t *testing.T) {
	old, err := process.Build(before(), nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	now := build(t, nil, nil)
	for _, class := range []process.Class{process.T0, process.T1, process.T2, process.T3} {
		for _, depth := range []process.Depth{process.Full, process.Lean, process.Hotfix} {
			if was, is := route(t, old, class, depth).Version, route(t, now, class, depth).Version; was != is {
				t.Errorf("%s %s: %s became %s", class, depth, was, is)
			}
		}
	}
	if old.Unclassed.Version != now.Unclassed.Version {
		t.Error("the judging of a class changed")
	}
}

// A project's file that built before Reel had a route for T4 builds with the same routes, whatever
// it says of the shared stages, and one that Reel's T4 does not fit has no T4.
func TestAProjectsRoutesStandBesideT4(t *testing.T) {
	stage := func(out string, in ...string) process.StageFile { return process.StageFile{Inputs: in, Output: &out} }
	reads := func(in ...string) process.StageFile { return process.StageFile{Inputs: in} }
	for name, c := range map[string]struct {
		routes  map[string][]string
		stages  map[string]process.StageFile
		without bool
	}{
		"a design before the analysis": {routes: map[string][]string{"T3": {"discover", "design", "analyze", "plan", "plan-check", "implement", "architecture-review", "verify", "consolidate"}}},
		"a design after the analysis":  {routes: map[string][]string{"T3": {"discover", "analyze", "design", "implement", "review-behaviour", "verify", "consolidate"}}},
		"a T2 with a design":           {routes: map[string][]string{"T2": {"discover", "design", "analyze", "implement", "review-behaviour", "verify", "consolidate"}}},
		"a design after the review":    {routes: map[string][]string{"T2": {"analyze", "implement", "review-behaviour", "design", "verify", "consolidate"}}},
		"a T4 of its own":              {routes: map[string][]string{"T4": {"discover", "design", "analyze", "implement", "verify", "consolidate"}}},
		"a reader of the verification": {map[string][]string{"T2": {"analyze", "implement", "verify", "review-behaviour", "consolidate"}},
			map[string]process.StageFile{"review-behaviour": reads("brief", "specification", "change", "verification")}, true},
		"a discovery after the analysis": {map[string][]string{"T3": {"analyze", "discover", "design", "implement", "verify", "consolidate"}},
			map[string]process.StageFile{"discover": reads("brief", "specification")}, true},
		"its own specify": {map[string][]string{"T3": {"discover", "design", "specify", "implement", "verify", "consolidate"}},
			map[string]process.StageFile{"specify": stage("specification", "brief", "design")}, true},
		"its own alternatives": {map[string][]string{"T2": {"analyze", "alternatives", "implement", "verify", "consolidate"}},
			map[string]process.StageFile{"alternatives": stage("plan", "brief", "specification")}, false},
		"its own alternatives that read nothing": {map[string][]string{"T3": {"discover", "alternatives", "analyze", "plan", "verify", "consolidate"}},
			map[string]process.StageFile{"alternatives": stage("plan")}, false},
		"its own specify that reads nothing": {map[string][]string{"T2": {"discover", "specify", "implement", "verify", "consolidate"}},
			map[string]process.StageFile{"specify": stage("specification")}, false},
	} {
		file := &process.File{Schema: ptr(1), Routes: c.routes, Stages: c.stages}
		texts := map[string][]byte{}
		for stage := range c.stages {
			texts[stage+".md"] = []byte("# Ours\n")
		}
		old, err := process.Build(before(), file, texts)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		now, err := process.Build(base(), file, texts)
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		for _, depth := range []process.Depth{process.Full, process.Lean, process.Hotfix} {
			for class := range old.Routes {
				was, is := route(t, old, class, depth), route(t, now, class, depth)
				if class != process.T4 && was.Version != is.Version {
					t.Errorf("%s: %s %s: %s became %s", name, class, depth, was.Version, is.Version)
				}
			}
			if _, has := now.Route(process.T4, depth); has == c.without {
				t.Errorf("%s: a route for T4 at %s: %t", name, depth, has)
			}
		}
		if r, has := now.Route(process.T4, process.Full); has && name == "its own alternatives" && r.Startable() == nil {
			t.Errorf("%s: T4 starts without its alternatives", name)
		}
	}
	// What a project writes for T4 itself is refused as anything of its file.
	file := &process.File{Schema: ptr(1), Routes: map[string][]string{"T4": {"implement", "analyze", "verify", "consolidate"}}}
	if _, err := process.Build(base(), file, nil); err == nil {
		t.Error("a route for T4 that cannot be is taken")
	}
}

// The rule a document of the gate is checked by is told where no text of a project takes it out.
func TestTheStagesOfT4AreToldTheRulesOfTheGate(t *testing.T) {
	const rework, whole = "an earlier version of this document", "block of code"
	own := process.File{Schema: ptr(1),
		Stages: map[string]process.StageFile{"write-spec": {Inputs: []string{"brief", "discovery"}, Output: ptr("specification")}},
		Routes: map[string][]string{"T4": {"discover", "write-spec", "alternatives", "design", "plan-check", "implement",
			"review-behaviour", "review-standards", "verify", "consolidate", "ship"}},
	}
	for name, c := range map[string]struct {
		file         *process.File
		instructions map[string]string
		stage        string
		says         []string
	}{
		"specify":               {stage: "specify", says: []string{rework, whole, "after its front matter"}},
		"specify replaced":      {instructions: map[string]string{"specify.md": "# Only this\n"}, stage: "specify", says: []string{"# Only this", whole}},
		"another name":          {file: &own, instructions: map[string]string{"write-spec.md": "# Ours\n"}, stage: "write-spec", says: []string{"# Ours", whole}},
		"alternatives":          {stage: "alternatives", says: []string{rework, whole, "class_reason:"}},
		"alternatives replaced": {instructions: map[string]string{"alternatives.md": "# Only this\n"}, stage: "alternatives", says: []string{whole, "class_reason:"}},
	} {
		p := build(t, c.file, c.instructions)
		for _, depth := range []process.Depth{process.Full, process.Lean} {
			s, at := route(t, p, process.T4, depth).Stage(c.stage)
			if at < 0 {
				t.Fatalf("%s: no stage", name)
			}
			text := flat(string(p.Instructions[s.InstructionVersion]))
			if s.InstructionVersion != a.Digest(p.Instructions[s.InstructionVersion]) {
				t.Errorf("%s: the version does not name the text", name)
			}
			for _, want := range c.says {
				if !strings.Contains(text, want) {
					t.Errorf("%s %s does not say %q", name, depth, want)
				}
			}
		}
	}
	// The analysis of another class is not shown at a gate and is not told so.
	if got := text(t, build(t, nil, nil), "analyze"); strings.Contains(got, "A document a person reads") {
		t.Error("the analysis of T1 is told of a gate")
	}
}
