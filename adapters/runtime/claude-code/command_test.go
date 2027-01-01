package claudecode

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	projectgit "github.com/fapost-reel/reel/adapters/project/git"
	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/process"
	"github.com/fapost-reel/reel/domain/workspace"
)

// The recording proves what reaches the model only while it was made with the adapter's flags.
func TestCommandIsTheRecordedOne(t *testing.T) {
	t.Parallel()
	data, err := os.ReadFile("testdata/adapter.meta.json")
	if err != nil {
		t.Fatal(err)
	}
	var meta struct {
		Command []string        `json:"command"`
		Hooks   map[string]bool `json:"hook_fired"`
		Request struct {
			Canaries map[string]bool `json:"canaries"`
		} `json:"request"`
	}
	if err := json.Unmarshal(data, &meta); err != nil {
		t.Fatal(err)
	}
	// The prompt is no argument: the recorded run got it on stdin, as the adapter gives it.
	recorded := meta.Command[slices.Index(meta.Command, "claude")+1:]
	ours := arguments("haiku", "/tmp/other")
	// The recording had no sandbox around it, so its CLI may only accept edits.
	ours[slices.Index(ours, "--permission-mode")+1] = "acceptEdits"
	if !slices.Equal(recorded, ours) {
		t.Errorf("recorded %q\nthe adapter runs %q", recorded, ours)
	}
	if len(meta.Request.Canaries) != 4 || len(meta.Hooks) != 2 {
		t.Fatalf("canaries %v, hooks %v", meta.Request.Canaries, meta.Hooks)
	}
	for channel, reached := range meta.Request.Canaries {
		if reached {
			t.Errorf("%s reached the model", channel)
		}
	}
	for level, fired := range meta.Hooks {
		if fired {
			t.Errorf("the %s hook fired", level)
		}
	}
}

func TestWhatANodeGets(t *testing.T) {
	t.Parallel()
	f := newRun(t, recording(t, "success"), artifacts.Specification)
	tools := t.TempDir()
	f.runtime.Read = []string{tools}
	execution := f.start(t)
	result(t, execution)

	before, node := f.sandbox.limits[0], f.sandbox.limits[len(f.sandbox.limits)-1]
	for _, limits := range f.sandbox.limits {
		if limits.Own != nil {
			node = limits
		}
	}
	state := filepath.Join(f.runtime.Data, "state", "attempt-1")
	// The CLI alone reaches the provider, and no command that is not it has a network.
	if node.Hosts != nil || !slices.Equal(node.Own, []string{"api.anthropic.com"}) {
		t.Errorf("the node reaches %v, and only itself %v", node.Hosts, node.Own)
	}
	networked := 0
	for _, limits := range f.sandbox.limits {
		if len(limits.Hosts)+len(limits.Own) > 0 {
			networked++
		}
	}
	if networked != 1 {
		t.Errorf("%d commands have a network, want the CLI alone", networked)
	}
	if before.Hosts != nil || before.Own != nil {
		t.Errorf("git reaches %v %v", before.Hosts, before.Own)
	}
	if node.Attempt != "attempt-1" || node.Tree != f.request.Tree || node.State != state {
		t.Errorf("limits %+v", node)
	}
	if want := []string{filepath.Dir(f.runtime.Program), tools}; !slices.Equal(node.Read, want) {
		t.Errorf("readable %v, want %v", node.Read, want)
	}
	if !slices.Equal(node.Hidden, []string{".ai/config.local.yaml"}) || !slices.Equal(node.Frozen, []string{".ai/workspace", ".reel", ".claude/settings.local.json"}) {
		t.Errorf("hidden %v, frozen %v", node.Hidden, node.Frozen)
	}
	if !slices.Equal(node.Sealed, []string{"settings.local.json", "lefthook-local.", ".lefthook-local.",
		"mise.local.toml", ".mise.local.toml", ".envrc.local", ".envrc.private"}) {
		t.Errorf("sealed %v", node.Sealed)
	}
	names := map[string]bool{}
	for _, pair := range f.sandbox.runEnv {
		name, _, _ := strings.Cut(pair, "=")
		if names[name] {
			t.Errorf("git gets %s twice", name)
		}
		names[name] = true
	}
	// What the agent wrote into its own is not what says which git Reel runs.
	if !slices.Contains(f.sandbox.runEnv, "xcrun_db="+filepath.Join(state, "git", "xcrun_db")) {
		t.Errorf("Reel's git has %v", f.sandbox.runEnv)
	}
	env := map[string]string{}
	for _, pair := range f.sandbox.command.Env {
		name, value, _ := strings.Cut(pair, "=")
		if _, twice := env[name]; twice {
			t.Errorf("%s is set twice", name)
		}
		env[name] = value
	}
	for _, name := range []string{"TMPDIR", "CLAUDE_CODE_TMPDIR", "TMPPREFIX", "XDG_CONFIG_HOME", "GOCACHE", "ZDOTDIR", "xcrun_db"} {
		if !strings.HasPrefix(env[name], state+string(filepath.Separator)) {
			t.Errorf("%s = %q", name, env[name])
		}
	}
	if len(env) != 21 || env["CLAUDE_CODE_DISABLE_MODEL_ACCESS_FALLBACK"] != "1" || env["CLAUDE_CODE_OAUTH_TOKEN_FILE_DESCRIPTOR"] != "3" || env["GIT_CONFIG_GLOBAL"] != os.DevNull || env["TERM"] != "dumb" {
		t.Errorf("the environment %v", env)
	}
	if len(f.sandbox.inputs) != 1 {
		t.Errorf("inputs %v", f.sandbox.inputs)
	}
	if _, err := os.Stat(state); !os.IsNotExist(err) {
		t.Errorf("the state directory stayed: %v", err)
	}
}

// The stage's instruction and the project's knowledge reach the agent as they are; between them
// Reel says only what they cannot know.
func TestPrompt(t *testing.T) {
	t.Parallel()
	knowledge := []byte("## Rules\n\n  100% as %s written {x}\n")
	for name, output := range map[string]artifacts.Kind{"a specification": artifacts.Specification, "a change": artifacts.Change} {
		f := newRun(t, recording(t, "success"), output)
		f.request.Stage, f.request.Knowledge = "implement", knowledge
		f.request.Inputs = append(f.request.Inputs, executors.Input{Kind: artifacts.Specification, Content: []byte("# Spec\n")})
		result(t, f.start(t))
		state := filepath.Join(f.runtime.Data, "state", "attempt-1")
		request := "\n## This request\n\nStage: implement\n\nInput artifacts:\n" +
			"- brief: " + filepath.Join(state, "in", "1-brief.md") + "\n" +
			"- specification: " + filepath.Join(state, "in", "2-specification.md") + "\n\n" +
			"Result file: " + filepath.Join(state, "out", string(output)+".md") + "\n" +
			"Questions file: " + filepath.Join(state, "out", "questions.json") + "\n"
		if output == artifacts.Change {
			request += "Reel adds the patch to the result file: describe the change there and include no diff.\n"
		}
		want := string(instruction) + request + "\n<project-knowledge>\n" + string(knowledge) + "</project-knowledge>\n"
		if got := string(f.sandbox.prompt); got != want {
			t.Errorf("%s: the prompt is\n%q\nwant\n%q", name, got, want)
		}
	}
	// The languages the person chose stand after the instruction, whose digest they do not change.
	f := newRun(t, recording(t, "success"), artifacts.Specification)
	f.request.Language = []byte("\n## Languages\n\nSpeak Russian.\n")
	result(t, f.start(t))
	if !strings.HasPrefix(string(f.sandbox.prompt), string(instruction)+"\n## Languages\n\nSpeak Russian.\n\n## This request\n") {
		t.Errorf("the prompt is %q", f.sandbox.prompt)
	}
	// With nothing known there is no empty block.
	f = newRun(t, recording(t, "success"), artifacts.Specification)
	result(t, f.start(t))
	if strings.Contains(string(f.sandbox.prompt), "project-knowledge") {
		t.Errorf("an empty block:\n%s", f.sandbox.prompt)
	}
}

func TestNothingStartsUnchecked(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		change func(*fixtureRun)
		kind   executors.ErrorKind
	}{
		"no program":          {func(f *fixtureRun) { f.runtime.Program = filepath.Join(f.runtime.Data, "none") }, executors.Configuration},
		"a blind sandbox":     {func(f *fixtureRun) { f.sandbox.checkErr = errors.New("blind") }, executors.Configuration},
		"no instruction":      {func(f *fixtureRun) { f.request.Instruction, f.request.InstructionVersion = nil, artifacts.Digest(nil) }, executors.Configuration},
		"another instruction": {func(f *fixtureRun) { f.request.Instruction = []byte("# Other\n") }, executors.Configuration},
		"a relative place":    {func(f *fixtureRun) { f.runtime.Read = []string{"tools"} }, executors.Configuration},
		"no sandbox":          {func(f *fixtureRun) { f.runtime.Sandbox = nil }, executors.Configuration},
		"a path as an id":     {func(f *fixtureRun) { f.request.Attempt = "../x" }, executors.Configuration},
		"another runtime":     {func(f *fixtureRun) { f.request.Executor.Runtime = "codex" }, executors.Configuration},
		"another provider":    {func(f *fixtureRun) { f.request.Executor.Provider = "openrouter" }, executors.Configuration},
		"a flag as model":     {func(f *fixtureRun) { f.request.Executor.Model = "--bare" }, executors.Configuration},
		"questions asked":     {func(f *fixtureRun) { f.request.Output = artifacts.Questions }, executors.Configuration},
		"a path as a kind":    {func(f *fixtureRun) { f.request.Inputs[0].Kind = "../x" }, executors.Configuration},
		"a relative tree":     {func(f *fixtureRun) { f.request.Tree = "tree" }, executors.Configuration},
		"a short commit":      {func(f *fixtureRun) { f.request.BaseCommit = "abc" }, executors.Configuration},
		"an unknown commit":   {func(f *fixtureRun) { f.request.BaseCommit = strings.Repeat("1", 40) }, executors.Configuration},
		"no git":              {func(f *fixtureRun) { f.sandbox.runErr = errors.New("refused") }, executors.Configuration},
		"a used id": {func(f *fixtureRun) {
			write(t, filepath.Join(f.runtime.Data, "state", "attempt-1", "out", "specification.md"), "old")
		}, executors.Configuration},
	} {
		f := newRun(t, recording(t, "success"), artifacts.Specification)
		c.change(f)
		execution, err := f.runtime.Start(context.Background(), f.request)
		var refusal *Error
		if execution != nil || !errors.As(err, &refusal) || refusal.Failure.Kind != c.kind {
			t.Errorf("%s: %v, want %s", name, err, c.kind)
		}
		if f.sandbox.proc != nil {
			t.Errorf("%s: the CLI was started", name)
		}
	}
}

func TestWhatTheCLIOpens(t *testing.T) {
	t.Parallel()
	r := &Runtime{}
	for program, own := range map[string]string{
		"/x/share/claude/versions/1.2.3": "/x/share/claude",
		"/x/bin/claude":                  "/x/bin",
		// Neither the home nor the whole disk is opened for a program that lies in it.
		"/home/a/claude":         "/home/a/claude",
		"/home/a/versions/1.2.3": "/home/a/versions/1.2.3",
		"/claude":                "/claude",
	} {
		read := r.limits("a", program, "/home/a", "/t", "/s").Read
		if want := []string{own}; !slices.Equal(read, want) {
			t.Errorf("%s: %v, want %v", program, read, want)
		}
	}
}

// A folder is frozen only where no link is on the way to it, which the sandbox would refuse.
func TestTheFrozenPlacesOfThePerson(t *testing.T) {
	t.Parallel()
	const claude, husky = ".claude/settings.local.json", ".husky/_"
	for name, c := range map[string]struct {
		dirs  []string
		links map[string]string
		want  []string
		stay  []string
	}{
		"no folder":      {want: []string{claude}},
		"plain folders":  {dirs: []string{".claude", ".husky"}, want: []string{claude, husky}},
		"linked folders": {dirs: []string{"x"}, links: map[string]string{".claude": "x", ".husky": "x/"}, want: []string{"x/settings.local.json", "x/_"}, stay: []string{".claude", ".husky"}},
		"by a full path": {dirs: []string{"x"}, links: map[string]string{".claude": "<tree>/x"}, want: []string{"x/settings.local.json"}, stay: []string{".claude"}},
		"a chain":        {dirs: []string{"a", "a/x"}, links: map[string]string{".claude": "a/y", "a/y": "../a/x"}, want: []string{"a/x/settings.local.json"}, stay: []string{".claude", "a/y"}},
		"packages":       {dirs: []string{"web", "web/.husky", "node_modules", "node_modules/p", "node_modules/p/.husky"}, want: []string{claude, "web/.husky/_"}},
		"a broken link":  {links: map[string]string{".claude": "gone"}, want: []string{"gone/settings.local.json"}, stay: []string{".claude"}},
		"a circle":       {links: map[string]string{".claude": "b", "b": ".claude"}, stay: []string{".claude", "b"}},
		"out of it":      {links: map[string]string{".claude": "../elsewhere"}, stay: []string{".claude"}},
	} {
		tree := realDir(t)
		for _, dir := range c.dirs {
			if err := os.Mkdir(filepath.Join(tree, dir), 0o755); err != nil {
				t.Fatal(err)
			}
		}
		for link, to := range c.links {
			if err := os.Symlink(strings.ReplaceAll(to, "<tree>", tree), filepath.Join(tree, link)); err != nil {
				t.Fatal(err)
			}
		}
		got, links := frozen(tree)
		if want := append(slices.Clone(notForNodes), c.want...); !slices.Equal(got, want) || !slices.Equal(links, c.stay) {
			t.Errorf("%s: %v with the links %v, want %v with %v", name, got, links, want, c.stay)
		}
	}
}

// The stages that plan, check a plan and review write and read kinds of their own.
func TestThePlanAndTheReviewAreKindsOfTheRuntime(t *testing.T) {
	t.Parallel()
	for _, kind := range []artifacts.Kind{artifacts.Plan, artifacts.PlanCheck, artifacts.Review, artifacts.Discovery, artifacts.Design, artifacts.Alternatives} {
		f := newRun(t, recording(t, "success"), artifacts.Specification)
		f.request.Output = kind
		f.request.Inputs = append(f.request.Inputs, executors.Input{Kind: kind, Content: []byte("# x\n")})
		if err := f.runtime.Validate(context.Background(), f.request); err != nil {
			t.Errorf("%s: %v", kind, err)
		}
	}
}

// Every stage of a release is taken as the engine asks for it: with what the route names and with what
// the engine adds, the release itself first of all.
func TestTheStagesOfAReleaseAreTaken(t *testing.T) {
	t.Parallel()
	f := newRun(t, recording(t, "success"), artifacts.Specification)
	p, err := projectgit.Source{}.Process(t.Context(), f.request.Tree, f.request.BaseCommit)
	if err != nil {
		t.Fatal(err)
	}
	for _, route := range []process.Route{p.Release, p.ReleaseAgain} {
		if len(route.Stages) == 0 || route.ReReview.Name == "" {
			t.Fatalf("no route: %s", p.ReleaseWhy)
		}
		for _, s := range append(slices.Clone(route.Stages), route.ReReview) {
			// Reel's own stage asks no agent.
			if s.Executor.Runtime == executors.Reel {
				continue
			}
			req := f.request
			req.Stage, req.Executor, req.Output, req.Inputs = s.Name, s.Executor, s.Output, nil
			req.Instruction, req.InstructionVersion = p.Instructions[s.InstructionVersion], s.InstructionVersion
			for _, kind := range append(slices.Clone(s.Inputs), artifacts.Release, artifacts.Questions, artifacts.Answers, artifacts.Findings, artifacts.Review, artifacts.Refusal) {
				req.Inputs = append(req.Inputs, executors.Input{Kind: kind, Content: []byte("x\n")})
			}
			if err := f.runtime.Validate(t.Context(), req); err != nil {
				t.Errorf("%s: %v", s.Name, err)
			}
		}
	}
	// The instruction speaks of the input of the kind `release`.
	f.request.Inputs = append(f.request.Inputs, executors.Input{Kind: artifacts.Release, Content: []byte("{}")})
	result(t, f.start(t))
	if want := "- release: " + filepath.Join(f.runtime.Data, "state", "attempt-1", "in", "2-release.md") + "\n"; !strings.Contains(string(f.sandbox.prompt), want) {
		t.Errorf("no %q in %q", want, f.sandbox.prompt)
	}
}

// A stage is given the findings so far, and none writes them.
func TestTheFindingsAreAnInputAndNoOutput(t *testing.T) {
	t.Parallel()
	f := newRun(t, recording(t, "success"), artifacts.Specification)
	f.request.Inputs = append(f.request.Inputs, executors.Input{Kind: artifacts.Findings, Content: []byte("# Findings\n")})
	if err := f.runtime.Validate(context.Background(), f.request); err != nil {
		t.Error(err)
	}
	f.request.Output = artifacts.Findings
	if f.runtime.Validate(context.Background(), f.request) == nil {
		t.Error("a stage writes the findings")
	}
}

// A node writes a classification, and the stages after it are given one.
func TestAClassificationGoesInAndComesOut(t *testing.T) {
	t.Parallel()
	f := newRun(t, recording(t, "success"), artifacts.Classification)
	f.request.Inputs = append(f.request.Inputs, executors.Input{Kind: artifacts.Classification, Content: []byte("---\nclass: T1\nclass_reason: r\n---\n")})
	if err := f.runtime.Validate(context.Background(), f.request); err != nil {
		t.Fatal(err)
	}
	result(t, f.start(t))
	state := filepath.Join(f.runtime.Data, "state", "attempt-1")
	for _, want := range []string{filepath.Join(state, "in", "2-classification.md"), filepath.Join(state, "out", "classification.md")} {
		if !strings.Contains(string(f.sandbox.prompt), want) {
			t.Errorf("the prompt names no %s:\n%s", want, f.sandbox.prompt)
		}
	}
}

// An agent and its checks are started through the sandbox's limits, which have no way to start a
// script without them: that is a port of its own, given to the leader alone.
func TestTheSandboxOfARuntimeStartsNoScript(t *testing.T) {
	t.Parallel()
	if _, ok := reflect.TypeFor[workspace.Sandbox]().MethodByName("StartScript"); ok {
		t.Error("what starts an agent can start a script with the person's rights")
	}
}
