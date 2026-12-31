package verify_test

import (
	"context"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/verify"
)

const before = "/w/before"

// proving is a project whose checks pass and whose runs of one test say what the test says. An
// evidence run is the one that keeps lines of its output.
type proving struct {
	*project
	// green answers a run in the tree, red one in the copy without the change.
	green, red func(c verify.Command) verify.Done
	runs       []verify.Command
}

func (p *proving) Run(ctx context.Context, c verify.Command) (verify.Done, error) {
	if c.Keep == nil {
		return p.project.Run(ctx, c)
	}
	p.runs = append(p.runs, c)
	answer := p.green
	if len(c.Without) > 0 {
		answer = p.red
	}
	return answer(c), nil
}

func says(code int, out ...string) func(verify.Command) verify.Done {
	return func(verify.Command) verify.Done {
		return verify.Done{Code: code, Output: []byte(strings.Join(out, "\n") + "\n")}
	}
}

func ends(d verify.Done) func(verify.Command) verify.Done {
	return func(verify.Command) verify.Done { return d }
}

// What go prints with -v, as go 1.27 does.
var (
	passes = says(0, "=== RUN   TestA", "--- PASS: TestA (0.00s)", "PASS", "ok  \texample.com/x/internal/foo\t0.1s")
	breaks = says(1, "=== RUN   TestA", "    foo_test.go:9: got 1, want 2", "--- FAIL: TestA (0.00s)", "FAIL", "FAIL\texample.com/x/internal/foo\t0.1s")
)

const testA = "package foo\n\nimport \"testing\"\n\nfunc TestMain(m *testing.M) {}\n\nfunc TestA(t *testing.T) {}\n\nfunc helper() {}\n"

// proof is a go project with the test internal/foo/foo_test.go beside foo.go, both changed.
func proof(extra map[string]string) *proving {
	files := map[string]string{"internal/foo/foo_test.go": testA}
	for name, text := range extra {
		files[name] = text
	}
	return &proving{project: goProject(files), green: passes, red: breaks}
}

const fooTest = "internal/foo/foo_test.go"

var changedFoo = []string{"internal/foo/foo.go", fooTest}

func (p *proving) prove(t *testing.T, evidence *artifacts.Evidence, changed []string, set ...func(*verify.Request)) verify.Report {
	t.Helper()
	req := verify.Request{Profiles: []string{"generic", "go"}, FullRun: "local", Root: root, Before: before,
		Base: strings.Repeat("a", 40), Changed: changed, Evidence: evidence}
	for _, s := range set {
		s(&req)
	}
	report, err := verify.Run(context.Background(), req, p, p)
	if err != nil {
		t.Fatal(err)
	}
	return report
}

func risks(tests ...string) *artifacts.Evidence { return &artifacts.Evidence{Tests: tests} }

func bugs(tests ...string) *artifacts.Evidence {
	return &artifacts.Evidence{Hotfix: true, Tests: tests}
}

// said are the lines of the evidence.
func said(r verify.Report) (out []string) {
	for _, l := range r.Lines() {
		if strings.HasPrefix(l, "risk test: ") || strings.HasPrefix(l, "bug test: ") {
			out = append(out, l)
		}
	}
	return out
}

// one is the only line of the evidence, which begins with head and holds every one of words.
func one(t *testing.T, name string, r verify.Report, verdict verify.Verdict, head string, words ...string) {
	t.Helper()
	lines := said(r)
	ok := len(lines) == 1 && r.Verdict == verdict && strings.HasPrefix(lines[0], head)
	for _, w := range words {
		ok = ok && strings.Contains(lines[0], w)
	}
	if !ok {
		t.Errorf("%s: %s %q, want %s %q with %q", name, r.Verdict, lines, verdict, head, words)
	}
}

const (
	proven     = "risk test: " + fooTest + ": pass (red without the change: "
	refusedRed = "risk test: " + fooTest + ": fail (never seen red: "
	notAlone   = "risk test: " + fooTest + ": fail ("
	held       = "risk test: " + fooTest + ": blocked ("
	cut        = "risk test: " + fooTest + ": incomplete ("
	giver      = "; the stage that writes the change gives this)"
)

// Every way a run of the test without the change can end, the run with it having passed.
func TestTheRunWithoutTheChange(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		red     func(verify.Command) verify.Done
		verdict verify.Verdict
		head    string
		words   []string
	}{
		"fails": {breaks, verify.Passed, proven, []string{"foo_test.go:9: got 1, want 2; green with it)"}},
		"passes too": {passes, verify.Failed, refusedRed,
			[]string{"it passes without the change too", "## Tests not seen red first", giver}},
		"no tests to run": {says(0, "testing: warning: no tests to run", "PASS", "ok  \tx\t0.1s [no tests to run]"),
			verify.Failed, refusedRed, []string{"none of its tests ran", giver}},
		"skips": {says(0, "=== RUN   TestA", "--- SKIP: TestA (0.00s)", "PASS"), verify.Failed, refusedRed, []string{"none of its tests ran"}},
		"the process died": {says(1, "=== RUN   TestA", "FAIL\texample.com/x/internal/foo\t0.1s"),
			verify.Passed, proven, []string{"the test process ended in it"}},
		"does not finish": {says(1, "=== RUN   TestA", "panic: test timed out after 3m0s"), verify.Passed, proven, []string{"it did not finish"}},
		"does not compile": {says(1, "# example.com/x/internal/foo [example.com/x/internal/foo.test]",
			"internal/foo/foo_test.go:3:28: undefined: Missing", "FAIL\texample.com/x/internal/foo [build failed]"),
			verify.Passed, proven, []string{"it does not build without the change"}},
		// Nothing that was put back is named, and nothing more can be put back.
		"an unchanged neighbour does not compile": {says(1, "# example.com/x/internal/foo",
			"internal/foo/other_test.go:3:28: undefined: Missing", "FAIL\texample.com/x/internal/foo [build failed]"),
			verify.Failed, refusedRed, []string{"it could not be set up without the change"}},
		"a new package": {says(1, "# example.com/x/internal/foo",
			"internal/foo/foo_test.go:4:1: no required module provides package example.com/x/internal/newpkg; to add it:",
			"\tgo get example.com/x/internal/newpkg", "FAIL\texample.com/x/internal/foo [setup failed]"),
			verify.Passed, proven, []string{"it does not build without the change"}},
		// The header and the last line name the test's own package, whatever the cause.
		"a module that is missing": {says(1, "# example.com/x/internal/foo",
			"internal/foo/foo_test.go:4:1: no required module provides package golang.org/x/nomod; to add it:",
			"FAIL\texample.com/x/internal/foo [setup failed]"),
			verify.Failed, refusedRed, []string{"it could not be set up without the change"}},
		"another package of a like name": {says(1, "x.go:4:1: no required module provides package example.com/x/internal/newpkg/sub",
			"FAIL\texample.com/x/internal/foo [setup failed]"), verify.Failed, refusedRed, []string{"set up"}},
		"ends before the test": {says(1, "panic: in init", "FAIL\tx\t0.1s"), verify.Failed, refusedRed, []string{"none of its tests ran"}},
		"refused by the sandbox": {ends(verify.Done{Code: 1, Refused: true, Output: []byte("=== RUN   TestA\n--- FAIL: TestA (0.00s)\n")}),
			verify.Blocked, held, []string{"the sandbox or the closed network refused it"}},
		"could not start": {ends(verify.Done{Code: 126}), verify.Blocked, held, []string{"exit 126"}},
		"killed":          {ends(verify.Done{Code: -1}), verify.Unfinished, cut, []string{"killed by a signal"}},
		"killed by nine":  {ends(verify.Done{Code: 137}), verify.Unfinished, cut, []string{"killed by signal 9"}},
		"out of time": {ends(verify.Done{Code: -1, Late: true}), verify.Blocked, held,
			[]string{"the time of the checks ran out before it was proved"}},
		"not copied": {ends(verify.Done{Code: -1, Uncopied: "cp: no space left"}), verify.Blocked, held, []string{"cp: no space left"}},
		"killed from outside": {says(1, "=== RUN   TestA", "signal: killed", "FAIL\texample.com/x/internal/foo\t9s"),
			verify.Unfinished, cut, []string{"its test process was killed"}},
		"the compiler killed": {says(1, "internal/goos: /opt/go/pkg/tool/darwin_arm64/compile: signal: killed", "FAIL\tx [build failed]"),
			verify.Unfinished, cut, []string{"killed"}},
	} {
		p := proof(map[string]string{"internal/newpkg/n.go": "package newpkg\n"})
		p.red = c.red
		r := p.prove(t, risks(fooTest), append([]string{"internal/newpkg/n.go"}, changedFoo...))
		one(t, name, r, c.verdict, c.head, c.words...)
		// Both runs are made in a copy, the first with nothing put back.
		if len(p.runs) != 2 || p.runs[0].Without == nil || len(p.runs[0].Without) != 0 || len(p.runs[1].Without) == 0 {
			t.Errorf("%s: %d runs", name, len(p.runs))
		}
	}
}

// A test that does not pass with the change is not run without it.
func TestTheRunWithTheChange(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		green   func(verify.Command) verify.Done
		verdict verify.Verdict
		head    string
		words   []string
	}{
		"fails": {breaks, verify.Failed, notAlone, []string{"does not pass run by itself", "in a copy of the tree", "## Tests not seen red first", "got 1, want 2", giver}},
		"does not finish": {says(1, "=== RUN   TestA", "panic: test timed out after 3m0s"), verify.Failed, notAlone,
			[]string{"it did not finish in 3m run by itself", giver}},
		"killed from outside": {says(1, "=== RUN   TestA", "signal: killed", "FAIL\tx\t9s"), verify.Unfinished, cut,
			[]string{"its test process was killed"}},
		"does not compile": {says(1, "internal/foo/foo_test.go:3:28: undefined: Missing", "FAIL\tx [build failed]"),
			verify.Failed, notAlone, []string{"does not pass run by itself", giver}},
		"the process died": {says(1, "=== RUN   TestA", "FAIL\tx\t0.1s"), verify.Failed, notAlone, []string{"does not pass"}},
		"nothing to run": {says(0, "PASS", "ok  \tx\t0.1s [no tests to run]"), verify.Failed, notAlone,
			[]string{"none of its tests ran", giver}},
		"only skipped":  {says(0, "=== RUN   TestA", "--- SKIP: TestA (0.00s)", "PASS"), verify.Failed, notAlone, []string{"none of its tests ran"}},
		"another's one": {says(0, "=== RUN   TestB", "--- PASS: TestB (0.00s)", "PASS"), verify.Failed, notAlone, []string{"none of its tests ran"}},
		"refused":       {ends(verify.Done{Code: 1, Refused: true}), verify.Blocked, held, []string{"the sandbox"}},
		"not found":     {ends(verify.Done{Code: 127}), verify.Blocked, held, []string{"exit 127"}},
		"killed":        {ends(verify.Done{Code: -1}), verify.Unfinished, cut, []string{"killed by a signal"}},
		"out of time":   {ends(verify.Done{Code: -1, Late: true}), verify.Blocked, held, []string{"the time of the checks ran out"}},
	} {
		p := proof(nil)
		p.green = c.green
		r := p.prove(t, risks(fooTest), changedFoo)
		one(t, name, r, c.verdict, c.head, c.words...)
		if len(p.runs) != 1 {
			t.Errorf("%s: %d runs", name, len(p.runs))
		}
	}
}

func TestTheCommandsOfAGoTest(t *testing.T) {
	t.Parallel()
	b := "package foo\n\nfunc TestB(t *testing.T) {}\nfunc FuzzC(f *testing.F) {}\nfunc ExampleD() {}\n"
	p := proof(map[string]string{"internal/foo/b_test.go": b})
	p.green = func(c verify.Command) verify.Done {
		name := "TestA"
		if strings.Contains(strings.Join(c.Args, " "), "TestB") {
			name = "TestB"
		}
		return says(0, "=== RUN   "+name, "--- PASS: "+name+" (0.00s)")(c)
	}
	p.prove(t, risks(fooTest, "internal/foo/b_test.go"), append([]string{"internal/foo/b_test.go"}, changedFoo...))
	var got []string
	for _, c := range p.runs {
		got = append(got, strings.Join(c.Args, " "))
	}
	want := []string{
		"go test ./internal/foo -v -run=^(TestA)$ -timeout=3m",
		"go test ./internal/foo -v -run=^(TestA)$ -gcflags=-e -timeout=3m",
		"go test ./internal/foo -v -run=^(TestB|FuzzC|ExampleD)$ -timeout=3m",
		"go test ./internal/foo -v -run=^(TestB|FuzzC|ExampleD)$ -gcflags=-e -timeout=3m",
	}
	if !slices.Equal(got, want) {
		t.Errorf("%q", got)
	}
	for _, c := range p.runs {
		for _, line := range []string{"=== RUN   TestA", "    --- FAIL: TestA/x (0.00s)", "--- PASS: TestA (0.00s)", "--- SKIP: TestA (0.00s)",
			"FAIL\tx [build failed]", "FAIL\tx [setup failed]", "./x_test.go:3:28: undefined: Missing", "x: no non-test Go files in /w",
			"panic: test timed out after 3m0s", "signal: killed"} {
			if !c.Keep.MatchString(line) {
				t.Errorf("%q is not kept", line)
			}
		}
	}
}

// The lines that are kept of a long output are read, not only what was kept of its ends.
func TestKeptLinesAreRead(t *testing.T) {
	t.Parallel()
	p := proof(nil)
	p.red = ends(verify.Done{Code: 1, Output: []byte("noise\n"), Kept: []byte("=== RUN   TestA\n--- FAIL: TestA (0.00s)\n")})
	one(t, "kept", p.prove(t, risks(fooTest), changedFoo), verify.Passed, proven, "--- FAIL: TestA")
}

// What stays as in the change in the copy is no code of the product: the test's surroundings.
func TestWhatIsPutBack(t *testing.T) {
	t.Parallel()
	back := []string{
		"README.md", "api.json", "cmd/bar/bar.go", "cmd/bar/bar_test.go", "internal/foo/foo.go", "internal/foo/deleted.go",
		"internal/test.go", "latest/x.txt", "spec/x.go", "testing/x.go", "web/a.ts",
	}
	stay := []string{
		".ai/profiles/go/profile.yaml", ".ai/verify/go.map", "go.mod", "go.sum", "go.work", "go.work.sum", "sub/go.mod",
		"vendor/a/a.go", "sub/vendor/modules.txt", "internal/foo/other_test.go", "internal/foo/testdata/in.txt",
		"testdata/x", "a/fixtures/y.json", "web/__tests__/a.ts", "test/x.go", "a/tests/y.go", "testutil/u.go",
		"domain/nodes/nodestest/n.go", "internal/processtest/p.go", "web/spec/a.ts", fooTest,
	}
	extra := map[string]string{}
	for _, name := range append(slices.Clone(back), stay...) {
		if name != "go.mod" && name != fooTest && !strings.HasPrefix(name, ".ai/") && name != "internal/foo/deleted.go" {
			extra[name] = "package x\n"
		}
	}
	p := proof(extra)
	p.prove(t, risks(fooTest), append(slices.Clone(back), stay...))
	if len(p.runs) != 2 {
		t.Fatalf("%d runs", len(p.runs))
	}
	got := slices.Sorted(slices.Values(p.runs[1].Without))
	if want := slices.Sorted(slices.Values(back)); !slices.Equal(got, want) {
		t.Errorf("put back %q,\nwant %q", got, want)
	}

	// A change of nothing but the test still runs in a copy.
	p = proof(nil)
	p.red = passes
	p.prove(t, risks(fooTest), []string{fooTest})
	if len(p.runs) != 2 || p.runs[0].Without == nil || p.runs[1].Without == nil || len(p.runs[1].Without) != 0 {
		t.Errorf("%+v", p.runs)
	}
}

// Changed test files of the test's package that do not compile without the change are put back too.
func TestAChangedNeighbour(t *testing.T) {
	t.Parallel()
	neighbour := "internal/foo/other_test.go"
	build := says(1, "internal/foo/other_test.go:3:28: undefined: Missing", "FAIL\tx [build failed]")
	for name, c := range map[string]struct {
		second  func(verify.Command) verify.Done
		verdict verify.Verdict
		head    string
		word    string
	}{
		"then fails":            {breaks, verify.Passed, proven, "got 1, want 2"},
		"then passes":           {passes, verify.Failed, refusedRed, "passes without the change too"},
		"then does not compile": {build, verify.Failed, refusedRed, "it could not be set up without the change"},
	} {
		p := proof(map[string]string{neighbour: "package foo\n"})
		p.red = func(cmd verify.Command) verify.Done {
			if slices.Contains(cmd.Without, neighbour) {
				return c.second(cmd)
			}
			return build(cmd)
		}
		r := p.prove(t, risks(fooTest), append([]string{neighbour}, changedFoo...))
		one(t, name, r, c.verdict, c.head, c.word)
		if len(p.runs) != 3 || slices.Contains(p.runs[1].Without, neighbour) || !slices.Contains(p.runs[2].Without, neighbour) ||
			!slices.Contains(p.runs[2].Without, "internal/foo/foo.go") {
			t.Errorf("%s: %d runs", name, len(p.runs))
		}
	}
}

// A test that needs a new package: internal, and external with nothing left in the directory but it.
func TestATestOfANewPackage(t *testing.T) {
	t.Parallel()
	test := "internal/newpkg/n_test.go"
	for name, out := range map[string]func(verify.Command) verify.Done{
		"internal": says(1, "internal/newpkg/n_test.go:5:2: undefined: F", "FAIL\texample.com/x/internal/newpkg [build failed]"),
		"external": says(1, "example.com/x/internal/newpkg: no non-test Go files in <tree>/internal/newpkg", "FAIL\tx [build failed]"),
	} {
		p := proof(map[string]string{"internal/newpkg/n.go": "package newpkg\n", test: testA})
		p.red = out
		r := p.prove(t, risks(test), []string{"internal/newpkg/n.go", test})
		one(t, name, r, verify.Passed, "risk test: "+test+": pass (", "it does not build without the change")
	}
}

// A path of a document is data: only a file of the tree and of the change is run, and it is never an
// argument of its own.
func TestPathsThatAreNotRun(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		path          string
		link, present bool
		// line is the start of its line, "" for a path that is only named in a note.
		line string
	}{
		"outside":   {path: "../x_test.go"},
		"absolute":  {path: "/etc/x_test.go"},
		"a link":    {path: "internal/foo/link_test.go", link: true, present: true},
		"a flag":    {path: "-exec=x_test.go", present: true, line: "risk test: -exec=x_test.go: fail ("},
		"a flag in": {path: "internal/-x_test.go", present: true, line: "risk test: internal/-x_test.go: fail ("},
		"a newline": {path: "a\nb_test.go", present: true, line: `risk test: "a\nb_test.go": fail (`},
		"dots":      {path: "a.../x_test.go", present: true, line: "risk test: a.../x_test.go: fail ("},
		"a folder":  {path: "internal/foo"},
		"not there": {path: "gone_test.go"},
	} {
		extra := map[string]string{}
		if c.present {
			extra[c.path] = testA
		}
		p := proof(extra)
		if c.link {
			p.links = []string{c.path}
		}
		r := p.prove(t, risks(c.path), []string{c.path})
		if len(p.runs) != 0 {
			t.Errorf("%s: %q is run", name, p.runs[0].Args)
		}
		if c.line != "" {
			one(t, name, r, verify.Failed, c.line, giver)
		} else if len(said(r)) != 0 || r.Verdict != verify.Passed ||
			!strings.Contains(r.Section(), "Named under What can break and no file of this change: "+c.path) {
			t.Errorf("%s: %s\n%s", name, r.Verdict, r.Section())
		}
		for _, l := range r.Lines() {
			if strings.ContainsAny(l, "\r\n") {
				t.Errorf("%s: a line of two: %q", name, l)
			}
		}
	}
	// A blank is a part of a name like any other.
	spaced := "internal/foo/a b_test.go"
	p := proof(map[string]string{spaced: testA})
	one(t, "a blank", p.prove(t, risks(spaced), []string{spaced, "internal/foo/foo.go"}), verify.Passed, "risk test: "+spaced+": pass (")
}

// Only a test of the change is a risk test, and no table asks for not one command more.
func TestWhatIsNotAsked(t *testing.T) {
	t.Parallel()
	guard := "other/o_test.go"
	p := proof(map[string]string{guard: testA})
	r := p.prove(t, risks(fooTest, guard), changedFoo)
	one(t, "a guard outside the change", r, verify.Passed, proven)
	if len(p.runs) != 2 || !strings.Contains(r.Section(), "no file of this change: "+guard+"\n") {
		t.Errorf("%d runs\n%s", len(p.runs), r.Section())
	}
	for name, e := range map[string]*artifacts.Evidence{"no evidence": nil, "no table": risks()} {
		p := proof(nil)
		r := p.prove(t, e, changedFoo)
		if len(p.runs) != 0 || len(said(r)) != 0 || r.Verdict != verify.Passed || strings.Contains(r.Section(), "What can break") {
			t.Errorf("%s: %d runs, %s", name, len(p.runs), r.Section())
		}
	}
	// Checks that did not pass are what is mended first.
	p = proof(nil)
	p.answer = func(line string) verify.Done {
		if strings.HasPrefix(line, "go vet") {
			return verify.Done{Code: 1}
		}
		return verify.Done{}
	}
	if r := p.prove(t, risks(fooTest), changedFoo); len(p.runs) != 0 || r.Verdict != verify.Failed {
		t.Errorf("%d runs, %s", len(p.runs), r.Verdict)
	}
}

func TestSkippedTests(t *testing.T) {
	t.Parallel()
	p := proof(nil)
	e := risks(fooTest)
	e.Skips = []artifacts.Skip{{Path: fooTest, Reason: "a guard (of\nwhat holds) " + strings.Repeat("long ", 200)}, {Path: "other/o.go", Reason: "x"}}
	r := p.prove(t, e, changedFoo)
	one(t, "skipped", r, verify.Passed, "risk test: "+fooTest+": skip (not seen red first: a guard (of what holds) long")
	if len(p.runs) != 0 {
		t.Errorf("%d runs", len(p.runs))
	}
	if l := said(r)[0]; len(l) > 450 || strings.Contains(l, "\n") {
		t.Errorf("a note of %d bytes", len(l))
	}
}

// What cannot be run is named and fails nothing.
func TestWhatNobodyCanRun(t *testing.T) {
	t.Parallel()
	head := "risk test: " + fooTest + ": skip (not proved: "
	own := func(profile string) func(*proving) {
		return func(p *proving) {
			delete(p.files, ".ai/profiles/go/profile.yaml")
			p.files[".ai/profiles/own/verify.sh"] = "exit 0\n"
			p.files[".ai/profiles/own/profile.yaml"] = profile
		}
	}
	mine := func(r *verify.Request) { r.Profiles = []string{"generic", "own"} }
	ci := func(r *verify.Request) { r.FullRun = "ci" }
	for name, c := range map[string]struct {
		set  func(*proving)
		req  func(*verify.Request)
		word string
	}{
		"only generic":            {nil, func(r *verify.Request) { r.Profiles = []string{"generic"} }, "no profile"},
		"a script of no scope":    {own("name: own\n"), mine, "scope: changed"},
		"a profile that extends":  {own("name: own\nextends: go\nscope: [changed]\n"), mine, "Reel does not run"},
		"a module of its own":     {func(p *proving) { p.files["internal/go.mod"] = "module x\n" }, func(*verify.Request) {}, "a Go module of its own"},
		"the map leaves it to CI": {func(p *proving) { p.files[".ai/verify/go.map"] = "internal/foo/**  -\n" }, ci, "the map leaves it to CI"},
	} {
		p := proof(nil)
		if c.set != nil {
			c.set(p)
		}
		r := p.prove(t, risks(fooTest), changedFoo, c.req)
		one(t, name, r, verify.Passed, head, c.word)
		if len(p.runs) != 0 {
			t.Errorf("%s: %d runs", name, len(p.runs))
		}
	}
	p := proof(nil)
	r := p.prove(t, risks("internal/foo/foo.go"), changedFoo)
	one(t, "not a test", r, verify.Passed, "risk test: internal/foo/foo.go: skip (not proved: ", "no test file of Go")
}

// script is a project with a script of its own, narrowed to the changed files.
func script() (*proving, []string) {
	p := &proving{project: &project{files: map[string]string{
		".ai/profiles/own/profile.yaml": "name: own\nscope: [changed]\n", ".ai/profiles/own/verify.sh": "exit 0\n",
		".ai/scripts/lib/profile.sh": "", "a.sh": "", "tests/a.sh": "",
	}}, green: says(0, "own: tests: pass"), red: says(1, "own: tests: fail (1 of 2)")}
	return p, []string{"a.sh", "tests/a.sh"}
}

func ownOnly(r *verify.Request) { r.Profiles = []string{"generic", "own"} }

// A script of the project is given the one test, in the tree and then from the copy.
func TestAScriptOfTheProject(t *testing.T) {
	t.Parallel()
	p, changed := script()
	r := p.prove(t, risks("tests/a.sh"), changed, ownOnly)
	one(t, "proven", r, verify.Passed, "risk test: tests/a.sh: pass (red without the change: ", "own: tests: fail (1 of 2)")
	if len(p.runs) != 2 {
		t.Fatalf("%d runs", len(p.runs))
	}
	for i, at := range []string{before, before} {
		c := p.runs[i]
		if strings.Join(c.Args, " ") != "bash "+at+"/.ai/profiles/own/verify.sh" || string(c.Files["JIG_VERIFY_FILES"]) != "tests/a.sh\n" {
			t.Errorf("%q %q", c.Args, c.Files["JIG_VERIFY_FILES"])
		}
		for _, v := range []string{"JIG_PROJECT=" + at, "JIG_LIB=" + at + "/.ai/scripts/lib", "JIG_VERIFY_SCOPE=changed"} {
			if !slices.Contains(c.Env, v) {
				t.Errorf("run %d has no %s: %q", i, v, c.Env)
			}
		}
		if !c.Keep.MatchString("own: tests: fail (1 of 2)") || !c.Keep.MatchString("own: test:unit: pass") {
			t.Error("its lines are not kept")
		}
	}

	for name, c := range map[string]struct {
		green, red func(verify.Command) verify.Done
		verdict    verify.Verdict
		head, word string
	}{
		"only skips": {green: says(2, "own: tests: skip (scope: nothing of it)"), verdict: verify.Passed,
			head: "risk test: tests/a.sh: skip (not proved: ", word: "skipped"},
		"says nothing": {green: says(0, ""), verdict: verify.Passed, head: "risk test: tests/a.sh: skip (not proved: ", word: "no line"},
		"fails alone": {green: says(1, "own: tests: fail"), verdict: verify.Failed,
			head: "risk test: tests/a.sh: fail (", word: "does not pass run by itself"},
		"ends badly, says nothing": {red: says(1, "syntax error"), verdict: verify.Failed,
			head: "risk test: tests/a.sh: fail (never seen red: ", word: "no line"},
		"skips without the change": {red: says(2, "own: tests: skip"), verdict: verify.Passed,
			head: "risk test: tests/a.sh: skip (not proved: ", word: "skipped own: tests: skip"},
		// A check that was skipped for want of a tool may be the one that runs the test.
		"a tool is missing": {green: says(0, "own: lint: pass", "own: tests: skip (no php)"), verdict: verify.Passed,
			head: "risk test: tests/a.sh: skip (not proved: ", word: "the script of own skipped own: tests: skip (no php)"},
		"fails beside a missing tool": {green: says(1, "own: lint: fail", "own: tests: skip (no php)"), verdict: verify.Failed,
			head: "risk test: tests/a.sh: fail (", word: "does not pass run by itself"},
		"says it failed and exits 0": {green: says(0, "own: lint: fail", "own: tests: skip (no php)"), verdict: verify.Failed,
			head: "risk test: tests/a.sh: fail (", word: "does not pass run by itself"},
		"killed, says the shell": {red: says(1, "verify.sh: line 3:  4123 Killed: 9               ./t", "own: tests: fail"),
			verdict: verify.Unfinished, head: "risk test: tests/a.sh: incomplete (", word: "its test process was killed"},
		"red beside a missing tool": {red: says(1, "own: lint: fail", "own: tests: skip (no php)"), verdict: verify.Passed,
			head: "risk test: tests/a.sh: skip (not proved: ", word: "skipped own: tests: skip (no php)"},
		"passes without the tool": {red: says(0, "own: lint: pass", "own: tests: skip (no php)"), verdict: verify.Passed,
			head: "risk test: tests/a.sh: skip (not proved: ", word: "skipped own: tests: skip (no php)"},
		"a skip by scope": {green: says(0, "own: tests: pass", "own: other: skip (scope: nothing of it)"),
			red: says(1, "own: tests: fail", "own: other: skip (scope: nothing of it)"), verdict: verify.Passed,
			head: "risk test: tests/a.sh: pass (", word: "own: tests: fail"},
		"killed from outside": {green: says(1, "signal: killed", "own: tests: fail"), verdict: verify.Unfinished,
			head: "risk test: tests/a.sh: incomplete (", word: "killed"},
		"refused": {red: ends(verify.Done{Code: 1, Refused: true, Output: []byte("own: tests: fail\n")}), verdict: verify.Blocked,
			head: "risk test: tests/a.sh: blocked (", word: "the sandbox"},
		"not started": {green: ends(verify.Done{Code: 127}), verdict: verify.Blocked,
			head: "risk test: tests/a.sh: blocked (", word: "exit 127"},
		"did not finish": {green: says(3, ""), verdict: verify.Unfinished, head: "risk test: tests/a.sh: incomplete (", word: "did not finish"},
	} {
		p, changed := script()
		if c.green != nil {
			p.green = c.green
		}
		if c.red != nil {
			p.red = c.red
		}
		one(t, name, p.prove(t, risks("tests/a.sh"), changed, ownOnly), c.verdict, c.head, c.word)
	}
}

// A hotfix's bug test is run in the tree itself, and a skipped check is no sight of it.
func TestAHotfixByAScript(t *testing.T) {
	t.Parallel()
	p, changed := script()
	one(t, "in the tree", p.prove(t, bugs("tests/a.sh"), changed, ownOnly), verify.Passed, "bug test: tests/a.sh: pass (")
	if len(p.runs) != 1 || p.runs[0].Without != nil || p.runs[0].Args[1] != root+"/.ai/profiles/own/verify.sh" {
		t.Errorf("%+v", p.runs)
	}
	p, changed = script()
	p.green = says(0, "own: lint: pass", "own: tests: skip (no php)")
	one(t, "a tool is missing", p.prove(t, bugs("tests/a.sh"), changed, ownOnly), verify.Passed,
		"bug test: tests/a.sh: skip (not proved: ", "no php")
}

// A build or a set-up that fails in another kept file says nothing of the test: it is run once more
// with those files put back too, and only that run decides.
func TestAFailureElsewhere(t *testing.T) {
	t.Parallel()
	helper, neighbour, added := "internal/footest/h.go", "internal/foo/other_test.go", "internal/newpkg/n.go"
	kept := []string{"vendor/a/a.go", "internal/foo/testdata/d.go", ".ai/x.go", "go.mod"}
	changed := append(append([]string{helper, neighbour, added}, kept...), changedFoo...)
	inHelper := says(1, "# example.com/x/internal/footest", "internal/footest/h.go:3:9: undefined: foo.New",
		"FAIL\texample.com/x/internal/foo [build failed]")
	setup := says(1, "# example.com/x/internal/foo",
		"internal/foo/other_test.go:4:1: no required module provides package example.com/x/internal/newpkg; to add it:",
		"FAIL\texample.com/x/internal/foo [setup failed]")
	own := says(1, "internal/foo/foo_test.go:3:28: undefined: New", "FAIL\tx [build failed]")
	nowhere := says(1, "internal/bar/bar.go:3:9: undefined: Other", "FAIL\tx [build failed]")
	old := says(1, "internal/foo/foo.go:3:9: undefined: Other", "FAIL\tx [build failed]")
	for name, c := range map[string]struct {
		first, second func(verify.Command) verify.Done
		verdict       verify.Verdict
		head, word    string
	}{
		"a helper, then passes":           {inHelper, passes, verify.Failed, refusedRed, "passes without the change too"},
		"a set-up elsewhere, then passes": {setup, passes, verify.Failed, refusedRed, "passes without the change too"},
		"a set-up elsewhere, then fails":  {setup, breaks, verify.Passed, proven, "got 1, want 2"},
		"then its own file":               {inHelper, own, verify.Passed, proven, "it does not build without the change"},
		"then elsewhere still":            {inHelper, nowhere, verify.Failed, refusedRed, "it could not be set up without the change"},
		// Such as code of the base that does not fit a dependency the change raised.
		"then in what was put back": {inHelper, old, verify.Failed, refusedRed, "it could not be set up without the change"},
	} {
		p := proof(map[string]string{helper: "package footest\n", neighbour: "package foo\n", added: "package newpkg\n"})
		p.red = func(cmd verify.Command) verify.Done {
			if slices.Contains(cmd.Without, neighbour) {
				return c.second(cmd)
			}
			return c.first(cmd)
		}
		r := p.prove(t, risks(fooTest), changed)
		one(t, name, r, c.verdict, c.head, c.word)
		if len(p.runs) != 3 {
			t.Errorf("%s: %d runs", name, len(p.runs))
			continue
		}
		back := p.runs[2].Without
		for _, f := range []string{helper, neighbour, added, "internal/foo/foo.go"} {
			if !slices.Contains(back, f) {
				t.Errorf("%s: %s is not put back: %q", name, f, back)
			}
		}
		for _, f := range append(kept, fooTest) {
			if slices.Contains(back, f) {
				t.Errorf("%s: %s is put back", name, f)
			}
		}
	}
}

// Of the profiles that run a test, one that fails it wins, and only one that passed it counts for red.
func TestTwoProfiles(t *testing.T) {
	t.Parallel()
	both := func() *proving {
		return proof(map[string]string{".ai/profiles/own/profile.yaml": "name: own\nscope: [changed]\n", ".ai/profiles/own/verify.sh": "exit 0\n"})
	}
	with := func(r *verify.Request) { r.Profiles = []string{"generic", "go", "own"} }
	script := func(c verify.Command) bool { return c.Args[0] == "bash" }

	p := both()
	p.green = func(c verify.Command) verify.Done {
		if script(c) {
			return says(1, "own: tests: fail")(c)
		}
		return passes(c)
	}
	one(t, "one fails", p.prove(t, risks(fooTest), changedFoo, with), verify.Failed, notAlone, "does not pass")

	p = both()
	p.green = func(c verify.Command) verify.Done {
		if script(c) {
			return says(2, "own: tests: skip")(c)
		}
		return passes(c)
	}
	p.red = func(c verify.Command) verify.Done {
		if script(c) {
			return says(1, "own: tests: fail")(c)
		}
		return passes(c)
	}
	one(t, "the red of one that did not pass it", p.prove(t, risks(fooTest), changedFoo, with), verify.Failed, refusedRed)
	for _, c := range p.runs {
		if len(c.Without) > 0 && script(c) {
			t.Error("a profile that did not pass the test ran it without the change")
		}
	}
}

// Time that runs out leaves the rest unproved and says so; the project's checks passed, so a person decides.
func TestTheTimeRunsOut(t *testing.T) {
	t.Parallel()
	p := proof(map[string]string{"internal/foo/b_test.go": testA})
	p.green = ends(verify.Done{Code: -1, Late: true})
	r := p.prove(t, risks(fooTest, "internal/foo/b_test.go"), append([]string{"internal/foo/b_test.go"}, changedFoo...))
	lines := said(r)
	if r.Verdict != verify.Blocked || len(p.runs) != 1 || len(lines) != 2 {
		t.Fatalf("%s, %d runs, %q", r.Verdict, len(p.runs), lines)
	}
	for _, l := range lines {
		if !strings.HasSuffix(l, ": blocked (the time of the checks ran out before it was proved)") {
			t.Error(l)
		}
	}
	if strings.Contains(r.Section(), "verify.full_run") {
		t.Errorf("a hint that mends nothing:\n%s", r.Section())
	}
}

// Output goes into the document only for a test that does not pass alone.
func TestTheOutputThatIsQuoted(t *testing.T) {
	t.Parallel()
	p := proof(nil)
	p.green = says(1, "=== RUN   TestA", "marker of the green run", "--- FAIL: TestA (0.00s)")
	if r := p.prove(t, risks(fooTest), changedFoo); !strings.Contains(r.Section(), "marker of the green run") {
		t.Errorf("%s", r.Section())
	}
	p = proof(nil)
	p.red = says(1, "=== RUN   TestA", "marker of the red run", "--- FAIL: TestA (0.00s)")
	if r := p.prove(t, risks(fooTest), changedFoo); strings.Contains(r.Log(), "marker of the red run") {
		t.Errorf("%s", r.Log())
	}
}

// A hotfix names the test of the bug, and one that passes by itself is enough.
func TestAHotfix(t *testing.T) {
	t.Parallel()
	const second = "internal/foo/b_test.go"
	passing := "bug test: " + fooTest + ": pass (seen passing by itself)"
	failing := func(c verify.Command) verify.Done {
		if strings.Contains(strings.Join(c.Args, " "), "TestB") {
			return breaks(c)
		}
		return passes(c)
	}
	two := func() *proving { return proof(map[string]string{second: "package foo\nfunc TestB(t *testing.T) {}\n"}) }

	for name, c := range map[string]struct{ tests []string }{"none named": {}, "none in the tree": {[]string{"gone_test.go", "../x_test.go"}}} {
		p := proof(nil)
		r := p.prove(t, bugs(c.tests...), changedFoo)
		one(t, name, r, verify.Failed, "bug test: What can break: fail (name the test that reproduces the bug", "table headed What can break", giver)
		if len(p.runs) != 0 {
			t.Errorf("%s: %d runs", name, len(p.runs))
		}
	}

	// A test that was there before counts, a skip does not stand in for it, and no red is asked.
	p := proof(nil)
	e := bugs(fooTest)
	e.Skips = []artifacts.Skip{{Path: fooTest, Reason: "x"}}
	r := p.prove(t, e, []string{"internal/foo/foo.go"})
	one(t, "outside the change", r, verify.Passed, passing)
	if len(p.runs) != 1 || p.runs[0].Without != nil {
		t.Errorf("%+v", p.runs)
	}

	p = two()
	p.green = failing
	r = p.prove(t, bugs(fooTest, second), changedFoo)
	want := []string{passing, "bug test: " + second + ": skip (not seen passing by itself)"}
	if got := said(r); r.Verdict != verify.Passed || !slices.Equal(got, want) {
		t.Errorf("one green: %s %q", r.Verdict, got)
	}

	p = proof(nil)
	p.green = breaks
	one(t, "none green", p.prove(t, bugs(fooTest), changedFoo), verify.Failed, "bug test: "+fooTest+": fail (", "does not pass run by itself", giver)

	p = proof(nil)
	p.green = ends(verify.Done{Code: 126})
	one(t, "held", p.prove(t, bugs(fooTest), changedFoo), verify.Blocked, "bug test: "+fooTest+": blocked (")

	p = proof(nil)
	one(t, "nobody runs it", p.prove(t, bugs("internal/foo/foo.go"), changedFoo), verify.Passed,
		"bug test: internal/foo/foo.go: skip (not proved: ")
}

// A test the sandbox refused is proved nowhere else: it waits for a person, but where one is asked
// before the merge it is left to CI and named.
func TestARefusedRiskTest(t *testing.T) {
	t.Parallel()
	const left = "not proved: the sandbox refused it, left to CI"
	refused := ends(verify.Done{Code: 1, Refused: true})
	for name, c := range map[string]struct {
		access     string
		ci, hotfix bool
		green, red func(verify.Command) verify.Done
		verdict    verify.Verdict
		line       string
		left       []string
	}{
		"closed, nobody waits": {access: "closed", green: refused, red: breaks, verdict: verify.Blocked,
			line: held + "the sandbox or the closed network refused it)"},
		"closed, without the change": {access: "closed", green: passes, red: refused, verdict: verify.Blocked,
			line: held + "the sandbox or the closed network refused it)"},
		"left to CI": {access: "closed", ci: true, green: refused, red: breaks, verdict: verify.Passed,
			line: "risk test: " + fooTest + ": skip (" + left + ")", left: []string{"risk test: " + fooTest}},
		"left to CI without the change": {access: "open", ci: true, green: passes, red: refused, verdict: verify.Passed,
			line: "risk test: " + fooTest + ": skip (" + left + ")", left: []string{"risk test: " + fooTest}},
		"the bug test": {access: "closed", ci: true, hotfix: true, green: refused, red: breaks, verdict: verify.Passed,
			line: "bug test: " + fooTest + ": skip (" + left + ")", left: []string{"bug test: " + fooTest}},
		"a busy port": {access: "open", ci: true, green: ends(verify.Done{Code: 1, Busy: true}), red: breaks, verdict: verify.Blocked,
			line: held + "a port it needs is busy)"},
		"begun before": {ci: true, green: refused, red: breaks, verdict: verify.Blocked,
			line: held + "the sandbox or the closed network refused it)"},
	} {
		p := proof(nil)
		p.green, p.red = c.green, c.red
		asked := risks(fooTest)
		if c.hotfix {
			asked = bugs(fooTest)
		}
		report := p.prove(t, asked, changedFoo, func(r *verify.Request) { r.Access, r.ToCI = c.access, c.ci })
		if got := said(report); report.Verdict != c.verdict || !slices.Equal(got, []string{c.line}) || !slices.Equal(report.Left(), c.left) {
			t.Errorf("%s: %s %q left %q, want %s %q left %q", name, report.Verdict, got, report.Left(), c.verdict, c.line, c.left)
		}
		// A test that was left is named among what nobody may have checked too.
		if strings.Contains(report.Section(), artifacts.MacUnchecked) != (c.left != nil) {
			t.Errorf("%s: %s", name, report.Section())
		}
	}
}

// Where a profile covers the tests of go, a test is asked of it first and of go after. A refusal met
// on either side is left to CI by name, unless the other side proves the test: nothing that was left
// is merged unasked. A test that fails on the change is a fault, which no refusal hides.
func TestARefusedTestOfACoveredCheck(t *testing.T) {
	t.Parallel()
	refused := ends(verify.Done{Code: 1, Refused: true})
	green, red := says(0, "upper: tests: pass"), says(1, "upper: tests: fail")
	skips := says(2, "upper: tests: skip")
	type side struct {
		green, red func(verify.Command) verify.Done
	}
	proving, failing := side{passes, breaks}, side{breaks, breaks}
	idle, killed := ends(verify.Done{}), ends(verify.Done{Code: 137})
	refusing, unproved := side{refused, breaks}, side{passes, passes}
	const (
		kept   = "skip (not proved: the sandbox refused it, left to CI"
		stop   = "blocked (the sandbox or the closed network refused it"
		ok     = "pass ("
		faulty = "fail (it does not pass run by itself"
	)
	for name, c := range map[string]struct {
		// upper is the runner, nil for one with no scope to run a single test; own is a second one.
		upper, own *side
		golang     side
		access     string
		ci         bool
		// risk and bug are how the line of the test begins, after the test's name.
		risk, bug string
	}{
		"the runner cannot run one, go refused":      {golang: refusing, access: "closed", ci: true, risk: kept, bug: kept},
		"the runner refused, go failing":             {upper: &side{refused, red}, golang: failing, access: "closed", ci: true, risk: faulty, bug: faulty},
		"the runner refused, go never red":           {upper: &side{refused, red}, golang: unproved, access: "closed", ci: true, risk: kept},
		"the runner refused, go runs no test":        {upper: &side{refused, red}, golang: side{idle, idle}, access: "closed", ci: true, risk: kept, bug: kept},
		"the runner refused, go killed":              {upper: &side{refused, red}, golang: side{killed, killed}, access: "closed", ci: true, risk: kept, bug: kept},
		"the runner refused, go proving":             {upper: &side{refused, red}, golang: proving, access: "closed", ci: true, risk: ok, bug: ok},
		"the runner refused without the change":      {upper: &side{green, refused}, golang: unproved, access: "closed", ci: true, risk: kept},
		"refused without the change, go failing":     {upper: &side{green, refused}, golang: failing, access: "closed", ci: true, risk: faulty},
		"the runner skips, go refused without":       {upper: &side{skips, red}, golang: side{passes, refused}, access: "closed", ci: true, risk: kept},
		"the runner skips without, go refused":       {upper: &side{green, skips}, golang: refusing, access: "closed", ci: true, risk: kept},
		"the runner skips, go refused":               {upper: &side{skips, red}, golang: refusing, access: "closed", ci: true, risk: kept, bug: kept},
		"one runner refused, one skips the red":      {upper: &side{refused, red}, own: &side{green, skips}, golang: unproved, access: "closed", ci: true, risk: kept},
		"the runner never red, go refused":           {upper: &side{green, green}, golang: refusing, access: "closed", ci: true, risk: "fail (never seen red"},
		"before the access, go refused":              {golang: refusing, risk: stop, bug: stop},
		"nobody waits for CI, go refused":            {golang: refusing, access: "closed", risk: stop, bug: stop},
		"nobody waits, the runner refused, go fails": {upper: &side{refused, red}, golang: failing, access: "closed", risk: stop, bug: stop},
		"nobody waits, the runner refused, go prove": {upper: &side{refused, red}, golang: proving, access: "closed", risk: stop, bug: stop},
	} {
		for _, hotfix := range []bool{false, true} {
			want, head, asked := c.risk, "risk test: "+fooTest, risks(fooTest)
			if hotfix {
				want, head, asked = c.bug, "bug test: "+fooTest, bugs(fooTest)
			}
			if want == "" {
				continue
			}
			scope := "scope: [changed]\n"
			if c.upper == nil {
				scope = ""
			}
			files := own("upper", "name: upper\n"+scope+"covers: [go:tests]\nchecks: [tests]\n")
			profiles := []string{"generic", "upper", "go"}
			if c.own != nil {
				maps.Copy(files, own("own", "name: own\nscope: [changed]\nchecks: [tests]\n"))
				profiles = []string{"generic", "upper", "own", "go"}
			}
			p := proof(files)
			p.there, p.answer = map[string]string{}, versions(nil)
			// The check of the whole profile passes, which the evidence asks for.
			p.printing(map[string]verify.Done{scriptOf("upper"): prints(0, "upper: tests: pass"), scriptOf("own"): prints(0, "own: tests: pass")})
			answer := func(without bool) func(verify.Command) verify.Done {
				return func(cmd verify.Command) verify.Done {
					by := c.golang
					switch line := strings.Join(cmd.Args, " "); {
					case strings.Contains(line, "profiles/upper/"):
						by = *c.upper
					case strings.Contains(line, "profiles/own/"):
						// The lines of a script name its profile.
						by = side{says(0, "own: tests: pass"), says(2, "own: tests: skip")}
					}
					if without {
						return by.red(cmd)
					}
					return by.green(cmd)
				}
			}
			p.green, p.red = answer(false), answer(true)
			report := p.prove(t, asked, changedFoo, func(r *verify.Request) {
				r.Profiles, r.Stacks, r.Main = profiles, true, p.project
				r.Access, r.ToCI = c.access, c.ci
			})
			var left []string
			if want == kept {
				left = []string{head}
			}
			verdict := map[string]verify.Verdict{kept: verify.Passed, ok: verify.Passed, stop: verify.Blocked}[want]
			if verdict == "" {
				verdict = verify.Failed
			}
			got := said(report)
			if len(got) != 1 || !strings.HasPrefix(got[0], head+": "+want) || report.Verdict != verdict || !slices.Equal(report.Left(), left) {
				t.Errorf("%s: %s: %s %q left %q, want %s %q left %q\n%s", name, head, report.Verdict, got, report.Left(), verdict, want, left, report.Section())
			}
		}
	}
}
