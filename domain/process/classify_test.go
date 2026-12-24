package process_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/process"
)

// unclassed is the one stage of the route of a task with no class, with its text.
func unclassed(t *testing.T, p process.Process) (process.Stage, string) {
	t.Helper()
	r, ok := p.Route("", "")
	if !ok || r.Class != "" || r.Version == "" || len(r.Stages) != 1 {
		t.Fatalf("the route with no class: %t %+v", ok, r)
	}
	if err := r.Validate(); err != nil {
		t.Fatal(err)
	}
	s := r.Stages[0]
	return s, string(p.Instructions[s.InstructionVersion])
}

func TestATaskWithNoClassHasARouteOfOneStage(t *testing.T) {
	p := build(t, nil, nil)
	s, text := unclassed(t, p)
	if s.Name != "classify" || s.Output != artifacts.Classification || !slices.Equal(s.Inputs, []artifacts.Kind{artifacts.Brief}) {
		t.Errorf("%+v", s)
	}
	for _, want := range []string{"# Stage contract", "class_reason:", "# Classify"} {
		if !strings.Contains(text, want) {
			t.Errorf("the text does not say %q", want)
		}
	}
	// The pages go through Routes as the classes there are.
	if _, listed := p.Routes[""]; listed || len(p.Routes) != 5 {
		t.Errorf("routes %v", p.Routes)
	}
	// The depth of a task is kept for the run that follows, and adds no words here.
	for _, depth := range []process.Depth{process.Lean, process.Hotfix} {
		r, _ := p.Route("", depth)
		if r.Depth != depth || r.Stages[0].InstructionVersion != s.InstructionVersion {
			t.Errorf("%s: %+v", depth, r)
		}
	}
	if !p.Ships("") || !p.Ships(process.T1) || !p.Ships(process.T4) {
		t.Errorf("ships %t %t %t", p.Ships(""), p.Ships(process.T1), p.Ships(process.T4))
	}
}

func TestAProcessThatSendsNothingShipsNothing(t *testing.T) {
	stays := []string{"implement", "verify", "consolidate"}
	p := build(t, &process.File{Schema: ptr(1), Routes: map[string][]string{"T0": stays, "T1": stays, "T2": stays, "T3": append([]string{"design"}, stays...)}}, nil)
	if p.Ships("") || p.Ships(process.T0) {
		t.Errorf("ships %t %t", p.Ships(""), p.Ships(process.T0))
	}
	// Reel's own T4 stands there and stays at home with the rest.
	r, has := p.Route(process.T4, process.Full)
	if !has || r.Startable() != nil || p.Ships(process.T4) {
		t.Errorf("T4: %t %v, ships %t", has, r.Startable(), p.Ships(process.T4))
	}
	// One route that sends is enough for Reel's to send, and a T4 the project wrote is as written.
	one := build(t, &process.File{Schema: ptr(1), Routes: map[string][]string{"T0": stays, "T1": stays, "T2": stays}}, nil)
	own := build(t, &process.File{Schema: ptr(1), Routes: map[string][]string{"T0": stays, "T1": stays, "T2": stays, "T3": append([]string{"design"}, stays...), "T4": t4Stages}}, nil)
	if !one.Ships(process.T4) || !own.Ships(process.T4) {
		t.Errorf("T4 beside a route that sends %t, of the project %t", one.Ships(process.T4), own.Ships(process.T4))
	}
}

func TestAProjectSetsTheExecutorOfTheClassification(t *testing.T) {
	want := &process.ExecutorFile{Runtime: "claude-code", Provider: "subscription", Model: "opus"}
	p := build(t, &process.File{Schema: ptr(1), Stages: map[string]process.StageFile{"classify": {Executor: want}}}, map[string]string{"classify.md": "# Ours\n"})
	s, text := unclassed(t, p)
	if s.Executor.Model != "opus" || !strings.Contains(text, "class_reason:") || !strings.HasSuffix(text, "# Ours\n") {
		t.Errorf("%s:\n%s", s.Executor.Model, text)
	}
}

// A project that had a stage of this name before Reel had one keeps it, and Reel judges the class
// with its own.
func TestAProjectsOwnStageNamedClassifyStaysItsOwn(t *testing.T) {
	p := build(t, &process.File{
		Schema: ptr(1), Executor: &process.ExecutorFile{Runtime: "claude-code", Provider: "subscription", Model: "opus"},
		Stages: map[string]process.StageFile{"classify": {Inputs: []string{"brief", "specification"}, Output: ptr("change")}},
		Routes: map[string][]string{"T1": {"analyze", "classify", "implement", "verify", "consolidate"}},
	}, map[string]string{"classify.md": "# Sort the files\n"})
	own, at := p.Routes[process.T1].Stage("classify")
	if at != 1 || own.Output != artifacts.Change || !strings.HasSuffix(string(p.Instructions[own.InstructionVersion]), "# Sort the files\n") {
		t.Fatalf("its own: %d %+v", at, own)
	}
	s, text := unclassed(t, p)
	if s.Output != artifacts.Classification || !slices.Equal(s.Inputs, []artifacts.Kind{artifacts.Brief}) || s.Executor.Model != "opus" {
		t.Errorf("Reel's: %+v", s)
	}
	if !strings.Contains(text, "# Classify") || strings.Contains(text, "Sort the files") {
		t.Errorf("Reel's text:\n%s", text)
	}
}

// A route of a class judges no class: its run has one, and nothing would follow the answer.
func TestARouteOfAClassJudgesNoClass(t *testing.T) {
	for name, f := range map[string]*process.File{
		"Reel's stage": {Schema: ptr(1), Routes: map[string][]string{"T1": {"classify", "implement", "verify", "consolidate"}}},
		"its own": {Schema: ptr(1), Stages: map[string]process.StageFile{"estimate": {Inputs: []string{"brief"}, Output: ptr("classification")}},
			Routes: map[string][]string{"T1": {"estimate", "implement", "verify", "consolidate"}}},
	} {
		_, err := process.Build(base(), f, byName(map[string]string{}))
		if name == "its own" {
			_, err = process.Build(base(), f, byName(map[string]string{"estimate.md": "# Estimate\n"}))
		}
		if err == nil || !strings.Contains(err.Error(), "routes.T1") || !strings.Contains(err.Error(), "classification") {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// Both forms ask for a class, so both say what the classes are in the same words.
func TestTheTwoFormsJudgeAClassAlike(t *testing.T) {
	texts := embedded(t)
	rubric := func(name string) string {
		text := texts["forms/"+name+".md"]
		from, to := strings.Index(text, "- **T2**"), strings.Index(text, "name. The name is not the test.")
		if from < 0 || to < from {
			t.Fatalf("%s has no rubric", name)
		}
		return text[from:to]
	}
	if a, b := rubric("specification"), rubric("classification"); a != b {
		t.Errorf("the forms differ:\n%s\n---\n%s", a, b)
	}
}

// The person reads the criteria under one heading, whatever language the text is in.
func TestTheAgentIsAskedForTheCriteria(t *testing.T) {
	if form := embedded(t)["forms/design.md"]; !strings.Contains(form, "`## Acceptance`") {
		t.Error("the form of a design has no fixed heading for its criteria")
	}
	if form := embedded(t)["forms/specification.md"]; !strings.Contains(form, "`## Acceptance`") {
		t.Errorf("the form does not name the heading:\n%s", form)
	}
}
