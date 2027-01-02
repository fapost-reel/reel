package verify_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/fapost-reel/reel/domain/verify"
)

const (
	saidNo    = "mktemp: mkstemp failed on /var/folders/x/T/tmp.1: Operation not permitted\n"
	saidBusy  = "listen tcp 127.0.0.1:4747: bind: address already in use\n"
	saidFault = "resources/js/pages/Board.vue(35,7): error TS6133: 'keep' is declared but never read.\n"
)

// ended is a script that wrote said and ended with code, judged as the runtime judges its output.
func ended(code int, said string) verify.Done {
	done := verify.Done{Code: code, Output: []byte(said)}
	for line := range strings.Lines(said) {
		done.Refused = done.Refused || verify.Refusal([]byte(line))
		done.Busy = done.Busy || verify.Busy([]byte(line))
	}
	return done
}

// A refusal and a busy port are of the check that met them: a fault beside them is a fault.
func TestARefusalIsOfTheCheckThatMetIt(t *testing.T) {
	t.Parallel()
	const (
		left    = "left to CI (the sandbox or the closed network refused it)"
		blocked = "blocked (the sandbox or the closed network refused it)"
		held    = "blocked (a port it needs is busy)"
	)
	closed, alone := verify.Request{Access: "closed", ToCI: true}, verify.Request{Access: "closed"}
	open := verify.Request{Access: "open", ToCI: true}
	for name, c := range map[string]struct {
		req     verify.Request
		said    string
		verdict verify.Verdict
		lines   []string
	}{
		// What the run of REEL-47 met.
		"a fault before a refusal": {closed, saidFault + "own: types: fail\n" + saidNo + "own: tests: fail (no temporary file)\nown: build: pass\n",
			verify.Failed, []string{"own: types: fail", "own: tests: " + left, "own: build: pass"}},
		"a fault after a refusal": {closed, saidNo + "own: tests: fail\n" + saidFault + "own: types: fail (vue-tsc)\n",
			verify.Failed, []string{"own: tests: " + left, "own: types: fail (vue-tsc)"}},
		"nobody waits for CI": {alone, saidFault + "own: types: fail\n" + saidNo + "own: tests: fail\n",
			verify.Failed, []string{"own: types: fail", "own: tests: " + blocked}},
		"refused in a check that passed": {closed, saidNo + "own: one: pass\n" + saidFault + "own: two: fail\n",
			verify.Failed, []string{"own: one: pass", "own: two: fail"}},
		"both refused": {closed, saidNo + "own: one: fail\n" + saidNo + "own: two: fail\n",
			verify.Passed, []string{"own: one: " + left, "own: two: " + left}},
		"a refusal among other words": {closed, "1 test ran\n" + saidNo + "it failed\nown: one: fail\n",
			verify.Passed, []string{"own: one: " + left}},
		"the line itself tells it": {closed, saidFault + "own: one: fail (bind: operation not permitted)\n",
			verify.Passed, []string{"own: one: " + left}},
		// What the first run of REEL-47 met: a check that wrote nothing met nothing.
		"a silent fault before a refusal": {closed, "own: types: fail (no node_modules)\n" + saidNo + "own: tests: fail\n",
			verify.Failed, []string{"own: types: fail (no node_modules)", "own: tests: " + left}},
		"a silent fault after a fault": {closed, saidFault + "own: one: fail\nown: two: fail (no tool)\n" + saidNo + "own: tests: fail\n",
			verify.Failed, []string{"own: one: fail", "own: two: fail (no tool)", "own: tests: " + left}},
		"a skip first and a count last": {closed, "own: lint: skip (scope: none)\n" + saidFault + "own: types: fail\n" + saidNo + "own: tests: fail\n2 checks failed\n",
			verify.Failed, []string{"own: lint: skip (scope: none)", "own: types: fail", "own: tests: " + left}},
		// Which check was refused is not told here, so none is taken for a fault.
		"a silent pass first and a count last": {closed, "own: lint: pass\n" + saidFault + "own: types: fail\n" + saidNo + "own: tests: fail\n2 checks failed\n",
			verify.Passed, []string{"own: lint: pass", "own: types: " + left, "own: tests: " + left}},
		"lines at the end": {closed, saidFault + saidNo + "own: one: fail\n\nown: two: fail\n\n",
			verify.Passed, []string{"own: one: " + left, "own: two: " + left}},
		"lines at the end of a group": {closed, "1 test ran\nown: one: pass\n" + saidNo + "own: two: fail\nown: three: fail\n",
			verify.Passed, []string{"own: one: pass", "own: two: " + left, "own: three: " + left}},
		"a refusal under the first line": {closed, "own: one: fail\n" + saidNo + "own: two: fail\n" + saidFault,
			verify.Passed, []string{"own: one: " + left, "own: two: " + left}},
		"a refusal under the last line": {closed, "own: one: fail\n" + saidFault + "own: two: fail\n" + saidNo,
			verify.Passed, []string{"own: one: " + left, "own: two: " + left}},
		"no line of a fault": {closed, saidNo + "own: one: pass\n",
			verify.Passed, []string{"own: one: pass", "own: verify.sh: " + left}},
		"a run begun before": {verify.Request{}, saidFault + "own: types: fail\n" + saidNo + "own: tests: fail\n",
			verify.Blocked, []string{"own: types: " + blocked, "own: tests: " + blocked}},
		"a fault before a busy port": {open, saidFault + "own: types: fail\n" + saidBusy + "own: tests: fail\n",
			verify.Failed, []string{"own: types: fail", "own: tests: " + held}},
		"a refusal before a busy port": {open, saidNo + "own: one: fail\n" + saidBusy + "own: two: fail\n",
			verify.Blocked, []string{"own: one: " + left, "own: two: " + held}},
	} {
		p := &project{files: map[string]string{".ai/profiles/own/verify.sh": ""}}
		p.answer = func(string) verify.Done { return ended(1, c.said) }
		c.req.Profiles, c.req.FullRun = []string{"own"}, "local"
		if report := p.run(t, c.req); report.Verdict != c.verdict || !slices.Equal(report.Lines(), c.lines) {
			t.Errorf("%s: %s %q\nwant %s %q", name, report.Verdict, report.Lines(), c.verdict, c.lines)
		}
	}
}

// Of a long output only its beginning and its end are kept, and a check is still told by all it wrote.
func TestARefusalIsKnownWhereTheOutputWasCut(t *testing.T) {
	t.Parallel()
	p := &project{files: map[string]string{".ai/profiles/own/verify.sh": ""}}
	said := saidFault + "own: types: fail\n" + saidNo + "own: tests: fail\nown: build: pass\n"
	p.saw = map[string]string{scriptOf("own"): said}
	p.answer = func(string) verify.Done {
		done := ended(1, said)
		done.Output = []byte(saidFault + "[cut]\nown: build: pass\n")
		return done
	}
	report := p.run(t, verify.Request{Profiles: []string{"own"}, FullRun: "local", Access: "closed", ToCI: true})
	want := []string{"own: types: fail", "own: tests: left to CI (the sandbox or the closed network refused it)", "own: build: pass"}
	if report.Verdict != verify.Failed || !slices.Equal(report.Lines(), want) {
		t.Errorf("%s %q", report.Verdict, report.Lines())
	}
}

// A script that never stops writing lines of passed checks fills no memory, and a fault after them is still seen.
func TestTheLinesOfAScriptAreBounded(t *testing.T) {
	t.Parallel()
	p := &project{files: map[string]string{".ai/profiles/own/verify.sh": ""}}
	p.answer = func(string) verify.Done {
		return ended(1, strings.Repeat("own: file: pass\n", 5000)+saidNo+"own: tests: fail\n"+saidFault+"own: types: fail\n")
	}
	report := p.run(t, verify.Request{Profiles: []string{"own"}, FullRun: "local", Access: "closed", ToCI: true})
	lines := report.Lines()
	if n := len(lines); report.Verdict != verify.Failed || n > 1002 || lines[n-1] != "own: types: fail" || !strings.HasPrefix(lines[n-2], "own: tests: left to CI") {
		t.Errorf("%s, %d lines, the last %q", report.Verdict, n, lines[max(0, n-2):])
	}
	// Nor is a fault lost behind as many checks that were refused.
	p.answer = func(string) verify.Done {
		return ended(1, strings.Repeat(saidNo+"own: tests: fail\n", 1500)+saidFault+"own: types: fail\n")
	}
	report = p.run(t, verify.Request{Profiles: []string{"own"}, FullRun: "local", Access: "closed", ToCI: true})
	lines = report.Lines()
	if n := len(lines); report.Verdict != verify.Failed || n != 1001 || lines[n-1] != "own: types: fail" {
		t.Errorf("after the refused: %s, %d lines, the last %q", report.Verdict, n, lines[max(0, n-1):])
	}
}
