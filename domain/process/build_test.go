package process_test

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/process"
)

func ptr[T any](v T) *T { return &v }

// base is the default process as an adapter would decode it, written here because the domain
// cannot decode YAML. The adapter's tests read the real file.
func base() process.File {
	stage := func(out string, in ...string) process.StageFile {
		return process.StageFile{Inputs: in, Output: &out}
	}
	f := process.File{
		Schema:      ptr(1),
		Executor:    &process.ExecutorFile{Runtime: "claude-code", Provider: "subscription", Model: "sonnet"},
		MaxAttempts: ptr(2),
		Stages: map[string]process.StageFile{
			"classify":            stage("classification", "brief"),
			"discover":            stage("discovery", "brief"),
			"specify":             stage("specification", "brief", "discovery"),
			"alternatives":        stage("alternatives", "brief", "discovery", "specification"),
			"design":              stage("design", "brief", "discovery"),
			"analyze":             stage("specification", "brief"),
			"plan":                stage("plan", "brief", "specification"),
			"plan-check":          stage("plan_check", "brief", "specification", "plan", "discovery", "design"),
			"implement":           stage("change", "brief", "specification", "plan", "design"),
			"review-behaviour":    stage("review", "brief", "specification", "plan", "change"),
			"review-standards":    stage("review", "brief", "specification", "plan", "change"),
			"architecture-review": stage("review", "brief", "design", "change"),
			"verify":              stage("verification", "brief", "specification", "plan", "design", "change"),
			"consolidate":         stage("knowledge", "brief", "specification", "plan", "design", "change", "verification"),
			"re-review":           stage("review", "brief", "specification", "plan", "design", "change"),
			"ship": {
				Inputs: []string{"brief", "specification", "change", "verification", "knowledge"}, Output: ptr("pull_request"),
				Executor: &process.ExecutorFile{Runtime: "reel"}, MaxAttempts: ptr(1), ActsOutside: ptr(true),
			},
		},
		Routes: map[string][]string{
			"T0": {"implement", "verify", "consolidate", "ship"},
			"T1": {"analyze", "implement", "verify", "consolidate", "ship"},
			"T2": {"analyze", "plan", "plan-check", "implement", "review-behaviour", "review-standards", "verify", "consolidate", "ship"},
			"T3": {"discover", "design", "plan-check", "implement", "architecture-review", "verify", "consolidate", "ship"},
			"T4": {"discover", "specify", "alternatives", "design", "plan-check", "implement", "review-behaviour", "review-standards", "verify", "consolidate", "ship"},
		},
	}
	return f
}

// text is the instruction of a stage of T1.
func text(t *testing.T, p process.Process, stage string) string {
	t.Helper()
	s, at := p.Routes[process.T1].Stage(stage)
	if at < 0 {
		t.Fatalf("no stage %s in %+v", stage, p.Routes)
	}
	return string(p.Instructions[s.InstructionVersion])
}

func build(t *testing.T, project *process.File, instructions map[string]string) process.Process {
	t.Helper()
	p, err := process.Build(base(), project, byName(instructions))
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func byName(files map[string]string) map[string][]byte {
	out := map[string][]byte{}
	for name, content := range files {
		out[name] = []byte(content)
	}
	return out
}

func TestTheDefaultProcessBuilds(t *testing.T) {
	p := build(t, nil, nil)
	route := p.Routes[process.T1]
	want := executors.Executor{Runtime: "claude-code", Provider: "subscription", Model: "sonnet"}
	if len(route.Stages) != 5 || route.Stages[1].MaxAttempts != 2 || route.Stages[1].Executor != want {
		t.Fatalf("%+v", route)
	}
	digest, ok := strings.CutPrefix(route.Version, "T1/")
	if !ok || len(digest) != 12 {
		t.Errorf("version %q", route.Version)
	}
}

func TestAStageFieldBeatsTheGeneralOne(t *testing.T) {
	p := build(t, &process.File{
		Schema:      ptr(1),
		MaxAttempts: ptr(3),
		Stages: map[string]process.StageFile{"verify": {
			MaxAttempts: ptr(5), ActsOutside: ptr(true),
			Executor: &process.ExecutorFile{Runtime: "codex", Provider: "subscription", Model: "x"},
		}},
	}, nil)
	verify, _ := p.Routes[process.T1].Stage("verify")
	implement, _ := p.Routes[process.T1].Stage("implement")
	if verify.MaxAttempts != 5 || !verify.ActsOutside || verify.Executor.Runtime != "codex" || len(verify.Inputs) != 3 {
		t.Errorf("verify %+v", verify)
	}
	if implement.MaxAttempts != 3 || implement.ActsOutside || implement.Executor.Model != "sonnet" {
		t.Errorf("implement %+v", implement)
	}
}

func TestAProjectMayAddAStageWithItsInstruction(t *testing.T) {
	p := build(t, &process.File{
		Schema: ptr(1),
		Stages: map[string]process.StageFile{"lint": {Inputs: []string{"brief"}, Output: ptr("change")}},
		Routes: map[string][]string{"T0": {"lint"}},
	}, map[string]string{"lint.md": "# Lint\n"})
	s := p.Routes[process.T0].Stages[0]
	if !strings.HasSuffix(string(p.Instructions[s.InstructionVersion]), "\n\n# Lint\n") {
		t.Errorf("%q", p.Instructions[s.InstructionVersion])
	}
}

func TestAProcessNoRunCouldFollowIsRefused(t *testing.T) {
	stage := func(name string, s process.StageFile) *process.File {
		return &process.File{Schema: ptr(1), Stages: map[string]process.StageFile{name: s}}
	}
	route := func(class string, stages ...string) *process.File {
		return &process.File{Schema: ptr(1), Routes: map[string][]string{class: stages}}
	}
	parallel := func(n *int) *process.File {
		f := &process.File{Schema: ptr(1)}
		f.Autopilot = &struct {
			Parallel *int `yaml:"parallel"`
		}{n}
		return f
	}
	added := process.StageFile{Inputs: []string{"brief"}, Output: ptr("change")}
	for name, c := range map[string]struct {
		file         *process.File
		instructions map[string]string
		names        []string // what the message has to name
	}{
		"no schema":                  {file: &process.File{}, names: []string{".reel/process.yaml", "schema"}},
		"another schema":             {file: &process.File{Schema: ptr(2)}, names: []string{".reel/process.yaml", "schema"}},
		"the autopilot limit":        {file: parallel(ptr(3)), names: []string{".reel/process.yaml", "autopilot.parallel", "Reel's settings"}},
		"no attempt":                 {file: &process.File{Schema: ptr(1), MaxAttempts: ptr(0)}, names: []string{".reel/process.yaml", "max_attempts"}},
		"no attempt of a stage":      {file: stage("verify", process.StageFile{MaxAttempts: ptr(-1)}), names: []string{"stages.verify.max_attempts"}},
		"half an executor":           {file: &process.File{Schema: ptr(1), Executor: &process.ExecutorFile{Model: "opus"}}, names: []string{"executor"}},
		"half a stage's executor":    {file: stage("verify", process.StageFile{Executor: &process.ExecutorFile{Runtime: "codex", Provider: "subscription"}}), names: []string{"stages.verify.executor"}},
		"a bad stage name":           {file: stage("Verify it", added), names: []string{"Verify it"}},
		"a stage called contract":    {file: stage("contract", added), names: []string{"contract"}},
		"an unknown input":           {file: stage("verify", process.StageFile{Inputs: []string{"diff"}}), names: []string{"stages.verify.inputs", "diff"}},
		"an unknown output":          {file: stage("verify", process.StageFile{Output: ptr("report")}), names: []string{"stages.verify.output", "report"}},
		"an input nobody makes":      {file: stage("analyze", process.StageFile{Inputs: []string{"brief", "change"}}), names: []string{"analyze", "change"}},
		"an unknown class":           {file: route("T9", "analyze"), names: []string{"routes.T9"}},
		"an empty route":             {file: route("T1"), names: []string{"T1"}},
		"a repeated stage":           {file: route("T1", "analyze", "analyze"), names: []string{"analyze"}},
		"a stage not described":      {file: route("T1", "analyze", "lint"), names: []string{"routes.T1", "lint"}},
		"no instruction":             {file: stage("lint", added), names: []string{"lint"}},
		"an instruction of no stage": {instructions: map[string]string{"lnit.md": "x\n"}, names: []string{"lnit.md"}},
		"both kinds of file":         {instructions: map[string]string{"verify.md": "x\n", "verify.sections.md": "## Project notes\n\nx\n"}, names: []string{"verify.md", "verify.sections.md"}},
		"the contract replaced":      {instructions: map[string]string{"contract.md": "x\n"}, names: []string{"contract.md", "Reel"}},
		"the contract's sections":    {instructions: map[string]string{"contract.sections.md": "## Limits\n"}, names: []string{"contract.sections.md", "Reel"}},
		"another file":               {instructions: map[string]string{"verify.txt": "x\n"}, names: []string{"verify.txt"}},
		"a nested file":              {instructions: map[string]string{"t1/verify.md": "x\n"}, names: []string{"t1/verify.md"}},
		"a blank replacement":        {instructions: map[string]string{"verify.md": " \n\n"}, names: []string{"verify.md"}},
		"a replacement not UTF-8":    {instructions: map[string]string{"verify.md": "\xff\n"}, names: []string{"verify.md"}},
	} {
		_, err := process.Build(base(), c.file, byName(c.instructions))
		if !errors.Is(err, process.ErrInvalid) {
			t.Errorf("%s: %v", name, err)
			continue
		}
		// A mistake of the project is never laid on Reel's own file.
		if c.file != nil && (!strings.Contains(err.Error(), ".reel/process.yaml") || strings.Contains(err.Error(), "default")) {
			t.Errorf("%s: %q does not blame the project's file", name, err)
		}
		for _, want := range c.names {
			if !strings.Contains(err.Error(), want) {
				t.Errorf("%s: %q does not name %q", name, err, want)
			}
		}
	}
	broken := base()
	broken.Schema = ptr(2)
	if _, err := process.Build(broken, nil, nil); !errors.Is(err, process.ErrInvalid) || !strings.Contains(err.Error(), "default") {
		t.Errorf("a broken default: %v", err)
	}
}

// Ship is Reel's own: no model, no instruction, one attempt, and a project changes none of that.
func TestShipIsReels(t *testing.T) {
	p := build(t, &process.File{
		Schema: ptr(1), MaxAttempts: ptr(5),
		Executor: &process.ExecutorFile{Runtime: "codex", Provider: "subscription", Model: "x"},
	}, nil)
	ship, at := p.Routes[process.T1].Stage("ship")
	if at != 4 || ship.Executor != (executors.Executor{Runtime: executors.Reel}) || ship.MaxAttempts != 1 ||
		!ship.ActsOutside || ship.Output != artifacts.PullRequest || ship.InstructionVersion != "" {
		t.Fatalf("ship %+v at %d", ship, at)
	}
	// A route of the project may do without it.
	without := build(t, &process.File{Schema: ptr(1), Routes: map[string][]string{"T1": {"analyze", "implement", "verify", "consolidate"}}}, nil)
	if _, at := without.Routes[process.T1].Stage("ship"); at >= 0 {
		t.Error("ship is in a route that left it out")
	}

	reel := &process.ExecutorFile{Runtime: "reel"}
	stage := func(name string, s process.StageFile) *process.File {
		return &process.File{Schema: ptr(1), Stages: map[string]process.StageFile{name: s}}
	}
	for name, c := range map[string]struct {
		file         *process.File
		instructions map[string]string
		names        []string
	}{
		"another executor":  {file: stage("ship", process.StageFile{Executor: &process.ExecutorFile{Runtime: "claude-code", Provider: "subscription", Model: "x"}}), names: []string{".reel/process.yaml", "stages.ship.executor"}},
		"its own executor":  {file: stage("ship", process.StageFile{Executor: reel}), names: []string{"stages.ship.executor"}},
		"a second attempt":  {file: stage("ship", process.StageFile{MaxAttempts: ptr(2)}), names: []string{"stages.ship.max_attempts"}},
		"kept inside":       {file: stage("ship", process.StageFile{ActsOutside: ptr(false)}), names: []string{"stages.ship.acts_outside"}},
		"another output":    {file: stage("ship", process.StageFile{Output: ptr("change")}), names: []string{"stages.ship.output"}},
		"an instruction":    {instructions: map[string]string{"ship.md": "x\n"}, names: []string{".reel/instructions/ship.md"}},
		"its sections":      {instructions: map[string]string{"ship.sections.md": "## Method\n"}, names: []string{".reel/instructions/ship.sections.md"}},
		"Reel for an agent": {file: stage("verify", process.StageFile{Executor: reel}), names: []string{".reel/process.yaml", "stages.verify.executor", "ship"}},
		"Reel for all":      {file: &process.File{Schema: ptr(1), Executor: reel}, names: []string{".reel/process.yaml", "executor", "reel"}},
		"Reel with a model": {file: stage("verify", process.StageFile{Executor: &process.ExecutorFile{Runtime: "reel", Model: "x"}}), names: []string{"stages.verify.executor"}},
		"no verification":   {file: stage("ship", process.StageFile{Inputs: []string{"brief", "change", "knowledge"}}), names: []string{".reel/process.yaml", "ship", "verification"}},
		"no knowledge":      {file: stage("ship", process.StageFile{Inputs: []string{"brief"}}), names: []string{"ship", "read"}},
		"unverified":        {file: &process.File{Schema: ptr(1), Routes: map[string][]string{"T1": {"analyze", "implement", "verify", "polish", "consolidate", "ship"}}, Stages: map[string]process.StageFile{"polish": {Inputs: []string{"brief", "change"}, Output: ptr("change")}}}, instructions: map[string]string{"polish.md": "# Polish\n"}, names: []string{".reel/process.yaml", "routes.T1", "polish", "verif"}},
		"another writes it": {file: &process.File{Schema: ptr(1), Routes: map[string][]string{"T1": {"analyze", "implement", "verify", "announce", "consolidate"}}, Stages: map[string]process.StageFile{"announce": {Inputs: []string{"brief"}, Output: ptr("pull_request")}}}, instructions: map[string]string{"announce.md": "# Announce\n"}, names: []string{".reel/process.yaml", "routes.T1", "announce", "pull_request"}},
		"not last":          {file: &process.File{Schema: ptr(1), Routes: map[string][]string{"T1": {"analyze", "implement", "verify", "consolidate", "ship", "lint"}}, Stages: map[string]process.StageFile{"lint": {Inputs: []string{"brief"}, Output: ptr("change")}}}, instructions: map[string]string{"lint.md": "# Lint\n"}, names: []string{".reel/process.yaml", "routes.T1", "ship", "last"}},
	} {
		_, err := process.Build(base(), c.file, byName(c.instructions))
		if !errors.Is(err, process.ErrInvalid) {
			t.Errorf("%s: %v", name, err)
			continue
		}
		for _, want := range c.names {
			if !strings.Contains(err.Error(), want) {
				t.Errorf("%s: %q does not name %q", name, err, want)
			}
		}
	}
}

// Leaving an input out is for a route nothing writes it in, never for a wrong order.
func TestAWrongOrderOfStagesIsStillRefused(t *testing.T) {
	for name, stages := range map[string][]string{
		"a writer that stands later": {"implement", "analyze", "verify", "consolidate", "ship"},
		"an input nobody writes":     {"analyze", "implement", "verify", "consolidate", "audit"},
	} {
		f := &process.File{Schema: ptr(1), Routes: map[string][]string{"T1": stages},
			Stages: map[string]process.StageFile{"audit": {Inputs: []string{"brief", "pull_request"}, Output: ptr("verification")}}}
		_, err := process.Build(base(), f, byName(map[string]string{"audit.md": "# Audit\n"}))
		if !errors.Is(err, process.ErrInvalid) || !strings.Contains(err.Error(), "no earlier stage writes") {
			t.Errorf("%s: %v", name, err)
		}
	}
	// A route a project made without an analysis works from the brief, as T0 does.
	p := build(t, &process.File{Schema: ptr(1), Routes: map[string][]string{"T1": {"implement", "verify", "consolidate", "ship"}}}, nil)
	if s, _ := p.Routes[process.T1].Stage("implement"); len(s.Inputs) != 1 {
		t.Errorf("implement reads %v", s.Inputs)
	}
}

// A route of a project's own in the place of one of Reel's does not take away the writer the
// other routes may do without.
func TestAReplacedRouteLeavesTheOthersBuilding(t *testing.T) {
	p := build(t, &process.File{Schema: ptr(1), Routes: map[string][]string{"T2": {"analyze", "implement", "verify", "consolidate", "ship"}}}, nil)
	if s, _ := p.Routes[process.T1].Stage("implement"); len(s.Inputs) != 2 {
		t.Errorf("implement reads %v", s.Inputs)
	}
}

// A project that wrote its specification in a stage it named plan, before Reel had one, still builds.
func TestAProjectsOwnPlanStageStillBuilds(t *testing.T) {
	p := build(t, &process.File{Schema: ptr(1),
		Stages: map[string]process.StageFile{"plan": {Inputs: []string{"brief"}, Output: ptr("specification")}},
		Routes: map[string][]string{"T1": {"plan", "implement", "verify", "consolidate", "ship"}},
	}, nil)
	if s, _ := p.Routes[process.T1].Stage("implement"); len(s.Inputs) != 2 {
		t.Errorf("implement reads %v", s.Inputs)
	}
}

// Reel reads a repair on every route that changes something, with the inputs that route writes.
func TestEveryRouteHasItsReReview(t *testing.T) {
	p := build(t, nil, nil)
	brief, spec, plan, change := artifacts.Brief, artifacts.Specification, artifacts.Plan, artifacts.Change
	for _, c := range []struct {
		class  process.Class
		depth  process.Depth
		inputs []artifacts.Kind
		last   string
	}{
		{process.T0, process.Full, []artifacts.Kind{brief, change}, "implement"},
		{process.T0, process.Hotfix, []artifacts.Kind{brief, change}, "implement"},
		{process.T1, process.Full, []artifacts.Kind{brief, spec, change}, "implement"},
		{process.T1, process.Lean, []artifacts.Kind{brief, spec, change}, "implement"},
		{process.T1, process.Hotfix, []artifacts.Kind{brief, spec, change}, "implement"},
		{process.T2, process.Full, []artifacts.Kind{brief, spec, plan, change}, "review-standards"},
		{process.T2, process.Lean, []artifacts.Kind{brief, spec, change}, "review-standards"},
		{process.T2, process.Hotfix, []artifacts.Kind{brief, spec, change}, "implement"},
	} {
		r, _ := p.Route(c.class, c.depth)
		s := r.ReReview
		if !r.HasReReview() || s.Name != "re-review" || s.Output != artifacts.Review || !slices.Equal(s.Inputs, c.inputs) || s.MaxAttempts != 2 {
			t.Errorf("%s %s: %+v", c.class, c.depth, s)
		}
		if _, ok := p.Instructions[s.InstructionVersion]; !ok {
			t.Errorf("%s %s: no text", c.class, c.depth)
		}
		// The page places it after the last review, or else after the last change.
		got, at := r.Stage(process.ReReview)
		if at < 0 || got.Name != s.Name || r.Stages[at].Name != c.last {
			t.Errorf("%s %s: %d", c.class, c.depth, at)
		}
		for _, listed := range r.Stages {
			if listed.Name == process.ReReview {
				t.Errorf("%s %s lists it", c.class, c.depth)
			}
		}
	}
	// A route that changes nothing has no repair to read.
	reads := build(t, &process.File{Schema: ptr(1), Routes: map[string][]string{"T1": {"analyze"}}}, nil)
	if reads.Routes[process.T1].HasReReview() {
		t.Error("a route with no change reads a repair")
	}
	if _, at := reads.Routes[process.T1].Stage(process.ReReview); at >= 0 {
		t.Error("and finds the stage")
	}
}

// A repair is read before the route goes on, so its reader is given only what the first change was
// written after: another input would stop the run for good.
func TestAReReviewWaitsForNothingLater(t *testing.T) {
	inputs := func(kinds ...string) map[string]process.StageFile {
		return map[string]process.StageFile{"re-review": {Inputs: kinds}}
	}
	got := build(t, &process.File{Schema: ptr(1), Stages: inputs("brief", "change", "verification")}, nil).Routes[process.T2].ReReview.Inputs
	if !slices.Equal(got, []artifacts.Kind{artifacts.Brief, artifacts.Change}) {
		t.Errorf("%v", got)
	}
	if _, err := process.Build(base(), &process.File{Schema: ptr(1), Stages: inputs("brief")}, nil); !errors.Is(err, process.ErrInvalid) {
		t.Errorf("a reader of a repair without the change: %v", err)
	}
	// The plan of a route that plans after its first change is not there for it either.
	late := &process.File{Schema: ptr(1), Stages: map[string]process.StageFile{"implement": {Inputs: []string{"brief", "specification"}}},
		Routes: map[string][]string{"T1": {"analyze", "implement", "plan", "verify"}}}
	if got := build(t, late, nil).Routes[process.T1].ReReview.Inputs; slices.Contains(got, artifacts.Plan) {
		t.Errorf("%v", got)
	}
}

func TestAProjectDoesNotListReReview(t *testing.T) {
	f := &process.File{Schema: ptr(1), Routes: map[string][]string{"T1": {"analyze", "implement", "re-review", "verify"}}}
	_, err := process.Build(base(), f, nil)
	if !errors.Is(err, process.ErrInvalid) || !strings.Contains(err.Error(), "Reel adds") {
		t.Error(err)
	}
}

// What a run would follow is in the version, the reader of a repair too.
func TestTheVersionCountsTheReReview(t *testing.T) {
	plain := build(t, nil, nil).Routes[process.T1].Version
	for name, change := range map[string]process.StageFile{
		"attempts": {MaxAttempts: ptr(3)},
		"inputs":   {Inputs: []string{"brief", "change"}},
	} {
		f := &process.File{Schema: ptr(1), Stages: map[string]process.StageFile{"re-review": change}}
		if got := build(t, f, nil).Routes[process.T1].Version; got == plain {
			t.Errorf("%s: %s", name, got)
		}
	}
	if got := build(t, nil, map[string]string{"re-review.md": "# Mine\n"}).Routes[process.T1].Version; got == plain {
		t.Errorf("another text: %s", got)
	}
}

func TestAReReviewNoRunCouldFollowIsRefused(t *testing.T) {
	route := func() process.Route { return build(t, nil, nil).Routes[process.T1] }
	for name, break_ := range map[string]func(*process.Route){
		"no attempt":        func(r *process.Route) { r.ReReview.MaxAttempts = 0 },
		"another output":    func(r *process.Route) { r.ReReview.Output = artifacts.Change },
		"Reel's runtime":    func(r *process.Route) { r.ReReview.Executor.Runtime = executors.Reel },
		"an input unmade":   func(r *process.Route) { r.ReReview.Inputs = append(r.ReReview.Inputs, artifacts.Plan) },
		"no change":         func(r *process.Route) { r.ReReview.Inputs = []artifacts.Kind{artifacts.Brief} },
		"what comes later":  func(r *process.Route) { r.ReReview.Inputs = append(r.ReReview.Inputs, artifacts.Verification) },
		"another name":      func(r *process.Route) { r.ReReview.Name = "again" },
		"findings by stage": func(r *process.Route) { r.Stages[0].Output = artifacts.Findings },
	} {
		r := route()
		break_(&r)
		if r.Validate() == nil {
			t.Errorf("%s: Validate accepted it", name)
		}
	}
	if err := route().Validate(); err != nil {
		t.Error(err)
	}
	f := &process.File{Schema: ptr(1), Stages: map[string]process.StageFile{"re-review": {Output: ptr("change")}}}
	if _, err := process.Build(base(), f, nil); !errors.Is(err, process.ErrInvalid) {
		t.Error(err)
	}
}

// Reel runs the project's checks before the agent of exactly the stages that write a verification.
func TestTheStagesThatVerifyHaveChecks(t *testing.T) {
	t.Parallel()
	p := build(t, nil, nil)
	found := 0
	for class, route := range p.Routes {
		for _, s := range route.Stages {
			if s.Checks != (s.Output == artifacts.Verification) {
				t.Errorf("%s %s: checks %v", class, s.Name, s.Checks)
			}
			if s.Checks {
				found++
			}
		}
	}
	if found == 0 {
		t.Error("no route verifies")
	}
}

// Reel judges the knowledge of exactly the stages that write it, and the route's version says so.
func TestTheStagesThatWriteKnowledgeAreSettled(t *testing.T) {
	t.Parallel()
	found := 0
	for class, route := range build(t, nil, nil).Routes {
		for _, s := range route.Stages {
			if s.Settles != (s.Output == artifacts.Knowledge) {
				t.Errorf("%s %s: settles %v", class, s.Name, s.Settles)
			}
			if s.Settles {
				found++
			}
		}
	}
	if found == 0 {
		t.Error("no route writes knowledge")
	}
}
