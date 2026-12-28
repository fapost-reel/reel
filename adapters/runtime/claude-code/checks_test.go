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
	"github.com/fapost-reel/reel/domain/secrets"
	"github.com/fapost-reel/reel/domain/workspace"
)

// verifying is a run of a verification in a project with a profile of its own, whose script ends as
// check says.
func verifying(t *testing.T, check func(line, tree, state string) checked) *fixtureRun {
	t.Helper()
	f := newRun(t, recording(t, "success"), artifacts.Verification)
	f.request.Tree, f.request.BaseCommit = repository(t, map[string]string{".ai/profiles/own/verify.sh": "exit 0\n"})
	f.request.Stage = "verify"
	f.request.Checks = &executors.Checks{Profiles: []string{"generic", "own"}, FullRun: "local"}
	f.sandbox.check = check
	f.sandbox.act = outputs(t, map[string]string{"verification.md": "---\nresult: passed\n---\nThe agent's word.\n"})
	return f
}

func ends(c checked) func(string, string, string) checked {
	return func(string, string, string) checked { return c }
}

// ran says whether the CLI was started: it alone is told to read the prompt.
func (f *fixtureRun) ran() bool {
	f.sandbox.mu.Lock()
	defer f.sandbox.mu.Unlock()
	return f.sandbox.prompt != nil
}

func (f *fixtureRun) read() bool {
	f.store.mu.Lock()
	defer f.store.mu.Unlock()
	return slices.ContainsFunc(f.store.calls, func(c string) bool { return strings.HasPrefix(c, "Read ") })
}

func messages(events []executors.Event, kind string) (out []string) {
	for _, e := range events {
		if e.Type == kind {
			out = append(out, e.Message)
		}
	}
	return out
}

// A red check is Reel's result: no agent runs, and no token is read.
func TestARedCheckRunsNoAgent(t *testing.T) {
	t.Parallel()
	f := verifying(t, ends(checked{out: "own: tests: fail (go 1)\n", code: 1}))
	execution := f.start(t)
	res := result(t, execution)
	if res.Status != executors.Completed || res.Kind != artifacts.Verification || f.ran() || f.read() {
		t.Fatalf("%s %+v, ran %v, read %v", res.Status, res.Failure, f.ran(), f.read())
	}
	doc := string(res.Artifact)
	if !strings.HasPrefix(doc, "---\nresult: failed\nchecks: failed\n---\n") || !strings.Contains(doc, "\nown: tests: fail (go 1)\n") ||
		artifacts.Check(res.Kind, res.Artifact) != nil || res.TreeHash == "" {
		t.Errorf("%s", doc)
	}
	events := observed(execution)
	if got := messages(events, "checks"); !slices.Equal(got, []string{"own: tests: fail (go 1)"}) {
		t.Errorf("events %q", got)
	}
	if got := messages(events, "tree"); !slices.Equal(got, []string{res.TreeHash}) {
		t.Errorf("tree events %q", got)
	}
	// Every command of a check is stopped, and none has a network.
	for _, l := range f.sandbox.limits {
		if len(l.Hosts)+len(l.Own) > 0 {
			t.Errorf("a command of the checks has a network: %v %v", l.Hosts, l.Own)
		}
	}
	if f.sandbox.stops < len(f.sandbox.checkedCalls) || !slices.ContainsFunc(f.sandbox.checkedCalls, func(l string) bool { return strings.HasSuffix(l, "/verify.sh") }) {
		t.Errorf("stopped %d times after %q", f.sandbox.stops, f.sandbox.checkedCalls)
	}
}

// After green checks the agent proves the criteria; the document is Reel's and no word of the agent
// makes a red one pass.
func TestAfterGreenChecksTheAgentRuns(t *testing.T) {
	t.Parallel()
	for claimed, want := range map[string]string{"passed": "passed", "failed": "failed"} {
		var handed string
		f := verifying(t, ends(checked{out: "own: tests: pass\n"}))
		f.sandbox.act = func(tree, state string) {
			log, _ := os.ReadFile(filepath.Join(state, "in", "2-checks.md"))
			handed = string(log)
			outputs(t, map[string]string{"verification.md": "---\nresult: " + claimed + "\n---\nThe agent's word.\n"})(tree, state)
		}
		execution := f.start(t)
		res := result(t, execution)
		doc := string(res.Artifact)
		if res.Status != executors.Completed || !strings.HasPrefix(doc, "---\nresult: "+want+"\nchecks: passed\n---\n\n## Checks run by Reel\n\nown: tests: pass\n") ||
			!strings.Contains(doc, "The agent's word.") || strings.Count(doc, "result:") != 1 {
			t.Errorf("%s: %s %+v\n%s", claimed, res.Status, res.Failure, doc)
		}
		if !strings.Contains(handed, "own: tests: pass") || !strings.Contains(string(f.sandbox.prompt), "in/2-checks.md") || !f.read() {
			t.Errorf("the agent was not told of the checks: %q\n%s", handed, f.sandbox.prompt)
		}
	}
	f := verifying(t, nil)
	questions := `{"questions":[{"id":"Q1","text":"?","options":["a"],"recommended":"a","reason":"r"}]}`
	f.sandbox.act = outputs(t, map[string]string{"questions.json": questions})
	if res := result(t, f.start(t)); res.Kind != artifacts.Questions || string(res.Artifact) != questions {
		t.Errorf("%s %s", res.Kind, res.Artifact)
	}
}

// A check that did not start, was killed, hangs or was broken off never looks green.
func TestAnUnfinishedCheckIsNotGreen(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		check  checked
		limit  time.Duration
		status executors.Status
		kind   executors.ErrorKind
		checks string
	}{
		"not started":  {check: checked{code: 127}, status: executors.Completed, checks: "blocked"},
		"not finished": {check: checked{code: 3}, status: executors.Failed, kind: executors.Crash},
		"killed":       {check: checked{code: -1}, status: executors.Failed, kind: executors.Crash},
		"out of time":  {check: checked{hang: true}, limit: 200 * time.Millisecond, status: executors.Failed, kind: executors.Timeout},
		"refused": {check: checked{out: "listen tcp 127.0.0.1:0: bind: operation not permitted\n" + strings.Repeat("x\n", 80<<10), code: 1},
			status: executors.Completed, checks: "blocked"},
	} {
		f := verifying(t, ends(c.check))
		f.runtime.checksLimit = c.limit
		res := result(t, f.start(t))
		if res.Status != c.status || res.Failure.Kind != c.kind || f.ran() || artifacts.ChecksOf(res.Artifact) != c.checks {
			t.Errorf("%s: %s %+v, ran %v\n%s", name, res.Status, res.Failure, f.ran(), res.Artifact)
		}
	}
}

// What breaks the checks off is told as it is, red or not.
func TestTheChecksBrokenOff(t *testing.T) {
	t.Parallel()
	// Cancelled while a check runs: stopped, and no crash.
	hanging := make(chan struct{}, 1)
	f := verifying(t, func(string, string, string) checked {
		hanging <- struct{}{}
		return checked{hang: true}
	})
	execution := f.start(t)
	select {
	case <-hanging:
	case <-time.After(10 * time.Second):
		t.Fatal("no check was started")
	}
	if err := execution.Cancel(context.Background()); err != nil {
		t.Fatal(err)
	}
	if res := result(t, execution); res.Status != executors.Stopped || res.Artifact != nil || f.ran() {
		t.Errorf("cancelled: %s %+v", res.Status, res.Failure)
	}

	f = verifying(t, ends(checked{code: 1}))
	f.sandbox.stopErr = errors.New("a process is left")
	if res := result(t, f.start(t)); res.Status != executors.Undetermined || res.Artifact != nil {
		t.Errorf("a stop that is not proved: %s %+v", res.Status, res.Failure)
	}

	f = verifying(t, nil)
	f.store.readErr = secrets.ErrMissing
	if res := result(t, f.start(t)); res.Status != executors.Failed || res.Failure.Kind != executors.Authentication || f.ran() {
		t.Errorf("no token after green checks: %s %+v", res.Status, res.Failure)
	}

	f = verifying(t, nil)
	f.sandbox.startErr = errors.New("no sandbox-exec")
	if res := result(t, f.start(t)); res.Status != executors.Failed || res.Failure.Kind != executors.Configuration {
		t.Errorf("a check that cannot be started: %s %+v", res.Status, res.Failure)
	}
}

// Nothing secret or personal that a check writes reaches the artifact, the journal or the agent.
func TestTheOutputIsCleared(t *testing.T) {
	t.Parallel()
	secret := fakeToken()
	key := "-----BEGIN " + "PRIVATE KEY-----\n" + strings.Repeat("A", 64) + "\n-----END PRIVATE KEY-----"
	for code, want := range map[int]string{0: "passed", 1: "failed"} {
		var f *fixtureRun
		var handed string
		f = verifying(t, func(_, tree, state string) checked {
			home, _ := homeDir()
			return checked{out: "own: tests in " + tree + ": " + map[int]string{0: "pass", 1: "fail"}[code] + " (" + secret + ")\n" +
				state + "/x " + home + "/y " + secret + "\n" + key + "\n", code: code}
		})
		f.sandbox.act = func(tree, state string) {
			log, _ := os.ReadFile(filepath.Join(state, "in", "2-checks.md"))
			handed = string(log)
			outputs(t, map[string]string{"verification.md": "---\nresult: passed\n---\nok\n"})(tree, state)
		}
		execution := f.start(t)
		res := result(t, execution)
		if artifacts.ChecksOf(res.Artifact) != want {
			t.Fatalf("%s %+v\n%s", res.Status, res.Failure, res.Artifact)
		}
		all := string(res.Artifact) + handed + strings.Join(messages(observed(execution), "checks"), "\n")
		home, _ := homeDir()
		for _, hidden := range []string{secret, strings.Repeat("A", 64), f.request.Tree, f.runtime.Data, home + "/"} {
			if strings.Contains(all, hidden) {
				t.Errorf("code %d: %q shows:\n%s", code, hidden, all)
			}
		}
		if !strings.Contains(all, "<tree>") {
			t.Errorf("nothing was replaced: %s", all)
		}
	}
}

// A check that changes a file of the tree fails: what is sent is what was checked.
func TestAChangedTreeFails(t *testing.T) {
	t.Parallel()
	f := verifying(t, func(_, tree, state string) checked {
		write(t, filepath.Join(tree, "note.txt"), "formatted\n")
		write(t, filepath.Join(tree, "generated.txt"), "new\n")
		return checked{out: "own: tests: pass\n"}
	})
	execution := f.start(t)
	res := result(t, execution)
	if artifacts.ChecksOf(res.Artifact) != "failed" || f.ran() ||
		!strings.Contains(string(res.Artifact), "\ntree: files changed by the checks: fail (generated.txt, note.txt)\n") {
		t.Errorf("%s %+v\n%s", res.Status, res.Failure, res.Artifact)
	}
	if got := messages(observed(execution), "tree"); len(got) != 1 {
		t.Errorf("tree events %q", got)
	}
}

// What a check writes into the state directory does not reach the agent: a report it planted would
// pass for the agent's own.
func TestTheStateIsLaidOutAfreshForTheAgent(t *testing.T) {
	t.Parallel()
	f := verifying(t, func(_, _, state string) checked {
		write(t, filepath.Join(state, "out", "verification.md"), "---\nresult: passed\n---\nplanted\n")
		write(t, filepath.Join(state, "shell", ".zshenv"), "planted\n")
		write(t, filepath.Join(state, "config", "git", "config"), "planted\n")
		return checked{}
	})
	var left []string
	f.sandbox.act = func(_, state string) {
		for _, name := range []string{"out/verification.md", "shell/.zshenv", "config/git/config"} {
			if _, err := os.Stat(filepath.Join(state, name)); err == nil {
				left = append(left, name)
			}
		}
	}
	res := result(t, f.start(t))
	if len(left) > 0 || res.Status != executors.Failed || res.Failure.Kind != executors.MissingArtifact {
		t.Errorf("left %q: %s %+v", left, res.Status, res.Failure)
	}
}

// A tree that is not the change's is not checked: what an attempt that was broken off left there would
// make a red change green. The knowledge that consolidation wrote is no such thing.
func TestATreeBesideTheChangeIsBlocked(t *testing.T) {
	t.Parallel()
	for name, want := range map[string]string{"": "passed", "generated.txt": "blocked", "note.txt": "blocked", ".ai/knowledge/a.md": "passed"} {
		f := verifying(t, ends(checked{out: "own: tests: pass\n"}))
		write(t, filepath.Join(f.request.Tree, "note.txt"), "The word is lamp.\n")
		git(t, f.request.Tree, "add", "-A")
		tree := git(t, f.request.Tree, "write-tree")
		change, err := artifacts.EncodeChange(artifacts.ChangeContent{Summary: "s", Base: f.request.BaseCommit, Tree: tree,
			Patch: git(t, f.request.Tree, "diff", "--binary", "--full-index", f.request.BaseCommit, tree) + "\n"})
		if err != nil {
			t.Fatal(err)
		}
		git(t, f.request.Tree, "reset", "-q")
		f.request.Inputs = append(f.request.Inputs, executors.Input{Kind: artifacts.Change, Content: change})
		if name != "" {
			write(t, filepath.Join(f.request.Tree, name), "left by a check\n")
		}
		res := result(t, f.start(t))
		if got := artifacts.ChecksOf(res.Artifact); got != want || f.ran() != (want == "passed") {
			t.Errorf("%q: checks %q, want %q: %+v\n%s", name, got, want, res.Failure, res.Artifact)
		}
		if want == "blocked" && !strings.Contains(string(res.Artifact), "\ntree: files differ from the change: blocked ("+name+")\n") {
			t.Errorf("%q is not named:\n%s", name, res.Artifact)
		}
	}
}

// reels are the ports a test says Reel listens on.
func reels() []int { return []int{4747, 50001} }

// The checks of an open project reach the loopback without Reel's ports, and nothing else of the
// attempt does. While Reel does not know its ports, they run closed and the report says why.
func TestTheAccessOfTheChecks(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		access string
		ports  func() []int
		open   bool
		says   string
	}{
		"open":              {"open", reels, true, "Access of the checks: open, the ports of this Mac but Reel's own."},
		"closed":            {"closed", reels, false, "Access of the checks: closed, no port of this Mac."},
		"begun before":      {"", reels, false, ""},
		"nobody told":       {"open", nil, false, "closed, no port of this Mac. The project asks for Open, but Reel does not know its own ports yet."},
		"ports not yet set": {"open", func() []int { return nil }, false, "Reel does not know its own ports yet."},
	} {
		f := verifying(t, ends(checked{out: "own: tests: pass\n"}))
		f.runtime.OwnPorts = c.ports
		f.request.Checks.Access = c.access
		res := result(t, f.start(t))
		if res.Status != executors.Completed || !f.ran() {
			t.Fatalf("%s: %s %+v\n%s", name, res.Status, res.Failure, res.Artifact)
		}
		doc := string(res.Artifact)
		if c.says == "" && strings.Contains(doc, "Access of the checks") || !strings.Contains(doc, c.says) {
			t.Errorf("%s: the report does not say %q:\n%s", name, c.says, doc)
		}
		if len(f.sandbox.checkLimits) == 0 {
			t.Fatalf("%s: no check ran", name)
		}
		for _, l := range f.sandbox.checkLimits {
			if l.Loopback != c.open || c.open && !slices.Equal(l.Closed, reels()) {
				t.Errorf("%s: a check ran with loopback %v, closed %v", name, l.Loopback, l.Closed)
			}
		}
		// git before and after, and the agent: the rest of the attempt is as it was.
		open := 0
		for _, l := range f.sandbox.limits {
			if l.Loopback {
				open++
			}
		}
		if c.open && open != len(f.sandbox.checkLimits) || !c.open && open != 0 {
			t.Errorf("%s: %d commands reached the loopback, %d of them checks", name, open, len(f.sandbox.checkLimits))
		}
	}
}

// A place a node may read that is not there, such as Go's file of the last tree of the sums, is left
// out. Every attempt would be refused over it otherwise.
func TestAPlaceThatIsNotThereIsLeftOut(t *testing.T) {
	t.Parallel()
	f := verifying(t, ends(checked{out: "own: tests: pass\n"}))
	there := realDir(t)
	absent := filepath.Join(there, "latest")
	f.runtime.Read = []string{there, absent}
	if res := result(t, f.start(t)); res.Status != executors.Completed {
		t.Fatalf("%s %+v", res.Status, res.Failure)
	}
	for _, l := range f.sandbox.limits {
		if slices.Contains(l.Read, absent) {
			t.Fatalf("the limits name a place that is not there: %q", l.Read)
		}
	}
	if !slices.ContainsFunc(f.sandbox.checkLimits, func(l workspace.Limits) bool { return slices.Contains(l.Read, there) }) {
		t.Error("a place that is there was left out")
	}
}

// Two open runs share one loopback, so their checks run one at a time on the machine. A wait ends at
// a cancel; a closed run waits for nobody.
func TestOpenChecksRunOneAtATime(t *testing.T) {
	t.Parallel()
	entered, release := make(chan string, 8), make(chan struct{})
	var held string
	f := verifying(t, func(_, tree, _ string) checked {
		entered <- tree
		if tree == held {
			<-release
		}
		return checked{out: "own: tests: pass\n"}
	})
	held = f.limitsTree(t)
	var more atomic.Bool
	f.runtime.OwnPorts = func() []int {
		if more.Load() {
			return append(reels(), 50002)
		}
		return reels()
	}
	f.request.Checks.Access = "open"
	// other starts one more attempt on the same machine.
	other := func(attempt, access string) executors.Execution {
		req := f.request
		req.Attempt = attempt
		req.Tree, req.BaseCommit = repository(t, map[string]string{".ai/profiles/own/verify.sh": "exit 0\n"})
		checks := *req.Checks
		checks.Access = access
		req.Checks = &checks
		execution, err := f.runtime.Start(context.Background(), req)
		if err != nil {
			t.Fatal(err)
		}
		return execution
	}
	enters := func(who string) {
		t.Helper()
		select {
		case <-entered:
		case <-time.After(20 * time.Second):
			t.Fatalf("%s: no check ran", who)
		}
	}
	first := f.start(t)
	enters("the first")
	second, cancelled := other("second", "open"), other("cancelled", "open")
	select {
	case tree := <-entered:
		t.Fatalf("a second open check ran beside the first, in %s", tree)
	case <-time.After(500 * time.Millisecond):
	}
	if err := cancelled.Cancel(context.Background()); err != nil {
		t.Fatal(err)
	}
	if res := result(t, cancelled); res.Status != executors.Stopped || res.Artifact != nil {
		t.Errorf("cancelled while it waited: %s %+v", res.Status, res.Failure)
	}
	closed := other("closed", "closed")
	enters("the closed one")
	if res := result(t, closed); res.Status != executors.Completed {
		t.Errorf("closed: %s %+v", res.Status, res.Failure)
	}
	// A port that Reel learns of while the second waits is closed to it too.
	more.Store(true)
	close(release)
	enters("the second, after the first")
	for name, execution := range map[string]executors.Execution{"first": first, "second": second} {
		res := result(t, execution)
		if res.Status != executors.Completed || artifacts.ChecksOf(res.Artifact) != "passed" {
			t.Errorf("%s: %s %+v\n%s", name, res.Status, res.Failure, res.Artifact)
		}
		waited := slices.ContainsFunc(messages(observed(execution), "checks"), func(m string) bool { return strings.HasPrefix(m, "waiting for ") })
		if waited != (name == "second") {
			t.Errorf("%s: told that it waits: %v", name, waited)
		}
	}
	if last := f.sandbox.checkLimits[len(f.sandbox.checkLimits)-1]; !slices.Contains(last.Closed, 50002) {
		t.Errorf("the second ran with the ports of before its wait: %v", last.Closed)
	}
}

// limitsTree is the tree of the request as the sandbox knows it.
func (f *fixtureRun) limitsTree(t *testing.T) string {
	t.Helper()
	tree, err := filepath.EvalSymlinks(f.request.Tree)
	if err != nil {
		t.Fatal(err)
	}
	return tree
}

// A refusal is judged on the line as the check wrote it: what goes on into the report has the
// person's home as "~", which no longer reads as a place the sandbox closes.
func TestAPackageRefusedOnTheHomeIsNotAFault(t *testing.T) {
	t.Parallel()
	home, err := os.UserHomeDir()
	if err != nil || !strings.HasPrefix(home, "/Users/") {
		t.Skip("the refusal of a home is told by the home of macOS")
	}
	table, err := os.ReadFile(filepath.Join("..", "..", "..", ".ai", "profiles", "go", "profile.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	refused := "--- FAIL: TestX (0.00s)\n    x_test.go:5: unable to access '" + home + "/.gitconfig': Operation not permitted\n" +
		"FAIL\nFAIL\texample.com/x\t0.1s\nFAIL\n"
	for toCI, want := range map[bool]string{true: "go: tests (go test): left to CI", false: "go: tests (go test): blocked"} {
		f := verifying(t, func(line, _, _ string) checked {
			if strings.Contains(line, "go test") {
				return checked{out: refused, code: 1}
			}
			return checked{}
		})
		f.request.Tree, f.request.BaseCommit = repository(t, map[string]string{
			".ai/profiles/go/profile.yaml": string(table), "go.mod": "module example.com/x\n\ngo 1.22\n", "x.go": "package x\n",
		})
		f.request.Checks = &executors.Checks{Profiles: []string{"generic", "go"}, FullRun: "local", Access: "closed", ToCI: toCI}
		res := result(t, f.start(t))
		if res.Status != executors.Completed || !strings.Contains(string(res.Artifact), want) {
			t.Errorf("to CI %v: %s %+v, want %q:\n%s", toCI, res.Status, res.Failure, want, res.Artifact)
		}
	}
}

// The port a check was refused is told from the line as it was written, and Reel's section says so.
func TestARefusedPortIsNoted(t *testing.T) {
	t.Parallel()
	table, err := os.ReadFile(filepath.Join("..", "..", "..", ".ai", "profiles", "go", "profile.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	f := verifying(t, func(line, _, _ string) checked {
		if strings.Contains(line, "go test") {
			return checked{out: "--- FAIL: TestX (0.00s)\n    x_test.go:5: listen tcp 127.0.0.1:0: bind: operation not permitted\nFAIL\nFAIL\texample.com/x\t0.1s\nFAIL\n", code: 1}
		}
		return checked{}
	})
	f.request.Tree, f.request.BaseCommit = repository(t, map[string]string{
		".ai/profiles/go/profile.yaml": string(table), "go.mod": "module example.com/x\n\ngo 1.22\n", "x.go": "package x\n",
	})
	f.request.Checks = &executors.Checks{Profiles: []string{"generic", "go"}, FullRun: "local", Access: "closed", ToCI: true}
	if res := result(t, f.start(t)); !strings.Contains(string(res.Artifact), "\n"+artifacts.NeedsPort+"\n") {
		t.Errorf("%s %+v:\n%s", res.Status, res.Failure, res.Artifact)
	}
}
