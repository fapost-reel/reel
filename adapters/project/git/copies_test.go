package git

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// starts counts the starts of git from here to the end of the test, through a git of the test's own
// that stands first on the PATH. The function it gives says those since it was asked last.
func starts(t *testing.T) func() []string {
	t.Helper()
	real, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	log := filepath.Join(dir, "log")
	script := "#!/bin/sh\necho \"$*\" >>'" + log + "'\nexec '" + real + "' \"$@\"\n"
	if err := os.WriteFile(filepath.Join(dir, "git"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	return func() []string {
		t.Helper()
		said, err := os.ReadFile(log)
		if err != nil && !os.IsNotExist(err) {
			t.Fatal(err)
		}
		_ = os.Remove(log)
		return strings.Split(strings.TrimSpace(string(said)), "\n")
	}
}

// Every read of a commit is of a commit that was found: to find it gives its hash, so git is not
// asked for it again.
func TestACommitIsResolvedOnce(t *testing.T) {
	r, commit := newRepo(t, map[string]string{
		".ai/config.yaml":         "git.base_branch: main\n",
		".ai/knowledge/RULES.md":  "# Rules\n",
		".ai/specs/one/spec.md":   "# One\n",
		".ai/profiles/own/a.yaml": "name: own\n",
		".reel/process.yaml":      "schema: 1\n",
	})
	ctx, source := context.Background(), Source{}
	since := starts(t)
	for name, read := range map[string]func() error{
		"the process":   func() error { _, err := source.Process(ctx, r.root, commit); return err },
		"the knowledge": func() error { _, err := source.Knowledge(ctx, r.root, commit); return err },
		"the team":      func() error { _, err := source.Team(ctx, r.root, commit); return err },
		"the team file": func() error { _, err := source.HasTeamFile(ctx, r.root, commit); return err },
		"the specs":     func() error { _, err := source.Specs(ctx, r.root, commit); return err },
		"the profiles":  func() error { _, err := source.Derived(ctx, r.root, commit, []string{"own"}); return err },
	} {
		if err := read(); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		var asked int
		all := since()
		for _, start := range all {
			if strings.Contains(start, " rev-parse ") {
				asked++
			}
		}
		if asked != 1 {
			t.Errorf("%s: the commit is asked for %d times:\n%s", name, asked, strings.Join(all, "\n"))
		}
	}
}
