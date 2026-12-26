package verify_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/verify"
)

// A red package of go is tested again without the change, and what was red there for the same reason is nobody's
// to repair.

const copyRoot = "/w/before"

// What `go test` wrote of packages that failed in the ordinary way, and of ones that did not end so.
const (
	olderNode = "no Node 24.15 or later: Node v23.6.1 is older"
	oldNode   = "--- FAIL: TestParent (0.00s)\n    --- FAIL: TestParent/a_b (0.00s)\n        s_test.go:3: " + olderNode + "\n" +
		"FAIL\nFAIL\texample.com/x/sub\t0.374s\nFAIL\n"
)

// compared runs the checks of a project of go whose tests said red, and said without in the copy.
func compared(t *testing.T, changed []string, red, without verify.Done, with func(*verify.Request)) (*project, verify.Report) {
	t.Helper()
	p := goProject(nil)
	p.answer = func(line string) verify.Done {
		switch {
		case !strings.HasPrefix(line, "go test"):
			return verify.Done{}
		case p.got[len(p.got)-1].Without != nil:
			return without
		}
		return red
	}
	req := verify.Request{Profiles: []string{"go"}, FullRun: "local", Changed: changed, Access: "closed", Compares: true, Before: copyRoot}
	if with != nil {
		with(&req)
	}
	return p, p.run(t, req)
}

func failed(output string) verify.Done { return verify.Done{Code: 1, Output: []byte(output)} }

func copies(p *project) (out []verify.Command) {
	for _, c := range p.got {
		if c.Without != nil {
			out = append(out, c)
		}
	}
	return out
}

const goTestsLine = "go: tests (go test): "

// states are the states of the lines of the tests, in order.
func oldStates(r verify.Report) (out []string) {
	for _, line := range r.Lines() {
		if rest, ok := strings.CutPrefix(line, goTestsLine); ok {
			state, _, _ := strings.Cut(rest, " ")
			out = append(out, state)
		}
	}
	return out
}

func TestAnOldRedOfGoIsNotRepaired(t *testing.T) {
	t.Parallel()
	later := strings.Replace(oldNode, "0.374s", "1.900s", 1)
	p, r := compared(t, []string{"internal/foo/foo.go"}, failed(oldNode), failed(later), nil)
	want := goTestsLine + "blocked (red without the change too: example.com/x/sub TestParent/a_b: s_test.go:3: " + olderNode + ")"
	if r.Verdict != verify.Blocked || !slices.Contains(r.Lines(), want) {
		t.Fatalf("%s %q", r.Verdict, r.Lines())
	}
	got := copies(p)
	if len(got) != 1 || strings.Join(got[0].Args, " ") != "go test ./..." ||
		!slices.Equal(got[0].Without, []string{"internal/foo/foo.go"}) || !got[0].Untouched {
		t.Errorf("%+v", got)
	}
	section := r.Section()
	for _, part := range []string{"it was not sent to repair", "Verify again", "Output of go:\n\n    --- FAIL: TestParent"} {
		if !strings.Contains(section, part) {
			t.Errorf("the section lacks %q:\n%s", part, section)
		}
	}
	if strings.Contains(section, "verify.full_run: ci") {
		t.Errorf("the advice of a refusal:\n%s", section)
	}
	document := verify.Document(r, nil)
	if old := artifacts.OldRed(document); len(old) != 1 || old[0] != want || len(artifacts.RedChecks(document)) != 0 {
		t.Errorf("%q %q", artifacts.OldRed(document), artifacts.RedChecks(document))
	}
}

// Whatever is in doubt stays the change's to mend.
func TestWhatIsNotTheSameRedIsRepaired(t *testing.T) {
	t.Parallel()
	const source = "internal/foo/foo.go"
	// pkg is a package that failed in the ordinary way with what stands before its end.
	pkg := func(tests string) string { return tests + "FAIL\nFAIL\texample.com/x/sub\t0.3s\nFAIL\n" }
	one := "--- FAIL: TestA (0.00s)\n    a_test.go:3: old\n"
	unit := pkg("--- FAIL: TestParent (0.00s)\n    --- FAIL: TestParent/a (0.00s)\n        s_test.go:3: old\n")
	for name, c := range map[string]struct {
		changed      []string
		red, without verify.Done
		// reruns is how often the copy is asked.
		reruns int
	}{
		"a test that passes without the change": {red: failed(pkg(one)), without: verify.Done{Output: []byte("ok  \texample.com/x/sub\t0.3s\n")}, reruns: 1},
		"another message":                       {red: failed(pkg(one)), without: failed(pkg("--- FAIL: TestA (0.00s)\n    a_test.go:3: older\n")), reruns: 1},
		"another value of one message": {red: failed(pkg("--- FAIL: TestA (0.00s)\n    a_test.go:3: expected 3 got 5\n")),
			without: failed(pkg("--- FAIL: TestA (0.00s)\n    a_test.go:3: expected 3 got 4\n")), reruns: 1},
		"another time in one message": {red: failed(pkg("--- FAIL: TestA (0.00s)\n    a_test.go:3: got 10:00:00, want 12:00:00 (2s)\n")),
			without: failed(pkg("--- FAIL: TestA (0.00s)\n    a_test.go:3: got 09:59:00, want 12:00:00 (3s)\n")), reruns: 1},
		"a line more in the message": {red: failed(pkg(one + "        and more\n")), without: failed(pkg(one)), reruns: 1},
		"a subtest the change broke under an old red parent": {red: failed(pkg("--- FAIL: TestParent (0.00s)\n    --- FAIL: TestParent/a (0.00s)\n        s_test.go:3: old\n    --- FAIL: TestParent/b (0.00s)\n        s_test.go:3: old\n")),
			without: failed(unit), reruns: 1},
		"what a parent says after its subtests": {red: failed(pkg("--- FAIL: TestParent (0.00s)\n    --- FAIL: TestParent/a (0.00s)\n        s_test.go:3: old\n    s_test.go:9: new\n")),
			without: failed(unit), reruns: 1},
		"a test that wrote nothing": {red: failed(pkg("--- FAIL: TestA (0.00s)\n")), without: failed(pkg("--- FAIL: TestA (0.00s)\n"))},
		"a package with no test named": {red: failed("open x: no such file\nFAIL\nFAIL\texample.com/x/sub\t0.3s\n"),
			without: failed("open x: no such file\nFAIL\nFAIL\texample.com/x/sub\t0.3s\n")},
		"a failed test headed after a prompt": {red: failed(pkg(one + "cannot ask--- FAIL: TestAsk (0.00s)\n    a_test.go:9: new\n")), without: failed(pkg(one))},
		"a panic": {red: failed(one + "panic: boom [recovered]\nFAIL\texample.com/x/sub\t0.3s\n"),
			without: failed(one + "panic: boom [recovered]\nFAIL\texample.com/x/sub\t0.3s\n")},
		"an exit": {red: failed("--- FAIL: TestA (0.00s)\n    a_test.go:3: old\nFAIL\texample.com/x/sub\t0.3s\n"),
			without: failed("--- FAIL: TestA (0.00s)\n    a_test.go:3: old\nFAIL\texample.com/x/sub\t0.3s\n")},
		"something said after the tests": {red: failed(one + "FAIL\nleaked\nFAIL\texample.com/x/sub\t0.3s\n"),
			without: failed(one + "FAIL\nleaked\nFAIL\texample.com/x/sub\t0.3s\n")},
		"a test that does not end in the copy as it did": {red: failed(pkg(one)), without: failed(one + "FAIL\texample.com/x/sub\t0.3s\n"), reruns: 1},
		"a check table the change edited":                {changed: []string{".ai/profiles/go/profile.yaml"}, red: failed(pkg(one)), without: failed(pkg(one))},
		"a map the change edited":                        {changed: []string{source, ".ai/verify/go.map"}, red: failed(pkg(one)), without: failed(pkg(one))},
		"a test the change edited":                       {changed: []string{source, "sub/s_test.go"}, red: failed(pkg(one)), without: failed(pkg(one))},
		"data of a test the change edited":               {changed: []string{"sub/testdata/a.txt"}, red: failed(pkg(one)), without: failed(pkg(one))},
		"a test of the root that the change edited":      {changed: []string{"a_test.go"}, red: failed(pkg(one)), without: failed(pkg(one))},
		"more than is read": {red: failed(pkg("--- FAIL: TestA (0.00s)\n" + strings.Repeat("    a_test.go:3: old\n", 20000))),
			without: failed(pkg("--- FAIL: TestA (0.00s)\n" + strings.Repeat("    a_test.go:3: old\n", 20000)))},
		"a copy out of time":  {red: failed(pkg(one)), without: verify.Done{Code: 1, Late: true, Output: []byte(pkg(one))}, reruns: 1},
		"a copy not made":     {red: failed(pkg(one)), without: verify.Done{Code: -1, Uncopied: "no room"}, reruns: 1},
		"a copy killed":       {red: failed(pkg(one)), without: verify.Done{Code: 137, Output: []byte(pkg(one))}, reruns: 1},
		"a refusal in a copy": {red: failed(pkg(one)), without: failed(pkg(one + "    a_test.go:4: listen tcp: bind: operation not permitted\n")), reruns: 1},
	} {
		changed := c.changed
		if changed == nil {
			changed = []string{source}
		}
		p, r := compared(t, changed, c.red, c.without, nil)
		if r.Verdict != verify.Failed || !slices.Equal(oldStates(r), []string{"fail"}) || len(copies(p)) != c.reruns {
			t.Errorf("%s: %s %q, %d reruns", name, r.Verdict, r.Lines(), len(copies(p)))
		}
	}
}

// New and old reds of one run stand apart: the new ones are repaired.
func TestOldAndNewRedsAreToldApart(t *testing.T) {
	t.Parallel()
	other := "--- FAIL: TestB (0.00s)\n    b_test.go:3: new\nFAIL\nFAIL\texample.com/x/other\t0.3s\n"
	both := failed("--- FAIL: TestA (0.00s)\n    a_test.go:3: old\nFAIL\nFAIL\texample.com/x/sub\t0.3s\n" + other + "FAIL\n")
	without := failed("--- FAIL: TestA (0.00s)\n    a_test.go:3: old\nFAIL\nFAIL\texample.com/x/sub\t0.3s\nok  \texample.com/x/other\t0.1s\nFAIL\n")
	p, r := compared(t, []string{"other/o.go"}, both, without, nil)
	if r.Verdict != verify.Failed || !slices.Equal(oldStates(r), []string{"fail", "blocked"}) ||
		!slices.Contains(r.Lines(), goTestsLine+"blocked (red without the change too: example.com/x/sub TestA: a_test.go:3: old)") {
		t.Fatalf("%s %q", r.Verdict, r.Lines())
	}
	if got := copies(p); len(got) != 1 || strings.Join(got[0].Args, " ") != "go test ./..." {
		t.Errorf("%+v", got)
	}
	if !strings.Contains(r.Section(), "it was not sent to repair") {
		t.Errorf("no word of the old red in a mixed report:\n%s", r.Section())
	}
}

// A hotfix is there to mend a red of the base, a run begun before goes on as it did, a container has no
// copy, and a change of no file still runs in the copy.
func TestWhenTheCopyIsAsked(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		with   func(*verify.Request)
		reruns int
		state  string
	}{
		"a hotfix": {func(r *verify.Request) {
			r.Evidence = &artifacts.Evidence{Hotfix: true, Tests: []string{"internal/foo/foo_test.go"}}
		}, 0, "fail"},
		"a run begun before": {func(r *verify.Request) { r.Compares = false }, 0, "fail"},
		// What a test left in a service is there for the second run too.
		"open ports": {func(r *verify.Request) { r.Access = "open" }, 0, "fail"},
		// A container has no copy: run there again, a new fault would pass for an old one.
		"in a container": {func(r *verify.Request) {
			r.Place, r.Container = verify.InContainer, "app"
		}, 0, "fail"},
		"risk tests asked": {func(r *verify.Request) { r.Evidence = &artifacts.Evidence{} }, 1, "blocked"},
		"no changed file":  {func(r *verify.Request) { r.Changed = nil }, 1, "blocked"},
	} {
		p, r := compared(t, []string{"internal/foo/foo.go"}, failed(oldNode), failed(oldNode), c.with)
		got := copies(p)
		if len(got) != c.reruns || !slices.Equal(oldStates(r), []string{c.state}) {
			t.Errorf("%s: %d reruns, %q", name, len(got), r.Lines())
		}
		if len(got) == 1 && got[0].Without == nil {
			t.Errorf("%s: the rerun is of the tree", name)
		}
	}
}

// Every other check is repaired as it was: what it writes twice may be a rule about the change itself, or a
// verdict with the reason left out.
func TestOnlyTheTestsOfGoAreAskedAgain(t *testing.T) {
	t.Parallel()
	script := &project{files: map[string]string{".ai/profiles/own/profile.yaml": "name: own\n", ".ai/profiles/own/verify.sh": "",
		".ai/scripts/lib/a.sh": "", "a.sh": ""}}
	script.answer = func(line string) verify.Done {
		if strings.HasPrefix(line, "bash ") {
			return failed("own: changelog: fail\nthe change has no line in the changelog\n")
		}
		return verify.Done{}
	}
	vet := goProject(nil)
	vet.answer = func(line string) verify.Done {
		if strings.HasPrefix(line, "go vet") {
			return failed("sub/a.go:3: missing\n")
		}
		return verify.Done{}
	}
	for name, c := range map[string]struct {
		p    *project
		line string
	}{"own": {script, "own: changelog: fail"}, "go": {vet, "go: static (go vet): fail"}} {
		r := c.p.run(t, verify.Request{Profiles: []string{name}, FullRun: "local", Access: "closed", Compares: true, Before: copyRoot, Changed: []string{"a.sh"}})
		if r.Verdict != verify.Failed || !slices.ContainsFunc(r.Lines(), func(l string) bool { return strings.HasPrefix(l, c.line) }) || len(copies(c.p)) != 0 {
			t.Errorf("%s: %s %q, %d reruns", name, r.Verdict, r.Lines(), len(copies(c.p)))
		}
	}
}
