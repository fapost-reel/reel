package git

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/external"
	"github.com/fapost-reel/reel/domain/process"
)

func TestDefaultsGiveTheRoutes(t *testing.T) {
	t.Parallel()
	r, commit := newRepo(t, nil)
	p := load(t, r.root, commit)
	route := p.Routes[process.T1]
	var got []string
	for _, s := range route.Stages {
		got = append(got, fmt.Sprintf("%s %v->%s x%d %v %v", s.Name, s.Inputs, s.Output, s.MaxAttempts, s.Executor, s.ActsOutside))
		if len(p.Instructions[s.InstructionVersion]) == 0 && s.Name != process.Ship {
			t.Errorf("%s has no instruction", s.Name)
		}
	}
	want := `analyze [brief]->specification x2 {claude-code subscription sonnet} false
implement [brief specification]->change x2 {claude-code subscription sonnet} false
verify [brief specification change]->verification x2 {claude-code subscription sonnet} false
consolidate [brief specification change verification]->knowledge x2 {claude-code subscription sonnet} false
ship [brief specification change verification knowledge]->pull_request x1 {reel  } true`
	if strings.Join(got, "\n") != want || len(p.Routes) != 5 {
		t.Errorf("%d routes:\n%s", len(p.Routes), strings.Join(got, "\n"))
	}
	if err := route.Validate(); err != nil {
		t.Error(err)
	}
	for _, c := range []struct {
		class process.Class
		depth process.Depth
		want  string
	}{
		{process.T0, process.Full, "implement verify consolidate ship"},
		{process.T2, process.Full, "analyze plan plan-check implement review-behaviour review-standards verify consolidate ship"},
		{process.T2, process.Lean, "analyze implement review-behaviour review-standards verify consolidate ship"},
		{process.T2, process.Hotfix, "analyze implement verify consolidate ship"},
		{process.T4, process.Full, "discover specify alternatives design plan-check implement review-behaviour review-standards verify consolidate ship"},
	} {
		r, ok := p.Route(c.class, c.depth)
		var names []string
		for _, s := range r.Stages {
			names = append(names, s.Name)
		}
		if !ok || strings.Join(names, " ") != c.want {
			t.Errorf("%s %s: %v", c.class, c.depth, names)
		}
	}
}

func TestAProjectOverridesOnlyWhatItNames(t *testing.T) {
	t.Parallel()
	r, commit := newRepo(t, nil)
	plain := load(t, r.root, commit).Routes[process.T1]
	r.write(".reel/process.yaml", `schema: 1
stages:
  implement:
    # sonnet lost its way in migrations
    executor: {runtime: claude-code, provider: subscription, model: opus}
`)
	p := load(t, r.root, r.commit())
	route := p.Routes[process.T1]
	opus := executors.Executor{Runtime: "claude-code", Provider: "subscription", Model: "opus"}
	if len(route.Stages) != 5 || route.Version == plain.Version {
		t.Fatalf("%+v", route)
	}
	for i, s := range route.Stages {
		want := plain.Stages[i]
		if s.Name == "implement" {
			want.Executor = opus
		}
		if fmt.Sprintf("%+v", s) != fmt.Sprintf("%+v", want) {
			t.Errorf("%+v\nwant %+v", s, want)
		}
	}
}

func TestAProjectsInstructionsReachItsRoute(t *testing.T) {
	t.Parallel()
	r, commit := newRepo(t, map[string]string{
		".reel/instructions/analyze.md":         "# Ours\n",
		".reel/instructions/verify.sections.md": "## Project checks\n\nmake check\n",
		".reel/README.md":                       "ignored\n",
	})
	p := load(t, r.root, commit)
	for stage, want := range map[string]string{"analyze": "\n# Ours\n", "verify": "## Project checks\n\nmake check\n"} {
		s, _ := p.Routes[process.T1].Stage(stage)
		if !strings.Contains(string(p.Instructions[s.InstructionVersion]), want) {
			t.Errorf("%s: %s", stage, p.Instructions[s.InstructionVersion])
		}
	}
}

func TestABrokenProcessFileIsRefused(t *testing.T) {
	t.Parallel()
	bomb := "a0: &a0 [x, x, x, x, x, x, x, x, x]\n"
	for i := 1; i < 9; i++ {
		bomb += fmt.Sprintf("a%d: &a%d [%s*a%d]\n", i, i, strings.Repeat(fmt.Sprintf("*a%d, ", i-1), 8), i-1)
	}
	const file = ".reel/process.yaml"
	for name, c := range map[string]struct {
		path, content string
		names         []string
	}{
		"a misspelled field":         {file, "schema: 1\nautopilot:\n  paralel: 3\n", []string{"paralel"}},
		"a misspelled stage field":   {file, "schema: 1\nstages:\n  verify:\n    max_attemps: 3\n", []string{"max_attemps"}},
		"a repeated field":           {file, "schema: 1\nmax_attempts: 2\nmax_attempts: 3\n", []string{"max_attempts"}},
		"an empty file":              {file, "", nil},
		"only a comment":             {file, "# schema: 1\n", nil},
		"a second document":          {file, "schema: 1\n---\nschema: 1\nmax_attempts: 9\n", []string{"document"}},
		"not a mapping":              {file, "- schema\n", nil},
		"not YAML":                   {file, "schema: [1\n", nil},
		"a wrong type":               {file, "schema: 1\nmax_attempts: many\n", nil},
		"a null document":            {file, "~\n", []string{"null"}},
		"stages with nothing":        {file, "schema: 1\nstages:\n", []string{"stages", "null"}},
		"a null stage":               {file, "schema: 1\nstages:\n  analyze:\n", []string{"stages.analyze", "null"}},
		"a null executor":            {file, "schema: 1\nexecutor: null\n", []string{"executor", "null"}},
		"a null in a list":           {file, "schema: 1\nroutes:\n  T1: [analyze, ~]\n", []string{"routes.T1.1", "null"}},
		"an alias bomb":              {file, bomb, []string{"alias"}},
		"an alias of itself":         {file, "schema: 1\nstages: &s\n  verify: *s\n", []string{"anchor"}},
		"process.yml":                {".reel/process.yml", "schema: 1\n", []string{"process.yml", "process.yaml"}},
		"process.json":               {".reel/process.json", "{}\n", []string{"process.json", "process.yaml"}},
		"another letter case":        {".reel/Process.yaml", "schema: 1\n", []string{"Process.yaml", "process.yaml"}},
		"a folder as the file":       {".reel/process.yaml/x", "schema: 1\n", []string{"process.yaml"}},
		"a file as the folder":       {".reel", "schema: 1\n", []string{".reel"}},
		"a file as instructions":     {".reel/instructions", "x\n", []string{".reel/instructions"}},
		"another instruction":        {".reel/instructions/notes.txt", "x\n", []string{"notes.txt"}},
		"instructions, another case": {".reel/Instructions/verify.md", "x\n", []string{".reel/Instructions"}},
		"a misspelled folder":        {".reel/instruction/verify.md", "x\n", []string{".reel/instruction/"}},
		"an instruction beside":      {".reel/verify.md", "x\n", []string{".reel/verify.md"}},
		"the folder, another case":   {".Reel/process.yaml", "schema: 1\n", []string{".Reel", ".reel"}},
		"an instruction of no stage": {".reel/instructions/review.md", "x\n", []string{"review.md"}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r, commit := newRepo(t, map[string]string{c.path: c.content})
			_, err := Source{}.Process(context.Background(), r.root, commit)
			if !errors.Is(err, process.ErrInvalid) {
				t.Fatalf("%v", err)
			}
			if !strings.Contains(err.Error(), ".reel") {
				t.Errorf("%q does not name the file", err)
			}
			for _, want := range c.names {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("%q does not name %q", err, want)
				}
			}
		})
	}
}

func TestACommentDoesNotChangeTheRouteVersion(t *testing.T) {
	t.Parallel()
	r, commit := newRepo(t, nil)
	plain := load(t, r.root, commit).Routes[process.T1].Version
	for _, content := range []string{
		"# why\nschema: 1\n",
		"schema: 1\nmax_attempts: 2 # the same\nstages: {}\n",
		"routes:\n  T1: [analyze, implement, verify, consolidate, ship]\nstages:\n  verify:\n    output: verification\nschema: 1\n",
	} {
		r.write(".reel/process.yaml", content)
		if got := load(t, r.root, r.commit()).Routes[process.T1].Version; got != plain {
			t.Errorf("%q: %s, not %s", content, got, plain)
		}
	}
}

// The stages after ship reach a run from the commit, and a mistake in one is named with its field.
func TestExternalStagesAreReadFromTheCommit(t *testing.T) {
	t.Parallel()
	const file = `schema: 1
stages:
  team-review:
    signal: person
  qa:
    signal: %s
routes:
  T1: [analyze, implement, verify, consolidate, ship, team-review, qa]
`
	r, commit := newRepo(t, map[string]string{".reel/process.yaml": fmt.Sprintf(file, "person")})
	want := []external.Stage{{Name: "team-review", Signal: external.Person}, {Name: "qa", Signal: external.Person}}
	if got := load(t, r.root, commit).Routes[process.T1].External; !slices.Equal(got, want) {
		t.Errorf("%+v", got)
	}
	r.write(".reel/process.yaml", fmt.Sprintf(file, "forge"))
	_, err := Source{}.Process(context.Background(), r.root, r.commit())
	if !errors.Is(err, process.ErrInvalid) || !strings.Contains(err.Error(), ".reel/process.yaml: stages.qa.signal") {
		t.Errorf("%v", err)
	}
}
