package jig

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/fapost-reel/reel/domain/nodes"
)

func text(s string) *string { return &s }

func briefOf(t *testing.T, root, id string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(root, ".ai", "workspace", "tasks", id, "task.md"))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

const written = "# Old title\n\nMine, before any section.\n\n## Goal\n\nOld goal.\n\n## Scope\n\nOld scope.\n\n## Decisions\n\nKeep me.\n\n### Under Goal no more\n\nAlso.\n"

// An edit changes the title and the sections it names, and nothing else of the file.
func TestAnEditKeepsTheRestOfTheBrief(t *testing.T) {
	for _, crlf := range []bool{false, true} {
		root := t.TempDir()
		end := func(s string) string {
			if crlf {
				return strings.ReplaceAll(s, "\n", "\r\n")
			}
			return s
		}
		folder(t, root, "a", end(written), "")
		old := briefOf(t, root, "a")
		before, after, err := tasks.EditBrief(root, "a", nodes.BriefEdit{Title: text("New title"), Goal: text("New goal.\nOn two lines."), Acceptance: text("- AC-01: it works.")}, digest([]byte(old)))
		if err != nil {
			t.Fatal(err)
		}
		want := end("# New title\n\nMine, before any section.\n\n## Goal\n\nNew goal.\nOn two lines.\n\n## Scope\n\nOld scope.\n\n## Decisions\n\nKeep me.\n\n### Under Goal no more\n\nAlso.\n\n## Acceptance\n\n- AC-01: it works.\n")
		if got := briefOf(t, root, "a"); got != want || string(after) != want || string(before) != old {
			t.Errorf("crlf %v:\n got %q\nwant %q", crlf, got, want)
		}
		// The text is put back only over what the edit left.
		if err := tasks.ReplaceBrief(root, "a", before, digest(before)); !errors.Is(err, nodes.ErrFileChanged) {
			t.Errorf("a stale digest: %v", err)
		}
		if err := tasks.ReplaceBrief(root, "a", before, digest(after)); err != nil || briefOf(t, root, "a") != old {
			t.Errorf("put back: %v", err)
		}
	}
}

// What is under way in Jig, was read otherwise than it stands, or would not be a task any more is
// left as it is.
func TestAnEditIsRefused(t *testing.T) {
	for name, c := range map[string]struct {
		state  string
		edit   nodes.BriefEdit
		digest string
		want   error
	}{
		"started in Jig":    {state: "branch: task/a\nbase_commit: abc\n"},
		"paused":            {state: "paused: true\n"},
		"not active":        {state: "status: consolidated\n"},
		"changed meanwhile": {digest: "stale", want: nodes.ErrFileChanged},
		"no goal left":      {edit: nodes.BriefEdit{Goal: text("  ")}, want: nodes.ErrNoGoal},
		"no title":          {edit: nodes.BriefEdit{Title: text("two\nlines")}, want: nodes.ErrInvalidTask},
		"another level":     {edit: nodes.BriefEdit{Scope: text("Spec: .ai/specs/s/")}},
		"a heading inside":  {edit: nodes.BriefEdit{Scope: text("fine\n## Goal\nanother")}, want: nodes.ErrInvalidTask},
		"nothing to edit":   {edit: nodes.BriefEdit{}, want: nodes.ErrInvalidTask},
	} {
		root := t.TempDir()
		folder(t, root, "a", written, c.state)
		put(t, root, "specs/s/roadmap.md", "Epic: epic/s\n")
		old := briefOf(t, root, "a")
		edit, expected, want := c.edit, c.digest, c.want
		if edit == (nodes.BriefEdit{}) && name != "nothing to edit" {
			edit.Goal = text("Another goal.")
		}
		if expected == "" {
			expected = digest([]byte(old))
		}
		if want == nil {
			want = nodes.ErrRefused
		}
		if _, _, err := tasks.EditBrief(root, "a", edit, expected); !errors.Is(err, want) {
			t.Errorf("%s: %v", name, err)
		}
		if got := briefOf(t, root, "a"); got != old {
			t.Errorf("%s: written all the same: %q", name, got)
		}
		if c.state != "" {
			if err := tasks.Unstarted(root, "a"); !errors.Is(err, nodes.ErrRefused) {
				t.Errorf("%s: unstarted: %v", name, err)
			}
		}
	}
	root := t.TempDir()
	folder(t, root, "a", "", "")
	if err := tasks.Unstarted(root, "a"); err != nil {
		t.Errorf("a new task: %v", err)
	}
}
