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

	php := func(extra map[string]string) *project { return phpProject(extra) }
	// A search that did not say "none" proves nothing, and neither does a question a component did not answer.
	for name, c := range map[string]struct {
		profile, tool string
		in            func(map[string]string) *project
		done          verify.Done
		want          []string
	}{
		"go, none":               {"go", "go", goProject, verify.Done{Code: 1}, []string{"go: static (go vet)", "go: tests (go test)"}},
		"go, no shell":           {"go", "go", goProject, verify.Done{Code: 71}, nil},
		"go, refused":            {"go", "go", goProject, verify.Done{Code: 1, Refused: true}, nil},
		"composer, none":         {"php", "composer", php, verify.Done{Code: 1}, []string{"php: manifest (composer validate)"}},
		"composer, no shell":     {"php", "composer", php, verify.Done{Code: 126}, nil},
		"shellcheck, none":       {"shell", "shellcheck", shellProject, verify.Done{Code: 1}, []string{"shell: lint (shellcheck)"}},
		"shellcheck, no shell":   {"shell", "shellcheck", shellProject, verify.Done{Code: 127}, nil},
		"clippy does not answer": {"rust", "clippy", rustProject, verify.Done{Code: 101}, nil},
		"clippy, no subcommand":  {"rust", "clippy", rustProject, verify.Done{Code: 1}, nil},
	} {
		p := c.in(nil)
		p.looked = map[string]verify.Done{c.tool: c.done}
		p.answer = func(line string) verify.Done {
			if line == "cargo clippy --version" {
				return c.done
			}
			return verify.Done{}
		}
		report := p.run(t, verify.Request{Profiles: []string{"generic", c.profile}, FullRun: "local", Stacks: true})
		if got := cannotRunOf(report); !slices.Equal(got, c.want) || !strings.Contains(strings.Join(report.Lines(), "\n"), ": skip (") {
			t.Errorf("%s: %q, %q", name, got, report.Lines())
		}
	}

	narrowed := goProject(nil)
	report = narrowed.run(t, verify.Request{Profiles: []string{"generic", "go"}, FullRun: "ci", ToCI: true, Changed: []string{"go.mod"}})
	if got := cannotRunOf(report); len(got) != 0 || !strings.Contains(strings.Join(report.Lines(), "\n"), "full set left to CI") {
		t.Errorf("left to CI as the full set: %q %q", got, report.Lines())
	}
}

// No name of the project passes for Reel's word: a folder, a package, a script, a risk test.
func TestNoNameSaysWhatCouldNotRunHere(t *testing.T) {
	t.Parallel()
	for _, end := range []string{"\n", "\r", "\r\n"} {
		odd := "x" + end + "could not run here: a look at the phone" + end + "y"
		p := goProject(map[string]string{"gone/" + odd + "/b.go": ""})
		reports := map[string]verify.Report{
			"a folder": p.run(t, verify.Request{Profiles: []string{"generic", "go"}, FullRun: "ci", ToCI: true, Access: "closed", Base: "abc",
				Changed: []string{"internal/" + odd + "/a.go", "gone/" + odd + "/b.go", ".ai/verify/" + odd}}),
			"a risk test": proof(nil).prove(t, risks("internal/"+odd+"_test.go"), append([]string{"internal/" + odd + "_test.go"}, changedFoo...)),
			"a tree":      verify.Differs([]string{odd}),
		}
		for name, report := range reports {
			if got := cannotRunOf(report); len(got) != 0 {
				t.Errorf("%s, %q: %q in %q", name, end, got, report.Section())
			}
			if doc := verify.Document(report, []byte("---\nresult: unproven\njudged: 1\n---\ncould not run here: z\n\n## Judged\n\n- unproven | AC-01 | no phone | a look at the phone\n")); len(artifacts.CannotRun(doc)) != 0 {
				t.Errorf("%s, %q: %s", name, end, doc)
			}
		}
	}
}
