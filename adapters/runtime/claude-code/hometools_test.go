package claudecode

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/workspace"
)

// homeTools gives the folder of the one tool it knows and counts the questions.
type homeTools struct {
	tool   workspace.HomeTool
	folder workspace.HomeFolder
	asked  int
}

func (h *homeTools) Versions(string) ([]string, error) { return []string{h.tool.Version}, nil }

func (h *homeTools) Open(tool workspace.HomeTool) (workspace.HomeFolder, error) {
	h.asked++
	if tool != h.tool {
		return workspace.HomeFolder{}, workspace.ErrNoHomeTool
	}
	return h.folder, nil
}

var (
	chosenNode = workspace.HomeTool{Manager: "nvm", Version: "v20.1.0"}
	goneNode   = workspace.HomeTool{Manager: "nvm", Version: "v18.0.0"}
)

func nodeFolder() *homeTools {
	return &homeTools{tool: chosenNode, folder: workspace.HomeFolder{Bin: "/h/v20/bin", Read: []string{"/h/v20/bin", "/h/v20/lib"}}}
}

// A project whose person chose nothing gives its nodes what they had: no place, no folder of programs,
// and the home folder is not even looked at. The files of its repository that name a version change nothing.
func TestWithoutAChoiceANodeGetsNothingNew(t *testing.T) {
	t.Parallel()
	run := func(tools workspace.HomeShelf) *fakeSandbox {
		f := newRun(t, recording(t, "success"), artifacts.Specification)
		f.runtime.HomeTools = tools
		for name, text := range map[string]string{
			".nvmrc": "v20.1.0\n", ".python-version": "3.12.1\n", ".node-version": "v20.1.0\n",
			".ai/config.yaml": "home_tools: nvm/v20.1.0\n", ".reel/process.yaml": "home_tools: nvm/v20.1.0\n",
		} {
			write(t, filepath.Join(f.request.Tree, name), text)
		}
		result(t, f.start(t))
		return f.sandbox
	}
	home := nodeFolder()
	with, without := run(home), run(nil)
	if home.asked != 0 {
		t.Errorf("the home folder was asked %d times", home.asked)
	}
	for _, box := range []*fakeSandbox{with, without} {
		for _, l := range box.limits {
			if l.Tools != nil {
				t.Errorf("tools %q", l.Tools)
			}
		}
		if path := variable(box.command.Env, "PATH"); !strings.HasSuffix(path, ":/opt/homebrew/bin:/opt/homebrew/sbin:/usr/bin:/bin:/usr/sbin:/sbin") || strings.Contains(path, "/h/") {
			t.Errorf("PATH %q", path)
		}
	}
	if string(loginText("/p/claude")) != "export PATH='/p:/opt/homebrew/bin:/opt/homebrew/sbin:/usr/bin:/bin:/usr/sbin:/sbin':\"$PATH\"\n" {
		t.Errorf("%s", loginText("/p/claude"))
	}
}

func variable(env []string, name string) string {
	for _, pair := range env {
		if value, ok := strings.CutPrefix(pair, name+"="); ok {
			return value
		}
	}
	return ""
}

// The agent and the checks read the chosen version alone and find it before any other.
func TestTheChosenToolReachesTheAgentAndTheChecks(t *testing.T) {
	t.Parallel()
	f := repeats(t, nil)
	f.runtime.HomeTools, f.request.Tools = nodeFolder(), []workspace.HomeTool{chosenNode}
	login := ""
	check := f.sandbox.check
	f.sandbox.check = func(line, tree, state string) checked {
		text, _ := os.ReadFile(filepath.Join(state, loginFile))
		login = string(text)
		return check(line, tree, state)
	}
	f.green("the first")
	want := []string{"/h/v20/bin", "/h/v20/lib"}
	if len(f.sandbox.checkLimits) == 0 {
		t.Fatal("no check ran")
	}
	agents := slices.DeleteFunc(slices.Clone(f.sandbox.limits), func(l workspace.Limits) bool { return l.Hosts == nil })
	if len(agents) == 0 {
		t.Fatal("no agent ran")
	}
	for _, l := range append(slices.Clone(f.sandbox.checkLimits), agents...) {
		if !slices.Equal(l.Tools, want) || slices.ContainsFunc(l.Read, func(p string) bool { return strings.HasPrefix(p, "/h/") }) {
			t.Errorf("tools %q, read %q", l.Tools, l.Read)
		}
	}
	for name, path := range map[string]string{"the checks": variable(f.sandbox.checkEnv, "PATH"), "the agent": variable(f.sandbox.command.Env, "PATH"), "the login shell": strings.TrimPrefix(login, "export PATH='")} {
		if !strings.HasPrefix(path, "/h/v20/bin:") {
			t.Errorf("%s: PATH %q", name, path)
		}
	}
}

// Reel's own git needs no tool and is given none: a version removed while the agent works must not cost
// the work that is there.
func TestGitOfAnAttemptGetsNoTool(t *testing.T) {
	t.Parallel()
	f := newRun(t, recording(t, "success"), artifacts.Change)
	f.runtime.HomeTools, f.request.Tools = nodeFolder(), []workspace.HomeTool{chosenNode}
	result(t, f.start(t))
	agents, gits := 0, 0
	for _, l := range f.sandbox.limits {
		if l.Hosts != nil {
			agents++
			continue
		}
		gits++
		if l.Tools != nil {
			t.Errorf("git is given %q", l.Tools)
		}
	}
	if agents == 0 || gits == 0 {
		t.Errorf("%d starts of the agent, %d of git", agents, gits)
	}
}

// What is installed into the version changes what the checks run, and no key sees it.
func TestNothingIsCarriedWhileAToolIsChosen(t *testing.T) {
	t.Parallel()
	f := repeats(t, nil)
	f.green("without a tool")
	f.runtime.HomeTools, f.request.Tools = nodeFolder(), []workspace.HomeTool{chosenNode}
	f.green("with one")
	f.green("with one again")
	if left := f.records(); len(left) != 0 {
		t.Errorf("records %q", left)
	}
	f.request.Tools = nil
	f.green("without it again")
	f.carries("unchanged", "nothing changed since")
}

// A version that is gone starts nothing, neither a stage nor a conversation nor a script of a gate.
func TestAToolThatIsGoneStartsNothing(t *testing.T) {
	t.Parallel()
	for name, home := range map[string]workspace.HomeShelf{"gone": nodeFolder(), "a Reel that knows no home folder": nil} {
		f := newRun(t, recording(t, "success"), artifacts.Specification)
		f.runtime.HomeTools, f.request.Tools = home, []workspace.HomeTool{goneNode}
		var refusal *Error
		if err := f.runtime.Validate(context.Background(), f.request); !errors.As(err, &refusal) || refusal.Failure.Kind != executors.Configuration || !strings.Contains(refusal.Failure.Message, "v18.0.0") {
			t.Errorf("%s: %v", name, err)
		}
		if execution, err := f.runtime.Start(context.Background(), f.request); err == nil {
			result(t, execution)
			t.Errorf("%s: a stage started", name)
		}
		if f.sandbox.proc != nil {
			t.Errorf("%s: the CLI was started", name)
		}
	}
	k := newTalking(t)
	k.runtime.HomeTools, k.talk.Tools = nodeFolder(), []workspace.HomeTool{goneNode}
	if _, err := k.runtime.Talk(context.Background(), k.talk); err == nil || !strings.Contains(err.Error(), "v18.0.0") {
		t.Errorf("a conversation: %v", err)
	}
}

// A conversation has the rights of a stage.
func TestAConversationGetsTheChosenTool(t *testing.T) {
	t.Parallel()
	k := newTalking(t)
	k.runtime.HomeTools, k.talk.Tools = nodeFolder(), []workspace.HomeTool{chosenNode}
	defer k.start().Close(context.Background())
	if l := k.box.limits[len(k.box.limits)-1]; !slices.Equal(l.Tools, []string{"/h/v20/bin", "/h/v20/lib"}) {
		t.Errorf("tools %q", l.Tools)
	}
	if path := variable(k.box.command.Env, "PATH"); !strings.HasPrefix(path, "/h/v20/bin:") {
		t.Errorf("PATH %q", path)
	}
}

// A recovery runs git alone: it opens no tool, and one that is gone does not keep it from its work.
func TestARecoveryOpensNoTool(t *testing.T) {
	t.Parallel()
	f := newRun(t, nil, artifacts.Specification)
	home := nodeFolder()
	f.runtime.HomeTools, f.request.Tools = home, []workspace.HomeTool{goneNode}
	if hash, err := f.runtime.TreeHash(context.Background(), f.request); err != nil || hash == "" {
		t.Errorf("%q %v", hash, err)
	}
	if home.asked != 0 || slices.ContainsFunc(f.sandbox.limits, func(l workspace.Limits) bool { return l.Tools != nil }) {
		t.Errorf("asked %d, %+v", home.asked, f.sandbox.limits)
	}
}

// What a runtime is told of tools is names, so that no caller hands it a path.
func TestARequestNamesToolsAndNoPlaces(t *testing.T) {
	t.Parallel()
	for _, told := range []any{executors.Request{}, executors.Talk{}} {
		field, ok := reflect.TypeOf(told).FieldByName("Tools")
		if !ok || field.Type != reflect.TypeOf([]workspace.HomeTool{}) {
			t.Errorf("%T: %v", told, field.Type)
		}
	}
}
