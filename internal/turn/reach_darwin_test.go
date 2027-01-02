package turn

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// tiny is a module that the real go lists, in place of Reel's own: the Makefile's lists name its packages.
var tiny = map[string]string{
	"go.mod": "module example.com/tiny\n\ngo 1.27\n",
	// m is reached through dep.
	"m/m.go":             "package m\n\nimport _ \"example.com/tiny/dep\"\n",
	"m/m_darwin_test.go": testsIn("m", "TestOnMac"),
	"m/m_test.go":        testsIn("m", "TestLinuxSkips", "TestOrdinary"),
	"m/helpers_test.go":  "package m\n\nfunc help() {}\n",
	// Linux does not build mo at all.
	"mo/mo_darwin.go":      "package mo\n",
	"mo/mo_darwin_test.go": testsIn("mo", "TestOfMacAlone"),
	// TestReads of rd reads cli, which rd does not import.
	"rd/rd.go":                       "package rd\n",
	"rd/rd_darwin_test.go":           testsIn("rd", "TestOfR", "TestReads"),
	"cli/cli.go":                     "package cli\n",
	"cli/cli_darwin_test.go":         testsIn("cli", "TestOfCli"),
	"ci/ci.go":                       "package ci\n\nimport _ \"example.com/tiny/dep\"\n",
	"ci/ci_test.go":                  testsIn("ci", "TestOnCI"),
	"ci/helpers_test.go":             "package ci\n\nfunc help() {}\n",
	"dep/dep.go":                     "package dep\n\nimport _ \"embed\"\n\n//go:embed text.txt\nvar text string\n",
	"dep/dep_darwin.go":              "package dep\n",
	"dep/dep_other.go":               "//go:build !darwin\n\npackage dep\n",
	"dep/os.go":                      "package dep\n\nimport \"runtime\"\n\nvar system = runtime.GOOS\n",
	"dep/text.txt":                   "text\n",
	"dep/testdata/case.txt":          "case\n",
	"dep/dep_test.go":                testsIn("dep", "TestDep"),
	"far/far.go":                     "package far\n",
	laravel + "/laravel.go":          "package laravel\n",
	laravel + "/l_darwin_test.go":    testsIn("laravel", "TestPage"),
	laravel + "/resources/js/app.ts": "app\n",
}

var tinyLists = map[string]string{
	"MAC":       "./m/ ./mo/ ./rd/ ./cli/ ./ci/ ./" + laravel + "/",
	"BY_CI":     "./ci/",
	"MAC_TESTS": "./m/:TestLinuxSkips",
	"MAC_READS": "./rd/:TestReads:./cli/",
}

func testsIn(pkg string, names ...string) string {
	out := "package " + pkg + "\n\nimport \"testing\"\n"
	for _, name := range names {
		out += "\nfunc " + name + "(t *testing.T) {}\n"
	}
	return out
}

// withTinyLists is Reel's Makefile with the lists of the tiny module in place of its own.
func withTinyLists(makefile string) string {
	for name, list := range tinyLists {
		makefile = regexp.MustCompile(`(?m)^override `+name+` := (?:.*\\\n)*.*$`).ReplaceAllLiteralString(makefile, "override "+name+" := "+list)
	}
	return makefile
}

// realGo is the go of this machine with its own home and cache, which the fake hands "list" on to.
var realGo = sync.OnceValues(func() (string, error) {
	program, err := exec.LookPath("go")
	if err != nil {
		return "", err
	}
	out, err := exec.Command(program, "env", "GOCACHE", "GOPATH").Output()
	if err != nil {
		return "", err
	}
	folders := strings.Fields(string(out))
	home, err := os.UserHomeDir()
	return "HOME='" + home + "' GOCACHE='" + folders[0] + "' GOPATH='" + folders[1] + "' GOTOOLCHAIN=local GOWORK=off '" + program + "'", err
})

const (
	allNamed = "go test -run ^(TestLinuxSkips|TestOfCli|TestOfMacAlone|TestOfR|TestOnMac|TestPage|TestReads)$ ./m/ ./mo/ ./rd/ ./cli/ ./" + laravel + "/"
	ofM      = "go test -run ^(TestLinuxSkips|TestOnMac)$ ./m/"
	wholeM   = "go test ./m/"
	wholeAll = "go test ./m/ ./mo/ ./rd/ ./cli/ ./ci/ ./" + laravel + "/"
)

// restore brings the files back to the commit that is checked out.
func (s shipped) restore() {
	s.git("checkout", "-q", "--", ".")
	s.git("clean", "-qfd")
}

// runs holds `run` to these calls, and `check` to refusing exactly where there are any.
func (s shipped) runs(t *testing.T, when string, calls ...string) outcome {
	t.Helper()
	r := s.mac(t, "run")
	if ran := s.ran(t); r.code != 0 || !slices.Equal(ran, calls) {
		t.Errorf("%s: ran %q, not %q: %+v", when, ran, calls, r)
	}
	checked := s.mac(t, "check")
	if len(calls) == 0 && checked.code != 0 || len(calls) != 0 && (checked.code != 1 || !strings.Contains(checked.err, "make mac")) {
		t.Errorf("%s: check: %+v", when, checked)
	}
	return r
}

// put writes each file, and takes away one whose content is "-".
func (s shipped) put(t *testing.T, files map[string]string) {
	t.Helper()
	for file, content := range files {
		if content == "-" {
			remove(t, s.dir, file)
		} else {
			write(t, s.dir, file, content)
		}
	}
}

func newTiny(t *testing.T) shipped {
	t.Helper()
	dir, tools, env, git := checkout(t)
	return shipped{dir, tools, env, git}
}

type change struct {
	name  string
	files map[string]string
	calls []string
}

func (s shipped) each(t *testing.T, changes []change) {
	t.Helper()
	for _, c := range changes {
		s.put(t, c.files)
		s.runs(t, c.name, c.calls...)
		s.restore()
	}
}

// Some 24 runs of scripts/mac-passed, each of which waits for make, git and go list.
func TestWhatAChangeReaches(t *testing.T) {
	t.Parallel()
	s := newTiny(t)
	s.each(t, []change{
		{"nothing changed", nil, nil},
		{"a package nothing of the list imports", map[string]string{"far/far.go": "package far // edited\n"}, nil},
		{"a page of the interface", map[string]string{laravel + "/resources/js/app.ts": "edited\n"}, nil},
		{"a package CI tests whole", map[string]string{"ci/ci.go": "package ci // edited\n\nimport _ \"example.com/tiny/dep\"\n"}, nil},
		{"a test of the Mac in a package CI tests", map[string]string{"ci/new_darwin_test.go": testsIn("ci", "TestNewOnMac")},
			[]string{"go test ./ci/"}},
		{"the tests of a dependency", map[string]string{"dep/dep_test.go": testsIn("dep", "TestOther")}, nil},
		// A package whose own file changed runs whole, as `jig verify` runs it, and Go keeps one result for both.
		{"its own tests", map[string]string{"m/m_test.go": testsIn("m", "TestLinuxSkips")}, []string{wholeM}},
		{"its own code", map[string]string{"m/m.go": "package m // edited\n\nimport _ \"example.com/tiny/dep\"\n"}, []string{wholeM}},
		{"its own test data", map[string]string{"m/testdata/case.txt": "a\n"}, []string{wholeM}},
		{"a dependency", map[string]string{"dep/dep.go": "package dep\n"}, []string{ofM}},
		{"test data", map[string]string{"dep/testdata/case.txt": "other\n"}, []string{ofM}},
		{"a built-in text", map[string]string{"dep/text.txt": "other\n"}, []string{ofM}},
		{"a deleted file", map[string]string{"dep/testdata/case.txt": "-"}, []string{ofM}},
		{"a file in no commit", map[string]string{"dep/new.go": "package dep\n"}, []string{ofM}},
		{"a package another test reads", map[string]string{"cli/cli.go": "package cli // edited\n"},
			[]string{"go test ./cli/", "go test -run ^(TestReads)$ ./rd/"}},
	})
}

// A dozen runs of scripts/mac-passed, as above.
func TestWhatCannotBeToldRunsAllOfTheMac(t *testing.T) {
	t.Parallel()
	s := newTiny(t)
	all := []string{allNamed}
	s.each(t, []change{
		{"a file of the top", map[string]string{"notes.txt": "a\n"}, all},
		{"go.mod", map[string]string{"go.mod": tiny["go.mod"] + "// edited\n"}, all},
		{"a script", map[string]string{"scripts/other.sh": "true\n"}, all},
		{"a folder of no package", map[string]string{"x/data.txt": "a\n"}, all},
		{"a Go file in a folder of no package", map[string]string{"m/sub/w.go": "//go:build windows\n\npackage sub\n"}, all},
		{"a name git quotes", map[string]string{"dep/é.txt": "a\n"}, all},
		{"a file of a package beside one of the top", map[string]string{"m/m_test.go": testsIn("m", "TestLinuxSkips"), "notes.txt": "a\n"},
			[]string{wholeM, "go test -run ^(TestOfCli|TestOfMacAlone|TestOfR|TestPage|TestReads)$ ./mo/ ./rd/ ./cli/ ./" + laravel + "/"}},
	})
}

// The hook has 60 s, and one that runs over them lets the ship through. It waits for the 2 s limit of a
// hanging go list four times.
func TestAListingThatFailsOrHangs(t *testing.T) {
	t.Parallel()
	s := newTiny(t)
	s.put(t, map[string]string{"far/far.go": "package far // edited\n"})
	write(t, s.tools, "nodeps", "")
	if r := s.runs(t, "the imports cannot be listed", allNamed); !strings.Contains(r.out, "go list") {
		t.Errorf("not said why: %+v", r)
	}
	// What is not known of the reach must not make a change of code of macOS run less.
	s.put(t, map[string]string{"dep/dep_darwin.go": "package dep // edited\n"})
	s.runs(t, "code of macOS, and the imports cannot be listed", wholeAll)
	remove(t, s.tools, "nodeps")
	s.restore()
	s.put(t, map[string]string{"far/far.go": "package far // edited\n"})
	s.runs(t, "and can again")

	write(t, s.tools, "hang", "")
	s.env = append(slices.Clone(s.env), "REEL_MAC_LIMIT=2")
	began := time.Now()
	// Nothing can be listed, not even the names of the tests.
	s.runs(t, "a hanging go list", "go test ./m/ ./mo/ ./rd/ ./cli/ ./"+laravel+"/")
	c := command(t, s.dir, append(slices.Clone(s.env), "CLAUDE_PROJECT_DIR="+s.dir), "bash", filepath.Join(s.dir, ".claude", "hooks", "before-command.sh"))
	c.Stdin = strings.NewReader(`{"cwd":"` + s.dir + `","tool_input":{"command":"jig task ship x"}}`)
	if r := do(t, c); r.code != 2 {
		t.Errorf("the hook: %+v", r)
	}
	// Three of them, each of at most the limit and the work beside it: far from the 30 s of one hang.
	if took := time.Since(began); took > 25*time.Second {
		t.Error("took", took)
	}
}

func TestWithoutOriginsMainAllOfTheMacRuns(t *testing.T) {
	t.Parallel()
	s := newTiny(t)
	s.git("update-ref", "-d", "refs/remotes/origin/main")
	if r := s.runs(t, "no origin/main", allNamed); !strings.Contains(r.out, "origin/main") || !strings.Contains(r.out, "left to CI: ./ci/\n") {
		t.Errorf("not said why: %+v", r)
	}
}

// CI reads such code through the files of other systems, so what it reaches runs whole, the packages
// left to CI among it. A dozen runs of scripts/mac-passed, as above.
func TestCodeOfMacOSRunsWhatItReachesWhole(t *testing.T) {
	t.Parallel()
	s := newTiny(t)
	whole := "go test ./m/ ./ci/"
	s.each(t, []change{
		{"changed", map[string]string{"dep/dep_darwin.go": "package dep // edited\n"}, []string{whole}},
		{"deleted", map[string]string{"dep/dep_darwin.go": "-"}, []string{whole}},
		{"GOOS taken out", map[string]string{"dep/os.go": "package dep\n"}, []string{whole}},
		{"a build line", map[string]string{"dep/tag.go": "//go:build darwin\n\npackage dep\n"}, []string{whole}},
		{"of a package Linux does not build", map[string]string{"mo/mo_darwin.go": "package mo // edited\n"},
			[]string{"go test ./mo/"}},
		{"beside a file of the top", map[string]string{"dep/dep_darwin.go": "package dep // edited\n", "notes.txt": "a\n"},
			[]string{whole, "go test -run ^(TestOfCli|TestOfMacAlone|TestOfR|TestPage|TestReads)$ ./mo/ ./rd/ ./cli/ ./" + laravel + "/"}},
	})
}

func TestTheHookAsksOnlyForWhatIsReached(t *testing.T) {
	t.Parallel()
	s := newTiny(t)
	ship := func() int {
		t.Helper()
		c := command(t, s.dir, append(slices.Clone(s.env), "CLAUDE_PROJECT_DIR="+s.dir), "bash", filepath.Join(s.dir, ".claude", "hooks", "before-command.sh"))
		c.Stdin = strings.NewReader(`{"cwd":"` + s.dir + `","tool_input":{"command":"jig task ship x"}}`)
		return do(t, c).code
	}
	s.put(t, map[string]string{"far/far.go": "package far // edited\n"})
	if code := ship(); code != 0 || s.ran(t) != nil {
		t.Error("nothing is reached, and the ship is refused or something ran:", code)
	}
	// The documents of the site are read by a test CI runs, so they ask nothing of a Mac. git quotes the
	// name of the last one.
	s.put(t, map[string]string{"docs/pages/a.mdx": "a\n", "docs/start/b.md": "b\n", "docs/docs.json": "{}\n",
		"docs/undescribed.txt": "c\n", "docs/pages/é.mdx": "d\n"})
	if code := ship(); code != 0 || s.ran(t) != nil {
		t.Error("documents of docs/ alone, and the ship is refused or something ran:", code)
	}
	// Anything else of docs/ is code still: nothing says what these two reach.
	for file, content := range map[string]string{"docs/tool.go": "//go:build ignore\n\npackage main\n", "docs/data.json": "{}\n"} {
		s.put(t, map[string]string{file: content})
		if code := ship(); code != 2 {
			t.Errorf("%s changed, and the hook says %d", file, code)
		}
		s.put(t, map[string]string{file: "-"})
	}
	s.put(t, map[string]string{"dep/dep.go": "package dep\n"})
	if code := ship(); code != 2 {
		t.Error("reached and not passed, and the hook says", code)
	}
	if r := do(t, command(t, s.dir, s.env, "make", "mac")); r.code != 0 {
		t.Fatal(r)
	}
	if code := ship(); code != 0 {
		t.Error("passed, and the hook says", code)
	}
}

func TestAllRunsTheWholeList(t *testing.T) {
	t.Parallel()
	s := newTiny(t)
	if r := do(t, command(t, s.dir, s.env, "make", "mac", "ALL=1")); r.code != 0 {
		t.Fatal(r)
	}
	if ran := s.ran(t); !slices.Equal(ran, []string{wholeAll}) {
		t.Errorf("ran %q", ran)
	}
	// What a build from a release reads of it.
	r := do(t, command(t, s.dir, s.env, "make", "-n", "mac", "ALL=1"))
	for _, pkg := range strings.Fields(tinyLists["MAC"]) {
		if !slices.Contains(strings.Fields(r.out), pkg) {
			t.Errorf("make -n mac ALL=1 has no %s: %q", pkg, r.out)
		}
	}
}

func TestWhatRunSays(t *testing.T) {
	t.Parallel()
	s := newTiny(t)
	s.put(t, map[string]string{"far/far.go": "package far // edited\n"})
	if r := s.mac(t, "run"); r.code != 0 || !strings.Contains(r.out, "nothing to run") {
		t.Errorf("nothing: %+v", r)
	}
	s.put(t, map[string]string{"dep/dep.go": "package dep\n"})
	r := s.mac(t, "run")
	for _, line := range []string{`Mac.*: \./m/`, `left to CI: \./ci/`, `not reached: \./mo/ \./rd/ \./cli/`} {
		if !regexp.MustCompile(line).MatchString(r.out) {
			t.Errorf("no %q in %+v", line, r)
		}
	}
	s.put(t, map[string]string{"notes.txt": "a\n"})
	if r := s.mac(t, "run"); !strings.Contains(r.out, "notes.txt") {
		t.Errorf("not said why all: %+v", r)
	}
	if r := s.mac(t, "check"); !strings.Contains(r.err, "./m/") || !strings.Contains(r.err, "notes.txt") {
		t.Errorf("the refusal: %+v", r)
	}
	if r := s.mac(t, "run"); !strings.Contains(r.out, "left to CI: ./ci/") {
		t.Errorf("what is left to CI where all is needed: %+v", r)
	}
	s.restore()
	// rd runs for the test that reads cli, so it is not told as not reached.
	s.put(t, map[string]string{"cli/cli.go": "package cli // edited\n"})
	if r := s.mac(t, "run"); !regexp.MustCompile(`not reached: \./m/ \./mo/ \./` + laravel + `/\n`).MatchString(r.out) {
		t.Errorf("not reached: %+v", r)
	}
}

// After a pass, of a package of the list only the changed tests and its tests for the Mac run. It waits
// for make and go list in each call of scripts/mac-passed.
func TestTheChangedTestsOfAHeavyPackage(t *testing.T) {
	t.Parallel()
	s := newTiny(t)
	s.put(t, map[string]string{"dep/dep.go": "package dep\n"})
	s.git("commit", "-qam", "ahead of main")
	if r := do(t, command(t, s.dir, s.env, "make", "mac")); r.code != 0 {
		t.Fatal(r)
	}
	if ran := s.ran(t); !slices.Equal(ran, []string{ofM}) {
		t.Fatalf("make mac ran %q", ran)
	}
	s.put(t, map[string]string{"m/helpers_test.go": "package m\n\nfunc help() { _ = 1 }\n"})
	s.asksForTests(t, "helpers alone", "m/helpers_test.go")
	s.pass(t, "helpers alone", "go test -run ^(TestLinuxSkips|TestOnMac)$ ./m")
	s.put(t, map[string]string{"m/m_test.go": testsIn("m", "TestLinuxSkips", "TestOrdinary", "TestNew")})
	s.pass(t, "changed tests", "go test -run ^(TestLinuxSkips|TestNew|TestOnMac|TestOrdinary)$ ./m")
	// Nothing of it is for the Mac, and it is still compiled.
	s.put(t, map[string]string{"ci/helpers_test.go": "package ci\n\nfunc help() { _ = 1 }\n"})
	s.pass(t, "of a package left to CI", "go test -run ^$ ./ci")
	s.put(t, map[string]string{"dep/dep_test.go": testsIn("dep", "TestDep", "TestMore"), "m/helpers_test.go": "package m\n"})
	s.pass(t, "beside a light package", "go test ./dep", "go test -run ^(TestLinuxSkips|TestOnMac)$ ./m")
}
