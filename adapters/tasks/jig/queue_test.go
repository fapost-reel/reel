package jig

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/process"
)

// put writes a file of the project at root.
func put(t *testing.T, root, path, content string) {
	t.Helper()
	path = filepath.Join(root, ".ai", path)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// folder files a task with a goal, and the given lines of state beside the usual ones.
func folder(t *testing.T, root, id, brief, state string) {
	t.Helper()
	if brief == "" {
		brief = "# " + id + "\n\n## Goal\n\nDo it.\n"
	}
	if !strings.Contains(state, "status:") {
		state += "status: active\n"
	}
	put(t, root, "workspace/tasks/"+id+"/task.md", brief)
	put(t, root, "workspace/tasks/"+id+"/state", "class: T1\n"+state)
}

// took writes Jig's record that a session works on a task, last touched ago.
func took(t *testing.T, root, task, session, record string, ago time.Duration) {
	t.Helper()
	path := "runtime/taken/" + task + "/" + session
	put(t, root, path, record)
	at := tasks.Now().Add(-ago)
	if err := os.Chtimes(filepath.Join(root, ".ai", path), at, at); err != nil {
		t.Fatal(err)
	}
}

// How long a record holds is the project's checkout.busy_ttl, as Jig reads its config file.
func TestATaskIsHeldForAsLongAsTheProjectSays(t *testing.T) {
	for config, held := range map[string]bool{
		"":                                       true,
		"# checkout.busy_ttl: 1m\n":              true,
		"checkout.busy_ttl: 1h # short\n":        false,
		"checkout.busy_ttl:90m\n":                false,
		"checkout.busy_ttl: 3h\r\n":              true,
		"checkout.busy_ttl: 1\n":                 true,
		"checkout.busy_ttl: soon\n":              true,
		"checkout.busy_ttl:\n":                   true,
		"checkout.busy_ttl: 60s\nx: y\n":         false,
		"a.b: c\ncheckout.busy_ttl: 7200s # .\n": true,
	} {
		root := t.TempDir()
		folder(t, root, "a", "", "")
		put(t, root, "runtime/queue", "# jig queue 1\nitem\ttask:a\t-\t100\t3\n")
		put(t, root, "config.yaml", config)
		took(t, root, "a", "s1", "since: x\n", 2*time.Hour)
		got, err := tasks.Queue(root)
		if err != nil || len(got.Items) != 1 || (got.Items[0].Why != "") != held {
			t.Errorf("%q: %+v %v, held %v", config, got, err, held)
		}
	}
}

// snapshot is every file and folder of the project, with its content.
func snapshot(t *testing.T, root string) map[string]string {
	t.Helper()
	out := map[string]string{}
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			out[path] = ""
			return err
		}
		b, err := os.ReadFile(path)
		out[path] = string(b)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func TestWhatTheQueueHoldsBack(t *testing.T) {
	root := t.TempDir()
	if got, err := tasks.Queue(root); err != nil || len(got.Items) != 0 {
		t.Fatalf("with no queue: %v %v", got, err)
	}
	stub := "# x\n\n## Goal\n\n<!-- One or two sentences:\nwhat should be true. -->\n\n## Notes\n\nnot the goal\n"
	cases := []struct {
		id, brief, state, lines string
		// why is a word of the reason, "" for a task that may be taken.
		why string
	}{
		{id: "free"},
		{id: "no-heading", brief: "# just a title\n"},
		{id: "goal-after-comment", brief: "# x\r\n\r\n## Goal\r\n\r\n<!-- note --> Do it.\r\n"},
		{id: "done-dep", lines: "dep\ttask:done-dep\ttask:finished\tneeds it\n"},
		{id: "gone", why: "no task"},
		{id: "Free", why: "no task"},
		{id: "ready", state: "status: ready\n", why: "status"},
		{id: "consolidated", state: "status: consolidated\n", why: "status"},
		{id: "paused", state: "paused: true\n", why: "paused"},
		{id: "asked-to-pause", lines: "request\ttask:asked-to-pause\tpause\t2026-12-23T00:00:00Z\tlater\n", why: "pause"},
		{id: "started", state: "branch: task/x\nbase_commit: 1111111111111111111111111111111111111111\n", why: "Jig"},
		{id: "on-a-branch", state: "branch: task/x\n"},
		{id: "has-a-base", state: "base_commit: 1111111111111111111111111111111111111111\n"},
		{id: "stub", brief: stub, why: "goal"},
		{id: "release-notes-1-0-0", why: "release"},
		{id: "release", state: "notes_through: abc\n", why: "release"},
		{id: "in-epic"},
		{id: "open-dep", lines: "dep\ttask:open-dep\ttask:free\t\n", why: "waits for task:free"},
		{id: "unknown-dep", lines: "dep\ttask:unknown-dep\ttask:nobody\t\n", why: "waits for task:nobody"},
		{id: "epic-dep", lines: "dep\ttask:epic-dep\tepic:s\t\n", why: "waits for epic:s"},
		{id: "other-case-dep", lines: "dep\ttask:other-case-dep\ttask:Finished\t\n", why: "waits for task:Finished"},
		// Jig's records of the sessions that work on a task.
		{id: "held", why: "session of Jig"},
		{id: "held-to-the-second", why: "session of Jig"},
		{id: "held-unreadably", why: "session of Jig"},
		{id: "held-by-one-of-two", why: "session of Jig"},
		{id: "let-go"},
		{id: "held-long-ago"},
		{id: "half-written"},
		{id: "no-session-name"},
	}
	record := "checkout: /x\nsince: 2026-12-23T08:00:00Z\ncommand: task start\n"
	took(t, root, "held", "s1", record, 0)
	took(t, root, "held-to-the-second", "s1", record, 12*time.Hour)
	took(t, root, "held-unreadably", "s1", "\x00 not a record\n", time.Minute)
	took(t, root, "held-by-one-of-two", "s1", record+"ended: 2026-12-23T08:30:00Z\n", time.Minute)
	took(t, root, "held-by-one-of-two", "s2", record, time.Hour)
	took(t, root, "let-go", "s1", "checkout: /x\r\nended: 2026-12-23T08:30:00Z\r\n", time.Minute)
	took(t, root, "held-long-ago", "s1", record, 12*time.Hour+time.Second)
	took(t, root, "half-written", ".tmp.s1.77", record, 0)
	took(t, root, "no-session-name", "-s", record, 0)
	folder(t, root, "finished", "", "status: consolidated\n")
	queue := "# jig queue 1\nitem\tepic:s\t-\t1\t0\n"
	for n, c := range cases {
		if c.id != "gone" && c.id != "Free" {
			folder(t, root, c.id, c.brief, c.state)
		}
		level := "-"
		if c.id == "in-epic" {
			level = "epic:s"
		}
		queue += "item\ttask:" + c.id + "\t" + level + "\t" + strconv.Itoa(100+n) + "\t3\n" + c.lines
	}
	put(t, root, "runtime/queue", queue)
	got, err := tasks.Queue(root)
	if err != nil {
		t.Fatal(err)
	}
	// The epic is no task; the item of it stands where its epic does.
	byID := map[string]nodes.Queued{}
	for _, q := range got.Items {
		byID[q.ID] = q
	}
	if len(got.Items) != len(cases) {
		t.Errorf("%d tasks, want %d: %+v", len(got.Items), len(cases), got.Items)
	}
	for _, c := range cases {
		q := byID[c.id]
		if c.why == "" && (q.Why != "" || q.Class != process.T1) || c.why != "" && !strings.Contains(q.Why, c.why) {
			t.Errorf("%s: %+v, want the reason %q", c.id, q, c.why)
		}
	}
}

func TestReadingTheQueueChangesNothing(t *testing.T) {
	root := t.TempDir()
	folder(t, root, "a", "", "")
	folder(t, root, "b", "", "")
	put(t, root, "runtime/queue", "# jig queue 1\n# a note\nitem\ttask:b\t-\t200\t1\nitem\ttask:a\t-\t100\t3\nlater\tx\n")
	put(t, root, "runtime/revision/7", "")
	before := snapshot(t, root)
	got, err := tasks.Queue(root)
	var ids []string
	for _, q := range got.Items {
		if q.Class != process.T1 || q.Why != "" {
			t.Errorf("%+v", q)
		}
		ids = append(ids, q.ID)
	}
	if want := []string{"b", "a"}; err != nil || !slices.Equal(ids, want) || got.Revision != 7 {
		t.Errorf("%v at %d %v, want %v at 7", ids, got.Revision, err, want)
	}
	// The same priority writes nothing and claims no revision.
	if err := tasks.Enqueue(root, "b", 1); err != nil {
		t.Error(err)
	}
	if after := snapshot(t, root); !mapsEqual(before, after) {
		t.Errorf("changed: %v, was %v", after, before)
	}
	put(t, root, "runtime/queue", "# jig queue 2\nitem\ttask:a\t-\t100\t3\n")
	before = snapshot(t, root)
	if _, err := tasks.Queue(root); !errors.Is(err, nodes.ErrUnreadable) || !strings.Contains(err.Error(), "another version") {
		t.Errorf("another version: %v", err)
	}
	if err := tasks.Enqueue(root, "a", 1); !errors.Is(err, nodes.ErrUnreadable) {
		t.Errorf("another version: %v", err)
	}
	if after := snapshot(t, root); !mapsEqual(before, after) {
		t.Errorf("changed: %v, was %v", after, before)
	}
}

func mapsEqual(a, b map[string]string) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		if got, ok := b[k]; !ok || got != v {
			return false
		}
	}
	return true
}

// revisions are the names in the revision folder.
func revisionNames(t *testing.T, root string) (out []int) {
	t.Helper()
	entries, err := os.ReadDir(filepath.Join(root, ".ai", "runtime", "revision"))
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		n, err := strconv.Atoi(e.Name())
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, n)
	}
	slices.Sort(out)
	return out
}

func read(t *testing.T, root string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(root, ".ai", "runtime", "queue"))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestAWriteAgainstAnotherRevisionIsMadeAgain(t *testing.T) {
	root := t.TempDir()
	folder(t, root, "a", "", "")
	folder(t, root, "b", "", "")
	put(t, root, "runtime/queue", "# jig queue 1\nitem\ttask:b\t-\t100\t3\n")
	put(t, root, "runtime/revision/7", "")
	// Jig writes between the reading and the claim, once.
	writes := 0
	other := tasks
	other.beforeClaim = func() {
		writes++
		if writes == 1 {
			put(t, root, "runtime/queue", "# jig queue 1\nitem\ttask:b\t-\t100\t3\nitem\ttask:jigs\t-\t200\t3\n")
			put(t, root, "runtime/revision/8", "")
		}
	}
	if err := other.Enqueue(root, "a", 3); err != nil {
		t.Fatal(err)
	}
	want := "# jig queue 1\nitem\ttask:b\t-\t100\t3\nitem\ttask:jigs\t-\t200\t3\nitem\ttask:a\t-\t300\t3\n"
	if got := read(t, root); got != want || writes != 2 {
		t.Errorf("after %d tries: %q, want %q", writes, got, want)
	}
	// A claim and a raise after it, on top of Jig's.
	if got := revisionNames(t, root); len(got) == 0 || got[len(got)-1] != 10 {
		t.Errorf("revisions = %v", got)
	}
	// One that never stands still is given up, and nothing of Reel's is left behind.
	next := 10
	other.beforeClaim = func() {
		next++
		put(t, root, "runtime/revision/"+strconv.Itoa(next), "")
	}
	if err := other.Enqueue(root, "a", 1); !errors.Is(err, nodes.ErrFileChanged) {
		t.Errorf("a queue that keeps changing: %v", err)
	}
	if got := read(t, root); got != want {
		t.Errorf("changed all the same: %q", got)
	}
	entries, err := os.ReadDir(filepath.Join(root, ".ai", "runtime"))
	if err != nil || len(entries) != 2 {
		t.Errorf("left behind: %v %v", entries, err)
	}
}

// Jig counts a first revision from the time, and a new task of no epic goes to the top level.
func TestEnqueue(t *testing.T) {
	root := t.TempDir()
	folder(t, root, "a", "", "")
	folder(t, root, "e", "", "")
	if err := tasks.Enqueue(root, "a", 2); err != nil {
		t.Fatal(err)
	}
	if got, want := read(t, root), "# jig queue 1 — written by `jig queue` only; do not edit by hand\nitem\ttask:a\t-\t100\t2\n"; got != want {
		t.Errorf("%q, want %q", got, want)
	}
	first := int(tasks.Now().Unix())
	if got := revisionNames(t, root); !slices.Equal(got, []int{first, first + 1}) {
		t.Errorf("revisions = %v", got)
	}
	// A task built on an open epic is written on the level of that epic.
	folder(t, root, "e", "# e\n\n## Goal\n\nDo it.\n\nSpec: .ai/specs/s/\n", "")
	put(t, root, "specs/s/roadmap.md", "Epic: epic/s\n")
	put(t, root, "runtime/queue", "item\ttask:e\tepic:s\t100\t2\n")
	if err := tasks.Enqueue(root, "e", 0); err != nil {
		t.Fatal(err)
	}
	if got, want := read(t, root), "item\ttask:e\tepic:s\t100\t0\n"; got != want {
		t.Errorf("%q, want %q", got, want)
	}
	for id, priority := range map[string]int{"nobody": 1, "A": 1, "../x": 1, "a": 6} {
		if err := tasks.Enqueue(root, id, priority); err == nil {
			t.Errorf("Enqueue(%q, %d) was accepted", id, priority)
		}
	}
}

// A task stands where Jig's queue set would put it: on the open epic of the specification its
// brief names, and on the top level otherwise.
func TestEnqueueFilesOnTheEpicAsJigDoes(t *testing.T) {
	brief := "# a\n\n## Goal\n\nDo it.\n\n"
	for name, c := range map[string]struct {
		links, roadmap string
		// level is "" where the task is refused.
		level string
	}{
		"no specification":   {level: "-"},
		"no roadmap":         {links: "Spec: .ai/specs/s/\n", level: "-"},
		"no epic":            {links: "Spec: .ai/specs/s/\n", roadmap: "# s\n", level: "-"},
		"open":               {links: "Spec: .ai/specs/s/\n", roadmap: "# s\n\nEpic: epic/s\n", level: "epic:s"},
		"a phase and CRLF":   {links: "Spec: .ai/specs/s/ — Phase 2\r\n", roadmap: "Epic: epic/s\r\n", level: "epic:s"},
		"finished":           {links: "Spec: .ai/specs/s/\n", roadmap: "Epic: epic/s — finished\n", level: "-"},
		"not a whole line":   {links: "See Spec: .ai/specs/s/\n", roadmap: "Epic: epic/s\n", level: "-"},
		"two specifications": {links: "Spec: .ai/specs/s/\nSpec: .ai/specs/t/\n", roadmap: "Epic: epic/s\n"},
		"two epics":          {links: "Spec: .ai/specs/s/\n", roadmap: "Epic: epic/s\nEpic: epic/t\n"},
	} {
		for _, queued := range []string{"", "item\ttask:a\t-\t100\t3\n"} {
			root := t.TempDir()
			folder(t, root, "a", brief+c.links, "")
			if c.roadmap != "" {
				put(t, root, "specs/s/roadmap.md", c.roadmap)
			}
			if queued != "" {
				put(t, root, "runtime/queue", "# jig queue 1\n"+queued)
			}
			before := snapshot(t, root)
			err := tasks.Enqueue(root, "a", 3)
			if c.level == "" {
				if !errors.Is(err, nodes.ErrRefused) || !mapsEqual(before, snapshot(t, root)) {
					t.Errorf("%s: %v", name, err)
				}
				continue
			}
			if got := read(t, root); err != nil || !strings.Contains(got, "item\ttask:a\t"+c.level+"\t") {
				t.Errorf("%s, queued %v: %v %q", name, queued != "", err, got)
			}
		}
	}
}

// A live hotfix of Jig is named to run alone, and a hotfix task says so when it is read: the
// engine holds the others back for both.
func TestALiveHotfixOfJig(t *testing.T) {
	root := t.TempDir()
	const hot = "branch: task/x\nroute_depth: hotfix\n"
	folder(t, root, "fix", "", hot)
	folder(t, root, "unstarted", "", "route_depth: hotfix\n")
	folder(t, root, "large", "", hot)
	put(t, root, "workspace/tasks/large/state", "class: T3\nstatus: active\n"+hot)
	folder(t, root, "other", "", "branch: task/y\n")
	got, err := tasks.Queue(root)
	if err != nil || !slices.Equal(got.Alone, []string{"fix"}) {
		t.Errorf("alone %q %v", got.Alone, err)
	}
	for id, hotfix := range map[string]bool{"fix": true, "unstarted": true, "large": false, "other": false} {
		if files, err := tasks.Read(root, id); err != nil || files.Hotfix != hotfix {
			t.Errorf("%s: hotfix %v %v", id, files.Hotfix, err)
		}
	}
}

// Whether a task waited for is closed decides for the autopilot, and Jig's own answer does not say
// it: it counts a merged task as finished.
func TestAWaitSaysWhetherItsTaskIsClosed(t *testing.T) {
	root := t.TempDir()
	folder(t, root, "a", "", "")
	folder(t, root, "closed", "", "status: consolidated\n")
	folder(t, root, "merged", "", "")
	put(t, root, "specs/s/roadmap.md", "Epic: epic/s — finished\n")
	put(t, root, "runtime/housekeeping.log", "--- run x\n2026-10-21T10:00:01Z task=merged remote=merged action=preserve\n")
	put(t, root, "runtime/queue", "# jig queue 1\nitem\ttask:a\t-\t100\t3\n"+
		"dep\ttask:a\ttask:closed\tx\ndep\ttask:a\ttask:merged\tx\ndep\ttask:a\tepic:s\tx\n")
	got, err := tasks.Queue(root)
	if err != nil || len(got.Items) != 1 {
		t.Fatalf("%+v %v", got, err)
	}
	var said []string
	for _, w := range got.Items[0].Waits {
		said = append(said, w.On+" "+w.State+" "+strconv.FormatBool(w.Closed))
	}
	if want := []string{"task:closed finished true", "task:merged finished false", "epic:s finished true"}; !slices.Equal(said, want) {
		t.Errorf("%q, want %q", said, want)
	}
}
