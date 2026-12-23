package process_test

import (
	"errors"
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
			"analyze":          stage("specification", "brief"),
			"plan":             stage("plan", "brief", "specification"),
			"plan-check":       stage("plan_check", "brief", "specification", "plan"),
			"implement":        stage("change", "brief", "specification", "plan"),
			"review-behaviour": stage("review", "brief", "specification", "plan", "change"),
			"review-standards": stage("review", "brief", "specification", "plan", "change"),
			"verify":           stage("verification", "brief", "specification", "plan", "change"),
			"consolidate":      stage("knowledge", "brief", "specification", "plan", "change", "verification"),
			"ship": {
				Inputs: []string{"brief", "specification", "change", "verification", "knowledge"}, Output: ptr("pull_request"),
				Executor: &process.ExecutorFile{Runtime: "reel"}, MaxAttempts: ptr(1), ActsOutside: ptr(true),
			},
		},
		Routes: map[string][]string{
			"T0": {"implement", "verify", "consolidate", "ship"},
			"T1": {"analyze", "implement", "verify", "consolidate", "ship"},
			"T2": {"analyze", "plan", "plan-check", "implement", "review-behaviour", "review-standards", "verify", "consolidate", "ship"},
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
