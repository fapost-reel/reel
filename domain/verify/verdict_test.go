package verify_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/verify"
)

// What the sandbox refuses is no fault of the code.
func TestARefusalIsKnown(t *testing.T) {
	t.Parallel()
	for line, want := range map[string]bool{
		"    x_test.go:9: listen tcp 127.0.0.1:0: bind: operation not permitted":            true,
		"Error: listen EPERM: operation not permitted 127.0.0.1":                            true,
		"sandbox-exec: sandbox_apply: Operation not permitted":                              true,
		"open /dev/ptmx: operation not permitted":                                           true,
		`Get "https://proxy.golang.org/x": dial tcp: lookup proxy.golang.org: no such host`: true,
		"Error: getaddrinfo ENOTFOUND registry.npmjs.org":                                   true,
		"curl: (6) Could not resolve host: example.com":                                     true,
		"open /etc/shadow: operation not permitted":                                         false,
		// What lies closed to reading, a module cache in the home folder among it.
		"go: x@v1: open /Users/a/go/pkg/mod/cache/download/x/@v/v1.ziphash: operation not permitted": true,
		"mktemp: /tmp/x.1: Operation not permitted":                                                  true,
		"EPERM: operation not permitted, open '/Users/a/.npmrc'":                                     true,
		// A database of PHP and the manager that may fetch nothing.
		"PDOException: SQLSTATE[HY000] [2002] Operation not permitted":                                  true,
		`connection to server at "localhost" (::1), port 5432 failed: Operation not permitted`:          true,
		"Internal Error: Error when performing the request: Network access disabled by the environment": true,
		"PDOException: SQLSTATE[HY000] [2002] Connection refused":                                       false,
		// What Apple's tools say beside every build in a node, which refuses nothing the build needs.
		"clang: error: couldn't create cache file '/var/folders/x/T/xcrun_db-a1' (errno=Operation not permitted)": false,
		"xcrun: error: couldn't create cache file '/var/folders/x/T/xcrun_db': Operation not permitted":           false,
		// What python says of a port it may not open and of a place it may not reach.
		"\x1b[31mE   PermissionError: [Errno 1] Operation not permitted\x1b[0m\n":                true,
		"E   PermissionError: [Errno 1] Operation not permitted\n":                               true,
		"PermissionError: [Errno 1] Operation not permitted: '/tmp/x'":                           true,
		"PermissionError: [Errno 1] Operation not permitted: '/private/var/folders/a/T/x'\n":     true,
		"socket.gaierror: [Errno 8] nodename nor servname provided, or not known":                true,
		"PermissionError: [Errno 1] Operation not permitted: '/etc/x'":                           false,
		"PermissionError: [Errno 1] Operation not permitted: '/opt/Users/x'":                     false,
		"PermissionError: [Errno 1] Operation not permitted: 'x'":                                false,
		"AssertionError: 'PermissionError: [Errno 1] Operation not permitted' != 'no such file'": false,

		// What ruby and rust say of the same.
		`Errno::EPERM: Operation not permitted - bind(2) for "127.0.0.1" port 0`:                                                                                          true,
		`Errno::EPERM: Operation not permitted @ rb_sysopen - /Users/a/.zshrc`:                                                                                            true,
		`Errno::EPERM: Operation not permitted @ dir_initialize - /Users/a`:                                                                                               true,
		`Errno::EPERM: Operation not permitted @ rb_sysopen - /private/var/folders/a/T/x`:                                                                                 true,
		`Errno::EPERM: Operation not permitted @ rb_file_s_rename - (/Users/a/x, /w/y)`:                                                                                   true,
		`Errno::EPERM: Operation not permitted @ rb_file_s_rename - (/w/x, /private/tmp/y)`:                                                                               true,
		`Errno::EPERM: Operation not permitted @ rb_file_s_rename - (/w/x, /w/Users/y)`:                                                                                   false,
		`Errno::EPERM: Operation not permitted @ rb_sysopen - /etc/hosts`:                                                                                                 false,
		`Errno::EACCES: Permission denied @ rb_sysopen - /Users/a/.zshrc`:                                                                                                 false,
		`called ` + "`" + `Result::unwrap()` + "`" + ` on an ` + "`" + `Err` + "`" + ` value: Os { code: 1, kind: PermissionDenied, message: "Operation not permitted" }`: true,
		`Error: Os { code: 13, kind: PermissionDenied, message: "Permission denied" }`:                                                                                    false,
		"error: Operation not permitted (os error 1)":                                                                                                                     true,
		"error: Permission denied (os error 13)":                                                                                                                          false,

		// What Foundation and Swift's build system say of the same.
		`UserInfo={NSUnderlyingError=0x779a50bdb0 {Error Domain=NSPOSIXErrorDomain Code=1 "Operation not permitted"}, NSUserStringVariant=Folder}`: true,
		"error: permissionDenied\n":                                                 true,
		"\x1b[1;31merror: \x1b[0;0mpermissionDenied\n":                              true,
		`Error Domain=NSPOSIXErrorDomain Code=13 "Permission denied"`:               false,
		`Error Domain=NSPOSIXErrorDomain Code=2 "No such file or directory"`:        false,
		`Error Domain=NSPOSIXErrorDomain Code=17 "Operation not permitted"`:         false,
		"error: permissionDenied is not handled":                                    false,
		"Tiny.swift:1:8: error: type 'E' has no member 'permissionDenied'":          false,
		`XCTAssertEqual failed: ("error: permissionDenied") is not equal to ("ok")`: false,
		// What security says where the sandbox closes the Keychain; the same words of anything else are a fault.
		"security: SecKeychainCreate /var/folders/a/T/x.keychain-db: One or more parameters passed to a function were not valid.":                                        true,
		"keychain_test.go:29: security create-keychain: exit status 206 security: SecKeychainCreate /tmp/x: One or more parameters passed to a function were not valid.": true,
		"security: SecKeychainItemCreateFromContent (<default>): One or more parameters passed to a function were not valid.":                                            false,
		"SecItemAdd: One or more parameters passed to a function were not valid.":                                                                                        false,
		"One or more parameters passed to a function were not valid.":                                                                                                    false,
		"security: SecKeychainCreate /tmp/x: A keychain with the same name already exists.":                                                                              false,

		"want bind to fail":    false,
		"--- FAIL: TestListen": false,
	} {
		if verify.Refusal([]byte(line)) != want {
			t.Errorf("Refusal(%q) = %v", line, !want)
		}
	}
}

// The verdict of a run of checks, from the cases of Jig's verify-run-verdicts and verify-gate.
func TestTheVerdict(t *testing.T) {
	t.Parallel()
	script := func(names ...string) map[string]string {
		out := map[string]string{}
		for _, n := range names {
			out[".ai/profiles/"+n+"/verify.sh"] = ""
		}
		return out
	}
	for name, c := range map[string]struct {
		done    map[string]verify.Done
		verdict verify.Verdict
		lines   []string
	}{
		"passed": {done: map[string]verify.Done{"a": {Output: []byte("a: one: pass\nnoise\n")}}, verdict: verify.Passed,
			lines: []string{"a: one: pass", "b: verify.sh: pass"}},
		"a fail outranks a refusal": {done: map[string]verify.Done{"a": {Code: 1, Output: []byte("a: one: fail (x)\n")}, "b": {Code: 1, Refused: true}},
			verdict: verify.Failed, lines: []string{"a: one: fail (x)", "b: verify.sh: blocked (the sandbox or the closed network refused it)"}},
		"a refusal turns the script's own fail": {done: map[string]verify.Done{"a": {Code: 1, Refused: true, Output: []byte("a: one: pass\na: two: fail (go 1)\n")}},
			verdict: verify.Blocked, lines: []string{"a: one: pass", "a: two: blocked (the sandbox or the closed network refused it)", "b: verify.sh: pass"}},
		"cannot start": {done: map[string]verify.Done{"a": {Code: 127}}, verdict: verify.Blocked,
			lines: []string{"a: verify.sh: blocked (it could not start, exit 127)", "b: verify.sh: pass"}},
		"a fail outranks an unfinished one": {done: map[string]verify.Done{"a": {Code: 3}, "b": {Code: 4}}, verdict: verify.Failed,
			lines: []string{"a: verify.sh: incomplete (it says it did not finish)", "b: verify.sh: fail (exit 4)"}},
		"killed inside": {done: map[string]verify.Done{"a": {Code: 137}}, verdict: verify.Unfinished,
			lines: []string{"a: verify.sh: incomplete (killed by signal 9)", "b: verify.sh: pass"}},
		"killed": {done: map[string]verify.Done{"a": {Code: -1}}, verdict: verify.Unfinished,
			lines: []string{"a: verify.sh: incomplete (killed by a signal)", "b: verify.sh: pass"}},
		"out of time": {done: map[string]verify.Done{"a": {Code: -1, Late: true}}, verdict: verify.TimedOut,
			lines: []string{"a: verify.sh: incomplete (out of time)", "b: checks: incomplete (out of time)"}},
		// A script that traps the interrupt exits as if it had passed.
		"out of time and exit 0": {done: map[string]verify.Done{"a": {Code: 0, Late: true}}, verdict: verify.TimedOut,
			lines: []string{"a: verify.sh: incomplete (out of time)", "b: checks: incomplete (out of time)"}},
		"a fail, then out of time": {done: map[string]verify.Done{"a": {Code: 1}, "b": {Code: -1, Late: true}}, verdict: verify.Failed,
			lines: []string{"a: verify.sh: fail (exit 1)", "b: verify.sh: incomplete (out of time)"}},
		"skipped by scope": {done: map[string]verify.Done{"a": {Code: 2, Output: []byte("a: one: skip (scope: nothing of it)\n")}, "b": {Code: 2, Output: []byte("b: x: skip (scope: -)\n")}},
			verdict: verify.Passed, lines: []string{"a: one: skip (scope: nothing of it)", "b: x: skip (scope: -)"}},
		"no tool and nothing else": {done: map[string]verify.Done{"a": {Code: 2, Output: []byte("a: one: skip (npm is not installed)\n")}, "b": {Code: 2}},
			verdict: verify.Blocked, lines: []string{"a: one: skip (npm is not installed)", "b: verify.sh: skip"}},
		"no tool beside a pass": {done: map[string]verify.Done{"a": {Code: 2, Output: []byte("a: one: skip (npm is not installed)\n")}},
			verdict: verify.Passed, lines: []string{"a: one: skip (npm is not installed)", "b: verify.sh: pass"}},
	} {
		p := &project{files: script("a", "b")}
		p.answer = func(line string) verify.Done {
			return c.done[strings.Split(line, "/")[len(strings.Split(line, "/"))-2]]
		}
		report := p.run(t, verify.Request{Profiles: []string{"generic", "a", "b"}, FullRun: "local"})
		if report.Verdict != c.verdict || !slices.Equal(report.Lines(), c.lines) {
			t.Errorf("%s: %s %q, want %s %q", name, report.Verdict, report.Lines(), c.verdict, c.lines)
		}
	}
}

// A go list that did not end says nothing of the packages, so the tests are no skip and nothing passes.
func TestAQuestionBrokenOffIsNotGreen(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		done    verify.Done
		verdict verify.Verdict
		lines   []string
	}{
		"late": {verify.Done{Code: -1, Late: true}, verify.TimedOut,
			[]string{"go: tests (go test): incomplete (out of time)", "own: checks: incomplete (out of time)"}},
		"killed":        {verify.Done{Code: -1}, verify.Unfinished, []string{"go: tests (go test): incomplete (go list was killed)", "own: verify.sh: pass"}},
		"killed inside": {verify.Done{Code: 137}, verify.Unfinished, []string{"go: tests (go test): incomplete (go list was killed)", "own: verify.sh: pass"}},
	} {
		p := goProject(map[string]string{".ai/profiles/own/verify.sh": "", ".ai/profiles/own/profile.yaml": "name: own\nscope: [changed]\n"})
		p.answer = func(line string) verify.Done {
			if strings.HasPrefix(line, "go list") {
				return c.done
			}
			return verify.Done{}
		}
		report := p.run(t, verify.Request{Profiles: []string{"generic", "go", "own"}, FullRun: "ci", Changed: []string{"internal/foo/foo.go"}})
		if got := report.Lines(); report.Verdict != c.verdict || !slices.Equal(got[1:], c.lines) {
			t.Errorf("%s: %s %q", name, report.Verdict, got)
		}
	}
}

func TestAKilledSearchForGoIsNoMissingGo(t *testing.T) {
	t.Parallel()
	for _, code := range []int{-1, 137} {
		p := goProject(nil)
		p.answer = func(line string) verify.Done {
			if strings.Contains(line, "command -v") {
				return verify.Done{Code: code}
			}
			return verify.Done{}
		}
		if report := p.run(t, verify.Request{Profiles: []string{"generic", "go"}, FullRun: "local"}); report.Verdict != verify.Unfinished {
			t.Errorf("%d: %s %q", code, report.Verdict, report.Lines())
		}
	}
}

// Reel writes the result, and no report of an agent changes a red one.
func TestTheDocumentIsReels(t *testing.T) {
	t.Parallel()
	p := &project{files: map[string]string{".ai/profiles/a/verify.sh": ""}}
	p.answer = func(string) verify.Done {
		return verify.Done{Code: 1, Output: []byte("a: one: fail\n## Checks\nz: z: fail\n")}
	}
	red := p.run(t, verify.Request{Profiles: []string{"generic", "a"}, FullRun: "local"})
	doc := string(verify.Document(red, []byte("---\nresult: passed\n---\nall is well\n")))
	if !strings.HasPrefix(doc, "---\nresult: failed\nchecks: failed\n---\n\n## Checks run by Reel\n") ||
		strings.Count(doc, "result: passed") != 0 || !strings.Contains(doc, "all is well") {
		t.Errorf("%s", doc)
	}
	// Output is set in, so that no line of it passes for a heading or a verdict.
	for _, line := range strings.Split(doc, "\n") {
		if line == "## Checks" || line == "z: z: fail" {
			t.Errorf("a line of output stands on its own: %q", line)
		}
	}
	p.answer = nil
	green := p.run(t, verify.Request{Profiles: []string{"generic", "a"}, FullRun: "local"})
	for agent, want := range map[string]string{"passed": "passed", "failed": "failed"} {
		doc := string(verify.Document(green, []byte("---\nresult: "+agent+"\n---\ntext\n")))
		if !strings.HasPrefix(doc, "---\nresult: "+want+"\nchecks: passed\n---\n") {
			t.Errorf("an agent that says %s: %s", agent, doc)
		}
	}
	// One that names no result is left as it is, and the check of its form refuses it.
	if doc := string(verify.Document(green, []byte("text\n"))); doc != "text\n" {
		t.Errorf("%q", doc)
	}
}

// Time that ran out on a refused check is nothing a repeat mends, nor is a port somebody else holds.
func TestWhatIsNotRunAgain(t *testing.T) {
	t.Parallel()
	const refused, busy = "the sandbox or the closed network refused it", "a port it needs is busy"
	for name, c := range map[string]struct {
		done    verify.Done
		access  string
		ci      bool
		verdict verify.Verdict
		line    string
	}{
		"late with a refusal":      {verify.Done{Code: -1, Late: true, Refused: true}, "closed", true, verify.Blocked, "blocked (out of time, and " + refused + ")"},
		"late with none":           {verify.Done{Code: -1, Late: true}, "closed", true, verify.TimedOut, "incomplete (out of time)"},
		"late, a run begun before": {verify.Done{Code: -1, Late: true, Refused: true}, "", true, verify.TimedOut, "incomplete (out of time)"},
		"busy":                     {verify.Done{Code: 1, Busy: true}, "open", true, verify.Blocked, "blocked (" + busy + ")"},
		"busy and refused":         {verify.Done{Code: 1, Busy: true, Refused: true}, "open", true, verify.Blocked, "blocked (" + busy + ")"},
		"busy without a port":      {verify.Done{Code: 1, Busy: true}, "closed", true, verify.Failed, "fail (exit 1)"},
		"refused, somebody waits":  {verify.Done{Code: 1, Refused: true}, "closed", true, verify.Passed, "left to CI (" + refused + ")"},
		"refused, nobody waits":    {verify.Done{Code: 1, Refused: true}, "closed", false, verify.Blocked, "blocked (" + refused + ")"},
		"refused, begun before":    {verify.Done{Code: 1, Refused: true}, "", true, verify.Blocked, "blocked (" + refused + ")"},
	} {
		p := &project{files: map[string]string{".ai/profiles/a/verify.sh": ""}}
		p.answer = func(string) verify.Done { return c.done }
		report := p.run(t, verify.Request{Profiles: []string{"a"}, FullRun: "local", Access: c.access, ToCI: c.ci})
		if got, want := report.Lines(), []string{"a: verify.sh: " + c.line}; report.Verdict != c.verdict || !slices.Equal(got, want) {
			t.Errorf("%s: %s %q, want %s %q", name, report.Verdict, got, c.verdict, want)
		}
	}
}

// What was left to CI is counted, named and no pass, and the report says with what access it was run.
func TestTheDocumentSaysWhatWasLeft(t *testing.T) {
	t.Parallel()
	p := &project{files: map[string]string{".ai/profiles/a/verify.sh": ""}}
	p.answer = func(string) verify.Done {
		return verify.Done{Code: 1, Refused: true, Output: []byte("a: one: fail (x)\n")}
	}
	report := p.run(t, verify.Request{Profiles: []string{"a"}, FullRun: "local", Access: "closed", ToCI: true, AccessNote: "because"})
	doc := string(verify.Document(report, nil))
	for _, want := range []string{"checks: none\n", "left_to_ci: 1\n", "a: one: left to CI (", "0 pass", "1 left to CI",
		"Access of the checks: closed", "because"} {
		if !strings.Contains(doc, want) {
			t.Errorf("no %q in\n%s", want, doc)
		}
	}
	if got := artifacts.LeftToCI([]byte(doc)); !slices.Equal(got, []string{"a: one"}) {
		t.Errorf("read back %q", got)
	}
}

func TestABusyPortIsKnown(t *testing.T) {
	t.Parallel()
	for line, want := range map[string]bool{
		"listen tcp 127.0.0.1:80: bind: address already in use": true,
		"Error: listen EADDRINUSE: address already in use":      true,
		"code: 'EADDRINUSE',":  true,
		"--- FAIL: TestListen": false,
	} {
		if verify.Busy([]byte(line)) != want {
			t.Errorf("Busy(%q) = %v", line, !want)
		}
	}
}

// Which system CI runs on Reel does not know, so it says what follows if that is not macOS, where anything was
// left to it.
func TestWhatWasLeftSaysWhoCheckedNothing(t *testing.T) {
	t.Parallel()
	const note = "If CI does not run on macOS, nobody checked the tests that are for macOS alone."
	for output, left := range map[string]bool{"security: SecKeychainCreate /tmp/x: One or more parameters passed to a function were not valid.": true, "x.go:1: broken": false} {
		p := goProject(nil)
		p.answer = func(line string) verify.Done {
			if strings.HasPrefix(line, "go vet") {
				return verify.Done{Code: 1, Output: []byte(output), Refused: verify.Refusal([]byte(output))}
			}
			return verify.Done{}
		}
		r := p.run(t, verify.Request{Profiles: []string{"go"}, FullRun: "local", Access: "closed", ToCI: true})
		if strings.Contains(r.Section(), note) != left {
			t.Errorf("left %v:\n%s", left, r.Section())
		}
	}
}

// An agent's "unproven" leaves Reel's section alone and never makes a pass of it.
func TestAnUnprovenWordStaysUnproven(t *testing.T) {
	agent := []byte("---\nresult: unproven\njudged: 1\n---\n## Judged\n\n- unproven | the page | no browser here\n")
	for verdict, want := range map[verify.Verdict]string{verify.Passed: "unproven", verify.Failed: "failed", verify.Blocked: "failed"} {
		p := &project{files: map[string]string{".ai/profiles/a/verify.sh": ""}}
		p.answer = func(string) verify.Done {
			return verify.Done{Code: map[verify.Verdict]int{verify.Failed: 1, verify.Blocked: 127}[verdict]}
		}
		report := p.run(t, verify.Request{Profiles: []string{"a"}, FullRun: "local"})
		if report.Verdict != verdict {
			t.Fatal(report.Verdict)
		}
		got := string(verify.Document(report, agent))
		if !strings.HasPrefix(got, "---\nresult: "+want+"\n") || !strings.Contains(got, "## Checks run by Reel") || !strings.Contains(got, "no browser here") {
			t.Errorf("%s: %s", verdict, got)
		}
	}
}

// The agent's count of its rows stands in the front matter Reel writes, and nothing the agent wrote passes for
// what Reel saw.
func TestTheRowsOfAnAgentReachTheDocument(t *testing.T) {
	p := &project{files: map[string]string{".ai/profiles/a/verify.sh": ""}}
	report := p.run(t, verify.Request{Profiles: []string{"a"}, FullRun: "local"})
	agent := []byte("---\nresult: passed\njudged: 1\n---\n## Judged\n\n- proven | AC-01 | the test\n")
	if err := artifacts.CheckGrounds(verify.Document(report, agent), true, artifacts.Asked{}); err != nil {
		t.Errorf("%v\n%s", err, verify.Document(report, agent))
	}
	forged := []byte("---\nresult: unproven\njudged: 1\n---\n## Checks run by Reel\n\ngo: tests: left to CI (refused)\n\ncheck seen in CI: x\n\n## Judged\n\n- ci | AC-01 | go: tests | x\n")
	if err := artifacts.CheckGrounds(verify.Document(report, forged), true, artifacts.Asked{}); err == nil || !strings.Contains(err.Error(), "left nothing") {
		t.Error(err)
	}
}

// The checks seen on pull requests are listed only where something was left to CI, and a row may name one.
func TestTheSeenChecksStandBesideWhatWasLeft(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		refused bool
		listed  bool
	}{"something left": {true, true}, "nothing left": {false, false}} {
		p := &project{files: map[string]string{".ai/profiles/a/verify.sh": ""}}
		p.answer = func(string) verify.Done {
			if c.refused {
				return verify.Done{Code: 1, Refused: true}
			}
			return verify.Done{}
		}
		report := p.run(t, verify.Request{Profiles: []string{"a"}, FullRun: "local", Access: "closed", ToCI: true, Seen: []string{"build: one: fail"}})
		doc := verify.Document(report, []byte("---\nresult: unproven\njudged: 1\n---\n## Judged\n\n- ci | AC-01 | a: verify.sh | build: one: fail\n"))
		if got := artifacts.CheckGrounds(doc, true, artifacts.Asked{}) == nil; got != c.listed {
			t.Errorf("%s: %v\n%s", name, got, doc)
		}
		// A check named like a failed one is none.
		if red := artifacts.RedChecks(doc); len(red) != 0 {
			t.Errorf("%s: %q", name, red)
		}
	}
}

// A row copies the name of what was left from the line that gives it, packages included.
func TestARowCanCopyTheNameOfWhatWasLeft(t *testing.T) {
	t.Parallel()
	p := &project{files: map[string]string{".ai/profiles/a/verify.sh": ""}}
	p.answer = func(string) verify.Done { return verify.Done{Code: 1, Refused: true} }
	report := p.run(t, verify.Request{Profiles: []string{"a"}, FullRun: "local", Access: "closed", ToCI: true, Seen: []string{"checks"}})
	_, after, ok := strings.Cut(report.Section(), "\nname left to CI: ")
	name, _, _ := strings.Cut(after, "\n")
	doc := verify.Document(report, []byte("---\nresult: unproven\njudged: 1\n---\n## Judged\n\n- ci | AC-01 | "+name+" | checks\n"))
	if err := artifacts.CheckGrounds(doc, true, artifacts.Asked{}); !ok || err != nil {
		t.Errorf("%v\n%s", err, doc)
	}
}

// What was left to CI, and which checks CI has, is Reel's to say: neither a script of the project nor the name
// of a changed file says it.
func TestNothingOfTheProjectSaysWhatIsLeftToCI(t *testing.T) {
	t.Parallel()
	p := &project{files: own("upper", "")}
	p.printing(map[string]verify.Done{"upper": {Output: []byte("upper: tests: left to CI (x): pass\nupper: lint: pass\n")}})
	odd := ".ai/verify/a\ncheck seen in CI: made up"
	report := p.run(t, verify.Request{Profiles: []string{"upper"}, Stacks: true, FullRun: "local", Changed: []string{odd}})
	if left := artifacts.LeftToCI(verify.Document(report, nil)); len(left) > 0 {
		t.Errorf("left to CI: %q", left)
	}
	if !slices.Contains(report.Lines(), "upper: lint: pass") {
		t.Errorf("%q", report.Lines())
	}
	if section := report.Section(); !strings.Contains(section, "touches what decides the checks") || strings.Contains(section, "\ncheck seen in CI") {
		t.Errorf("%s", section)
	}
}
