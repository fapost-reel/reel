package verify_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/verify"
)

func cannotRunOf(r verify.Report) []string {
	return artifacts.CannotRun([]byte("## Checks run by Reel\n\n" + r.Section()))
}

// Reel names what could not run here by its own lines, and by no word of a test or of a script.
func TestReelNamesWhatCouldNotRunHere(t *testing.T) {
	t.Parallel()
	toCI := func(r *verify.Request) { r.Access, r.ToCI = "closed", true }

	// What the sandbox refused is left to CI and named nowhere, however plain the refusal looks.
	const refusal = "    a_test.go:9: listen tcp 127.0.0.1:0: bind: operation not permitted\n"
	for name, output := range map[string]string{
		"each test refused": "--- FAIL: TestA (0.00s)\n" + refusal + "FAIL\nFAIL\texample.com/x/a\t0.1s\n",
		"a fault beside it": "--- FAIL: TestA (0.00s)\n" + refusal + "--- FAIL: TestB (0.00s)\n    a_test.go:20: got 1, want 2\nFAIL\nFAIL\texample.com/x/a\t0.1s\n",
		"a panic":           "panic: bind: operation not permitted\n\ngoroutine 1 [running]:\nexample.com/x/a.init.0()\nFAIL\texample.com/x/a\t0.1s\n",
		"no package":        "bind: operation not permitted\n",
	} {
		p := goProject(nil)
		p.answer = func(line string) verify.Done {
			if !strings.HasPrefix(line, "go test") {
				return verify.Done{}
			}
			return verify.Done{Code: 1, Refused: true, Output: []byte(output)}
		}
		r := verify.Request{Profiles: []string{"generic", "go"}, FullRun: "local"}
		toCI(&r)
		if report := p.run(t, r); len(cannotRunOf(report)) != 0 || len(report.Left()) == 0 {
			t.Errorf("%s: %q, left %q", name, cannotRunOf(report), report.Left())
		}
	}

	// Refused in both runs of a risk test, or in the one without the change alone.
	for _, green := range []func(verify.Command) verify.Done{passes, ends(verify.Done{Code: 1, Refused: true})} {
		p := proof(nil)
		p.green, p.red = green, ends(verify.Done{Code: 1, Refused: true})
		if report := p.prove(t, risks(fooTest), changedFoo, toCI); len(cannotRunOf(report)) != 0 || len(report.Left()) == 0 {
			t.Errorf("a risk test: %q, left %q", cannotRunOf(report), report.Left())
		}
	}

	own := map[string]string{".ai/profiles/own/profile.yaml": "name: own\n", ".ai/profiles/own/verify.sh": "#!/bin/sh\n"}
	without := goProject(own)
	without.missing = []string{"go"}
	report := without.run(t, verify.Request{Profiles: []string{"generic", "go", "own"}, FullRun: "local"})
	want := []string{"go: static (go vet)", "go: tests (go test)"}
	if got := cannotRunOf(report); report.Verdict != verify.Passed || !slices.Equal(got, want) {
		t.Errorf("no go: %s %q %q", report.Verdict, got, report.Lines())
	}

	// A script's line of a missing program may be what a test it runs wrote.
	printed := goProject(own)
	printed.answer = func(string) verify.Done {
		return verify.Done{Output: []byte("own: tests: skip (go not found in $PATH)\nown: static: pass\n")}
	}
	report = printed.run(t, verify.Request{Profiles: []string{"generic", "own"}, FullRun: "local"})
	if got := cannotRunOf(report); len(got) != 0 {
		t.Errorf("a script: %q", got)
	}

	// A script that failed for a reason of its own beside a refusal says not which was which.
	failing := goProject(own)
	failing.answer = func(string) verify.Done {
		return verify.Done{Code: 1, Refused: true, Output: []byte("own: lint: pass\nwrong type\nown: types: fail\nbind: operation not permitted\nown: tests: fail\n2 checks failed\n")}
	}
	r := verify.Request{Profiles: []string{"generic", "own"}, FullRun: "local"}
	toCI(&r)
	if report = failing.run(t, r); len(cannotRunOf(report)) != 0 || len(report.Left()) == 0 {
		t.Errorf("a failing script: %q, left %q", cannotRunOf(report), report.Left())
	}

	for _, said := range []string{"the sandbox refused it, left to CI", ": skip (go not found in $PATH)"} {
		p := proof(nil)
		p.green = says(1, "=== RUN   TestA", "    foo_test.go:9: "+said, "--- FAIL: TestA (0.00s)", "FAIL", "FAIL\texample.com/x/internal/foo\t0.1s")
		if got := cannotRunOf(p.prove(t, risks(fooTest), changedFoo, toCI)); len(got) != 0 {
			t.Errorf("%s: %q", said, got)
		}
	}

	narrowed := goProject(nil)
	report = narrowed.run(t, verify.Request{Profiles: []string{"generic", "go"}, FullRun: "ci", ToCI: true, Changed: []string{"go.mod"}})
	if got := cannotRunOf(report); len(got) != 0 || !strings.Contains(strings.Join(report.Lines(), "\n"), "full set left to CI") {
		t.Errorf("left to CI as the full set: %q %q", got, report.Lines())
	}
}
