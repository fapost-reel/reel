package claudecode

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/fapost-reel/reel/domain/artifacts"
)

// proving is a go module of the base files, checked in the real sandbox with the change on top of
// it, and asked for the evidence of the tests.
func proving(t *testing.T, base, change map[string]string, tests ...string) *fixtureRun {
	t.Helper()
	files := goModule(t, "", "")
	delete(files, "x_test.go")
	for name, content := range base {
		files[name] = content
	}
	f := checking(t, "go", files, "")
	for name, content := range change {
		write(t, filepath.Join(f.request.Tree, name), content)
	}
	f.request.Checks.Evidence = &artifacts.Evidence{Tests: tests}
	return f
}

// wantLines are parts of lines the document has to hold, by test.
func wantLines(t *testing.T, doc []byte, want ...string) {
	t.Helper()
	for _, w := range want {
		if !strings.Contains(string(doc), "\nrisk test: "+w) {
			t.Errorf("no line %q in\n%s", w, doc)
		}
	}
}

func testOf(pkg, imports, body string) string {
	name := strings.ToUpper(pkg[:1]) + strings.ReplaceAll(pkg[1:], "_", "")
	return "package " + pkg + "\n\nimport (\n\t\"testing\"\n" + imports + ")\n\nfunc Test" + name + "(t *testing.T) {\n" + body + "\n}\n"
}

const one, two = "package x\n\nfunc F() int { return 1 }\n", "package x\n\nfunc F() int { return 2 }\n"

const asksTwo = "if got := F(); got != 2 {\nt.Fatalf(\"F is %d\", got)\n}"

func TestATestSeenRedInTheRealSandbox(t *testing.T) {
	t.Parallel()
	f := proving(t, map[string]string{"x.go": one}, map[string]string{
		"x.go": two, "x_test.go": testOf("x", "", asksTwo), "y_test.go": "package x\n\nimport \"testing\"\n\nfunc TestY(t *testing.T) {}\n",
	}, "x_test.go", "y_test.go")
	res := verdict(t, f, "risk test: ", "failed")
	wantLines(t, res.Artifact,
		"x_test.go: pass (red without the change: x_test.go:",
		"y_test.go: fail (never seen red: it passes without the change too")
	if !strings.Contains(string(res.Artifact), "F is 1; green with it)") {
		t.Errorf("%s", res.Artifact)
	}
}

func TestATestOfNewCodeInTheRealSandbox(t *testing.T) {
	t.Parallel()
	n := "package n\n\nfunc N() {}\n"
	f := proving(t, map[string]string{"x.go": one}, map[string]string{
		"inner/n.go": n, "inner/n_test.go": testOf("n", "", "N()"),
		"outer/n.go": n, "outer/n_test.go": testOf("n_test", "\t\"example.com/x/outer\"\n", "n.N()"),
		"fresh/n.go": n, "x_test.go": testOf("x", "\t\"example.com/x/fresh\"\n", "n.N()"),
	}, "inner/n_test.go", "outer/n_test.go", "x_test.go")
	res := verdict(t, f, "risk test: ", "passed")
	red := ": pass (red without the change: it does not build without the change; green with it)"
	wantLines(t, res.Artifact, "inner/n_test.go"+red, "outer/n_test.go"+red, "x_test.go"+red)
}

// Without the change the code needs a module that is nowhere to be had: that is no red.
func TestAMissingModuleIsNoRed(t *testing.T) {
	t.Parallel()
	old := "package x\n\nimport _ \"golang.org/x/sync/errgroup\"\n\nfunc F() int { return 1 }\n"
	f := proving(t, map[string]string{"x.go": old}, map[string]string{"x.go": two, "x_test.go": testOf("x", "", asksTwo)}, "x_test.go")
	res := verdict(t, f, "risk test: ", "failed")
	wantLines(t, res.Artifact, "x_test.go: fail (never seen red: it could not be set up without the change")
}

// A test that fails only because the sandbox refuses the old code a port is no proof.
func TestARefusalIsNoRed(t *testing.T) {
	t.Parallel()
	old := "package x\n\nimport \"net\"\n\nfunc F() int {\nif _, err := net.Listen(\"tcp\", \"127.0.0.1:0\"); err != nil {\nprintln(err.Error())\nreturn 1\n}\nreturn 2\n}\n"
	f := proving(t, map[string]string{"x.go": old}, map[string]string{"x.go": two, "x_test.go": testOf("x", "", asksTwo)}, "x_test.go")
	res := verdict(t, f, "risk test: ", "blocked")
	wantLines(t, res.Artifact, "x_test.go: blocked (the sandbox or the closed network refused it)")
}

// What depends on the place of the tree, as an editable install does, is no red of the change: both
// runs are made in a copy, so it is not green there either.
func TestAPlaceOfTheTreeIsNoRed(t *testing.T) {
	t.Parallel()
	reads := "p, err := os.ReadFile(\"where\")\nif err != nil {\nt.Fatal(err)\n}\n" +
		"if _, err := os.ReadFile(string(p) + \"/go.mod\"); err != nil {\nt.Fatal(\"no module named x\")\n}"
	f := proving(t, map[string]string{"x.go": one, ".gitignore": "where\n"},
		map[string]string{"x.go": two, "x_test.go": testOf("x", "\t\"os\"\n", reads)}, "x_test.go")
	write(t, filepath.Join(f.request.Tree, "where"), f.request.Tree)
	res := verdict(t, f, "risk test: ", "failed")
	wantLines(t, res.Artifact, "x_test.go: fail (it does not pass run by itself: ")
}

func TestAPlaceOfTheTreeInAScriptIsNoRed(t *testing.T) {
	t.Parallel()
	f := checking(t, "own", map[string]string{
		".gitignore": "where\n", "value": "1\n",
		".ai/profiles/own/profile.yaml": "name: own\nscope: [changed]\nchecks: [tests]\n",
		".ai/profiles/own/verify.sh": `
			if [ -z "${JIG_VERIFY_FILES-}" ]; then echo "own: all: pass"; exit 0; fi
			if cat "$(cat "$JIG_PROJECT/where")/value" >/dev/null 2>&1; then echo "own: tests: pass"; exit 0; fi
			echo "own: tests: fail (no module named x)"
			exit 1
		`,
	}, "")
	write(t, filepath.Join(f.request.Tree, "where"), f.request.Tree)
	write(t, filepath.Join(f.request.Tree, "t.sh"), "x\n")
	f.request.Checks.Evidence = &artifacts.Evidence{Tests: []string{"t.sh"}}
	res := verdict(t, f, "risk test: ", "failed")
	wantLines(t, res.Artifact, "t.sh: fail (it does not pass run by itself: ")
}

// A changed test file beside it that imports a new package is not what a test says: a set-up that
// fails there is run once more without that file.
func TestASetUpThatFailsElsewhereIsNoRed(t *testing.T) {
	t.Parallel()
	f := proving(t, map[string]string{"x.go": one}, map[string]string{
		"fresh/n.go": "package fresh\n\nfunc N() {}\n",
		"a_test.go":  "package x\n\nimport \"testing\"\n\nfunc TestA(t *testing.T) {}\n",
		"b_test.go":  testOf("x", "\t\"example.com/x/fresh\"\n", "fresh.N()"),
	}, "a_test.go")
	res := verdict(t, f, "risk test: ", "failed")
	wantLines(t, res.Artifact, "a_test.go: fail (never seen red: it passes without the change too")
}

// A package of fakes that calls new code breaks every test that imports it.
func TestAHelperThatCallsNewCodeIsNoRed(t *testing.T) {
	t.Parallel()
	helper := "package xtest\n\nfunc H() {}\n"
	calls := "package xtest\n\nimport \"example.com/x\"\n\nfunc H() { x.G() }\n"
	f := proving(t, map[string]string{"x.go": one, "xtest/h.go": helper}, map[string]string{
		"x.go": one + "\nfunc G() {}\n", "xtest/h.go": calls,
		"a_test.go": testOf("x_test", "\t\"example.com/x/xtest\"\n", "xtest.H()"),
	}, "a_test.go")
	res := verdict(t, f, "risk test: ", "failed")
	wantLines(t, res.Artifact, "a_test.go: fail (never seen red: it passes without the change too")
}

// A script of the project runs from the copy: what it reads there is the base, and it is told so.
func TestAScriptRunsFromTheCopy(t *testing.T) {
	t.Parallel()
	f := checking(t, "own", map[string]string{
		".gitignore": ".ai/config.local.yaml\n", "value": "old\n",
		".ai/profiles/own/profile.yaml": "name: own\nscope: [changed]\nchecks: [tests]\n",
		".ai/profiles/own/verify.sh": `
			if [ -z "${JIG_VERIFY_FILES-}" ]; then echo "own: all: pass"; exit 0; fi
			if grep -q new "$JIG_PROJECT/value"; then echo "own: tests: pass"; exit 0; fi
			test -e "$JIG_PROJECT/.ai/config.local.yaml" && echo "own: hidden: fail"
			echo "own: tests: fail ($JIG_PROJECT)"
			exit 1
		`,
	}, "")
	for name, content := range map[string]string{"value": "new\n", "t.sh": "x\n", ".ai/config.local.yaml": "mine: true\n"} {
		write(t, filepath.Join(f.request.Tree, name), content)
	}
	f.request.Checks.Evidence = &artifacts.Evidence{Tests: []string{"t.sh"}}
	res := verdict(t, f, "risk test: ", "passed")
	wantLines(t, res.Artifact, "t.sh: pass (red without the change: own: tests: fail (<tree>); green with it)")
	if got, err := os.ReadFile(filepath.Join(f.request.Tree, "value")); err != nil || string(got) != "new\n" {
		t.Errorf("the tree was written: %q %v", got, err)
	}
}
