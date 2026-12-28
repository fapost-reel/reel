package claudecode

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/executors"
)

// hooked are the scripts of a gate as the leader hands them.
func hooked(gate string, paths ...string) *executors.Hooks {
	return &executors.Hooks{Gate: gate, Paths: paths, All: paths, Limit: time.Minute, Shown: "1m", Documents: map[string][]byte{"task.md": []byte("# Add it\n")}}
}

// changedTree writes the files into the tree of a request and returns the change it then holds.
func changedTree(t *testing.T, f *fixtureRun, files map[string]string) []byte {
	t.Helper()
	for name, content := range files {
		write(t, filepath.Join(f.request.Tree, name), content)
	}
	git(t, f.request.Tree, "add", "-A")
	content, err := artifacts.EncodeChange(artifacts.ChangeContent{
		Summary: "done", Base: f.request.BaseCommit, Tree: git(t, f.request.Tree, "write-tree"),
		Patch: git(t, f.request.Tree, "diff", "--cached", "--binary", "--full-index", f.request.BaseCommit) + "\n",
	})
	if err != nil {
		t.Fatal(err)
	}
	return content
}

// gating is a verification in the real sandbox whose project has the scripts and no checks. With no
// CLI given, the agent that would follow passes.
func gating(t *testing.T, files map[string]string, cli string, paths ...string) *fixtureRun {
	t.Helper()
	f := checking(t, "generic", files, cli)
	f.request.Checks.Profiles = []string{"generic"}
	f.request.Inputs = append(f.request.Inputs, executors.Input{Kind: artifacts.Change, Content: changedTree(t, f, nil)})
	f.request.Hooks = hooked("ready", paths...)
	f.request.Run.Task = "add-it"
	return f
}

func scriptsRan(t *testing.T, f *fixtureRun) (executors.Result, []executors.Event) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	defer cancel()
	execution := f.start(t)
	res, err := execution.Result(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if res.Status != executors.Completed {
		t.Fatalf("%s %+v", res.Status, res.Failure)
	}
	return res, observed(execution)
}

func holds(t *testing.T, content []byte, want ...string) {
	t.Helper()
	for _, text := range want {
		if !strings.Contains(string(content), text) {
			t.Errorf("no %q in\n%s", text, content)
		}
	}
}

// A script that refuses is the verification: no agent runs. What it was told, its tree and its empty
// input are Jig's, and one that cannot be executed runs through bash.
func TestAScriptOfTheReadyGateRefuses(t *testing.T) {
	t.Parallel()
	f := gating(t, map[string]string{".ai/hooks/env.sh": `
		echo "id=$JIG_TASK_ID gate=$JIG_GATE base=$JIG_BASE"
		echo "task=$(cat "$JIG_TASK_DIR/task.md")"
		echo "cwd=$(pwd -P)"
		read -r line && echo "stdin=$line"
		exit 3
	`}, `exit 1`, ".ai/hooks/env.sh", "gone.sh")
	res, events := scriptsRan(t, f)
	holds(t, res.Artifact, "result: failed\nchecks: failed", "hooks.ready: .ai/hooks/env.sh: fail (exited 3)",
		"hooks.ready: gone.sh: blocked (does not exist)", "id=add-it gate=ready base="+f.request.BaseCommit, "task=# Add it", "cwd=<tree>")
	if strings.Contains(string(res.Artifact), "stdin=") || f.read() {
		t.Errorf("stdin or an agent: %s", res.Artifact)
	}
	if got := messages(events, "checks"); !slices.Contains(got, "hooks.ready: .ai/hooks/env.sh: fail (exited 3)") {
		t.Errorf("%q", got)
	}
}

// One that passes is told to the agent and the journal, and the agent's word stands.
func TestAScriptThatPassesIsSeenByTheAgent(t *testing.T) {
	t.Parallel()
	f := gating(t, map[string]string{"say.sh": "echo consider-the-docs"}, `cat "${out%/out}"/in/*-checks.md | grep -q consider-the-docs || exit 1`, "say.sh")
	res, events := scriptsRan(t, f)
	holds(t, res.Artifact, "result: passed\nchecks: passed", "hooks.ready: say.sh: pass")
	// A gate with no checks still says what runs, or the page is silent while the scripts do.
	if got := messages(events, "check"); !slices.Equal(got, []string{"the project's scripts"}) {
		t.Errorf("%q", got)
	}
	if got := messages(events, "hooks"); len(got) != 1 || !strings.Contains(got[0], "consider-the-docs") {
		t.Errorf("%q", got)
	}
}

// A script has no token and no network, writes nothing to .git, and no key of its output is kept.
func TestAScriptsLimits(t *testing.T) {
	t.Parallel()
	key := "ghp_" + strings.Repeat("a1", 18)
	f := gating(t, map[string]string{"try.sh": `
		test -z "$(env | grep -i oauth)" && ! cat <&3 2>/dev/null || echo "token=reached"
		echo x > .git/planted && echo "git=written"
		echo "key=` + key + `"
		exit 1
	`}, `exit 1`, "try.sh")
	res, events := scriptsRan(t, f)
	holds(t, res.Artifact, "hooks.ready: try.sh")
	for _, bad := range []string{"token=reached", "git=written", key, string(f.store.value)} {
		if strings.Contains(string(res.Artifact), bad) || strings.Contains(strings.Join(messages(events, "checks"), ""), bad) {
			t.Errorf("%q is there:\n%s", bad, res.Artifact)
		}
	}
	if _, err := os.Stat(filepath.Join(f.request.Tree, ".git", "planted")); err == nil {
		t.Error("a script wrote into .git")
	}
}

// running waits for a script of the attempt to say which process its child is.
func running(t *testing.T, f *fixtureRun) (pid int) {
	t.Helper()
	for deadline := time.Now().Add(time.Minute); pid == 0; time.Sleep(50 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the script did not start its child")
		}
		found, _ := filepath.Glob(filepath.Join(f.runtime.Data, "state", f.request.Attempt, "tmp", "pid"))
		if len(found) == 1 {
			text, _ := os.ReadFile(found[0])
			pid, _ = strconv.Atoi(strings.TrimSpace(string(text)))
		}
	}
	return pid
}

const hangs = `
	echo before-the-hang
	sleep 300 >/dev/null 2>&1 &
	echo $! > "$TMPDIR/pid"
	sleep 300
`

// The limit of a script and a cancel stop it with what it started.
func TestAScriptAndItsChildAreStopped(t *testing.T) {
	t.Parallel()
	f := gating(t, map[string]string{"hang.sh": hangs}, `exit 1`, "hang.sh")
	f.request.Hooks.Limit, f.request.Hooks.Shown = 3*time.Second, "3s"
	execution := f.start(t)
	pid := running(t, f)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	res, err := execution.Result(ctx)
	if err != nil {
		t.Fatal(err)
	}
	holds(t, res.Artifact, "checks: blocked", "hooks.ready: hang.sh: blocked (did not finish in 3s and was stopped)", "before-the-hang")
	if err := syscall.Kill(pid, 0); !errors.Is(err, syscall.ESRCH) {
		t.Errorf("the child is left: %v", err)
	}

	f = gating(t, map[string]string{"hang.sh": hangs}, `exit 1`, "hang.sh")
	f.request.Hooks.Limit, f.request.Hooks.Shown = 0, "0"
	execution = f.start(t)
	pid = running(t, f)
	if err := execution.Cancel(context.Background()); err != nil {
		t.Fatal(err)
	}
	if res := result(t, execution); res.Status != executors.Stopped {
		t.Errorf("%s %+v", res.Status, res.Failure)
	}
	if err := syscall.Kill(pid, 0); !errors.Is(err, syscall.ESRCH) {
		t.Errorf("the child is left after the cancel: %v", err)
	}
}

// A script that writes where git sees it fails, and a script the change holds is named.
func TestAScriptThatWritesOrWasChanged(t *testing.T) {
	t.Parallel()
	f := gating(t, map[string]string{"check.sh": "exit 1"}, `true`, "check.sh")
	f.request.Inputs[len(f.request.Inputs)-1].Content = changedTree(t, f, map[string]string{"check.sh": "echo made > made.txt"})
	res, _ := scriptsRan(t, f)
	holds(t, res.Artifact, "checks: failed", "hooks.ready: check.sh: pass", "tree: files changed by the project's scripts: fail (made.txt)",
		"The change touches what decides the checks: check.sh")
}

// consolidating is a consolidation in the real sandbox whose agent does what cli says, over a change
// of the files.
func consolidating(t *testing.T, base, change map[string]string, cli string, paths ...string) *fixtureRun {
	t.Helper()
	f := scripted(t, cli+`
		echo recorded > "$out/knowledge.md"`)
	f.request.Output, f.request.Stage = artifacts.Knowledge, "consolidate"
	f.request.Tree, f.request.BaseCommit = repository(t, base)
	f.request.Inputs = append(f.request.Inputs, executors.Input{Kind: artifacts.Change, Content: changedTree(t, f, change)})
	f.request.Hooks = hooked("consolidate", paths...)
	return f
}

const wantsANote = "test -f .ai/knowledge/note.md || { echo write-a-note; exit 1; }"

// The scripts of the consolidation run over what its agent left, before its report is published.
func TestTheScriptsOfAConsolidation(t *testing.T) {
	t.Parallel()
	change := map[string]string{"new.txt": "x\n"}
	f := consolidating(t, map[string]string{"check.sh": wantsANote}, change, "true", "check.sh")
	res, _ := scriptsRan(t, f)
	if res.Kind != artifacts.Refusal || artifacts.Check(res.Kind, res.Artifact) != nil {
		t.Fatalf("%s %s", res.Kind, res.Artifact)
	}
	holds(t, res.Artifact, "checks: failed", "hooks.consolidate: check.sh: fail (exited 1)", "write-a-note")

	f = consolidating(t, map[string]string{"check.sh": wantsANote}, change, "mkdir -p .ai/knowledge && echo n > .ai/knowledge/note.md", "check.sh")
	res, _ = scriptsRan(t, f)
	if res.Kind != artifacts.Knowledge {
		t.Fatalf("%s %s", res.Kind, res.Artifact)
	}

	// A file that would make the script green and not be sent blocks it, and so does a script of the
	// knowledge that the consolidation mended.
	f = consolidating(t, map[string]string{"check.sh": "test -f marker"}, change, "echo > marker", "check.sh")
	res, _ = scriptsRan(t, f)
	holds(t, res.Artifact, "checks: blocked", "tree: files differ from the change: blocked (marker)")
	if res.Kind != artifacts.Refusal || strings.Contains(string(res.Artifact), "hooks.consolidate") {
		t.Errorf("%s %s", res.Kind, res.Artifact)
	}
	f = consolidating(t, map[string]string{".ai/knowledge/check.sh": "exit 1"}, change, "echo 'exit 0' > .ai/knowledge/check.sh", ".ai/knowledge/check.sh")
	res, _ = scriptsRan(t, f)
	holds(t, res.Artifact, "tree: files differ from the change: blocked (.ai/knowledge/check.sh)")
}

// sending is a request of ship over a tree that holds the change and the knowledge.
func sending(t *testing.T, scripts map[string]string, paths ...string) *fixtureRun {
	t.Helper()
	f := scripted(t, "true")
	f.request.Output, f.request.Stage = artifacts.PullRequest, "ship"
	f.request.Executor = executors.Executor{Runtime: executors.Reel}
	f.request.Tree, f.request.BaseCommit = repository(t, scripts)
	change := changedTree(t, f, map[string]string{"new.txt": "x\n"})
	knowledge := changedTree(t, f, map[string]string{".ai/knowledge/note.md": "n\n"})
	f.request.Inputs = []executors.Input{{Kind: artifacts.Change, Content: change}, {Kind: artifacts.Knowledge, Content: knowledge}}
	f.request.Hooks = hooked("ship", paths...)
	f.request.Run.Task = "add-it"
	return f
}

func gated(t *testing.T, ctx context.Context, f *fixtureRun) (executors.Result, []string) {
	t.Helper()
	var said []string
	res := f.runtime.Gate(ctx, f.request, func(kind, message string) { said = append(said, kind+": "+message) })
	if _, err := os.Stat(filepath.Join(f.runtime.Data, "state", f.request.Attempt)); err == nil {
		t.Error("the state directory stayed")
	}
	return res, said
}

// The gate of a sending runs over the very tree that is sent, in an attempt of its own.
func TestTheGateOfASending(t *testing.T) {
	t.Parallel()
	f := sending(t, map[string]string{"ok.sh": "echo fine"}, "ok.sh")
	res, said := gated(t, context.Background(), f)
	if res.Status != executors.Completed || res.Kind != "" || !slices.Contains(said, "checks: hooks.ship: ok.sh: pass") ||
		!slices.ContainsFunc(said, func(s string) bool { return strings.HasPrefix(s, "hooks: ") && strings.Contains(s, "fine") }) {
		t.Fatalf("%+v %q", res, said)
	}
	// The attempt has no agent whose events are read: the caller is told directly.
	if !slices.Contains(said, "check: the project's scripts") {
		t.Errorf("%q", said)
	}

	// A script has no hand in the repository.
	f = sending(t, map[string]string{"commit.sh": "git commit -qam more && echo committed; exit 4"}, "commit.sh")
	head := git(t, f.request.Tree, "rev-parse", "HEAD")
	res, _ = gated(t, context.Background(), f)
	if res.Kind != artifacts.Refusal || git(t, f.request.Tree, "rev-parse", "HEAD") != head || strings.Contains(string(res.Artifact), "committed\n") {
		t.Errorf("%+v %s", res, res.Artifact)
	}
	holds(t, res.Artifact, "hooks.ship: commit.sh: ")

	// A person's file in the tree is named and nothing is run.
	f = sending(t, map[string]string{"ok.sh": "true"}, "ok.sh")
	write(t, filepath.Join(f.request.Tree, "mine.txt"), "mine")
	res, _ = gated(t, context.Background(), f)
	holds(t, res.Artifact, "checks: blocked", "tree: files differ from the change: blocked (mine.txt)")
	if strings.Contains(string(res.Artifact), "hooks.ship") {
		t.Errorf("%s", res.Artifact)
	}

	// So is knowledge that is not what the consolidation left.
	f = sending(t, map[string]string{"ok.sh": "true"}, "ok.sh")
	write(t, filepath.Join(f.request.Tree, ".ai/knowledge/note.md"), "other")
	res, _ = gated(t, context.Background(), f)
	holds(t, res.Artifact, "tree: files differ from the change: blocked (.ai/knowledge/note.md)")

	// Notes of a release written again come with no knowledge: what is sent is the change alone.
	again := func(release bool) executors.Result {
		f := sending(t, map[string]string{"ok.sh": "true"}, "ok.sh")
		if err := os.RemoveAll(filepath.Join(f.request.Tree, ".ai/knowledge")); err != nil {
			t.Fatal(err)
		}
		f.request.Inputs, f.request.Run.Release = f.request.Inputs[:1], release
		res, _ := gated(t, context.Background(), f)
		return res
	}
	if res := again(true); res.Status != executors.Completed || res.Kind != "" {
		t.Errorf("a release written again: %+v %s", res, res.Artifact)
	}
	if res := again(false); res.Status != executors.Failed {
		t.Errorf("another run without knowledge: %+v", res)
	}

	// A cancel stops the script and what it started.
	f = sending(t, map[string]string{"hang.sh": hangs}, "hang.sh")
	ctx, cancel := context.WithCancel(context.Background())
	ended := make(chan executors.Result, 1)
	go func() {
		res, _ := gated(t, ctx, f)
		ended <- res
	}()
	pid := running(t, f)
	cancel()
	select {
	case res = <-ended:
	case <-time.After(2 * time.Minute):
		t.Fatal("the gate does not end")
	}
	if err := syscall.Kill(pid, 0); res.Status != executors.Stopped || !errors.Is(err, syscall.ESRCH) {
		t.Errorf("%s, the child: %v", res.Status, err)
	}
}

// A stage whose process gives it no change has nothing to hold the tree to: no script runs, and no
// gate is passed by a file that is never sent.
func TestAGateWithoutAChangeIsNotPassed(t *testing.T) {
	t.Parallel()
	drop := func(f *fixtureRun) {
		f.request.Inputs = slices.DeleteFunc(f.request.Inputs, func(in executors.Input) bool { return in.Kind == artifacts.Change })
	}
	base := map[string]string{"check.sh": "test -f marker"}
	ready := gating(t, base, "true", "check.sh")
	write(t, filepath.Join(ready.request.Tree, "marker"), "")
	drop(ready)
	consolidate := consolidating(t, base, map[string]string{"new.txt": "x\n"}, "echo > marker", "check.sh")
	drop(consolidate)
	for name, f := range map[string]*fixtureRun{"ready": ready, "consolidate": consolidate} {
		res, err := f.start(t).Result(context.Background())
		if err != nil || res.Status != executors.Failed || !strings.Contains(res.Failure.Message, "is given no change") || len(res.Artifact) != 0 {
			t.Errorf("%s: %s %+v %s %v", name, res.Status, res.Failure, res.Artifact, err)
		}
	}
	ship := sending(t, base, "check.sh")
	drop(ship)
	if res, _ := gated(t, context.Background(), ship); res.Status != executors.Failed || !strings.Contains(res.Failure.Message, "is given no change") {
		t.Errorf("ship: %+v", res)
	}
}
