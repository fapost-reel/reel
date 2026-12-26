package jig

import (
	"errors"
	"strings"
	"testing"

	"github.com/fapost-reel/reel/domain/nodes"
)

const phase3 = ".ai/specs/reel/ — Phase 3"

// A task made for a roadmap item names its specification between the title and the goal.
func TestANewTaskNamesItsSpecification(t *testing.T) {
	root := t.TempDir()
	put(t, root, "specs/reel/roadmap.md", "## Phase 3\n- [ ] the page\n")
	n := task
	n.Spec = phase3
	if err := tasks.Create(root, n); err != nil {
		t.Fatal(err)
	}
	want := "# Add a login\n\nSpec: " + phase3 + "\n\n## Goal\n\nPeople sign in.\n"
	if got := content(t, root, "task.md"); got != want {
		t.Errorf("%q", got)
	}
	for name, spec := range map[string]string{
		"no value of the line": "reel",
		"two lines":            ".ai/specs/reel/\nSpec: .ai/specs/other/",
		"a heading":            ".ai/specs/reel/\n## Goal",
	} {
		other := task
		other.ID, other.Spec = "other", spec
		if err := tasks.Check(root, other); err == nil {
			t.Errorf("%s: passed", name)
		}
	}
}

// A line that names an open epic puts the new task on it, and the check says what the queue would
// refuse of the brief as it will be.
func TestANewTasksSpecificationSetsItsLevel(t *testing.T) {
	root := t.TempDir()
	put(t, root, "specs/reel/roadmap.md", "Epic: epic/reel\n")
	n := task
	n.Spec = ".ai/specs/reel/"
	n.Goal = "Do it.\n\nSpec: .ai/specs/other/"
	if err := tasks.Check(root, n); !errors.Is(err, nodes.ErrRefused) {
		t.Errorf("two specifications: %v", err)
	}
	n.Goal = "Do it."
	if err := tasks.Create(root, n); err != nil {
		t.Fatal(err)
	}
	if err := tasks.Enqueue(root, n.ID, 2); err != nil {
		t.Fatal(err)
	}
	q, err := tasks.Queue(root)
	if err != nil || len(q.Items) != 1 || q.Items[0].Level != "epic:reel" {
		t.Errorf("%+v, %v", q.Items, err)
	}
}

// A link adds one line under the title and keeps every other byte; the line that is there already is
// written no second time.
func TestALinkAddsTheSpecLine(t *testing.T) {
	for name, c := range map[string]struct{ brief, want string }{
		"under the title": {"# T\n\n## Goal\n\nDo it.\n", "# T\n\nSpec: " + phase3 + "\n\n## Goal\n\nDo it.\n"},
		"crlf":            {"# T\r\n\r\n## Goal\r\n\r\nDo it.", "# T\r\n\r\nSpec: " + phase3 + "\r\n\r\n## Goal\r\n\r\nDo it."},
		"no title":        {"## Goal\n\nDo it.\n", "Spec: " + phase3 + "\n\n## Goal\n\nDo it.\n"},
		"a title last":    {"## Goal\n\nDo it.\n# T", "## Goal\n\nDo it.\n# T\n\nSpec: " + phase3},
	} {
		root := t.TempDir()
		folder(t, root, "a", c.brief, "")
		if err := tasks.LinkSpec(root, "a", phase3, digest([]byte(c.brief))); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if got := briefOf(t, root, "a"); got != c.want {
			t.Errorf("%s:\n got %q\nwant %q", name, got, c.want)
		}
		if err := tasks.LinkSpec(root, "a", phase3, digest([]byte(c.want))); err != nil || briefOf(t, root, "a") != c.want {
			t.Errorf("%s again: %v", name, err)
		}
	}
}

// What Jig has started or holds, a brief that changed since it was read, another Spec: line, another
// level of the queue and a task that is not there are left as they are.
func TestALinkIsRefused(t *testing.T) {
	const brief = "# T\n\n## Goal\n\nDo it.\n"
	linked := func(line string) string { return strings.Replace(brief, "\n\n", "\n\n"+line+"\n\n", 1) }
	for name, c := range map[string]struct {
		brief, state, spec, digest, roadmap string
		want                                error
	}{
		"started in Jig":    {state: "branch: task/a\nbase_commit: abc\n"},
		"paused":            {state: "paused: true\n"},
		"not active":        {state: "status: abandoned\n"},
		"changed meanwhile": {digest: "stale", want: nodes.ErrFileChanged},
		"another line":      {brief: linked("Spec: .ai/specs/other/")},
		"another phase":     {brief: linked("Spec: .ai/specs/reel/ — Phase 1")},
		"two lines":         {brief: linked("Spec: .ai/specs/other/\nSpec: .ai/specs/reel/")},
		"an open epic":      {roadmap: "Epic: epic/reel\n"},
		"no value":          {spec: "reel"},
	} {
		root := t.TempDir()
		text, spec, expected, want := brief, phase3, c.digest, c.want
		if c.brief != "" {
			text = c.brief
		}
		if c.spec != "" {
			spec = c.spec
		}
		if expected == "" {
			expected = digest([]byte(text))
		}
		if want == nil {
			want = nodes.ErrRefused
			if name == "no value" {
				want = nodes.ErrInvalidTask
			}
		}
		folder(t, root, "a", text, c.state)
		put(t, root, "specs/reel/roadmap.md", c.roadmap)
		if err := tasks.LinkSpec(root, "a", spec, expected); !errors.Is(err, want) || briefOf(t, root, "a") != text {
			t.Errorf("%s: %v, %q", name, err, briefOf(t, root, "a"))
		}
	}
	root := t.TempDir()
	folder(t, root, "a", brief, "")
	if err := tasks.LinkSpec(root, "b", phase3, digest([]byte(brief))); !errors.Is(err, nodes.ErrNotFound) {
		t.Errorf("no task: %v", err)
	}
}

// As Jig: a task whose id lacks the issue the items of the specification share is not linked to it.
func TestALinkAsksForTheSharedIssue(t *testing.T) {
	const brief = "# T\n\n## Goal\n\nDo it.\n"
	root := t.TempDir()
	configured(t, root, letters)
	put(t, root, "specs/reel/roadmap.md", "Issue: SRD-1\n\n## Phase 3\n- [ ] the page\n")
	folder(t, root, "a", brief, "")
	if err := tasks.LinkSpec(root, "a", phase3, digest([]byte(brief))); !errors.Is(err, nodes.ErrRefused) {
		t.Errorf("%v", err)
	}
}
