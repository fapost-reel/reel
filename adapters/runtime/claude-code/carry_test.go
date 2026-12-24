package claudecode

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/executors"
)

// carried is what Reel's section says in place of the checks.
const carriedLine = "verify: carried the green run of "

// repeating is a verification that carries a green run, in a project of a script that explains
// itself, with a change of code and of a document since the base. Its PATH is one folder of the test.
type repeating struct {
	*fixtureRun
	t *testing.T
	// runs counts the runs of the checks, not of their plans.
	runs     atomic.Int32
	attempts int
	programs string
	// end is how a run of the checks ends.
	end checked
}

func repeats(t *testing.T, more map[string]string) *repeating {
	t.Helper()
	f := &repeating{fixtureRun: verifying(t, nil), t: t, programs: realDir(t), end: checked{out: "own: tests: pass\n"}}
	files := map[string]string{
		".ai/profiles/own/verify.sh": "exit 0\n", ".ai/profiles/own/profile.yaml": "name: own\nscope: [changed, explain]\n",
		".ai/profiles/rust/profile.yaml": "name: rust\n",
		".gitattributes":                 "* text=auto\n", ".gitignore": "vendor/\ncache/\n",
		"code.sh": "one\ntwo\n", "README.md": "one\n", "node_modules/p/readme.md": "one\n",
		"src/x.sh": "one\n",
	}
	for name, text := range more {
		files[name] = text
	}
	f.request.Tree, f.request.BaseCommit = repository(t, files)
	f.change("code.sh", "one\nthree\n")
	f.change("README.md", "two\n")
	f.change("vendor/a.sh", "old\n")
	write(t, filepath.Join(f.programs, "tool"), "one\n")
	f.sandbox.path = f.programs + ":/no/such/folder"
	f.request.Checks = &executors.Checks{Profiles: []string{"generic", "own"}, FullRun: "local", Stacks: true, Inert: true, Carries: true}
	f.sandbox.check = func(line, _, _ string) checked {
		if !strings.HasSuffix(line, "/verify.sh") {
			return checked{}
		}
		env := f.sandbox.checkEnv
		switch {
		case !slices.Contains(env, "JIG_VERIFY_EXPLAIN=1"):
			f.runs.Add(1)
			return f.end
		case slices.Contains(env, "JIG_VERIFY_SCOPE=changed"):
			return checked{out: "PLAN own: tests: skip (scope: nothing to do)\n"}
		}
		return checked{out: "PLAN own: tests: full (the full set)\n"}
	}
	return f
}

func (f *repeating) change(name, text string) {
	f.t.Helper()
	write(f.t, filepath.Join(f.request.Tree, name), text)
}

// again is one more attempt in the same tree. It says what it came to and whether the checks ran.
func (f *repeating) again() (res executors.Result, ran bool) {
	f.t.Helper()
	f.attempts++
	f.request.Attempt = "attempt-" + string(rune('a'+f.attempts))
	before := f.runs.Load()
	res = result(f.t, f.start(f.t))
	return res, f.runs.Load() > before
}

// green is a run that has to run the checks and pass.
func (f *repeating) green(name string) {
	f.t.Helper()
	if res, ran := f.again(); !ran || artifacts.ChecksOf(res.Artifact) != "passed" || strings.Contains(string(res.Artifact), carriedLine) {
		f.t.Fatalf("%s: ran %v, %s %+v\n%s", name, ran, res.Status, res.Failure, res.Artifact)
	}
}

// carries is a run that has to run nothing and say what it carried.
func (f *repeating) carries(name, since string) {
	f.t.Helper()
	res, ran := f.again()
	if ran || artifacts.ChecksOf(res.Artifact) != "passed" || !strings.Contains(string(res.Artifact), carriedLine) || !strings.Contains(string(res.Artifact), since+"\n") {
		f.t.Fatalf("%s: ran %v, %s %+v\n%s", name, ran, res.Status, res.Failure, res.Artifact)
	}
}

// record is the one file of a green run.
func (f *repeating) record() string {
	f.t.Helper()
	found := f.records()
	if len(found) != 1 {
		f.t.Fatalf("records %q", found)
	}
	return found[0]
}

// records are the files of green runs.
func (f *repeating) records() []string {
	found, _ := filepath.Glob(filepath.Join(f.runtime.Data, "green", "*"))
	return found
}

func TestAGreenRunIsCarried(t *testing.T) {
	t.Parallel()
	f := repeats(t, nil)
	f.green("the first")
	info, err := os.Stat(f.record())
	dir, dirErr := os.Stat(filepath.Join(f.runtime.Data, "green"))
	if err != nil || dirErr != nil || info.Mode().Perm() != 0o600 || dir.Mode().Perm() != 0o700 {
		t.Errorf("%v %v %v %v", info, dir, err, dirErr)
	}
	f.carries("unchanged", "nothing changed since")
	f.change("README.md", "three\n")
	f.carries("a document", "since then only documents changed: `README.md`")
	f.change("docs/new.md", "new\n")
	f.carries("a new document", "since then only documents changed: `README.md`, `docs/new.md`")
	if err := os.Remove(filepath.Join(f.request.Tree, "README.md")); err != nil {
		t.Fatal(err)
	}
	f.carries("a removed one", "since then only documents changed: `README.md`, `docs/new.md`")
}

// Renamed, removed and added documents are told by name; one whose mode changed is none.
func TestWhatDiffersSinceAGreenRun(t *testing.T) {
	t.Parallel()
	f := repeats(t, map[string]string{"GONE.md": "x\n"})
	f.green("the first")
	if err := os.Rename(filepath.Join(f.request.Tree, "README.md"), filepath.Join(f.request.Tree, "GUIDE.md")); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(f.request.Tree, "GONE.md")); err != nil {
		t.Fatal(err)
	}
	f.change("NEW.md", "new\n")
	f.carries("renamed, removed and added", "since then only documents changed: `GONE.md`, `GUIDE.md`, `NEW.md`, `README.md`")
}

// Whatever a check reads, and whatever is not known to be as it was, runs the checks.
func TestWhatRunsTheChecksAgain(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		change func(t *testing.T, f *repeating)
		// never says that no run of such a tree is recorded.
		never bool
	}{
		"the base": {change: func(t *testing.T, f *repeating) {
			git(t, f.request.Tree, "add", "-A")
			git(t, f.request.Tree, "commit", "-q", "-m", "more")
			f.request.BaseCommit = git(t, f.request.Tree, "rev-parse", "HEAD")
		}},
		"the profiles": {change: func(_ *testing.T, f *repeating) { f.request.Checks.Profiles = []string{"generic", "own", "rust"} }},
		"full_run":     {change: func(_ *testing.T, f *repeating) { f.request.Checks.FullRun = "ci" }},
		"the access":   {change: func(_ *testing.T, f *repeating) { f.request.Checks.Access = "closed" }},
		"a mark":       {change: func(_ *testing.T, f *repeating) { f.request.Checks.Covers = true }},
		"the scripts of the gates": {change: func(_ *testing.T, f *repeating) {
			f.request.Hooks = &executors.Hooks{Gate: "ready", All: []string{"gate.sh"}}
		}},
		"the running Reel": {change: func(_ *testing.T, f *repeating) { f.runtime.build = "another" }},
		"a program":        {change: func(t *testing.T, f *repeating) { write(t, filepath.Join(f.programs, "tool"), "another\n") }},
		"a new program":    {change: func(t *testing.T, f *repeating) { write(t, filepath.Join(f.programs, "new"), "x") }},
		"the PATH":         {change: func(t *testing.T, f *repeating) { f.sandbox.path = f.programs }},
		"code":             {change: func(_ *testing.T, f *repeating) { f.change("code.sh", "one\nfour\n") }},
		"a map":            {change: func(_ *testing.T, f *repeating) { f.change(".ai/verify/own.map", "code.sh -\n") }},
		// The same size at the same time: only the content tells.
		"an installed package": {change: func(t *testing.T, f *repeating) {
			path := filepath.Join(f.request.Tree, "vendor", "a.sh")
			info, err := os.Stat(path)
			if err != nil {
				t.Fatal(err)
			}
			f.change("vendor/a.sh", "new\n")
			if err := os.Chtimes(path, info.ModTime(), info.ModTime()); err != nil {
				t.Fatal(err)
			}
		}},
		// git may keep a package too; it is no document of the project's.
		"a document of a package": {change: func(_ *testing.T, f *repeating) { f.change("node_modules/p/readme.md", "two\n") }},
		// git takes both for one blob.
		"other ends of lines": {change: func(t *testing.T, f *repeating) { f.change("code.sh", "one\r\nthree\r\n") }},
		"a mode": {change: func(t *testing.T, f *repeating) {
			if err := os.Chmod(filepath.Join(f.request.Tree, "code.sh"), 0o755); err != nil {
				t.Fatal(err)
			}
		}},
		"the mode of a folder of code": {change: func(t *testing.T, f *repeating) {
			if err := os.Chmod(filepath.Join(f.request.Tree, "src"), 0o750); err != nil {
				t.Fatal(err)
			}
		}},
		"the mode of a document": {change: func(t *testing.T, f *repeating) {
			if err := os.Chmod(filepath.Join(f.request.Tree, "README.md"), 0o755); err != nil {
				t.Fatal(err)
			}
		}},
		"an ignored file":           {change: func(_ *testing.T, f *repeating) { f.change("cache/results", "x") }},
		"an empty folder":           {change: func(t *testing.T, f *repeating) { mkdir(t, f.request.Tree, "empty") }},
		"a link that leads out":     {never: true, change: func(t *testing.T, f *repeating) { link(t, realDir(t), f.request.Tree, "cache") }},
		"a link that leads nowhere": {never: true, change: func(t *testing.T, f *repeating) { link(t, "gone", f.request.Tree, "vendor/gone") }},
		"a link into .git":          {never: true, change: func(t *testing.T, f *repeating) { link(t, "../.git/HEAD", f.request.Tree, "vendor/head") }},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := repeats(t, nil)
			f.green("the first")
			// Else the case would prove nothing.
			f.carries("unchanged", "nothing changed since")
			c.change(t, f)
			f.green("after the change")
			if c.never {
				f.green("once more")
				if found := f.records(); len(found) > 0 {
					t.Errorf("records %q", found)
				}
			}
		})
	}
}

func mkdir(t *testing.T, root, name string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(root, name), 0o755); err != nil {
		t.Fatal(err)
	}
}

func link(t *testing.T, to, root, name string) {
	t.Helper()
	mkdir(t, root, filepath.Dir(name))
	if err := os.Symlink(to, filepath.Join(root, name)); err != nil {
		t.Fatal(err)
	}
}

// An ignored file the agent left after the checks is one the next checks may read.
func TestWhatTheAgentLeftRunsTheChecks(t *testing.T) {
	t.Parallel()
	f := repeats(t, nil)
	act := f.sandbox.act
	f.sandbox.act = func(tree, state string) {
		write(t, filepath.Join(tree, "cache", "seen"), "x")
		act(tree, state)
	}
	f.green("the first")
	f.green("the second")
}

// A check that writes into the tree did not run on what lies there after it: nothing is recorded, also
// where git takes the two for one.
func TestAChecksOwnEditsAreNotRecorded(t *testing.T) {
	t.Parallel()
	for name, edit := range map[string]struct{ file, text string }{
		"code, other ends of lines":       {"code.sh", "one\r\nthree\r\n"},
		"an installed package":            {"vendor/a.sh", "new\n"},
		"a cache":                         {"cache/results", "x"},
		"a document, other ends of lines": {"README.md", "two\r\n"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := repeats(t, nil)
			plain := f.sandbox.check
			f.sandbox.check = func(line, tree, state string) checked {
				if strings.HasSuffix(line, "/verify.sh") && !slices.Contains(f.sandbox.checkEnv, "JIG_VERIFY_EXPLAIN=1") {
					write(t, filepath.Join(tree, edit.file), edit.text)
				}
				return plain(line, tree, state)
			}
			f.green("the first")
			if found := f.records(); len(found) > 0 {
				t.Errorf("records %q", found)
			}
			f.green("the repeat")
		})
	}
}

func TestARedRunForgetsTheGreenOne(t *testing.T) {
	t.Parallel()
	for name, end := range map[string]checked{"red": {out: "own: tests: fail\n", code: 1}, "broken off": {code: -1}} {
		f := repeats(t, nil)
		f.green("the first")
		f.change("code.sh", "broken\n")
		f.end = end
		if _, ran := f.again(); !ran {
			t.Fatalf("%s: no check ran", name)
		}
		if found := f.records(); len(found) > 0 {
			t.Errorf("%s: records %q", name, found)
		}
		f.change("code.sh", "one\nthree\n")
		f.end = checked{out: "own: tests: pass\n"}
		f.green(name + ", and back")
	}
	// Cancelled while a check ran.
	f := repeats(t, nil)
	f.green("the first")
	f.change("code.sh", "slow\n")
	hanging := make(chan struct{}, 1)
	plain := f.sandbox.check
	f.sandbox.check = func(line, tree, state string) checked {
		if strings.HasSuffix(line, "/verify.sh") && !slices.Contains(f.sandbox.checkEnv, "JIG_VERIFY_EXPLAIN=1") {
			hanging <- struct{}{}
			return checked{hang: true}
		}
		return plain(line, tree, state)
	}
	f.request.Attempt = "cancelled"
	execution := f.start(t)
	select {
	case <-hanging:
	case <-time.After(20 * time.Second):
		t.Fatal("no check was started")
	}
	if err := execution.Cancel(context.Background()); err != nil {
		t.Fatal(err)
	}
	if res := result(t, execution); res.Status != executors.Stopped {
		t.Errorf("%s %+v", res.Status, res.Failure)
	}
	if found := f.records(); len(found) > 0 {
		t.Errorf("cancelled: records %q", found)
	}
}

func TestADamagedRecordCarriesNothing(t *testing.T) {
	t.Parallel()
	f := repeats(t, nil)
	f.green("the first")
	for _, text := range []string{"{", "null", `{"tree":"x"}`} {
		write(t, f.record(), text)
		f.green("after " + text)
	}
}

// An older green that cannot be taken away would outlive a red run.
func TestARecordThatStaysEndsTheAttempt(t *testing.T) {
	t.Parallel()
	f := repeats(t, nil)
	f.green("the first")
	record := f.record()
	if err := os.Remove(record); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(record, "held"), "x")
	if res, ran := f.again(); ran || res.Status != executors.Failed || res.Failure.Kind != executors.Configuration || f.runs.Load() != 1 {
		t.Errorf("ran %v, %s %+v", ran, res.Status, res.Failure)
	}
}

func TestRecordsOfGoneTreesArePruned(t *testing.T) {
	t.Parallel()
	f := repeats(t, nil)
	gone := filepath.Join(f.runtime.Data, "green", "gone.json")
	there := filepath.Join(f.runtime.Data, "green", "there.json")
	write(t, gone, `{"tree":"`+filepath.Join(f.runtime.Data, "no-tree")+`"}`)
	write(t, there, `{"tree":"`+f.runtime.Data+`"}`)
	f.green("the first")
	if found := f.records(); len(found) != 2 || slices.Contains(found, gone) || !slices.Contains(found, there) {
		t.Errorf("records %q", found)
	}
}

// A run begun before has no mark: nothing is asked, kept or carried.
func TestARunBegunBeforeCarriesNothing(t *testing.T) {
	t.Parallel()
	f := repeats(t, nil)
	f.request.Checks.Carries = false
	f.sandbox.git = func(_ context.Context, args []string) error {
		if slices.Contains(args, "-lc") {
			t.Errorf("asked %q", args)
		}
		return nil
	}
	f.green("the first")
	f.green("the second")
	if _, err := os.Stat(filepath.Join(f.runtime.Data, "green")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("%v", err)
	}
}

// A PATH that cannot be asked for leaves the programs unknown: the checks run.
func TestProgramsNotKnownCarryNothing(t *testing.T) {
	t.Parallel()
	f := repeats(t, nil)
	f.green("the first")
	f.sandbox.git = func(_ context.Context, args []string) error {
		if slices.Contains(args, "-lc") {
			return errors.New("no shell")
		}
		return nil
	}
	f.green("unknown programs")
	if found := f.records(); len(found) > 0 {
		t.Errorf("records %q", found)
	}
}

// After a carry the scripts of ready run as after checks that ran.
func TestACarriedRunStillRunsTheScriptsOfReady(t *testing.T) {
	t.Parallel()
	f := repeats(t, map[string]string{"gate.sh": "exit 0\n"})
	var gates atomic.Int32
	plain := f.sandbox.check
	f.sandbox.check = func(line, tree, state string) checked {
		if strings.HasSuffix(line, "gate.sh") {
			gates.Add(1)
			return checked{}
		}
		return plain(line, tree, state)
	}
	git(t, f.request.Tree, "add", "-A")
	named := git(t, f.request.Tree, "write-tree")
	change, err := artifacts.EncodeChange(artifacts.ChangeContent{Summary: "x", Base: f.request.BaseCommit, Tree: named, Patch: "x"})
	if err != nil {
		t.Fatal(err)
	}
	f.request.Inputs = append(f.request.Inputs, executors.Input{Kind: artifacts.Change, Content: change})
	f.request.Hooks = &executors.Hooks{Gate: "ready", Paths: []string{"gate.sh"}, All: []string{"gate.sh"}}
	f.green("the first")
	f.carries("unchanged", "nothing changed since")
	if got := gates.Load(); got != 2 {
		t.Errorf("the script ran %d times", got)
	}
}

// The walks end at a cancel and when the time of the checks ran out.
func TestACancelEndsTheWalk(t *testing.T) {
	t.Parallel()
	root := realDir(t)
	write(t, filepath.Join(root, "a"), "x")
	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	later := time.Now().Add(time.Minute)
	if _, _, err := treeState(cancelled, later, root, nil, nil); !errors.Is(err, context.Canceled) {
		t.Errorf("the tree: %v", err)
	}
	if _, err := programsState(cancelled, later, root); !errors.Is(err, context.Canceled) {
		t.Errorf("the programs: %v", err)
	}
	past := time.Now().Add(-time.Second)
	if _, _, err := treeState(context.Background(), past, root, nil, nil); err == nil {
		t.Error("the tree was walked after its time")
	}
	if _, err := programsState(context.Background(), past, root); err == nil {
		t.Error("the programs were walked after their time")
	}
}
