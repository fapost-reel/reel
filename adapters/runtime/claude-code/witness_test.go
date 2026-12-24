package claudecode

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/verify"
)

// jestRun is a verification of a node project that is asked for the evidence of a.test.js. Its
// runner is jest: report writes what one run of the test leaves in the report's place, red says
// that this is the run without the change, whose tree is in.
func jestRun(t *testing.T, report func(path, in string, red bool)) *fixtureRun {
	t.Helper()
	f := newRun(t, recording(t, "success"), artifacts.Verification)
	f.request.Tree, f.request.BaseCommit = repository(t, map[string]string{
		"package.json": `{"scripts": {"test": "jest"}, "devDependencies": {"jest": "1"}}`, "a.js": "old\n",
		".ai/profiles/node/profile.yaml": "name: node\nchecks: [tests]\nchecks.tests.narrowed: {selection}\n",
	})
	write(t, filepath.Join(f.request.Tree, "a.js"), "new\n")
	write(t, filepath.Join(f.request.Tree, "a.test.js"), "test\n")
	f.request.Stage = "verify"
	f.request.Checks = &executors.Checks{Profiles: []string{"generic", "node"}, FullRun: "local", Stacks: true, Proves: true,
		Evidence: &artifacts.Evidence{Tests: []string{"a.test.js"}}}
	f.sandbox.check = func(line, in, _ string) checked {
		_, path, ok := strings.Cut(line, "--outputFile=")
		switch {
		// The question which files are there: the packages are.
		case strings.HasPrefix(line, "/bin/sh -c for p"):
			return checked{out: "d node_modules\n"}
		case !ok:
			return checked{}
		}
		code, _ := os.ReadFile(filepath.Join(in, "a.js"))
		red := string(code) == "old\n"
		report(path, in, red)
		if red {
			return checked{code: 1}
		}
		return checked{}
	}
	f.sandbox.act = outputs(t, map[string]string{"verification.md": "---\nresult: passed\n---\nok\n"})
	return f
}

// jestReport is jest's JSON of one test of the file.
func jestReport(file string, failure string) string {
	status, messages := "passed", []string{}
	if failure != "" {
		status, messages = "failed", []string{failure}
	}
	out, _ := json.Marshal(map[string]any{"success": failure == "", "testResults": []any{map[string]any{
		"name": file, "status": status, "message": "",
		"assertionResults": []any{map[string]any{"status": status, "fullName": "a", "failureMessages": messages}},
	}}})
	return string(out)
}

// What a failure says is quoted in the document: no secret and no place of this machine goes with it.
func TestAQuotedFailureIsCleared(t *testing.T) {
	t.Parallel()
	token := fakeToken()
	var tree string
	f := jestRun(t, func(path, in string, red bool) {
		failure := ""
		if red {
			tree = in
			// Colors split what would else be found.
			failure = "\x1b[31mAssertionError: expected '" + token[:8] + "\x1b[39m" + token[8:] + "' to equal '" + in + "/a.js'\n    at x (" + in + "/a.test.js:1:1)"
		}
		write(t, path, jestReport(filepath.Join(in, "a.test.js"), failure))
	})
	res := result(t, f.start(t))
	doc := string(res.Artifact)
	if !strings.Contains(doc, "\nrisk test: a.test.js: pass (red without the change: AssertionError: expected '") || !strings.Contains(doc, "<tree>/a.js'; green with it)") {
		t.Fatalf("%s %+v\n%s", res.Status, res.Failure, doc)
	}
	if strings.Contains(doc, token[8:40]) || tree == "" || strings.Contains(doc, tree) || strings.Contains(doc, "[31m") {
		t.Errorf("not cleared:\n%s", doc)
	}
}

// A report that is a link, a pipe or too big is not read.
func TestAReportIsAPlainFile(t *testing.T) {
	t.Parallel()
	for name, put := range map[string]func(t *testing.T, path, content string){
		"a link": func(t *testing.T, path, content string) {
			other := filepath.Join(t.TempDir(), "r")
			write(t, other, content)
			if err := os.Symlink(other, path); err != nil {
				t.Error(err)
			}
		},
		"a second name": func(t *testing.T, path, content string) {
			write(t, path, content)
			if err := os.Link(path, path+"2"); err != nil {
				t.Error(err)
			}
		},
		"a pipe": func(t *testing.T, path, _ string) {
			if err := syscall.Mkfifo(path, 0o600); err != nil {
				t.Error(err)
			}
		},
		"too big": func(t *testing.T, path, content string) {
			write(t, path, content+strings.Repeat(" ", 16<<20))
		},
		"not text": func(t *testing.T, path, content string) { write(t, path, content+"\xff") },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := jestRun(t, func(path, in string, _ bool) {
				put(t, path, jestReport(filepath.Join(in, "a.test.js"), ""))
			})
			res := result(t, f.start(t))
			if !strings.Contains(string(res.Artifact), "\nrisk test: a.test.js: skip (not proved: jest wrote no report that can be read") {
				t.Errorf("%s %+v\n%s", res.Status, res.Failure, res.Artifact)
			}
		})
	}
}

// Coverage makes jest's report far longer than a document of an agent may be.
func TestALongReportIsRead(t *testing.T) {
	t.Parallel()
	f := jestRun(t, func(path, in string, red bool) {
		failure := ""
		if red {
			failure = "AssertionError: expected 1 to equal 2"
		}
		write(t, path, jestReport(filepath.Join(in, "a.test.js"), failure)+strings.Repeat(" ", 2*resultLimit))
	})
	res := result(t, f.start(t))
	if !strings.Contains(string(res.Artifact), "\nrisk test: a.test.js: pass (") {
		t.Errorf("%s %+v\n%s", res.Status, res.Failure, res.Artifact)
	}
}

// A command's own limit bounds it within the time of the checks: what ends it is told apart, and the
// time of the checks wins.
func TestALimitOfACommandIsWithinTheTimeOfTheChecks(t *testing.T) {
	t.Parallel()
	until := time.Now().Add(time.Hour)
	r := &checkRunner{until: until}
	for name, c := range map[string]struct {
		command verify.Command
		within  time.Duration
		own     bool
	}{
		"none":                   {verify.Command{}, time.Hour, false},
		"nearer":                 {verify.Command{Limit: time.Minute}, time.Minute, true},
		"farther":                {verify.Command{Limit: 2 * time.Hour}, time.Hour, false},
		"a script's beyond them": {verify.Command{Own: true, Limit: 2 * time.Hour}, 2 * time.Hour, false},
	} {
		at, own := r.deadline(c.command)
		if off := time.Until(at) - c.within; off > time.Second || off < -time.Minute/2 || own != c.own {
			t.Errorf("%s: in %s, own %v", name, time.Until(at), own)
		}
	}
	if at, own := r.deadline(verify.Command{Own: true}); !at.IsZero() || own {
		t.Errorf("no limit: %v %v", at, own)
	}
}
