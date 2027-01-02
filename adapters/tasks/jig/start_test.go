package jig

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/process"
)

// lay writes a file of the project, and ages it against the clock of the tasks.
func lay(t *testing.T, root, path, text string, age time.Duration) {
	t.Helper()
	full := filepath.Join(root, filepath.FromSlash(path))
	at := tasks.Now().Add(-age)
	if err := errors.Join(
		os.MkdirAll(filepath.Dir(full), 0o755),
		os.WriteFile(full, []byte(text), 0o644),
		os.Chtimes(full, at, at),
	); err != nil {
		t.Fatal(err)
	}
}

// filedAs writes a task folder with the lines of its state beside the ones every task has.
func filedAs(t *testing.T, root, id, brief, state string) {
	t.Helper()
	if !strings.Contains(state, "status: ") {
		state += "status: active\n"
	}
	if !strings.Contains(state, "class: ") {
		state += "class: T1\n"
	}
	lay(t, root, ".ai/workspace/tasks/"+id+"/task.md", brief, 0)
	lay(t, root, ".ai/workspace/tasks/"+id+"/state", "task_id: "+id+"\n"+state, 0)
}

const goal = "# It\n\n## Goal\n\nIt changes.\n"

// refusedWith tells a refusal a person can act on from any other error.
func refusedWith(t *testing.T, err error, says string) {
	t.Helper()
	if !errors.Is(err, nodes.ErrRefused) || !strings.Contains(err.Error(), says) {
		t.Errorf("%v, want a refusal that says %q", err, says)
	}
}

func TestMayStartRefuses(t *testing.T) {
	t.Parallel()
	roadmap := ".ai/specs/big/roadmap.md"
	linked := goal + "\nSpec: .ai/specs/big/ — Phase 1\n"
	for name, c := range map[string]struct {
		brief, state string
		files        map[string]string
		says         string
	}{
		"consolidated":                 {state: "status: consolidated\n", says: "consolidated"},
		"abandoned":                    {state: "status: abandoned\n", says: "abandoned"},
		"archived":                     {state: "status: archived\n", says: "archived"},
		"ready to ship":                {state: "status: ready\n", says: "ready"},
		"paused":                       {state: "paused: true\n", says: "jig task resume it"},
		"started in Jig":               {state: "branch: task/it\nbase_commit: abc\n", says: "task/it"},
		"held by a session":            {files: map[string]string{".ai/runtime/taken/it/s1": "command: verify\n"}, says: "session of Jig"},
		"T3 without a goal":            {brief: "# It\n\n## Goal\n\n<!-- say what -->\n", state: "class: T3\n", says: "## Goal"},
		"T4 without a goal":            {brief: "# It\n\n## Goal\n", state: "class: T4\n", says: "## Goal"},
		"two specifications":           {brief: linked + "Spec: .ai/specs/other/\n", says: "one Spec: line"},
		"a specification that is gone": {brief: linked, says: "roadmap.md"},
		"two epics":                    {brief: linked, files: map[string]string{roadmap: "Epic: epic/big\nEpic: epic/other\n"}, says: "one Epic: line"},
		"an open epic":                 {brief: linked, files: map[string]string{roadmap: "# Big\n\nEpic: epic/big\n"}, says: "main branch"},
		"a finished epic":              {brief: linked, files: map[string]string{roadmap: "Epic: epic/big — finished\n"}, says: "finished"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			root := t.TempDir()
			if c.brief == "" {
				c.brief = goal
			}
			filedAs(t, root, "it", c.brief, c.state)
			for path, text := range c.files {
				lay(t, root, path, text, time.Minute)
			}
			refusedWith(t, tasks.MayStart(root, "it"), c.says)
			// Nor is there a run of such a task in a copy.
			refusedWith(t, tasks.MayStartAside(root, "it"), c.says)
		})
	}
	t.Run("no such task", func(t *testing.T) {
		t.Parallel()
		if err := tasks.MayStart(t.TempDir(), "it"); !errors.Is(err, nodes.ErrNotFound) {
			t.Error(err)
		}
	})
}

// other is a checkout where the work of another task of Jig stands, as its record says.
func other(t *testing.T, root, head, state, record string, age time.Duration) {
	t.Helper()
	filedAs(t, root, "it", goal, "")
	filedAs(t, root, "theirs", goal, state)
	lay(t, root, ".git/HEAD", head, 0)
	lay(t, root, ".ai/runtime/working/theirs", record, age)
}

const (
	onTheirs = "ref: refs/heads/task/theirs\n"
	started  = "branch: task/theirs\nbase_commit: abc\n"
	working  = "command: verify\n"
	// elsewhere is a checkout where their work holds nothing: for the rules of the task itself.
	elsewhere = "ref: refs/heads/main\n"
)

func TestACheckoutInUseRefusesTheStart(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	other(t, root, onTheirs, started, working, 12*time.Hour)
	for name, err := range map[string]error{"a task": tasks.MayStart(root, "it"), "a new task": tasks.MayStartNew(root, task)} {
		t.Run(name, func(t *testing.T) {
			refusedWith(t, err, "theirs")
			var busy *nodes.CheckoutBusy
			if !errors.As(err, &busy) || busy.Kind != nodes.BusySession || busy.Task != "theirs" {
				t.Errorf("%+v", busy)
			}
		})
	}
	// A run in a copy works beside that session.
	if err := tasks.MayStartAside(root, "it"); err != nil {
		t.Error(err)
	}
	// As long as the project says, and no longer.
	lay(t, root, ".ai/config.yaml", "checkout.busy_ttl: 1h\n", 0)
	if err := tasks.MayStart(root, "it"); err != nil {
		t.Error(err)
	}
}

func TestWhatDoesNotRefuseTheStart(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		head, state, record string
		age                 time.Duration
		set                 func(t *testing.T, root string)
	}{
		"a record that is too old":  {age: 12*time.Hour + time.Second},
		"a session that ended":      {record: working + "ended: 2026-12-23T08:00:00Z\n"},
		"a finished task":           {state: started + "status: consolidated\n"},
		"an abandoned task":         {state: started + "status: abandoned\n"},
		"an archived task":          {state: started + "status: archived\n"},
		"another branch":            {head: "ref: refs/heads/main\n"},
		"a detached HEAD":           {head: strings.Repeat("ab", 20) + "\n"},
		"a task that has no branch": {state: "base_commit: abc\n"},
		"a record that names no task": {set: func(t *testing.T, root string) {
			if err := os.RemoveAll(filepath.Join(root, ".ai", "workspace", "tasks", "theirs")); err != nil {
				t.Fatal(err)
			}
		}},
		"its own record": {set: func(t *testing.T, root string) {
			lay(t, root, ".ai/runtime/working/it", working, 0)
			filedAs(t, root, "it", goal, "branch: task/theirs\n")
			if err := os.Remove(filepath.Join(root, ".ai", "runtime", "working", "theirs")); err != nil {
				t.Fatal(err)
			}
		}},
		"a branch without a fork point": {head: elsewhere, set: func(t *testing.T, root string) { filedAs(t, root, "it", goal, "branch: task/it\n") }},
		"a fork point without a branch": {head: elsewhere, set: func(t *testing.T, root string) { filedAs(t, root, "it", goal, "base_commit: abc\n") }},
		"a task that is not paused":     {head: elsewhere, set: func(t *testing.T, root string) { filedAs(t, root, "it", goal, "paused: false\n") }},
		"T2 without a goal":             {head: elsewhere, set: func(t *testing.T, root string) { filedAs(t, root, "it", "# It\n\n## Goal\n", "class: T2\n") }},
		"T3 with a goal":                {head: elsewhere, set: func(t *testing.T, root string) { filedAs(t, root, "it", goal, "class: "+string(process.T3)+"\n") }},
		"a specification with no epic": {head: elsewhere, set: func(t *testing.T, root string) {
			filedAs(t, root, "it", goal+"\nSpec: .ai/specs/small/\n", "")
			lay(t, root, ".ai/specs/small/roadmap.md", "# Small\n", 0)
		}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			root := t.TempDir()
			if c.head == "" {
				c.head = onTheirs
			}
			if c.state == "" {
				c.state = started
			}
			if c.record == "" {
				c.record = working
			}
			other(t, root, c.head, c.state, c.record, c.age)
			if c.set != nil {
				c.set(t, root)
			}
			if err := tasks.MayStart(root, "it"); err != nil {
				t.Error(err)
			}
		})
	}
}

// A new task is asked about only what can be known before it is made: the epic of the brief that
// would be written, and the checkout.
func TestMayStartNewReadsTheBriefItWouldWrite(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	n := task
	n.Goal = "People sign in.\n\nSpec: .ai/specs/big/"
	refusedWith(t, tasks.MayStartNew(root, n), "roadmap.md")
	lay(t, root, ".ai/specs/big/roadmap.md", "Epic: epic/big\n", 0)
	refusedWith(t, tasks.MayStartNew(root, n), "add it to the queue")
	if err := tasks.MayStartNew(root, task); err != nil {
		t.Error(err)
	}
	nothingWritten(t, root)
}

// A release is prepared by Reel on its page: no run of it starts, by any way in.
func TestAReleaseIsStartedByNoRun(t *testing.T) {
	t.Parallel()
	const says = "It is a release: it is prepared on the page Release."
	release := nodes.NewTask{ID: "release-notes-2027-01-15", Title: "Release notes", Goal: "Write them.", Class: process.T2}
	root := t.TempDir()
	refusedWith(t, tasks.MayStartNew(root, release), says)
	refusedWith(t, tasks.MayFix(root, release), says)
	filedAs(t, root, release.ID, goal, "")
	filedAs(t, root, "by-hand", goal, "notes_through: abc\n")
	for _, id := range []string{release.ID, "by-hand"} {
		refusedWith(t, tasks.MayStart(root, id), says)
		refusedWith(t, tasks.MayFix(root, nodes.NewTask{ID: id}), says)
	}
}

// A release task is given up only while nothing of it is under way.
func TestAbandonRefuses(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct{ brief, state, says string }{
		"started in Jig":     {state: "branch: task/it\nbase_commit: abc\n", says: "was started in Jig"},
		"closed":             {state: "status: consolidated\n", says: "consolidated"},
		"of a specification": {brief: goal + "\nSpec: .ai/specs/big/\n", says: "jig task abandon it"},
		"a session on it":    {says: "a session of Jig"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			root := t.TempDir()
			if c.brief == "" {
				c.brief = goal
			}
			filedAs(t, root, "it", c.brief, c.state)
			if name == "a session on it" {
				took(t, root, "it", "session-1", "", time.Minute)
			}
			refusedWith(t, tasks.MayAbandon(root, "it"), c.says)
			refusedWith(t, tasks.Abandon(root, "it", "dropped"), c.says)
		})
	}
	root := t.TempDir()
	filedAs(t, root, "it", goal, "status: abandoned\n")
	if err := tasks.Abandon(root, "it", "dropped"); err != nil {
		t.Errorf("given up already: %v", err)
	}
}
