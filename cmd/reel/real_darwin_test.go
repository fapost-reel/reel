package main

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// The whole route of a small task on everything real but the forge: the daemon, the sandbox, the
// person's own Claude Code on their subscription and git. The push goes to a local bare repository
// and the pull request is kept in memory.
func TestARealAgentTakesATaskToAPullRequest(t *testing.T) {
	if os.Getenv("REEL_REAL") != "1" {
		t.Skip("spends the person's subscription; set REEL_REAL=1")
	}
	// The home is the person's: the agent's program and the saved token are found by it. The data
	// directory is the test's own.
	t.Setenv("HOME", personHome)
	data, err := os.MkdirTemp("/tmp", "reel")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(data) })
	repo := newRepository(t)
	put(t, filepath.Join(repo.path, "go.mod"), "module example.invalid/greet\n\ngo 1.27\n")
	put(t, filepath.Join(repo.path, "greet.go"), "// Package greet greets people.\npackage greet\n\n// Greet greets a person by name.\nfunc Greet(name string) string { return \"Hello, \" + name }\n")
	put(t, filepath.Join(repo.path, "greet_test.go"), "package greet\n\nimport \"testing\"\n\nfunc TestGreet(t *testing.T) {\n\tif got := Greet(\"Ada\"); got != \"Hello, Ada\" {\n\t\tt.Error(got)\n\t}\n}\n")
	put(t, filepath.Join(repo.path, ".reel", "process.yaml"), "schema: 1\nexecutor: {runtime: claude-code, provider: subscription, model: haiku}\n")
	author := []string{"GIT_AUTHOR_NAME=a", "GIT_AUTHOR_EMAIL=a@example.invalid", "GIT_COMMITTER_NAME=a", "GIT_COMMITTER_EMAIL=a@example.invalid"}
	gitOut(t, repo.path, nil, "add", "-A")
	gitOut(t, repo.path, author, "commit", "-qm", "greet")
	gitOut(t, repo.path, nil, "push", "-q", repo.bare, "main")
	repo.base = strings.TrimSpace(gitOut(t, repo.path, nil, "rev-parse", "HEAD"))

	forge := &fakeForge{address: repo.bare}
	machines(t, filepath.Join(data, "data"), func(data string) *machine {
		m, why := ownMachine(data)
		if m == nil {
			t.Error(why)
			return nil
		}
		m.forge = forge
		return m
	})
	s := start(t, filepath.Join(data, "data"), "--no-open")
	v := visit(t, filepath.Join(data, "data"))
	at := addTask(t, v, repo, "greet-nobody", "Greet nobody by name",
		"Greet(\"\") returns \"Hello, friend\" instead of \"Hello, \". Any other name is greeted as before. A test proves both.")
	before := repo.gitFiles(t)
	runAt := v.post(at, at+"/runs", map[string]string{"task": "greet-nobody"}).url

	var last string
	for deadline := time.Now().Add(9 * time.Minute); ; time.Sleep(time.Second) {
		page := v.get(runAt)
		run := page.run(t)
		if now := run.Status + " " + run.Need; now != last {
			last = now
			t.Logf("%s %s", time.Now().Format(time.TimeOnly), now)
		}
		if run.Status == "completed" {
			break
		}
		if run.Status != "running" && run.Status != "ready" || time.Now().After(deadline) {
			t.Fatalf("the run is %s %s: %s\n%s", run.Status, run.Need, page.Props["journal"], s.errs.String())
		}
	}
	var node struct {
		Output struct {
			Pull struct{ Branch, Commit string }
		}
	}
	if err := json.Unmarshal(v.get(runAt).Props["node"], &node); err != nil {
		t.Fatal(err)
	}
	commit := node.Output.Pull.Commit
	t.Logf("the pull request:\n%+v\n%s", forge.pulls(), gitOut(t, repo.bare, nil, "show", "--stat", "--patch", commit))

	// The sent commit does what the task asks and holds a test of it.
	work := filepath.Join(t.TempDir(), "sent")
	gitOut(t, filepath.Dir(work), nil, "clone", "-q", "--branch", node.Output.Pull.Branch, repo.bare, work)
	put(t, filepath.Join(work, "asked_test.go"), "package greet\n\nimport \"testing\"\n\nfunc TestAsked(t *testing.T) {\n\tif Greet(\"\") != \"Hello, friend\" || Greet(\"Ada\") != \"Hello, Ada\" {\n\t\tt.Error(Greet(\"\"), Greet(\"Ada\"))\n\t}\n}\n")
	cmd := exec.Command("go", "test", "./...")
	cmd.Dir = work
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Errorf("%v: %s", err, out)
	}
	for deadline := time.Now().Add(30 * time.Second); gitOut(t, repo.path, nil, "status", "--porcelain", "--untracked-files=all") != ""; time.Sleep(100 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("the checkout stays changed: %s", gitOut(t, repo.path, nil, "status", "--porcelain"))
		}
	}
	for name, content := range repo.gitFiles(t) {
		if before[name] != content {
			t.Errorf(".git/%s changed", name)
		}
	}
}
