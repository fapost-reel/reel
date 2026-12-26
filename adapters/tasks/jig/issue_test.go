package jig

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/fapost-reel/reel/domain/nodes"
)

const letters = "'[A-Z][A-Z0-9]*-[0-9]+'"

func configured(t *testing.T, root, pattern string) {
	t.Helper()
	config := "git.base_branch: main\n"
	if pattern != "" {
		config += "task.issue_pattern: " + pattern + "\n"
	}
	lay(t, root, ".ai/config.yaml", config, 0)
}

// jigNew is `jig task new` of this repository in the project, which may refuse.
func jigNew(t *testing.T, root string, args ...string) (string, error) {
	t.Helper()
	script, err := filepath.Abs("../../../.ai/scripts/jig")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, script, append([]string{"task", "new"}, args...)...)
	cmd.Dir = root
	cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "HOME=" + t.TempDir(), "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=/dev/null", "NODE_COMPILE_CACHE=" + nodeCache}
	out, err := cmd.CombinedOutput()
	return string(out), err
}

// The number Reel writes into state is the one Jig would have written, line for line.
func TestReelWritesTheIssueJigWrites(t *testing.T) {
	t.Parallel()
	theirs, jig := project(t)
	ours := t.TempDir()
	for _, c := range []struct{ pattern, id, issue string }{
		{"", "PROJ-12-fix-login", ""},
		{letters, "SRD-2455-fix-login", "SRD-2455"},
		{letters, "SRD-77", "SRD-77"},
		{letters, "SRD-2455x-fix", ""},
		{letters, "fix-SRD-1", ""},
		{"[0-9]+", "123-fix-login", "123"},
		{`"[0-9]+"`, "45_cache", "45"},
		{"[0-9]+", "release-0-25-1", ""},
		// Unreadable: the task is filed all the same.
		{"[0-9", "124-fix", ""},
	} {
		configured(t, theirs, c.pattern)
		configured(t, ours, c.pattern)
		made := task
		made.ID = c.id
		jig("task", "new", made.ID, "--class", string(made.Class), "--goal", made.Goal)
		if err := tasks.Create(ours, made); err != nil {
			t.Fatal(err)
		}
		read := func(root string) string {
			b, err := os.ReadFile(filepath.Join(tasksDir(root), made.ID, stateFile))
			if err != nil {
				t.Fatal(err)
			}
			return dates.ReplaceAllString(string(b), "$1:")
		}
		if want, got := read(theirs), read(ours); got != want {
			t.Errorf("%s with %s: Reel writes:\n%s\nJig writes:\n%s", c.id, c.pattern, got, want)
		}
		files, err := tasks.Read(ours, made.ID)
		if err != nil || files.Issue != c.issue {
			t.Errorf("%s with %s: %q %v", c.id, c.pattern, files.Issue, err)
		}
		// The files of one case would take the id of the next.
		if err := os.RemoveAll(tasksDir(ours)); err != nil {
			t.Fatal(err)
		}
	}
}

func TestThePatternIsTheCheckouts(t *testing.T) {
	root := t.TempDir()
	if p, err := tasks.IssuePattern(root); err != nil || !p.IsZero() {
		t.Errorf("no file: %v", err)
	}
	configured(t, root, letters)
	if p, err := tasks.IssuePattern(root); err != nil || p.Of("SRD-1-x") != "SRD-1" {
		t.Errorf("%q %v", p.String(), err)
	}
	configured(t, root, "[0-9")
	if _, err := tasks.IssuePattern(root); err == nil {
		t.Error("an unreadable pattern was read")
	}
}

// The six cases of the "Issue:" line, as Jig decides them.
func TestAnIDCarriesTheIssueOfItsSpecification(t *testing.T) {
	t.Parallel()
	root, _ := project(t)
	const shared = "# Roadmap\n\nIssue: PROJ-12\n"
	for name, c := range map[string]struct {
		pattern, roadmap, id, says string // says "" is taken
	}{
		"they disagree":          {letters, shared + "Issue: PROJ-13\n", "PROJ-12-a", "disagree"},
		"no such line":           {letters, "Issue: PROJ-12 and more\n", "PROJ-12-b", "is not `Issue: <issue>`"},
		"the key alone":          {letters, "Issue:\n", "PROJ-12-d", "is not `Issue: <issue>`"},
		"no issue":               {"", shared, "PROJ-12-c", "not a whole issue"},
		"an id without a number": {letters, shared, "sandbox-switch", "file it as PROJ-12-sandbox-switch"},
		"an id with another":     {letters, shared, "PROJ-99-x", "PROJ-99-x carries PROJ-99"},
		"an unreadable pattern":  {"'[A-Z'", shared, "plain", ""},
		"the id carries it":      {letters, shared, "PROJ-12-sandbox-switch", ""},
	} {
		configured(t, root, c.pattern)
		lay(t, root, ".ai/specs/rel/roadmap.md", c.roadmap, 0)
		made := task
		made.ID, made.Goal = c.id, "Spec: .ai/specs/rel/ — Phase 1\n\nDo it."

		err := tasks.Check(root, made)
		switch {
		case c.says == "" && err != nil:
			t.Errorf("%s: %v", name, err)
		case c.says != "" && (!errors.Is(err, nodes.ErrRefused) || !strings.Contains(err.Error(), c.says)):
			t.Errorf("%s: %v, want %q", name, err, c.says)
		}
		if c.says != "" {
			if err := tasks.Create(root, made); err == nil {
				t.Errorf("%s: filed", name)
			}
		}
		from := filepath.Join(t.TempDir(), "brief.md")
		if err := os.WriteFile(from, brief(made), 0o644); err != nil {
			t.Fatal(err)
		}
		out, err := jigNew(t, root, made.ID, "--from", from)
		if (err == nil) != (c.says == "") || !strings.Contains(out, c.says) {
			t.Errorf("%s: Jig says: %v\n%s", name, err, out)
		}
	}
}
