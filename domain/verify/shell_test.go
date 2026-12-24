package verify_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/fapost-reel/reel/domain/verify"
)

// The cases of Jig's profile-shell, profile-shell-table, profile-shell-verdicts and
// verify-shell-narrowing.

// shellTable is the profile.yaml of Jig's shell profile.
const shellTable = `name: shell
detect: [scripts/**/*.sh, **/*.sh, scripts/jig]
scope: [changed, map, explain, environment]
checks: [lint, tests]
checks.lint.command: shellcheck
checks.lint.narrowed: -s bash -e SC1091 {selection}
checks.tests.command: tests/run.sh
checks.tests.narrowed: {selection}
`

const (
	lintLine  = "shell: lint (shellcheck): "
	testsLine = "shell: tests (tests/run.sh): "
	lintOf    = "shellcheck -s bash -e SC1091 "
)

// shellProject has a.sh with a test of its own, b.sh without one and the runner.
func shellProject(extra map[string]string) *project {
	files := map[string]string{
		".ai/profiles/shell/profile.yaml": shellTable, "a.sh": "", "b.sh": "", "tests/run.sh": "",
		"tests/a.t.sh": "test_one() {\n}\nfunction test_two\n{\n}\n",
	}
	for name, text := range extra {
		files[name] = text
	}
	p := &project{files: files, there: map[string]string{"tests/run.sh": "x"}}
	p.answer = shellSays(nil)
	return p
}

func shellSays(more map[string]verify.Done) func(string) verify.Done {
	return func(line string) verify.Done {
		if done, ok := more[line]; ok {
			return done
		}
		if line == "shellcheck --version" {
			return verify.Done{Output: []byte("ShellCheck\nversion: 0.10.0\n")}
		}
		return verify.Done{}
	}
}

func TestShellLintsEveryScriptAndRunsTheSuite(t *testing.T) {
	t.Parallel()
	p := shellProject(map[string]string{
		"bin/tool": "#!/usr/bin/env bash\n", "bin/sh-tool": "#!/bin/sh\n", "bin/py": "#!/usr/bin/env python3\n", "notes.txt": "x", "link.sh": "a.sh",
	})
	p.links = []string{"link.sh"}
	expect(t, "full", p, p.stacked(t, "local", nil, "shell"), verify.Passed,
		[]string{lintLine + "pass (shellcheck 0.10.0)", testsLine + "pass"},
		[]string{lintOf + "a.sh", lintOf + "b.sh", lintOf + "bin/sh-tool", lintOf + "bin/tool", lintOf + "tests/a.t.sh", lintOf + "tests/run.sh", "tests/run.sh"})

	p = shellProject(nil)
	p.missing = []string{"shellcheck"}
	delete(p.there, "tests/run.sh")
	expect(t, "no tools", p, p.stacked(t, "local", nil, "shell"), verify.Blocked,
		[]string{lintLine + "skip (shellcheck not found)", testsLine + "skip (not found or not executable)"}, nil)
}

// A check that was killed, ran out of time or says a test did not finish is neither a pass nor a skip.
func TestShellACheckThatDidNotFinish(t *testing.T) {
	t.Parallel()
	const lint = lintLine + "pass (shellcheck 0.10.0)"
	for name, c := range map[string]struct {
		line    string
		done    verify.Done
		verdict verify.Verdict
		want    []string
	}{
		"a test":      {"tests/run.sh", verify.Done{Code: 3}, verify.Unfinished, []string{lint, testsLine + "incomplete (a test did not finish)"}},
		"killed":      {"tests/run.sh", verify.Done{Code: 137}, verify.Unfinished, []string{lint, testsLine + "incomplete (killed by signal 9)"}},
		"a signal":    {"tests/run.sh", verify.Done{Code: -1}, verify.Unfinished, []string{lint, testsLine + "incomplete (killed by a signal)"}},
		"it fails":    {"tests/run.sh", verify.Done{Code: 1}, verify.Failed, []string{lint, testsLine + "fail"}},
		"the lint":    {lintOf + "b.sh", verify.Done{Code: 1}, verify.Failed, []string{lintLine + "fail (shellcheck 0.10.0)", testsLine + "pass"}},
		"lint killed": {lintOf + "a.sh", verify.Done{Code: -1}, verify.Unfinished, []string{lintLine + "incomplete (killed by a signal, shellcheck 0.10.0)", testsLine + "pass"}},
		"lint late":   {lintOf + "a.sh", verify.Done{Code: -1, Late: true}, verify.TimedOut, []string{lintLine + "incomplete (out of time)", testsLine + "incomplete (out of time)"}},
		"the question": {"shellcheck --version", verify.Done{Code: -1, Late: true}, verify.TimedOut,
			[]string{lintLine + "incomplete (out of time)", testsLine + "incomplete (out of time)"}},
	} {
		p := shellProject(nil)
		p.answer = shellSays(map[string]verify.Done{c.line: c.done})
		report := p.stacked(t, "local", nil, "shell")
		if !slices.Equal(report.Lines(), c.want) || report.Verdict != c.verdict {
			t.Errorf("%s: %s %q, want %s %q", name, report.Verdict, report.Lines(), c.verdict, c.want)
		}
	}

	// The question which files are there was killed: nothing is taken for missing.
	p := shellProject(nil)
	p.answer = func(line string) verify.Done {
		if strings.HasPrefix(line, "/bin/sh -c for ") {
			return verify.Done{Code: 137}
		}
		return verify.Done{}
	}
	report := p.stacked(t, "local", nil, "shell")
	if report.Verdict != verify.Unfinished || strings.Contains(strings.Join(report.Lines(), " "), "not found") {
		t.Errorf("%s %q", report.Verdict, report.Lines())
	}
}

func TestShellNarrowsAsJigDoes(t *testing.T) {
	t.Parallel()
	const left = ", full set left to CI)"
	const clean = lintLine + "pass (shellcheck 0.10.0, scope: 1 files)"
	const noScript = lintLine + "skip (scope: no changed shell scripts)"
	noTest := testsLine + "skip (scope: no changed file maps to a test)"
	ran := func(filters int) string {
		if filters == 1 {
			return testsLine + "pass (scope: 1 filters)"
		}
		return testsLine + "pass (scope: 2 filters)"
	}
	for name, c := range map[string]struct {
		changed []string
		extra   map[string]string
		lines   []string
		ran     []string
	}{
		"its own test":   {changed: []string{"a.sh"}, lines: []string{clean, ran(1)}, ran: []string{lintOf + "a.sh", "tests/run.sh a::"}},
		"a test file":    {changed: []string{"tests/a.t.sh"}, lines: []string{clean, ran(1)}, ran: []string{lintOf + "tests/a.t.sh", "tests/run.sh a::"}},
		"no test":        {changed: []string{"b.sh"}, lines: []string{clean, testsLine + "skip (scope: not narrowable" + left}, ran: []string{lintOf + "b.sh"}},
		"the runner":     {changed: []string{"tests/run.sh"}, lines: []string{clean, testsLine + "skip (scope: not narrowable" + left}, ran: []string{lintOf + "tests/run.sh"}},
		"all beside one": {changed: []string{"a.sh", "b.sh"}, lines: []string{lintLine + "pass (shellcheck 0.10.0, scope: 2 files)", testsLine + "pass (scope: 1 filters, full set left to CI)"}, ran: []string{lintOf + "a.sh", lintOf + "b.sh", "tests/run.sh a::"}},
		"documents":      {changed: []string{"README.md"}, lines: []string{noScript, noTest}},
		"a deleted one":  {changed: []string{"docs/gone.sh"}, lines: []string{noScript, noTest}},
		"the map": {changed: []string{"b.sh"}, extra: map[string]string{".ai/verify/shell.map": "b.sh test_one test_two\n"},
			lines: []string{clean, ran(2)}, ran: []string{lintOf + "b.sh", "tests/run.sh test_one", "tests/run.sh test_two"}},
		"the map says no": {changed: []string{"b.sh"}, extra: map[string]string{".ai/verify/shell.map": "b.sh -\n"},
			lines: []string{clean, noTest}, ran: []string{lintOf + "b.sh"}},
		"no such test": {changed: []string{"b.sh"}, extra: map[string]string{".ai/verify/shell.map": "b.sh nope::\n"},
			lines: []string{clean, testsLine + "skip (scope: filter 'nope::' selects no tests" + left}, ran: []string{lintOf + "b.sh"}},
		"a filter that is an option": {changed: []string{"b.sh"}, extra: map[string]string{".ai/verify/shell.map": "b.sh -x\n"},
			lines: []string{clean, testsLine + "skip (scope: not narrowable" + left}, ran: []string{lintOf + "b.sh"}},
		".shellcheckrc": {changed: []string{".shellcheckrc"}, extra: map[string]string{".shellcheckrc": ""},
			lines: []string{lintLine + "skip (scope: .shellcheckrc changed; whole script set, full set left to CI)", noTest}},
	} {
		p := shellProject(c.extra)
		expect(t, name, p, p.stacked(t, "ci", c.changed, "shell"), verify.Passed, c.lines, c.ran)
	}
}

// The suite is told its scope; of several filters the worst answer decides.
func TestShellTheSuiteUnderAScope(t *testing.T) {
	t.Parallel()
	both := map[string]string{".ai/verify/shell.map": "b.sh test_one test_two\n"}
	p := shellProject(nil)
	p.stacked(t, "ci", []string{"a.sh"}, "shell")
	var suite *verify.Command
	for i := range p.got {
		if p.got[i].Args[0] == "tests/run.sh" {
			suite = &p.got[i]
		}
	}
	if suite == nil || !slices.Contains(suite.Env, "JIG_VERIFY_SCOPE=changed") || string(suite.Files["JIG_VERIFY_FILES"]) != "a.sh\n" {
		t.Errorf("%+v", suite)
	}
	for name, c := range map[string]struct {
		first, second int
		want          string
	}{
		"one did not finish": {1, 3, testsLine + "incomplete (a test did not finish, scope: 2 filters)"},
		"one failed":         {1, 0, testsLine + "fail (scope: 2 filters)"},
		"one was killed":     {0, 143, testsLine + "incomplete (killed by signal 15, scope: 2 filters)"},
	} {
		p = shellProject(both)
		p.answer = shellSays(map[string]verify.Done{"tests/run.sh test_one": {Code: c.first}, "tests/run.sh test_two": {Code: c.second}})
		report := p.stacked(t, "ci", []string{"b.sh"}, "shell")
		if got := report.Lines(); len(got) != 2 || got[1] != c.want {
			t.Errorf("%s: %q, want %q", name, got, c.want)
		}
	}
}

// A name with control characters is one argument and stays on its line in a note.
func TestShellNamesAreNoShellText(t *testing.T) {
	t.Parallel()
	name := "-a b;rm.sh"
	p := shellProject(map[string]string{name: ""})
	p.stacked(t, "ci", []string{name}, "shell")
	var lint []string
	for _, c := range p.got {
		if !c.Question && c.Args[0] == "shellcheck" {
			lint = c.Args
		}
	}
	if want := []string{"shellcheck", "-s", "bash", "-e", "SC1091", "./-a b;rm.sh"}; !slices.Equal(lint, want) {
		t.Errorf("%q, want %q", lint, want)
	}
	p = shellProject(map[string]string{".ai/verify/shell.map": "b.sh x\x01y\n"})
	report := p.stacked(t, "ci", []string{"b.sh"}, "shell")
	want := testsLine + `skip (scope: filter '"x\x01y"' selects no tests, full set left to CI)`
	if got := report.Lines(); len(got) != 2 || got[1] != want {
		t.Errorf("%q, want %q", got, want)
	}
}
