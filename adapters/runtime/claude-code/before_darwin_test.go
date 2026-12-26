package claudecode

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// A red package of go is tested again in the copy without the change, in the real sandbox.

// comparing is a verification of the change on top of the base files, with red checks compared.
func comparing(t *testing.T, profile string, base, change map[string]string) *fixtureRun {
	t.Helper()
	f := checking(t, profile, base, "")
	compares(f)
	for name, text := range change {
		write(t, filepath.Join(f.request.Tree, name), text)
	}
	return f
}

// compares has a run begin now that compares: one begun after projects said what their checks reach.
func compares(f *fixtureRun) {
	f.request.Checks.Compares, f.request.Checks.Access, f.request.Run.Given = true, "closed", time.Now()
}

// A test that asks for a program this Mac has not is red with and without the change, and one the change
// broke is red with it alone.
func TestAnOldRedOfGoInTheRealSandbox(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		body, change string
		want, checks string
	}{
		"asks for a newer program": {body: `t.Fatal("no Node 24.15 or later: Node v23.6.1 is older")`, change: "package x\n\nconst A = 2\n",
			want: "go: tests (go test): blocked (red without the change too: example.com/x TestX: x_test.go:", checks: "blocked"},
		"broken by the change": {body: "if A != 1 {\nt.Fatal(\"A is not one\")\n}", change: "package x\n\nconst A = 2\n",
			want: "go: tests (go test): fail", checks: "failed"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			files := goModule(t, "", c.body)
			files["x.go"] = "package x\n\nconst A = 1\n"
			verdict(t, comparing(t, "go", files, map[string]string{"x.go": c.change}), c.want, c.checks)
		})
	}
}

// The copy holds the base: a changed file as it was, an added one gone, a deleted one and a link back. The
// test is red in the copy only when it finds them so.
func TestTheCopyWithoutTheChangeIsTheBase(t *testing.T) {
	t.Parallel()
	files := goModule(t, "\t\"os\"\n\t\"path/filepath\"\n", `
		dir, _ := os.Getwd()
		kept, _ := os.ReadFile("kept.txt")
		_, added := os.Stat("added.txt")
		_, gone := os.Stat("gone.txt")
		link, _ := os.Readlink("link")
		if filepath.Base(dir) == "before" && (string(kept) != "was" || added == nil || gone != nil || link != "kept.txt") {
			return
		}
		t.Fatal("a program is missing")`)
	files["kept.txt"], files["gone.txt"] = "was", "gone"
	f := checking(t, "go", files, "")
	if err := os.Symlink("kept.txt", filepath.Join(f.request.Tree, "link")); err != nil {
		t.Fatal(err)
	}
	git(t, f.request.Tree, "add", "-A")
	git(t, f.request.Tree, "commit", "-q", "-m", "a link")
	f.request.BaseCommit = git(t, f.request.Tree, "rev-parse", "HEAD")
	compares(f)
	write(t, filepath.Join(f.request.Tree, "kept.txt"), "now")
	write(t, filepath.Join(f.request.Tree, "added.txt"), "added")
	for _, name := range []string{"gone.txt", "link"} {
		if err := os.Remove(filepath.Join(f.request.Tree, name)); err != nil {
			t.Fatal(err)
		}
	}
	verdict(t, f, "go: tests (go test): blocked (red without the change too: example.com/x TestX: x_test.go:", "blocked")
}

// A test that fails alone and passes after the one ahead of it is no old red.
func TestAPackageIsTestedWholeWithoutTheChange(t *testing.T) {
	t.Parallel()
	files := goModule(t, "", "")
	files["x.go"] = "package x\n\nvar Items []string\n\nfunc Add(s string) { Items = append(Items, s) }\n"
	files["x_test.go"] = "package x\n\nimport \"testing\"\n\nfunc TestAdd(t *testing.T) { Add(\"a\") }\n\n" +
		"func TestList(t *testing.T) {\n\tif len(Items) != 1 {\n\t\tt.Fatalf(\"got %d items, want 1\", len(Items))\n\t}\n}\n"
	verdict(t, comparing(t, "go", files, map[string]string{"x.go": "package x\n\nvar Items []string\n\nfunc Add(s string) {}\n"}),
		"go: tests (go test): fail", "failed")
}

// What git does not know stays in the copy. Built from the change it would be red "without" it, so nothing is
// compared then; what the tree was given before the run began is no reason not to.
func TestABuildOfTheChangeIsNoOldRed(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct{ built, want, checks string }{
		"built in the run":    {"bad", "go: tests (go test): fail", "failed"},
		"given with the tree": {"", "go: tests (go test): blocked (red without the change too: ", "blocked"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			files := goModule(t, "\t\"os\"\n", "b, _ := os.ReadFile(\"dist/app.js\")\nif string(b) != \"good\" {\nt.Fatalf(\"app says %q\", b)\n}")
			files[".gitignore"], files["src/app.js"], files["dist/app.js"] = "dist/\n", "good", "old"
			change := map[string]string{"src/app.js": "bad"}
			if c.built != "" {
				change["dist/app.js"] = c.built
			}
			verdict(t, comparing(t, "go", files, change), c.want, c.checks)
		})
	}
}

// In a manual run Reel itself writes under .ai while the run goes on: that is no work of the change, and no copy gets it.
func TestWhatReelWritesInTheTreeDoesNotStopTheComparison(t *testing.T) {
	t.Parallel()
	for _, name := range []string{".ai/runtime/revision/5", ".ai/workspace/tasks/a/plan.md"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			files := goModule(t, "", "t.Fatal(\"no Node 24.15\")")
			files[".gitignore"], files["x.go"] = ".ai/runtime/\n.ai/workspace/\n", "package x\n\nconst A = 1\n"
			verdict(t, comparing(t, "go", files, map[string]string{"x.go": "package x\n\nconst A = 2\n", name: "now"}),
				"go: tests (go test): blocked (red without the change too: ", "blocked")
		})
	}
}

// The tree the copy is made of is the one the checks began with, or the first run's work would stand in the second.
func TestATreeTheTestsChangedIsNotCompared(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct{ file, act string }{
		"a given file is gone":        {"cache/a.txt", `os.Remove("cache/a.txt")`},
		"a file is emptied":           {"cache/a.txt", `os.WriteFile("cache/a.txt", nil, 0o644)`},
		"a file at the root is gone":  {"root.txt", `os.Remove("root.txt")`},
		"a file git knows is emptied": {"known.txt", `os.WriteFile("known.txt", nil, 0o644)`},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			files := goModule(t, "\t\"os\"\n", "Clean()\nif b, _ := os.ReadFile(\""+c.file+"\"); string(b) != \"a\" {\nt.Fatal(\"no cache\")\n}")
			files[".gitignore"], files[c.file], files["x.go"] = "cache/\nroot.txt\n", "a", "package x\n\nfunc Clean() {}\n"
			verdict(t, comparing(t, "go", files, map[string]string{"x.go": "package x\n\nimport \"os\"\n\nfunc Clean() { _ = " + c.act + " }\n"}),
				"go: tests (go test): fail", "failed")
		})
	}
}

// What the real security says of a Keychain in the sandbox is known as its refusal. The keychain is of a
// folder of the attempt, and is deleted should the sandbox ever let it be made.
func TestTheKeychainIsRefusedInTheRealSandbox(t *testing.T) {
	t.Parallel()
	f := checking(t, "own", map[string]string{".ai/profiles/own/profile.yaml": "name: own\n", ".ai/profiles/own/verify.sh": `
		kc="$TMPDIR/reel-test.keychain-db"
		/usr/bin/security create-keychain -p x "$kc"
		code=$?
		[ "$code" = 0 ] && /usr/bin/security delete-keychain "$kc"
		[ "$code" = 0 ] && { echo "own: tests: pass"; exit 0; }
		echo "own: tests: fail"
		exit 1
	`}, "")
	verdict(t, f, "own: tests: blocked (the sandbox or the closed network refused it)", "blocked")
}
