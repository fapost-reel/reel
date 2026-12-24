package verify_test

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/verify"
)

// witnessing is a project whose checks pass and whose runs of one test end as the test says. A run
// of a test is the command that writes a report.
type witnessing struct {
	*project
	// green answers a run in the copy with the change, red one without it.
	green, red runEnd
	runs       []verify.Command
}

// runEnd is how a run ends in a tree at root.
type runEnd func(root string) verify.Done

func (w *witnessing) Run(ctx context.Context, c verify.Command) (verify.Done, error) {
	if !c.Report {
		return w.project.Run(ctx, c)
	}
	w.runs = append(w.runs, c)
	at := root
	if c.Without != nil {
		at = before
	}
	if len(c.Without) > 0 {
		return w.red(at), nil
	}
	return w.green(at), nil
}

// stack is a project of one profile with a test of its own, which passes with the change.
type stack struct {
	profile, test string
	changed       []string
	project       func() *project
	green, red    runEnd
}

const jsTest, phpTest, shTest = "a.test.js", "tests/unit/FooTest.php", "tests/a.t.sh"

func node(runner string) stack {
	manifest := `{"scripts": {"test": "` + runner + `"}, "devDependencies": {"` + runner + `": "1"}}`
	return stack{profile: "node", test: jsTest, changed: []string{"src/a.js", jsTest},
		project: func() *project {
			p := nodeProject(manifest, nil)
			p.there["node_modules"] = "d"
			return p
		},
		green: jest(0, true, "passed"), red: jest(1, false, "failed", "AssertionError: expected 1 to be 2 // Object.is equality\n    at a.test.js:1")}
}

func php(tool, composer string) stack {
	return stack{profile: "php", test: phpTest, changed: []string{"src/Foo.php", phpTest},
		project: func() *project {
			p := phpProject(map[string]string{"composer.json": composer}, tool)
			p.there["vendor"] = "d"
			return p
		},
		green: junit(0, ""), red: junit(1, `<failure type="E">Tests\FooTest::testIt
Failed asserting that 1 matches expected 2.

/w/before/tests/unit/FooTest.php:9</failure>`)}
}

func shell() stack {
	return stack{profile: "shell", test: shTest, changed: []string{"a.sh", shTest},
		project: func() *project { return shellProject(nil) },
		green:   rows(0, "0\t1\ta::test_one"), red: rows(1, "1\t1\ta::test_one")}
}

func stacks() map[string]stack {
	return map[string]stack{"jest": node("jest"), "vitest": node("vitest"),
		"phpunit": php("phpunit", `{"require-dev": {"phpunit/phpunit": "1"}}`), "run.sh": shell()}
}

// jest is a run that leaves jest's JSON of one test of the file, which vitest writes too.
func jest(code int, success bool, status string, messages ...string) runEnd {
	return func(at string) verify.Done {
		return jestOf(code, success, at+"/"+jsTest, "", status, messages...)
	}
}

func jestOf(code int, success bool, file, message, status string, messages ...string) verify.Done {
	assertions := []any{}
	fileStatus := "passed"
	if status != "" {
		assertions = []any{map[string]any{"status": status, "fullName": "a works", "failureMessages": messages}}
	}
	if status == "failed" || message != "" {
		fileStatus = "failed"
	}
	report, _ := json.Marshal(map[string]any{"success": success, "testResults": []any{map[string]any{
		"name": file, "status": fileStatus, "message": message, "assertionResults": assertions}}})
	return verify.Done{Code: code, Report: report}
}

// junit is a run of one test case of the file, with what stands in it.
func junit(code int, inner string) runEnd {
	return func(at string) verify.Done {
		return verify.Done{Code: code, Report: []byte(`<?xml version="1.0"?><testsuites><testsuite name="s"><testsuite name="t">` +
			`<testcase name="testIt" file="` + at + "/" + phpTest + `">` + inner + `</testcase></testsuite></testsuite></testsuites>`)}
	}
}

// pestOf is a failure as Pest writes it: the name of the test and its message with nothing between
// them, and a stack of lines that are not set in.
func pestOf(message string) runEnd {
	const name = "it answers 500 on an Exception"
	return func(string) verify.Done {
		return verify.Done{Code: 1, Report: []byte(`<testsuites><testsuite name="s"><testcase name="` + name + `" file="` + phpTest + `::` + name + `"><failure>` +
			name + strings.ReplaceAll(message, "<", "&lt;") + "\nat tests/Unit/Exception/FooTest.php:512\nat vendor/x/throw.php:500" + `</failure></testcase></testsuite></testsuites>`)}
	}
}

func rows(code int, lines ...string) runEnd {
	return func(string) verify.Done {
		return verify.Done{Code: code, Report: []byte(strings.Join(lines, "\n") + "\n")}
	}
}

func done(d verify.Done) runEnd { return func(string) verify.Done { return d } }

func (s stack) prove(t *testing.T, set ...func(*project, *verify.Request)) (*witnessing, verify.Report) {
	t.Helper()
	p := s.project()
	if _, ok := p.files[s.test]; !ok {
		p.files[s.test] = ""
	}
	w := &witnessing{project: p, green: s.green, red: s.red}
	req := verify.Request{Profiles: []string{"generic", s.profile}, FullRun: "local", Root: root, Before: before,
		Base: strings.Repeat("a", 40), Changed: s.changed, Stacks: true, Proves: true, Evidence: risks(s.test)}
	for _, f := range set {
		f(p, &req)
	}
	report, err := verify.Run(context.Background(), req, p, w)
	if err != nil {
		t.Fatal(err)
	}
	return w, report
}

// line is the one line of the test, which says state and holds every one of words.
func (s stack) line(t *testing.T, name string, r verify.Report, state string, words ...string) {
	t.Helper()
	verdict := map[string]verify.Verdict{"pass": verify.Passed, "skip": verify.Passed, "fail": verify.Failed,
		"blocked": verify.Blocked, "incomplete": verify.Unfinished}[state]
	one(t, name, r, verdict, "risk test: "+s.test+": "+state+" (", words...)
}

func TestEachRunnerIsSeenRedThenGreen(t *testing.T) {
	t.Parallel()
	pest := php("pest", `{"require-dev": {"pestphp/pest": "1", "phpunit/phpunit": "1"}}`)
	pest.green = func(string) verify.Done {
		return verify.Done{Report: []byte(`<testsuites><testsuite name="s"><testcase name="it works" file="` + phpTest + `::it works"/></testsuite></testsuites>`)}
	}
	pest.red = pestOf("Failed asserting that 1 is identical to 2.")
	artisan := php("phpunit", `{"require-dev": {"phpunit/phpunit": "1"}}`)
	plain := artisan.project
	artisan.profile, artisan.project = "laravel", func() *project {
		p := plain()
		p.files[".ai/profiles/laravel/profile.yaml"] = "name: laravel\nextends: php\nchecks.tests.command: php artisan test\n"
		p.files[".ai/profiles/php/profile.yaml"] = phpTable
		return p
	}
	all := stacks()
	all["pest"], all["artisan"] = pest, artisan
	commands := map[string]string{
		"jest":    "node_modules/.bin/jest --runTestsByPath a.test.js --no-watchman --json --outputFile={report}",
		"vitest":  "node_modules/.bin/vitest run a.test.js --reporter=default --reporter=json --outputFile.json={report}",
		"phpunit": "vendor/bin/phpunit " + phpTest + " --log-junit {report}",
		"pest":    "vendor/bin/pest " + phpTest + " --log-junit {report}",
		"artisan": "php artisan test " + phpTest + " --log-junit {report}",
		"run.sh":  "tests/run.sh a::",
	}
	words := map[string]string{"jest": "AssertionError: expected 1 to be 2 // Object.is equality; green with it", "run.sh": "a::test_one",
		"phpunit": "Failed asserting that 1 matches expected 2.; green with it",
		"pest":    "it answers 500 on an Exception Failed asserting that 1 is identical to 2.; green with it"}
	for name, s := range all {
		w, r := s.prove(t)
		s.line(t, name, r, "pass", "red without the change: ", words[name], "green with it)")
		if len(w.runs) != 2 {
			t.Errorf("%s: %d runs", name, len(w.runs))
			continue
		}
		c := w.runs[0]
		if got := strings.Join(c.Args, " "); got != commands[name] {
			t.Errorf("%s: ran %q, want %q", name, got, commands[name])
		}
		if c.Limit != 3*time.Minute || c.Own || c.Dirs["HOME"] == nil {
			t.Errorf("%s: %+v", name, c)
		}
		if name == "run.sh" && (strings.Join(c.Env, " ") != "JIG_TEST_REPORT={report} JIG_VERIFY_SCOPE=changed" ||
			string(c.Files["JIG_VERIFY_FILES"]) != "a.sh\ntests/a.t.sh\n" || c.Keep == nil) {
			t.Errorf("%s: %+v", name, c)
		}
		// jest words a failure of node:assert its own way.
		if name == "jest" {
			s.red = jest(1, false, "failed", "assert.strictEqual(received, expected)\n\nExpected value to strictly be equal to:\n  2")
			_, r = s.prove(t)
			s.line(t, "node:assert in jest", r, "pass", "red without the change: assert.strictEqual")
		}
		// A test that passes without the change too is no proof.
		s.red = s.green
		_, r = s.prove(t)
		s.line(t, name, r, "fail", "never seen red: it passes without the change too")
	}
}

// A failure that shows an absent set-up is no red, whatever kind it is.
func TestADoubtfulFailureIsNoRed(t *testing.T) {
	t.Parallel()
	for _, text := range []string{
		"Cannot find module './new' from 'a.test.js'", "Failed to resolve import \"x\" from \"a.ts\"", "connect ECONNREFUSED",
		"Error: ENOENT: no such file or directory", "thrown: \"Exceeded timeout of 5000 ms for a test.\"", "Test timed out in 5000ms.",
		`Class "App\Foo" not found`, "Call to undefined function helper()", "SQLSTATE[HY000] could not find driver",
		"failed to open stream", "bash: jq: command not found", "FATAL ERROR: JavaScript heap out of memory", "Worker exited unexpectedly",
		"run.sh: NEW: unbound variable", "syntax error near unexpected token", "./x.sh: Permission denied", "mkdir: x: Operation not permitted",
		"./a.sh:source:1: no such file or directory: ./lib.sh", "zsh: can't open input file: b.sh", "a.sh: 1: jq2: not found", "No module named 'foo'",
		// An assertion that wraps an error of code that is not there.
		"Rejected to value: [TypeError: api.reset is not a function]", "to throw error including 'bad' but got '(0 , parse) is not a function'",
		"Received message: \"Cannot read properties of undefined (reading 'x')\"", "got 'added is not defined'",
		"exception of type \"Error\" matches expected exception \"E\". Message was: \"Call to undefined method A::b()\"",
		"The following exception occurred during the last request:", "Undefined constant A::B", "Call to a member function x() on null",
	} {
		s := node("jest")
		s.red = jest(1, false, "failed", "AssertionError: "+text)
		_, r := s.prove(t)
		s.line(t, text, r, "skip", "not proved: ", "absent")
		p := php("phpunit", `{}`)
		p.red = junit(1, "<failure>X::testIt\n"+strings.ReplaceAll(text, "<", "&lt;")+"</failure>")
		_, r = p.prove(t)
		p.line(t, "junit: "+text, r, "skip", "not proved: ", "absent")
		sh := shell()
		sh.red = func(at string) verify.Done {
			d := rows(1, "1\t1\ta::test_one")(at)
			d.Output = []byte("line 3: " + text + "\n")
			return d
		}
		_, r = sh.prove(t)
		sh.line(t, "shell: "+text, r, "skip", "not proved: ", "absent")
	}
	// A command of a shell test that could not start.
	for _, code := range []string{"126", "127"} {
		sh := shell()
		sh.red = rows(1, code+"\t1\ta::test_one")
		_, r := sh.prove(t)
		sh.line(t, code, r, "skip", "not proved: ", "exit "+code)
	}
}

// An assertion about an error does not say which one came: code that is not there throws one too.
func TestAnAssertionAboutAnErrorIsNoRed(t *testing.T) {
	t.Parallel()
	for _, text := range []string{
		"expected error to be instance of BadInput", "expected [Function] to throw an error", "Error: expect(received).toThrow(expected)",
		`Failed asserting that exception of type "App\BadInput" was thrown.`, "Target class [App\\NewGateway] does not exist.",
		"Matcher error: expected value must be a function",
	} {
		s := node("jest")
		s.red = jest(1, false, "failed", "AssertionError: "+text)
		_, r := s.prove(t)
		s.line(t, text, r, "skip", "not proved: it is about an error")
		p := php("phpunit", `{}`)
		p.red = junit(1, "<failure>X::testIt\n"+text+"</failure>")
		_, r = p.prove(t)
		p.line(t, "junit: "+text, r, "skip", "not proved: it is about an error")
	}
	// The stack of a plain comparison names functions of the runner.
	s := node("jest")
	s.red = jest(1, false, "failed", "Error: expect(received).toBe(expected)\n    at Object.throwingMatcher [as toBe] (node_modules/expect/index.js:1:1)")
	_, r := s.prove(t)
	s.line(t, "a stack", r, "pass", "red without the change")
}

// Without the change only a comparison of values Reel knows is a red: in any other failure, an answer
// 5xx too, code that broke cannot be told from the behaviour that is asked for.
func TestOnlyAComparisonOfValuesIsRed(t *testing.T) {
	t.Parallel()
	script := func(message string) stack {
		s := node("jest")
		s.red = jest(1, false, "failed", message)
		return s
	}
	unit := func(message string) stack {
		s := php("phpunit", `{}`)
		s.red = junit(1, `<failure>Tests\Exception\FooTest::testItThrowsATypeErrorFor500
`+strings.ReplaceAll(message, "<", "&lt;")+"\n\n/w/before/tests/unit/FooTest.php:500</failure>")
		return s
	}
	for _, message := range []string{
		"AssertionError: expected 404 to be 200 // Object.is equality", "AssertionError: expected 'a' to equal 'b'",
		"AssertionError: expected { a: 1 } to deeply equal { a: 2, …(3) }", "AssertionError: expected [ 1, 2 ] to strictly equal [ 1 ]",
		"AssertionError: expected false to be true", "AssertionError: expected null to be truthy",
		"AssertionError [ERR_ASSERTION]: Expected values to be strictly equal:\n\n1 !== 2\n",
		"Error: expect(received).toBe(expected) // Object.is equality\n\nExpected: 2\nReceived: 1\n    at a.test.js:500:3",
		"Error: expect(received).resolves.toEqual(expected) // deep equality\n\nExpected: 2\nReceived: 1",
		"Error: expect(received).toBeTruthy()\n\nReceived: false",
		"assert.deepStrictEqual(received, expected)\n\nExpected value to deeply and strictly equal to:\n  1",
	} {
		s := script(message)
		_, r := s.prove(t)
		s.line(t, message, r, "pass", "red without the change")
	}
	for _, message := range []string{
		"Failed asserting that 404 is identical to 200.", "Failed asserting that 1.5 matches expected 2.", "Failed asserting that false is true.",
		"Failed asserting that two strings are identical.\n--- Expected\n+++ Actual\n@@ @@\n-'a'\n+'b'",
		"the sum\nFailed asserting that two arrays are equal.", "Failed asserting that actual size 1 matches expected size 2.",
		"Expected response status code [200] but received 404.\nFailed asserting that 404 is identical to 200.",
	} {
		s := unit(message)
		_, r := s.prove(t)
		s.line(t, message, r, "pass", "red without the change")
	}

	const other, server = "not proved: it is no comparison of values", "not proved: it shows an answer 5xx"
	for message, why := range map[string]string{
		"AssertionError: expected 500 to be 200 // Object.is equality":                                   server,
		"AssertionError: expected 500 to deeply equal 200":                                               server,
		"AssertionError: expected 503 to equal 200":                                                      server,
		"AssertionError: expected { status: 502 } to deeply equal { status: 200 }":                       server,
		"AssertionError: expected 'Bad Gateway' to be 'ok' // Object.is equality":                        server,
		"Error: expect(received).toEqual(expected) // deep equality\n\n-   \"s\": 200,\n+   \"s\": 500,": server,
		"AssertionError: expected { status: 1, …(2) } to deeply equal { status: 200 }":                   other,
		"AssertionError: expected [ Array(3) ] to deeply equal [ 1 ]":                                    other,
		"AssertionError: expected undefined to be a function":                                            other,
		"AssertionError: expected undefined to be defined":                                               other,
		"AssertionError: expected [ 1 ] to include 2":                                                    other,
		"AssertionError: expected 'it is expected 1 to equal 2' to include 'x'":                          other,
		"AssertionError: expected \"spy\" to be called with arguments: [ 1 ]":                            other,
		"AssertionError: a word of the test's own":                                                       other,
		"Error: expect(received).not.toBe(expected) // Object.is equality":                               other,
		"Error: expect(received).toHaveProperty(path, value)":                                            other,
		"TestingLibraryElementError: Unable to find an element with the text: a":                         other,
		"Error: expect(received).toBeNull()\n\nReceived: [Error: boom]":                                  "not proved: it is about an error",
	} {
		s := script(message)
		_, r := s.prove(t)
		s.line(t, message, r, "skip", why)
	}
	for message, why := range map[string]string{
		"Failed asserting that 500 is identical to 200.":                                          server,
		"Failed asserting that 500 matches expected 200.":                                         server,
		"Expected response status code [200] but received 503.":                                   server,
		"Failed asserting that two arrays are equal.\n-    'status' => 200\n+    'status' => 500": server,
		"Failed asserting that an array contains 1.":                                              other,
		"Failed asserting that '1 is identical to 2' contains \"x\".":                             other,
		"Failed asserting that 1 is not identical to 1.":                                          other,
		"Failed asserting that file \"x\" does not exist.":                                        other,
		"Failed asserting that a row in the table [users] matches the attributes.":                other,
		"a word of the test's own":                                                                other,
	} {
		s := unit(message)
		_, r := s.prove(t)
		s.line(t, message, r, "skip", why)
	}
	// Pest: the name and the stack are no part of the message, and the first line is.
	for message, want := range map[string][2]string{
		"Failed asserting that 1 is identical to 2.":                                                          {"pass", "red without the change"},
		"Failed asserting that two strings are identical.\n--- Expected\n+++ Actual\n@@ @@\n-'a'\n+'b'":       {"pass", "red without the change"},
		"Call to undefined method App\\Foo::bar()\nFailed asserting that false is true.":                      {"skip", "absent"},
		"Expected 200, got 500\nFailed asserting that false is true.":                                         {"skip", server},
		"Expected response status code [>=200, <300] but received 500.\nFailed asserting that false is true.": {"skip", server},
		"Failed asserting that 500 is identical to 200.":                                                      {"skip", server},
		"a word of the test's own": {"skip", other},
	} {
		s := php("pest", `{"require-dev": {"pestphp/pest": "1"}}`)
		s.red = pestOf(message)
		_, r := s.prove(t)
		s.line(t, "pest: "+message, r, want[0], want[1])
	}
	// A first line that names no test is the message's.
	named := php("phpunit", `{}`)
	named.red = junit(1, "<failure>Call to undefined method A::b()\nFailed asserting that false is true.</failure>")
	_, r := named.prove(t)
	named.line(t, "no name", r, "skip", "absent")

	// One of two messages of a test is no comparison.
	s := node("jest")
	s.red = jest(1, false, "failed", "AssertionError: expected 1 to equal 2", "AssertionError: a")
	_, r = s.prove(t)
	s.line(t, "two messages", r, "skip", other)

	// With the change any assertion that fails fails the test: the rule is of the red alone.
	for _, message := range []string{"AssertionError: expected [ 1 ] to include 2", "AssertionError: expected 500 to be 200 // Object.is equality",
		"Error: expect(received).toBe(expected) // Object.is equality\n\nExpected: 200\nReceived: 500"} {
		s := script(message)
		s.green = s.red
		_, r := s.prove(t)
		s.line(t, message+" with the change", r, "fail", "it does not pass run by itself")
	}
	s = unit("Expected response status code [200] but received 500.\nFailed asserting that false is true.")
	s.green = s.red
	_, r = s.prove(t)
	s.line(t, "an answer 500 with the change", r, "fail", "it does not pass run by itself")
}

// An error that is no assertion may be a helper that misses what was put back.
func TestAnErrorThatIsNoAssertionIsNoRed(t *testing.T) {
	t.Parallel()
	for name, message := range map[string]string{
		"jest": "TypeError: helper is not a function\n    at a.test.js:3", "vitest": "ReferenceError: x is not defined",
		"thrown": "Error: AssertionError expected",
	} {
		s := node("jest")
		s.red = jest(1, false, "failed", message)
		_, r := s.prove(t)
		s.line(t, name, r, "skip", "not proved: ", "no assertion", strings.SplitN(message, "\n", 2)[0])
		// With the change it fails nothing either.
		s.green, s.red = s.red, s.green
		_, r = s.prove(t)
		s.line(t, name+" in the green run", r, "skip", "not proved: ")
	}
	// One of two messages of a test is no assertion.
	s := node("jest")
	s.red = jest(1, false, "failed", "AssertionError: a", "TypeError: b")
	_, r := s.prove(t)
	s.line(t, "two messages", r, "skip", "not proved: ")

	p := php("phpunit", `{}`)
	p.red = junit(2, `<error type="Error">X::testIt
Error: Call to undefined method A::b()</error>`)
	_, r = p.prove(t)
	p.line(t, "an error of junit", r, "skip", "not proved: ", "no assertion", "undefined method")

	// An assertion that fails with the change fails the test.
	s = node("jest")
	s.green = s.red
	_, r = s.prove(t)
	s.line(t, "an assertion in the green run", r, "fail", "it does not pass run by itself: AssertionError")
}

func TestWhatIsNotProved(t *testing.T) {
	t.Parallel()
	loads := func(at string) verify.Done {
		return jestOf(1, false, at+"/"+jsTest, "  ● Test suite failed to run\n\n    SyntaxError: boom", "")
	}
	cases := map[string]struct {
		stack stack
		run   runEnd
		state string
		words []string
	}{
		"not loaded": {node("jest"), loads, "skip", []string{"could not be loaded", "SyntaxError: boom"}},
		"no test":    {node("jest"), jest(1, false, ""), "skip", []string{"ran no test of the file"}},
		"another root": {node("jest"), done(jestOf(1, false, "/w/other/a.test.js", "", "failed", "AssertionError: a")), "skip",
			[]string{"ran no test of the file"}},
		"all skipped": {node("jest"), jest(0, true, "skipped"), "skip", []string{"all of its tests were skipped"}},
		"todo":        {node("vitest"), jest(0, true, "todo"), "skip", []string{"all of its tests were skipped"}},
		"no report": {node("jest"), done(verify.Done{Code: 1, Output: []byte("\n\x1b[31mboom here\x1b[0m\nmore\n")}), "skip",
			[]string{"jest wrote no report that can be read: boom here"}},
		"half a report":     {node("jest"), done(verify.Done{Code: 1, Report: []byte(`{"success": false, "testResults": [`)}), "skip", []string{"no report that can be read"}},
		"half a junit":      {php("phpunit", `{}`), done(verify.Done{Report: []byte(`<testsuites><testsuite><testcase name="a"/>`)}), "skip", []string{"no report that can be read"}},
		"not junit":         {php("phpunit", `{}`), done(verify.Done{Report: []byte(`<html/>`)}), "skip", []string{"no report that can be read"}},
		"an unknown status": {node("jest"), jest(0, true, "flaky"), "skip", []string{"does not know"}},
		"an unknown element": {php("phpunit", `{}`), junit(0, "<warning>w</warning>"), "skip",
			[]string{"does not know", "warning"}},
		"an unknown row":            {shell(), rows(0, "ok\t1\ta::test_one"), "skip", []string{"does not know"}},
		"the report disagrees":      {node("jest"), jest(0, false, "passed"), "skip", []string{"disagree"}},
		"a failure at exit 0":       {node("jest"), jest(0, false, "failed", "AssertionError: a"), "skip", []string{"disagree"}},
		"a pass at exit 1":          {node("jest"), jest(1, true, "passed"), "skip", []string{"disagree"}},
		"exit 4":                    {node("jest"), jest(4, false, "failed", "AssertionError: a"), "skip", []string{"exit 4"}},
		"a fatal error of php":      {php("phpunit", `{}`), junit(255, `<failure>a</failure>`), "skip", []string{"exit 255"}},
		"could not start":           {node("jest"), done(verify.Done{Code: 127}), "skip", []string{"jest could not start, exit 127"}},
		"may not start":             {php("phpunit", `{}`), done(verify.Done{Code: 126, Refused: true}), "blocked", []string{"refused"}},
		"a signal":                  {node("jest"), done(verify.Done{Code: 137}), "incomplete", []string{"killed by signal 9"}},
		"killed":                    {node("jest"), done(verify.Done{Code: -1}), "incomplete", []string{"killed by a signal"}},
		"refused":                   {node("jest"), done(verify.Done{Code: 1, Refused: true}), "blocked", []string{"refused"}},
		"refused at 255":            {php("phpunit", `{}`), done(verify.Done{Code: 255, Refused: true}), "blocked", []string{"refused"}},
		"refused in the report":     {node("jest"), jest(1, false, "failed", "AssertionError: a\nError: listen EPERM: operation not permitted"), "blocked", []string{"refused"}},
		"a test of run.sh was cut":  {shell(), rows(3, "0\t1\ta::test_one"), "incomplete", []string{"a test did not finish"}},
		"run.sh cut with no report": {shell(), done(verify.Done{Code: 3}), "incomplete", []string{"a test did not finish"}},
		"a missing row":             {shell(), rows(1, "missing\t0\ta::test_one"), "incomplete", []string{"a test did not finish"}},
		"a killed row":              {shell(), rows(1, "137\t1\ta::test_one"), "incomplete", []string{"a test did not finish"}},
		"a shell skip":              {shell(), rows(0, "77\t1\ta::test_one"), "skip", []string{"all of its tests were skipped"}},
		"run.sh writes no report":   {shell(), done(verify.Done{Code: 1}), "skip", []string{"no report that can be read"}},
		"no copy":                   {node("jest"), done(verify.Done{Code: -1, Uncopied: "full"}), "blocked", []string{"full"}},
		"out of the time":           {node("jest"), done(verify.Done{Code: -1, Late: true}), "blocked", []string{"the time of the checks ran out"}},
	}
	for name, c := range cases {
		// Without the change, and with it.
		s := c.stack
		s.red = c.run
		_, r := s.prove(t)
		words := c.words
		if c.state == "skip" {
			words = append([]string{"not proved: "}, words...)
		}
		s.line(t, name, r, c.state, words...)
		s.green = c.run
		w, r := s.prove(t)
		s.line(t, name+" with the change", r, c.state, words...)
		if len(w.runs) != 1 {
			t.Errorf("%s: %d runs", name, len(w.runs))
		}
	}
}

// Only the report is read: a line a test prints is no verdict.
func TestPrintedVerdictsAreNotRead(t *testing.T) {
	t.Parallel()
	said := []byte("Tests: 1 failed\n--- FAIL: a\nAssertionError: expected\nFAILURES!\n1\t1\ta::test_one\nnot ok\n{\"success\":false}\n")
	for name, s := range stacks() {
		green := s.green
		s.red = func(at string) verify.Done {
			d := green(at)
			d.Output = said
			return d
		}
		_, r := s.prove(t)
		s.line(t, name, r, "fail", "it passes without the change too")
	}
}

func TestOnlyTheResultsOfTheFileCount(t *testing.T) {
	t.Parallel()
	s := node("jest")
	s.red = func(at string) verify.Done {
		return jestOf(1, false, at+"/x"+jsTest, "", "failed", "AssertionError: a")
	}
	_, r := s.prove(t)
	s.line(t, "jest", r, "skip", "ran no test of the file")

	p := php("phpunit", `{}`)
	p.red = func(string) verify.Done {
		return verify.Done{Code: 1, Report: []byte(`<testsuites><testsuite><testcase name="a" file="` + before + `/tests/unit/OtherFooTest.php"><failure>no</failure></testcase>` +
			`<testcase name="b" file="tests/unit/XFooTest.php::it"><failure>no</failure></testcase></testsuite></testsuites>`)}
	}
	_, r = p.prove(t)
	p.line(t, "junit", r, "skip", "ran no test of the file")

	sh := shell()
	sh.red = rows(1, "1\t1\txa::test_one")
	_, r = sh.prove(t)
	sh.line(t, "run.sh", r, "skip", "ran no test of the file")

	// The place of the tree under /private is the same place.
	s = node("jest")
	s.green = func(at string) verify.Done { return jestOf(0, true, "/private"+at+"/"+jsTest, "", "passed") }
	s.red = func(at string) verify.Done {
		return jestOf(1, false, "/private"+at+"/"+jsTest, "", "failed", "AssertionError: expected 1 to equal 2")
	}
	_, r = s.prove(t)
	s.line(t, "private", r, "pass", "red without the change")
}

func TestALimitIsNoRed(t *testing.T) {
	t.Parallel()
	for name, s := range stacks() {
		for _, c := range []struct {
			run   runEnd
			state string
			word  string
		}{
			{done(verify.Done{Code: -1, Over: true}), "skip", "not proved: it did not finish in 3m"},
			{done(verify.Done{Code: -1, Late: true}), "blocked", "the time of the checks ran out"},
		} {
			of := s
			of.red = c.run
			_, r := of.prove(t)
			of.line(t, name, r, c.state, c.word)
			of.green = c.run
			_, r = of.prove(t)
			of.line(t, name+" with the change", r, c.state, c.word)
		}
	}
}

// What stays as in the change beside the test may not fit the code before it: a raised package, a
// helper that calls new code.
func TestWhatStaysBesideATestMakesItsRedDoubtful(t *testing.T) {
	t.Parallel()
	for name, s := range stacks() {
		plain := s.changed
		for _, stays := range []string{"package.json", "web/yarn.lock", "composer.lock", "vite.config.ts", "tests/helpers.js", "tests/TestCase.php",
			"scripts/fixtures/fake.sh", "test/helpers.bash", "tests/run.sh", "vendor/a/a.php", "src/__mocks__/a.js",
			"tests/AbstractApiTest.php", "tests/BaseTest.php"} {
			s.changed = append(slices.Clone(plain), stays)
			_, r := s.prove(t)
			s.line(t, name+" "+stays, r, "skip", "not proved: ", "the change edits "+stays)
		}
		// Data, a snapshot, other tests and what is put back leave the red as it is.
		s.changed = append(slices.Clone(plain), "tests/b.test.js", "tests/BTest.php", "tests/Base64Test.php", "tests/BaseButton.test.js", "tests/b.t.sh", "tests/fixtures/in.json", "src/__snapshots__/a.snap",
			"README.md", ".ai/verify/node.map", "src/helper.js")
		_, r := s.prove(t)
		s.line(t, name+" beside other tests", r, "pass", "red without the change")
		// A test that fails with the change fails whatever stays.
		s.changed, s.green = append(slices.Clone(plain), "package.json"), s.red
		_, r = s.prove(t)
		s.line(t, name+" with the change", r, "fail", "it does not pass run by itself")
	}
}

func TestAChangedHelperOfTheShellIsNoRed(t *testing.T) {
	t.Parallel()
	for _, helper := range []string{"tests/lib/assert.sh", "tests/run.sh", "tests/fixtures/x.sh"} {
		s := shell()
		s.changed = append(s.changed, helper)
		_, r := s.prove(t, func(p *project, _ *verify.Request) { p.files[helper] = "" })
		s.line(t, helper, r, "skip", "not proved: ", "the change edits "+helper)
	}
	// Another test file beside it is no helper.
	s := shell()
	s.changed = append(s.changed, "tests/b.t.sh")
	_, r := s.prove(t, func(p *project, _ *verify.Request) { p.files["tests/b.t.sh"] = "" })
	s.line(t, "a test beside it", r, "pass")
}

func TestKeptLinesOfTheShellAreRead(t *testing.T) {
	t.Parallel()
	s := shell()
	s.red = func(at string) verify.Done {
		d := rows(1, "1\t1\ta::test_one")(at)
		d.Output, d.Kept = []byte("the start\n[10 bytes left out]\nthe end\n"), []byte("x.sh: line 1: jq: command not found\n")
		return d
	}
	w, r := s.prove(t)
	s.line(t, "kept", r, "skip", "not proved: ", "absent")
	if len(w.runs) != 2 || w.runs[1].Keep == nil || !w.runs[1].Keep.MatchString("jq: command not found") || !w.runs[1].Keep.MatchString("TIMEOUT a::b\n") {
		t.Errorf("%+v", w.runs)
	}
}

func TestTheMapLeavesATestOfOtherStacksToCI(t *testing.T) {
	t.Parallel()
	for name, s := range stacks() {
		w, r := s.prove(t, func(p *project, req *verify.Request) {
			req.FullRun = "ci"
			p.files[".ai/verify/"+s.profile+".map"] = s.test + " -\n* ALL\n"
		})
		s.line(t, name, r, "skip", "not proved: ", "the map leaves it to CI")
		if len(w.runs) != 0 {
			t.Errorf("%s: %d runs", name, len(w.runs))
		}
	}
	// The map of a layer over the profile says it too.
	s := php("phpunit", `{}`)
	plain := s.project
	s.profile, s.project = "laravel", func() *project {
		p := plain()
		p.files[".ai/profiles/laravel/profile.yaml"] = "name: laravel\nextends: php\nchecks.tests.command: php artisan test\n"
		p.files[".ai/profiles/php/profile.yaml"] = phpTable
		return p
	}
	w, r := s.prove(t, func(p *project, req *verify.Request) {
		req.FullRun = "ci"
		p.files[".ai/verify/laravel.map"] = s.test + " -\n"
	})
	s.line(t, "layer", r, "skip", "the map leaves it to CI")
	if len(w.runs) != 0 {
		t.Errorf("layer: %d runs", len(w.runs))
	}
	// So does the map of a profile whose tests this one covers.
	s = node("jest")
	w, r = s.prove(t, func(p *project, req *verify.Request) {
		req.FullRun, req.Main, req.Profiles = "ci", p, []string{"generic", "node", "shell"}
		p.files[".ai/profiles/node/profile.yaml"] = nodeTable + "covers: [shell:tests]\n"
		p.files[".ai/profiles/shell/profile.yaml"] = shellTable
		p.files[".ai/verify/shell.map"] = s.test + " -\n"
	})
	s.line(t, "covered", r, "skip", "the map leaves it to CI")
	if len(w.runs) != 0 {
		t.Errorf("covered: %d runs", len(w.runs))
	}
}

// What no runner of Reel's can run by itself is said so, and nothing is run.
func TestWhatNoRunnerIsAskedFor(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		stack stack
		set   func(*project, *verify.Request)
		word  string
	}{
		"no runner": {node("jest"), func(p *project, _ *verify.Request) { p.files["package.json"] = `{"scripts": {"test": "node t.js"}}` }, "names no jest or vitest"},
		"a layer's command": {node("jest"), func(p *project, _ *verify.Request) {
			p.files[".ai/profiles/node/profile.yaml"] = nodeTable + "checks.tests.command: turbo test\n"
		}, "another command"},
		"another command of php": {php("phpunit", `{}`), func(p *project, _ *verify.Request) {
			p.files[".ai/profiles/php/profile.yaml"] = phpTable + "checks.tests.command: sail test\n"
		}, "another command"},
		"no file of javascript": {node("jest"), func(_ *project, r *verify.Request) { r.Evidence = risks("src/a.py") }, "no test file of JavaScript"},
		"no file of php":        {php("phpunit", `{}`), func(_ *project, r *verify.Request) { r.Evidence = risks("tests/unit/foo.js") }, "no test file of PHP"},
		"no test of run.sh":     {shell(), func(_ *project, r *verify.Request) { r.Evidence = risks("a.sh") }, "no test of tests/run.sh"},
	} {
		s := c.stack
		w, r := s.prove(t, func(p *project, req *verify.Request) {
			c.set(p, req)
			s.test = req.Evidence.Tests[0]
			if _, ok := p.files[s.test]; !ok {
				p.files[s.test] = ""
			}
			req.Changed = append(req.Changed, s.test)
		})
		s.line(t, name, r, "skip", "not proved: ", c.word)
		if len(w.runs) != 0 {
			t.Errorf("%s: %d runs", name, len(w.runs))
		}
	}
}

func TestWhatStaysForOtherStacks(t *testing.T) {
	t.Parallel()
	kept := []string{"package.json", "web/package-lock.json", "pnpm-lock.yaml", "yarn.lock", "bun.lockb", "tsconfig.json", "tsconfig.base.json",
		"jsconfig.json", "jest.config.ts", "jest.setup.js", "vitest.workspace.ts", "vite.config.mjs", "babel.config.js", ".babelrc", ".swcrc",
		".npmrc", ".yarnrc.yml", "composer.json", "composer.lock", "phpunit.xml", "phpunit.xml.dist", "phpunit.dist.xml", ".env.testing",
		"src/__mocks__/x.js", "src/__fixtures__/x.json", "src/__snapshots__/a.snap"}
	put := []string{"src/a.js", ".env", "src/config.json", "vite.ts", "jest/x.js"}
	s := node("jest")
	s.changed = append(append([]string{jsTest}, kept...), put...)
	w, _ := s.prove(t, func(p *project, _ *verify.Request) { p.there["node_modules"] = "d" })
	if len(w.runs) != 2 || strings.Join(w.runs[1].Without, " ") != strings.Join(put, " ") {
		t.Errorf("put back %q", w.runs[len(w.runs)-1].Without)
	}
	// Of a test of Go nothing changes.
	p := proof(nil)
	p.prove(t, risks(fooTest), append(changedFoo, "composer.json", "a/__mocks__/x.js"))
	if len(p.runs) != 2 || strings.Join(p.runs[1].Without, " ") != "internal/foo/foo.go composer.json a/__mocks__/x.js" {
		t.Errorf("go: put back %q", p.runs[len(p.runs)-1].Without)
	}
	// Nor of a run begun before, whose project's script is put back what it always was.
	old, changed := script()
	old.prove(t, risks(changed[len(changed)-1]), append([]string{"composer.json"}, changed...), ownOnly)
	if len(old.runs) != 2 || !slices.Contains(old.runs[1].Without, "composer.json") {
		t.Errorf("begun before: %+v", old.runs)
	}
}

func TestARunBegunBeforeProvesOnlyGo(t *testing.T) {
	t.Parallel()
	for name, s := range stacks() {
		w, r := s.prove(t, func(_ *project, req *verify.Request) { req.Proves = false })
		s.line(t, name, r, "skip", "not proved: Reel cannot run one test of the profile "+s.profile+" by itself yet")
		if len(w.runs) != 0 {
			t.Errorf("%s: %d runs", name, len(w.runs))
		}
	}
}

func TestAHotfixOfOtherStacks(t *testing.T) {
	t.Parallel()
	for name, s := range stacks() {
		hotfix := func(_ *project, req *verify.Request) {
			req.Evidence = &artifacts.Evidence{Hotfix: true, Tests: []string{s.test}}
		}
		w, r := s.prove(t, hotfix)
		one(t, name, r, verify.Passed, "bug test: "+s.test+": pass (seen passing by itself")
		if len(w.runs) != 1 || w.runs[0].Without != nil {
			t.Errorf("%s: %+v", name, w.runs)
		}
		s.green = s.red
		_, r = s.prove(t, hotfix)
		one(t, name+" red", r, verify.Failed, "bug test: "+s.test+": fail (it does not pass run by itself: ")
	}
}

// What the sandbox refuses a test of any stack is left to CI by name where somebody waits for CI,
// whether the exit, the report or the limit of the run shows it, and waits for a person elsewhere.
func TestARefusedTestOfAnotherStackIsLeftToCI(t *testing.T) {
	t.Parallel()
	done := func(d verify.Done) runEnd { return func(string) verify.Done { return d } }
	listen := jest(1, false, "failed", "AssertionError: a\nError: listen EPERM: operation not permitted")
	for name, s := range map[string]struct {
		stack
		end runEnd
	}{
		"by the exit":      {node("jest"), done(verify.Done{Code: 1, Refused: true})},
		"at 255":           {php("phpunit", `{}`), done(verify.Done{Code: 255, Refused: true})},
		"by the report":    {node("jest"), listen},
		"and then it hung": {node("jest"), done(verify.Done{Code: -1, Refused: true, Over: true})},
	} {
		for _, without := range []bool{false, true} {
			was := s.stack
			if s.green = s.end; without {
				s.green, s.red = was.green, s.end
			}
			_, r := s.prove(t, func(_ *project, req *verify.Request) { req.Access, req.ToCI = "closed", true })
			s.line(t, name, r, "skip", "not proved: the sandbox refused it, left to CI")
			if left := r.Left(); len(left) != 1 || left[0] != "risk test: "+s.test {
				t.Errorf("%s: left %q", name, left)
			}
			if _, r = s.prove(t, func(_ *project, req *verify.Request) { req.Access = "closed" }); len(r.Left()) != 0 {
				t.Errorf("%s: left with nobody waiting for CI: %q", name, r.Left())
			}
			s.stack = was
		}
	}
	// A port somebody holds waits for a person at any level.
	s := node("jest")
	s.green = done(verify.Done{Code: 1, Busy: true})
	_, r := s.prove(t, func(_ *project, req *verify.Request) { req.Access, req.ToCI = "open", true })
	s.line(t, "a busy port", r, "blocked", "a port it needs is busy")
}
