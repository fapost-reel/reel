package process_test

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/fapost-reel/reel/domain/external"
	"github.com/fapost-reel/reel/domain/process"
	"github.com/fapost-reel/reel/domain/process/processtest"
)

// waits is a project's file with two external stages and the route of T2 that ends in the given ones.
func waits(last ...string) *process.File {
	t2 := []string{"analyze", "plan", "plan-check", "implement", "review-behaviour", "review-standards", "verify", "consolidate"}
	return &process.File{Schema: ptr(1),
		Stages: map[string]process.StageFile{"team-review": {Signal: ptr("person")}, "qa": {Signal: ptr("person")}},
		Routes: map[string][]string{"T2": append(t2, last...)}}
}

func TestExternalStagesStandAfterShipAtEveryDepth(t *testing.T) {
	want := []external.Stage{{Name: "team-review", Signal: external.Person}, {Name: "qa", Signal: external.Person}}
	p := build(t, waits("ship", "team-review", "qa"), nil)
	for _, depth := range []process.Depth{process.Full, process.Lean, process.Hotfix} {
		route, ok := p.Route(process.T2, depth)
		if !ok || !slices.Equal(route.External, want) {
			t.Errorf("%s: %+v", depth, route.External)
		}
		if route.Stages[len(route.Stages)-1].Name != process.Ship {
			t.Errorf("%s: the last stage of Reel is %s", depth, route.Stages[len(route.Stages)-1].Name)
		}
	}
	for class, route := range p.Routes {
		if class != process.T2 && route.External != nil {
			t.Errorf("%s waits for %+v", class, route.External)
		}
	}
}

// The approval of the pull request is one moment, so one stage of a route may wait for it.
func TestAStageMayWaitForTheApproval(t *testing.T) {
	file := waits("ship", "team-review", "qa")
	file.Stages["team-review"] = process.StageFile{Signal: ptr("approved")}
	want := []external.Stage{{Name: "team-review", Signal: external.Approved}, {Name: "qa", Signal: external.Person}}
	p := build(t, file, nil)
	if got := p.Routes[process.T2]; !slices.Equal(got.External, want) || got.Version == build(t, waits("ship", "team-review", "qa"), nil).Routes[process.T2].Version {
		t.Errorf("%+v, version %s", got.External, got.Version)
	}
	file.Stages["qa"] = process.StageFile{Signal: ptr("approved")}
	_, err := process.Build(base(), file, nil)
	if !errors.Is(err, process.ErrInvalid) {
		t.Fatalf("twice: %v", err)
	}
	for _, name := range []string{"routes.T2", "team-review", "qa", "approved"} {
		if !strings.Contains(err.Error(), name) {
			t.Errorf("%q does not name %q", err, name)
		}
	}
	// Two such stages that no one route has together hold nothing up.
	file.Routes["T2"] = file.Routes["T2"][:len(file.Routes["T2"])-1]
	build(t, file, nil)
}

// A run is told from another by the version of its route, so a route nobody changed keeps its own.
func TestTheVersionCountsTheExternalStages(t *testing.T) {
	const before = "T1/8a0871b0faea"
	if got := process.VersionOf(processtest.Shipping(process.T1)); got != before {
		t.Errorf("a route without external stages is %s, it was %s", got, before)
	}
	version := func(last ...string) string { return build(t, waits(last...), nil).Routes[process.T2].Version }
	plain := version("ship")
	if own := build(t, nil, nil).Routes[process.T2].Version; plain != own {
		t.Errorf("external stages that no route has: %s, want %s", plain, own)
	}
	seen := map[string]string{plain: "none"}
	for _, last := range [][]string{{"team-review"}, {"qa"}, {"team-review", "qa"}, {"qa", "team-review"}} {
		got := version(append([]string{"ship"}, last...)...)
		if other, ok := seen[got]; ok {
			t.Errorf("%v has the version of %s", last, other)
		}
		seen[got] = strings.Join(last, " ")
	}
}

func TestAnExternalStageNoRunCouldFollowIsRefused(t *testing.T) {
	stage := func(name string, s process.StageFile) *process.File {
		f := waits("ship", "qa")
		f.Stages[name] = s
		return f
	}
	person := ptr("person")
	for name, c := range map[string]struct {
		file         *process.File
		instructions map[string]string
		names        []string
	}{
		"an unknown signal":            {file: stage("qa", process.StageFile{Signal: ptr("forge")}), names: []string{"stages.qa.signal", `"forge"`, "person", "approved"}},
		"an empty signal":              {file: stage("qa", process.StageFile{Signal: ptr("")}), names: []string{"stages.qa.signal"}},
		"unknown and in no route":      {file: stage("legal", process.StageFile{Signal: ptr("forge")}), names: []string{"stages.legal.signal"}},
		"with inputs":                  {file: stage("qa", process.StageFile{Signal: person, Inputs: []string{"brief"}}), names: []string{"stages.qa.inputs"}},
		"with an empty list of inputs": {file: stage("qa", process.StageFile{Signal: person, Inputs: []string{}}), names: []string{"stages.qa.inputs"}},
		"with an output":               {file: stage("qa", process.StageFile{Signal: person, Output: ptr("review")}), names: []string{"stages.qa.output"}},
		"with an executor":             {file: stage("qa", process.StageFile{Signal: person, Executor: &process.ExecutorFile{Runtime: "claude-code", Provider: "subscription", Model: "opus"}}), names: []string{"stages.qa.executor"}},
		"with attempts":                {file: stage("qa", process.StageFile{Signal: person, MaxAttempts: ptr(2)}), names: []string{"stages.qa.max_attempts"}},
		"that acts outside":            {file: stage("qa", process.StageFile{Signal: person, ActsOutside: ptr(false)}), names: []string{"stages.qa.acts_outside"}},
		"on ship":                      {file: stage("ship", process.StageFile{Signal: person}), names: []string{"stages.ship.signal", "Reel's"}},
		"on the reader of a repair":    {file: stage("re-review", process.StageFile{Signal: person}), names: []string{"stages.re-review.signal", "Reel's"}},
		"on the judge of a class":      {file: stage("classify", process.StageFile{Signal: person}), names: []string{"stages.classify.signal", "Reel's"}},
		"on a stage of Reel":           {file: stage("review-standards", process.StageFile{Signal: person}), names: []string{"stages.review-standards.signal", "Reel's"}},
		"with an instruction":          {file: waits("ship", "qa"), instructions: map[string]string{"qa.md": "# QA\n"}, names: []string{".reel/instructions/qa.md", "outside Reel"}},
		"with a section of one":        {file: waits("ship", "qa"), instructions: map[string]string{"qa.sections.md": "## QA\n"}, names: []string{".reel/instructions/qa.sections.md", "outside Reel"}},
		"in a route that sends none":   {file: waits("qa"), names: []string{"routes.T2", "qa", "ship"}},
		"before ship":                  {file: waits("qa", "ship"), names: []string{"routes.T2", "ship", "qa"}},
		"before a stage of Reel":       {file: waits("ship", "qa", "verify"), names: []string{"routes.T2", "verify", "qa"}},
		"twice":                        {file: waits("ship", "qa", "qa"), names: []string{"routes.T2", `"qa"`, "repeated"}},
	} {
		_, err := process.Build(base(), c.file, byName(c.instructions))
		if !errors.Is(err, process.ErrInvalid) {
			t.Errorf("%s: %v", name, err)
			continue
		}
		if strings.Contains(err.Error(), "default") {
			t.Errorf("%s: %q blames Reel's own file", name, err)
		}
		for _, want := range c.names {
			if !strings.Contains(err.Error(), want) {
				t.Errorf("%s: %q does not name %q", name, err, want)
			}
		}
	}
}
