package claudecode

// The result of an attempt says how each check ended, whatever came of the attempt after them.

import (
	"context"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/executors"
)

// endsOfChecks are the results as "profile | check | state", each of them one the journal takes.
func endsOfChecks(t *testing.T, res executors.Result) (out []string) {
	t.Helper()
	for _, c := range res.CheckResults {
		if err := c.Validate(); err != nil {
			t.Error(err)
		}
		out = append(out, strings.Join([]string{c.Profile, c.Check, c.State}, " | "))
	}
	return out
}

func wantEnds(t *testing.T, name string, res executors.Result, want ...string) {
	t.Helper()
	if got := endsOfChecks(t, res); !slices.Equal(got, want) {
		t.Errorf("%s: %s %+v\nresults %q\nwant    %q", name, res.Status, res.Failure, got, want)
	}
}

// Checks that did not finish end the attempt as a failure with no document: the result is all that is left.
func TestTheResultKeepsTheChecksThatDidNotFinish(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		check checked
		limit time.Duration
		kind  executors.ErrorKind
		state string
	}{
		"out of time":  {check: checked{hang: true}, limit: 300 * time.Millisecond, kind: executors.Timeout, state: "incomplete"},
		"not finished": {check: checked{code: 3}, kind: executors.Crash, state: "incomplete"},
		"red":          {check: checked{code: 1}, state: "fail"},
		// The agent of the green checks ends without its report.
		"green, then the agent fails": {check: checked{}, kind: executors.MissingArtifact, state: "pass"},
	} {
		f := verifying(t, ends(c.check))
		f.runtime.checksLimit = c.limit
		f.sandbox.act = nil
		res := result(t, f.start(t))
		if res.Failure.Kind != c.kind {
			t.Errorf("%s: %+v", name, res.Failure)
		}
		wantEnds(t, name, res, "own | verify.sh | "+c.state)
		for _, end := range res.CheckResults {
			if end.Seconds == nil {
				t.Errorf("%s: the time of a check that ran is missing: %+v", name, end)
			}
		}
	}
}

// What a script printed goes into the records without its keys.
func TestNoKeyGoesIntoTheResultsOfTheChecks(t *testing.T) {
	t.Parallel()
	key := fakeToken()
	f := verifying(t, ends(checked{out: "own: login " + key + ": fail (with " + key + ")\n", code: 1}))
	res := result(t, f.start(t))
	if len(res.CheckResults) != 1 || res.CheckResults[0].State != "fail" || res.CheckResults[0].Reason == "" {
		t.Fatalf("results %+v", res.CheckResults)
	}
	if text := fmt.Sprintf("%+v", res.CheckResults); strings.Contains(text, key) {
		t.Errorf("a key in the results: %s", text)
	}
}

func TestAChecksRunThatWasCancelledHasNoResults(t *testing.T) {
	t.Parallel()
	hanging := make(chan struct{}, 1)
	f := verifying(t, func(string, string, string) checked {
		hanging <- struct{}{}
		return checked{hang: true}
	})
	execution := f.start(t)
	select {
	case <-hanging:
	case <-time.After(30 * time.Second):
		t.Fatal("no check started")
	}
	if err := execution.Cancel(context.Background()); err != nil {
		t.Fatal(err)
	}
	wantEnds(t, "cancelled", result(t, execution))
}

// changed makes the request carry a change of its tree, as the leader hands it to a stage with a gate.
func changed(t *testing.T, f *fixtureRun) {
	t.Helper()
	write(t, filepath.Join(f.request.Tree, "new.txt"), "x\n")
	git(t, f.request.Tree, "add", "-A")
	content, err := artifacts.EncodeChange(artifacts.ChangeContent{
		Summary: "done", Base: f.request.BaseCommit, Tree: git(t, f.request.Tree, "write-tree"),
		Patch: git(t, f.request.Tree, "diff", "--cached", "--binary", "--full-index", f.request.BaseCommit) + "\n",
	})
	if err != nil {
		t.Fatal(err)
	}
	f.request.Inputs = append(f.request.Inputs, executors.Input{Kind: artifacts.Change, Content: content})
}

func gateScript(gate string) *executors.Hooks {
	return &executors.Hooks{Gate: gate, Paths: []string{"check.sh"}, All: []string{"check.sh"}, Limit: time.Minute, Shown: "1m"}
}

// The scripts of a gate are recorded beside the checks before them, and those of a consolidation, which
// run after its agent, too.
func TestTheResultKeepsTheScriptsOfAGate(t *testing.T) {
	t.Parallel()
	for name, code := range map[string]int{"passes": 0, "refuses": 1} {
		script := func(line string, _ string, _ string) checked {
			if strings.Contains(line, "check.sh") {
				return checked{code: code}
			}
			return checked{}
		}
		state := map[int]string{0: "pass", 1: "fail"}[code]

		f := verifying(t, script)
		f.request.Tree, f.request.BaseCommit = repository(t, map[string]string{".ai/profiles/own/verify.sh": "exit 0\n", "check.sh": "exit 0\n"})
		changed(t, f)
		f.request.Hooks = gateScript("ready")
		wantEnds(t, "ready "+name, result(t, f.start(t)), "own | verify.sh | pass", "hooks.ready | check.sh | "+state)

		f = newRun(t, recording(t, "success"), artifacts.Knowledge)
		f.request.Tree, f.request.BaseCommit = repository(t, map[string]string{"check.sh": "exit 0\n"})
		f.request.Stage = "consolidate"
		changed(t, f)
		f.request.Hooks = gateScript("consolidate")
		f.sandbox.check = script
		f.sandbox.act = outputs(t, map[string]string{"knowledge.md": "recorded\n"})
		res := result(t, f.start(t))
		if res.Status != executors.Completed {
			t.Errorf("consolidate %s: %+v", name, res.Failure)
		}
		wantEnds(t, "consolidate "+name, res, "hooks.consolidate | check.sh | "+state)
	}
}
