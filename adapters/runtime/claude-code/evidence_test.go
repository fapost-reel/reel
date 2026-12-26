package claudecode

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	goruntime "runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/executors"
)

const evidenceGo = `name: go
checks: [static, tests]
checks.static.command: go
checks.static.full: vet ./...
checks.static.narrowed: vet {selection}
checks.tests.command: go
checks.tests.full: test ./...
checks.tests.narrowed: test {selection}
`

const (
	goPassed = "=== RUN   TestX\n--- PASS: TestX (0.00s)\nPASS\n"
	goFailed = "=== RUN   TestX\n--- FAIL: TestX (0.00s)\nFAIL\n"
)

// changedRun is a verification of a go project that is asked for the evidence of x_test.go, over a
// tree with every kind of change. answer says how a run of one test ends: in is the tree it runs
// in, without whether that is the copy.
func changedRun(t *testing.T, answer func(line, in string, without bool) checked) *fixtureRun {
	t.Helper()
	f := newRun(t, recording(t, "success"), artifacts.Verification)
	tree, outside := realDir(t), realDir(t)
	write(t, filepath.Join(outside, "i"), "outside\n")
	git(t, tree, "init", "-q")
	for name, content := range map[string]string{
		".ai/profiles/go/profile.yaml": evidenceGo, ".gitignore": ".ai/config.local.yaml\n.ai/workspace/\n",
		"go.mod": "module example.com/x\n", "a.go": "base a\n", "gone.go": "base gone\n", "run.sh": "base run\n",
		"kept.txt": "kept\n", "d/f": "base f\n", "e": "base e\n", "h/i": "base i\n", "x_test.go": "func TestX(\n", "y_test.go": "func TestY(\n",
	} {
		write(t, filepath.Join(tree, name), content)
	}
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(os.Chmod(filepath.Join(tree, "run.sh"), 0o755))
	must(os.Symlink("a.go", filepath.Join(tree, "link")))
	git(t, tree, "add", "-A")
	git(t, tree, "commit", "-q", "-m", "base")
	f.request.BaseCommit = git(t, tree, "rev-parse", "HEAD")

	for _, name := range []string{"gone.go", "d", "e", "h", "link"} {
		must(os.RemoveAll(filepath.Join(tree, name)))
	}
	for name, content := range map[string]string{
		"a.go": "new a\n", "new.go": "new\n", "made/deep/m.go": "new m\n", "run.sh": "new run\n", "d": "new d\n", "e/g": "new g\n",
		"x_test.go": "func TestX(\n// new\n", "y_test.go": "func TestY(\n// new\n",
		".ai/config.local.yaml": "mine: true\n", ".ai/workspace/tasks/t/state": "mine\n",
	} {
		write(t, filepath.Join(tree, name), content)
	}
	must(os.Chmod(filepath.Join(tree, "run.sh"), 0o644))
	must(os.Symlink("new.go", filepath.Join(tree, "link")))
	must(os.Symlink(outside, filepath.Join(tree, "h")))
	t.Cleanup(func() {
		if got, err := os.ReadFile(filepath.Join(outside, "i")); err != nil || string(got) != "outside\n" {
			t.Errorf("a file outside was written: %q %v", got, err)
		}
	})

	f.request.Tree, f.request.Stage = tree, "verify"
	f.request.Checks = &executors.Checks{Profiles: []string{"generic", "go"}, FullRun: "local",
		Evidence: &artifacts.Evidence{Tests: []string{"x_test.go"}}}
	f.sandbox.check = func(line, in, _ string) checked {
		if !strings.Contains(line, "-run=") {
			return checked{}
		}
		// Every run of a risk test is made in a copy; the one without the change holds the base.
		if !strings.HasSuffix(in, string(filepath.Separator)+"before") {
			t.Errorf("a test run in the tree itself: %s", in)
		}
		code, _ := os.ReadFile(filepath.Join(in, "a.go"))
		return answer(line, in, string(code) == "base a\n")
	}
	f.sandbox.act = outputs(t, map[string]string{"verification.md": "---\nresult: passed\n---\nThe agent's word.\n"})
	return f
}

// proves is a test that passes with the change and fails without it; look sees the copy.
func proves(look func(copy string)) func(string, string, bool) checked {
	return func(line, in string, without bool) checked {
		said := func(out string) string {
			if strings.Contains(line, "TestY") {
				return strings.ReplaceAll(out, "TestX", "TestY")
			}
			return out
		}
		if !without {
			return checked{out: said(goPassed)}
		}
		if look != nil {
			look(in)
		}
		return checked{out: said(goFailed), code: 1}
	}
}

// listing is every file of a tree but git's own, with its mode and content.
func listing(t *testing.T, tree string) (out []string) {
	t.Helper()
	err := filepath.WalkDir(tree, func(path string, d fs.DirEntry, err error) error {
		switch {
		case err != nil:
			return err
		case d.Name() == ".git":
			return fs.SkipDir
		case d.IsDir():
			return nil
		}
		name, _ := filepath.Rel(tree, path)
		if d.Type()&fs.ModeSymlink != 0 {
			to, err := os.Readlink(path)
			if strings.HasPrefix(to, "/") {
				to = "<outside>"
			}
			out = append(out, name+" -> "+to)
			return err
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		mode := "-"
		if info.Mode()&0o100 != 0 {
			mode = "x"
		}
		content, err := os.ReadFile(path)
		out = append(out, name+" "+mode+" "+string(content))
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	slices.Sort(out)
	return out
}

func TestTheCopyHoldsTheBase(t *testing.T) {
	t.Parallel()
	var held []string
	f := changedRun(t, proves(func(copy string) { held = listing(t, copy) }))
	was := listing(t, f.request.Tree)
	execution := f.start(t)
	res := result(t, execution)
	doc := string(res.Artifact)
	if res.Status != executors.Completed || artifacts.ChecksOf(res.Artifact) != "passed" || !f.ran() ||
		!strings.Contains(doc, "\nrisk test: x_test.go: pass (red without the change: --- FAIL: TestX; green with it)\n") {
		t.Fatalf("%s %+v\n%s", res.Status, res.Failure, doc)
	}
	// The test itself stays as in the change, and so does the other one of its package: go put it
	// back only if they would not build.
	want := []string{
		".ai/profiles/go/profile.yaml - " + evidenceGo,
		".gitignore - .ai/config.local.yaml\n.ai/workspace/\n",
		"a.go - base a\n", "d/f - base f\n", "e - base e\n", "go.mod - module example.com/x\n", "gone.go - base gone\n",
		"h/i - base i\n", "kept.txt - kept\n", "link -> a.go", "run.sh x base run\n",
		"x_test.go - func TestX(\n// new\n", "y_test.go - func TestY(\n// new\n",
	}
	slices.Sort(want)
	if !slices.Equal(held, want) {
		t.Errorf("the copy holds\n%q, want\n%q", held, want)
	}
	if now := listing(t, f.request.Tree); !slices.Equal(now, was) {
		t.Errorf("the tree was written:\n%q\n%q", was, now)
	}
	if _, err := os.Stat(filepath.Join(f.runtime.Data, "state", f.request.Attempt)); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("the state directory stayed: %v", err)
	}
}

// What a run leaves in its copy is gone before the next one.
func TestTheCopyIsMadeForEachRun(t *testing.T) {
	t.Parallel()
	seen := 0
	f := changedRun(t, proves(func(copy string) {
		marker := filepath.Join(copy, "left")
		if _, err := os.Stat(marker); err == nil {
			t.Error("the copy of the run before")
		}
		write(t, marker, "x")
		seen++
	}))
	f.request.Checks.Evidence.Tests = []string{"x_test.go", "y_test.go"}
	res := result(t, f.start(t))
	if artifacts.ChecksOf(res.Artifact) == "" || seen != 2 {
		t.Errorf("%d copies\n%s", seen, res.Artifact)
	}
}

func TestACancelDuringTheRunWithout(t *testing.T) {
	t.Parallel()
	running := make(chan struct{}, 1)
	f := changedRun(t, func(_, _ string, without bool) checked {
		if !without {
			return checked{out: goPassed}
		}
		running <- struct{}{}
		return checked{hang: true}
	})
	was := listing(t, f.request.Tree)
	execution := f.start(t)
	select {
	case <-running:
	case <-time.After(20 * time.Second):
		t.Fatal("no run without the change")
	}
	if err := execution.Cancel(context.Background()); err != nil {
		t.Fatal(err)
	}
	if res := result(t, execution); res.Status != executors.Stopped || res.Artifact != nil || f.ran() {
		t.Errorf("%s %+v, ran %v", res.Status, res.Failure, f.ran())
	}
	if now := listing(t, f.request.Tree); !slices.Equal(now, was) {
		t.Errorf("the tree was written:\n%q", now)
	}
}

// A line that says the test failed is found however much is written around it.
func TestAFailureInTheMiddleOfALongOutput(t *testing.T) {
	t.Parallel()
	noise := strings.Repeat(strings.Repeat("n", 99)+"\n", 1000)
	f := changedRun(t, func(_, _ string, without bool) checked {
		if !without {
			return checked{out: goPassed}
		}
		return checked{out: "=== RUN   TestX\n" + noise + "--- FAIL: TestX (0.00s)\n" + noise, code: 1}
	})
	res := result(t, f.start(t))
	if doc := string(res.Artifact); !strings.Contains(doc, "risk test: x_test.go: pass (red without the change: --- FAIL: TestX;") {
		t.Errorf("%s", doc[:min(len(doc), 2000)])
	}
}

// Nothing secret or of this machine reaches a note, the copy's own place among it.
func TestTheNotesAreCleared(t *testing.T) {
	t.Parallel()
	secret := fakeToken()
	home, _ := homeDir()
	var copied string
	f := changedRun(t, func(_, in string, without bool) checked {
		if !without {
			return checked{out: goPassed}
		}
		copied = in
		return checked{out: "=== RUN   TestX\n    x_test.go:3: " + in + "/a.go " + home + "/y " + secret + "\n--- FAIL: TestX (0.00s)\n", code: 1}
	})
	f.request.Checks.Evidence.Tests = []string{"x_test.go", "y_test.go"}
	f.request.Checks.Evidence.Skips = []artifacts.Skip{{Path: "y_test.go", Reason: "the key is " + secret}}
	res := result(t, f.start(t))
	doc := string(res.Artifact)
	if copied == "" || !strings.Contains(doc, "x_test.go:3: <tree>/a.go ~/y ") || !strings.Contains(doc, "risk test: y_test.go: skip (not seen red first: the key is ") {
		t.Errorf("%q\n%s", copied, doc)
	}
	for _, leak := range []string{secret, home, copied, f.runtime.Data} {
		if strings.Contains(doc, leak) {
			t.Errorf("%q is in the document", leak)
		}
	}
}

// Time that runs out during a proof waits for a person: the checks passed, and no agent runs.
func TestTheTimeRunsOutDuringAProof(t *testing.T) {
	t.Parallel()
	f := changedRun(t, func(_, _ string, without bool) checked {
		if !without {
			return checked{out: goPassed}
		}
		return checked{hang: true}
	})
	f.runtime.checksLimit = 8 * time.Second
	res := result(t, f.start(t))
	doc := string(res.Artifact)
	if res.Status != executors.Completed || artifacts.ChecksOf(res.Artifact) != "blocked" || f.ran() ||
		!strings.Contains(doc, "risk test: x_test.go: blocked (the time of the checks ran out before it was proved)") {
		t.Errorf("%s %+v, ran %v\n%s", res.Status, res.Failure, f.ran(), doc)
	}
}

func TestACopyThatCannotBeMade(t *testing.T) {
	t.Parallel()
	f := changedRun(t, proves(func(string) { t.Error("run without a copy") }))
	f.sandbox.git = func(_ context.Context, args []string) error {
		if len(args) > 0 && (args[0] == "-cR" || args[0] == "-R") {
			return errors.New("no space left in " + f.request.Tree)
		}
		return nil
	}
	res := result(t, f.start(t))
	doc := string(res.Artifact)
	if artifacts.ChecksOf(res.Artifact) != "blocked" || f.ran() || strings.Contains(doc, f.request.Tree) ||
		!strings.Contains(doc, "risk test: x_test.go: blocked (the copy of the tree could not be made: no space left in <tree>") {
		t.Errorf("%s %+v\n%s", res.Status, res.Failure, doc)
	}
}

// Why .git is copied apart: cp reads the list of a folder and copies its files after, so one that is
// removed meanwhile ends it in an error. The unread pipe holds cp in the middle of the folder.
func TestCpFailsOnAFileThatIsGone(t *testing.T) {
	t.Parallel()
	from, to := filepath.Join(realDir(t), "from"), filepath.Join(realDir(t), "to")
	// The names make what cp says far longer than a pipe and its own buffer hold.
	names := make([]string, 3000)
	for i := range names {
		names[i] = fmt.Sprintf("%s%04d", strings.Repeat("n", 100), i)
		write(t, filepath.Join(from, "d", names[i]), "x")
	}
	flag := "-Rv"
	if goruntime.GOOS == "darwin" {
		flag = "-cRv"
	}
	ctx, stop := context.WithTimeout(context.Background(), patience)
	defer stop()
	cmd := exec.CommandContext(ctx, "/bin/cp", flag, from, to)
	var said bytes.Buffer
	cmd.Stderr = &said
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	lines := bufio.NewReader(out)
	for {
		line, err := lines.ReadString('\n')
		if err != nil {
			t.Fatalf("cp named no file of the folder: %v %s", err, said.String())
		}
		if strings.Contains(line, "/d/nnn") {
			break
		}
	}
	var gone []string
	for _, name := range names {
		if _, err := os.Lstat(filepath.Join(to, "d", name)); errors.Is(err, fs.ErrNotExist) {
			if err := os.Remove(filepath.Join(from, "d", name)); err != nil {
				t.Fatal(err)
			}
			gone = append(gone, name)
		}
	}
	if _, err := io.Copy(io.Discard, lines); err != nil {
		t.Fatal(err)
	}
	var exit *exec.ExitError
	if err := cmd.Wait(); !errors.As(err, &exit) || !slices.ContainsFunc(gone, func(name string) bool { return strings.Contains(said.String(), name) }) {
		t.Errorf("%d files gone, cp ended with %v: %.500s", len(gone), err, said.String())
	}
}

// onCopy calls before ahead of each cp of a copy; git and work say what that one takes.
func onCopy(f *fixtureRun, before func(git, work bool, to string) error) {
	f.sandbox.git = func(_ context.Context, args []string) error {
		if len(args) == 0 || args[0] != "-cR" && args[0] != "-R" {
			return nil
		}
		takes := func(end string) bool {
			return slices.ContainsFunc(args, func(a string) bool { return strings.HasSuffix(a, end) })
		}
		return before(takes("/.git"), takes("/kept.txt"), args[len(args)-1])
	}
}

// A copy of .git counts only when cp took all of it and git left it alone meanwhile.
func TestTheCopyOfGit(t *testing.T) {
	t.Parallel()
	pack := func(n int) string { return fmt.Sprintf(".git/objects/pack/pack-%d.pack", n) }
	for name, c := range map[string]struct {
		// during is what happens while the n-th cp of .git runs; an error is cp's.
		during func(t *testing.T, tree, to string, n int) error
		// again is how many copies of .git were made over; holds is a file every copy has to have.
		again int
		holds string
		// blocked is why no copy was made.
		blocked string
	}{
		"cp fails": {again: 1, holds: ".git/HEAD", during: func(t *testing.T, _, to string, n int) error {
			if n > 1 {
				return nil
			}
			write(t, filepath.Join(to, ".git", "partial"), "half\n")
			return errors.New("cp: a file is gone")
		}},
		"a new pack": {again: 1, holds: pack(1), during: func(t *testing.T, tree, _ string, n int) error {
			if n == 1 {
				write(t, filepath.Join(tree, pack(n)), "new\n")
			}
			return nil
		}},
		"files that come and go": {holds: ".git/HEAD", during: func(t *testing.T, tree, _ string, n int) error {
			for _, file := range []string{"objects/maintenance.lock", "modules/m/objects/pack/tmp_pack_1", "gc.pid", "gc.pid.lock"} {
				write(t, filepath.Join(tree, ".git", file), fmt.Sprint(n))
			}
			return nil
		}},
		"git never rests": {blocked: "git kept changing .git while it was copied", during: func(t *testing.T, tree, _ string, n int) error {
			write(t, filepath.Join(tree, pack(n)), "new\n")
			return nil
		}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			pass := proves(nil)
			f := changedRun(t, func(line, in string, without bool) checked {
				if c.blocked != "" {
					t.Error("run without a copy")
				} else if _, err := os.Stat(filepath.Join(in, c.holds)); err != nil {
					t.Error(err)
				}
				if _, err := os.Stat(filepath.Join(in, ".git", "partial")); err == nil {
					t.Error("what a failed cp left is in the copy")
				}
				return pass(line, in, without)
			})
			gits, works := 0, 0
			onCopy(f, func(git, work bool, to string) error {
				if work {
					works++
				}
				if !git {
					return nil
				}
				gits++
				return c.during(t, f.request.Tree, to, gits)
			})
			res := result(t, f.start(t))
			doc := string(res.Artifact)
			if c.blocked != "" {
				if gits != 5 || artifacts.ChecksOf(res.Artifact) != "blocked" || f.ran() ||
					!strings.Contains(doc, "risk test: x_test.go: blocked (the copy of the tree could not be made: "+c.blocked) {
					t.Errorf("%d copies of .git, %s\n%s", gits, res.Status, doc)
				}
				return
			}
			if works != 2 || gits != works+c.again || artifacts.ChecksOf(res.Artifact) != "passed" ||
				!strings.Contains(doc, "\nrisk test: x_test.go: pass (") {
				t.Errorf("%d copies of .git, %d of the work, %s\n%s", gits, works, res.Status, doc)
			}
		})
	}
}

// A file of the work that is gone is an error still, unlike one of .git.
func TestAFileOfTheWorkThatIsGone(t *testing.T) {
	t.Parallel()
	f := changedRun(t, proves(func(string) { t.Error("run without a copy") }))
	onCopy(f, func(_, work bool, _ string) error {
		if !work {
			return nil
		}
		return os.Remove(filepath.Join(f.request.Tree, "kept.txt"))
	})
	res := result(t, f.start(t))
	doc := string(res.Artifact)
	// The file is gone from the tree too, so the verification fails for that as well.
	if artifacts.ChecksOf(res.Artifact) == "passed" || f.ran() || strings.Contains(doc, f.request.Tree) || strings.Contains(doc, f.runtime.Data) ||
		!strings.Contains(doc, "risk test: x_test.go: blocked (the copy of the tree could not be made: ") || !strings.Contains(doc, "<tree>/kept.txt") {
		t.Errorf("%s %+v\n%s", res.Status, res.Failure, doc)
	}
}
