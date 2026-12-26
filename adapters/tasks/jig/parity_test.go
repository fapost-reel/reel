package jig

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/fapost-reel/reel/domain/jigformat"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/process"
)

// The queue is compared with the real Jig of this repository, which is the only judge of what its
// file means. Every project is a throwaway folder with a repository of its own: Jig resolves a
// worktree to its main checkout, so without one it would write the real queue.

// jigAt is one throwaway project that Jig and Reel both work on.
type jigAt struct {
	t          *testing.T
	root, home string
	now        time.Time
}

func newJigProject(t *testing.T, now time.Time) jigAt {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	p := jigAt{t: t, root: root, home: t.TempDir(), now: now}
	p.git("init", "-q", "-b", "main")
	if top := p.git("rev-parse", "--show-toplevel"); top != root {
		t.Fatalf("the project is in the repository %q and not %q: Jig would write there", top, root)
	}
	put(t, root, "config.yaml", "git.base_branch: main\n")
	if err := os.MkdirAll(tasksDir(root), 0o755); err != nil {
		t.Fatal(err)
	}
	return p
}

// env is all that Jig and git are given: nothing of the person's, and no session of an agent.
func (p jigAt) env() []string {
	return []string{"PATH=" + os.Getenv("PATH"), "HOME=" + p.home, "JIG_NOW=" + strconv.FormatInt(p.now.Unix(), 10), "NODE_COMPILE_CACHE=" + nodeCache}
}

func (p jigAt) git(args ...string) string {
	p.t.Helper()
	cmd := exec.Command("git", append([]string{"-C", p.root, "-c", "user.name=t", "-c", "user.email=t@t", "-c", "commit.gpgsign=false"}, args...)...)
	cmd.Env = p.env()
	out, err := cmd.Output()
	if err != nil {
		p.t.Fatalf("git %v: %v", args, err)
	}
	return strings.TrimSpace(string(out))
}

// jig runs the project's Jig and gives the data of its answer. A Jig that cannot run fails the
// test: skipped, the comparison would be passed by nobody noticing.
func (p jigAt) jig(args ...string) json.RawMessage {
	p.t.Helper()
	repo, err := filepath.Abs("../../..")
	if err != nil {
		p.t.Fatal(err)
	}
	// Go's cache of test results knows the files the test reads: an upgrade of Jig runs it again.
	if _, err := os.ReadFile(filepath.Join(repo, ".ai/scripts/VERSION")); err != nil {
		p.t.Fatal(err)
	}
	ctx, done := context.WithTimeout(context.Background(), time.Minute)
	defer done()
	cmd := exec.CommandContext(ctx, filepath.Join(repo, ".ai/scripts/jig"), append(args, "--json")...)
	cmd.Dir, cmd.Env = p.root, p.env()
	out, err := cmd.Output()
	if err != nil {
		said := ""
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			said = string(exit.Stderr)
		}
		p.t.Fatalf("jig %v: %v\n%s%s", args, err, out, said)
	}
	var answer struct {
		Data json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(out, &answer); err != nil || answer.Data == nil {
		p.t.Fatalf("jig %v gave no data: %v %s", args, err, out)
	}
	return answer.Data
}

// sample is a project as a queue finds it.
type sample struct {
	// tasks are the lines of the state of each task, briefs those that have a task.md of their own.
	tasks, briefs map[string]string
	queue         string
	// files are other files, by their path under .ai.
	files map[string]string
	// prepare does what files cannot, such as branches.
	prepare func(jigAt)
}

func (p jigAt) fill(s sample) {
	p.t.Helper()
	for id, state := range s.tasks {
		folder(p.t, p.root, id, s.briefs[id], state)
	}
	if s.queue != "" {
		put(p.t, p.root, "runtime/queue", s.queue)
	}
	for path, content := range s.files {
		put(p.t, p.root, path, content)
	}
	if s.prepare != nil {
		s.prepare(p)
	}
}

// said is what Jig and Reel say of the next task, in one form.
type said struct {
	Next                                                string
	Reason                                              string
	Waiting, Taken, InProgress, Blocked, Hotfix, Resume []string
	NotQueued                                           int
}

func (s *said) sort() {
	for _, list := range [][]string{s.Waiting, s.Taken, s.InProgress, s.Blocked, s.Hotfix, s.Resume} {
		slices.Sort(list)
	}
}

type jigItem struct {
	Ref, Kind string
	Level     *string
	Position  int
	Priority  *int
	DependsOn []struct{ On, Reason string } `json:"depends_on"`
}

func textOr(s *string, none string) string {
	if s == nil {
		return none
	}
	return *s
}

func number(n *int) string {
	if n == nil {
		return "-"
	}
	return strconv.Itoa(*n)
}

// jigSaid is Jig's answer of `queue next` and `queue list`: the items of each level in order, and
// the advice.
func jigSaid(p jigAt) (map[string][]string, said, []jigItem) {
	p.t.Helper()
	var list struct{ Items []jigItem }
	if err := json.Unmarshal(p.jig("queue", "list"), &list); err != nil {
		p.t.Fatal(err)
	}
	levels := map[string][]string{}
	for _, i := range list.Items {
		if i.Kind != "task" {
			continue
		}
		var deps []string
		for _, d := range i.DependsOn {
			deps = append(deps, d.On+" "+d.Reason)
		}
		slices.Sort(deps)
		level := textOr(i.Level, "-")
		levels[level] = append(levels[level], fmt.Sprintf("%s %d %s %v", i.Ref, i.Position, number(i.Priority), deps))
	}
	var next struct {
		Next *struct {
			Ref      string
			Position int
			Priority *int
		}
		Reason  *string
		Waiting []struct{ Ref, On, State, Reason string }
		Taken   []struct {
			Ref             string
			Checkout, Since *string
		}
		InProgress []struct{ Ref string } `json:"in_progress"`
		Blocked    []struct{ Ref, Kind string }
		NotQueued  int `json:"not_queued"`
		Resume     []struct{ Ref string }
		Hotfix     []string
	}
	if err := json.Unmarshal(p.jig("queue", "next"), &next); err != nil {
		p.t.Fatal(err)
	}
	out := said{Reason: textOr(next.Reason, ""), NotQueued: next.NotQueued, Hotfix: next.Hotfix}
	if n := next.Next; n != nil {
		out.Next = fmt.Sprintf("%s %d %s", n.Ref, n.Position, number(n.Priority))
	}
	for _, w := range next.Waiting {
		out.Waiting = append(out.Waiting, fmt.Sprintf("%s on %s %s %q", w.Ref, w.On, w.State, w.Reason))
	}
	for _, t := range next.Taken {
		out.Taken = append(out.Taken, fmt.Sprintf("%s %s %s", t.Ref, textOr(t.Checkout, ""), textOr(t.Since, "")))
	}
	for _, t := range next.InProgress {
		out.InProgress = append(out.InProgress, t.Ref)
	}
	for _, b := range next.Blocked {
		out.Blocked = append(out.Blocked, b.Ref+" "+b.Kind)
	}
	queued := map[string]bool{}
	for _, i := range list.Items {
		queued[i.Ref] = true
	}
	for _, r := range next.Resume {
		// Jig lists an answered run that was never started here and advises it too.
		if queued[r.Ref] && (next.Next == nil || next.Next.Ref != r.Ref) {
			out.Resume = append(out.Resume, r.Ref)
		}
	}
	out.sort()
	return levels, out, list.Items
}

// reelSaid is the same of Reel's adapter.
func reelSaid(t *testing.T, q nodes.Queue) (map[string][]string, said) {
	t.Helper()
	items := slices.Clone(q.Items)
	slices.SortStableFunc(items, func(a, b nodes.Queued) int {
		x, _ := strconv.Atoi(a.Position)
		y, _ := strconv.Atoi(b.Position)
		if x != y {
			return x - y
		}
		return strings.Compare(a.ID, b.ID)
	})
	levels := map[string][]string{}
	out := said{NotQueued: q.NotQueued}
	for _, i := range items {
		var deps []string
		for _, d := range i.Waits {
			if d.Ref == "task:"+i.ID {
				deps = append(deps, d.On+" "+d.Reason)
			}
		}
		slices.Sort(deps)
		levels[i.Level] = append(levels[i.Level], fmt.Sprintf("task:%s %s %s %v", i.ID, i.Position, i.Priority, deps))
		if i.Hold == nodes.HoldAnswered {
			out.Resume = append(out.Resume, "task:"+i.ID)
		}
	}
	a := q.Next()
	out.Reason = a.Reason
	if n := a.Next; n != nil {
		out.Next = fmt.Sprintf("task:%s %s %s", n.ID, n.Position, n.Priority)
	}
	for _, w := range a.Waiting {
		state := w.State
		if state == nodes.DepNotStarted {
			state = nodes.DepUnknown
		}
		out.Waiting = append(out.Waiting, fmt.Sprintf("%s on %s %s %q", w.Ref, w.On, state, w.Reason))
	}
	for _, i := range a.Taken {
		if i.Taken == nil {
			t.Errorf("%s is taken by nobody", i.ID)
			continue
		}
		out.Taken = append(out.Taken, fmt.Sprintf("task:%s %s %s", i.ID, i.Taken.Checkout, i.Taken.Since))
	}
	for _, i := range a.InProgress {
		out.InProgress = append(out.InProgress, "task:"+i.ID)
	}
	for _, b := range a.Blocked {
		out.Blocked = append(out.Blocked, "task:"+b.ID+" "+string(b.Kind))
	}
	for _, id := range q.Alone {
		out.Hotfix = append(out.Hotfix, id)
	}
	out.sort()
	return levels, out
}

// item is a line of the queue.
func item(ref, level string, position int, priority string) string {
	return fmt.Sprintf("item\t%s\t%s\t%d\t%s\n", ref, level, position, priority)
}

func dep(ref, on string) string { return "dep\t" + ref + "\t" + on + "\tneeds " + on + "\n" }

// queueOf queues tasks on the top level in the order given, each with its wait, "" for none.
func queueOf(pairs ...string) string {
	q := "# jig queue 1\n"
	for i := 0; i < len(pairs); i += 2 {
		q += item("task:"+pairs[i], "-", 100*(i/2+1), "3")
		if on := pairs[i+1]; on != "" {
			q += dep("task:"+pairs[i], on)
		}
	}
	return q
}

const (
	stoppedRun = "autopilot: stopped\n"
	begun      = "branch: task/x\nbase_commit: 1111111111111111111111111111111111111111\n"
	answered   = "autopilot: stopped\nautopilot_answered: 2026-11-14T08:00:00Z\n"
	inHotfix   = "branch: task/x\nroute_depth: hotfix\n"
	stubBrief  = "# x\n\n## Goal\n\n<!-- what should be true -->\n\n## Notes\n\nnot the goal\n"
)

func journal(events ...string) string {
	var out string
	for _, e := range events {
		out += "2026-11-16T10:00:00Z\t" + e + "\n"
	}
	return out
}

func samples(now time.Time) map[string]sample {
	record := "checkout: /x/shop\nsince: 2026-10-30T15:09:12Z\ncommand: task set a class T1\n"
	lapsed := func(task string, ago time.Duration) func(jigAt) {
		return func(p jigAt) {
			path := filepath.Join(p.root, ".ai", "runtime", "taken", task, "s1")
			at := now.Add(-ago)
			if err := os.Chtimes(path, at, at); err != nil {
				p.t.Fatal(err)
			}
		}
	}
	one := func(state string) sample {
		return sample{tasks: map[string]string{"a": state}, queue: queueOf("a", "")}
	}
	with := func(s sample, files map[string]string) sample {
		s.files = files
		return s
	}
	ids := func(state string, names ...string) map[string]string {
		out := map[string]string{}
		for _, n := range names {
			out[n] = state
		}
		return out
	}
	// Every state a wait can be in: each task "w-x" waits for "x".
	states := sample{
		tasks: map[string]string{
			"done": "status: consolidated\n", "dropped": "status: abandoned\n", "old": "status: archived\n",
			"merged": begun, "open": begun, "shut": begun, "older": begun, "stopped": stoppedRun + begun,
			"answered": answered + begun, "at-ready": "status: ready\n" + stoppedRun, "fresh": "", "half": "branch: task/h\n",
			"base": "base_commit: 2222222222222222222222222222222222222222\n", "both": begun, "stale-stop": "status: consolidated\n" + stoppedRun,
			"ready-answered": "status: ready\n" + answered + begun, "held-answered": answered + begun,
		},
		files: map[string]string{"runtime/housekeeping.log": "--- run 2026-10-20T10:00:00Z forge=none\n" +
			"2026-10-20T10:00:01Z task=older status=active remote=merged via=ancestry action=preserve\n" +
			"--- run 2026-10-21T10:00:00Z forge=none\n" +
			"2026-10-21T10:00:01Z task=merged status=active remote=merged via=ancestry action=preserve\n" +
			"2026-10-21T10:00:01Z task=open status=active remote=open action=preserve\n" +
			"2026-10-21T10:00:01Z task=shut status=active remote=closed action=preserve\n" +
			"2026-10-21T10:00:01Z task=older status=active remote=unknown action=preserve\n",
			"runtime/taken/held-answered/s1": record},
		queue: "# jig queue 1\n",
	}
	var waits []string
	for _, id := range []string{"done", "dropped", "old", "nobody", "merged", "open", "shut", "older", "stopped", "answered", "at-ready", "fresh", "half", "base", "both", "stale-stop", "ready-answered", "held-answered"} {
		waits = append(waits, id)
	}
	for n, on := range waits {
		states.tasks["w-"+on] = ""
		states.queue += item("task:w-"+on, "-", 100*(n+1), "3") + dep("task:w-"+on, "task:"+on)
	}
	states.queue += dep("task:w-both", "task:dropped") + dep("task:w-both", "task:fresh") +
		// The same pair again: the first line says why.
		"dep\ttask:w-both\ttask:fresh\tsaid again\n"

	epics := sample{
		tasks: ids("", "t-open", "t-finished", "t-two", "t-merged", "t-apart", "t-missing", "t-none", "t-conflict"),
		files: map[string]string{
			"specs/open/roadmap.md":     "# open\n\nEpic: epic/open\n",
			"specs/finished/roadmap.md": "Epic: epic/finished — finished\n",
			"specs/conflict/roadmap.md": "Epic: epic/a\nEpic: epic/b\n",
			"specs/none/roadmap.md":     "# no epic here\n",
		},
		prepare: func(p jigAt) {
			p.git("commit", "-q", "--allow-empty", "-m", "first")
			p.git("branch", "epic/merged")
			p.git("branch", "epic/none")
			p.git("commit", "-q", "--allow-empty", "-m", "second")
			p.git("update-ref", "refs/heads/epic/apart", p.git("commit-tree", "-p", "HEAD", "-m", "apart", "HEAD^{tree}"))
			// The team's settings are read from what was fetched of the default branch.
			p.git("add", "-f", ".ai/config.yaml")
			p.git("commit", "-q", "-m", "settings")
			p.git("update-ref", "refs/remotes/origin/main", "HEAD")
		},
		queue: queueOf("t-open", "epic:open", "t-finished", "epic:finished", "t-merged", "epic:merged", "t-apart", "epic:apart",
			"t-missing", "epic:missing", "t-none", "epic:none", "t-conflict", "epic:conflict", "t-two", "nonsense"),
	}

	held := sample{
		tasks: map[string]string{
			"paused": "paused: true\n", "asked": "", "taken": "", "ended": "", "lapsed": "", "no-keys": "", "stub": "",
			"no-heading": "", "stub-started": begun, "release-notes-1-0-0": "", "noted": "notes_through: abc\n",
			"not-merged": "autopilot: done\n" + begun, "landed": "autopilot: done\n" + begun, "with-pr": "autopilot: done\n" + begun,
			"run-again": "autopilot: done\n" + begun, "on-branch": "branch: task/b\n", "has-base": "base_commit: 1\n",
			"started": begun, "resumed": answered + begun, "resumed-held": answered + begun, "ready-stop": "status: ready\n" + stoppedRun + begun,
			"ready-not-merged": "status: ready\nautopilot: done\n", "ready": "status: ready\n", "closed": "status: consolidated\n",
			"dropped": "status: abandoned\n", "epic-task": "", "free": "", "stopped": stoppedRun, "two-records": "",
		},
		briefs: map[string]string{"stub": stubBrief, "stub-started": stubBrief, "no-heading": "# only a title\n"},
		files: map[string]string{
			"runtime/taken/taken/s1":                     record,
			"runtime/taken/ended/s1":                     record + "ended: 2026-10-30T16:00:00Z\n",
			"runtime/taken/lapsed/s1":                    record,
			"runtime/taken/two-records/s1":               record,
			"runtime/taken/two-records/s2":               "checkout: /x/newer\n",
			"runtime/taken/no-keys/s2":                   "other: 1\n",
			"runtime/taken/resumed-held/s1":              record,
			"workspace/tasks/not-merged/autopilot":       journal("start\tunattended", "end\tnot merged: CI red"),
			"workspace/tasks/ready-not-merged/autopilot": journal("start\tgo", "end\tnot merged: conflict"),
			"workspace/tasks/landed/autopilot":           journal("start\tunattended", "end\tnot merged: CI red"),
			"workspace/tasks/with-pr/autopilot":          journal("start\tunattended", "end\tpushed for review"),
			"workspace/tasks/run-again/autopilot":        journal("end\tnot merged: CI red", "resume\tagain"),
			"runtime/housekeeping.log":                   "--- run x\n2026-10-21T10:00:01Z task=landed remote=merged action=preserve\n",
		},
		prepare: func(p jigAt) {
			lapsed("lapsed", 13*time.Hour)(p)
			// The older of two live records, so that the newer one is named.
			at := now.Add(-time.Hour)
			if err := os.Chtimes(filepath.Join(p.root, ".ai", "runtime", "taken", "two-records", "s1"), at, at); err != nil {
				p.t.Fatal(err)
			}
		},
		queue: "# jig queue 1\nrequest\ttask:asked\tpause\t2026-12-23T00:00:00Z\tlater\n",
	}
	n := 0
	for _, id := range []string{"paused", "asked", "taken", "no-keys", "stub", "stub-started", "release-notes-1-0-0", "noted",
		"not-merged", "with-pr", "run-again", "started", "resumed", "resumed-held", "ready-stop", "ready-not-merged", "ready",
		"closed", "dropped", "stopped", "nobody", "on-branch", "has-base", "no-heading", "landed", "ended", "lapsed", "two-records", "free"} {
		n += 100
		priority := "3"
		if id == "free" || id == "lapsed" || id == "ended" {
			priority = "4"
		}
		held.queue += item("task:"+id, "-", n, priority)
	}

	// Waits behind a stop, and beside something that resolves itself.
	behind := sample{
		tasks: map[string]string{
			"stopped": stoppedRun + begun, "stub": "", "noted": "notes_through: abc\n", "answered": answered + begun,
			"behind": "", "behind-stub": "", "behind-release": "", "both": "", "after-answer": "", "stub-elsewhere": "", "behind-unqueued": "",
		},
		briefs: map[string]string{"stub": stubBrief, "stub-elsewhere": stubBrief},
		queue: queueOf("stopped", "", "stub", "", "noted", "", "behind", "task:stopped", "behind-stub", "task:stub",
			"behind-release", "task:noted", "both", "task:stopped", "after-answer", "task:answered", "behind-unqueued", "task:stub-elsewhere") +
			dep("task:both", "task:behind"),
	}
	only := behind
	only.queue = queueOf("stopped", "", "behind", "task:stopped")

	return map[string]sample{
		"no queue":   {tasks: ids("", "a", "b")},
		"empty file": {queue: "# jig queue 1\n"},
		"priorities": {
			tasks: map[string]string{"none": "", "five": "", "one": "", "one-later": "", "zero-started": begun,
				"unqueued": "", "unqueued-paused": "paused: true\n", "unqueued-closed": "status: consolidated\n"},
			queue: item("task:none", "-", 100, "-") + item("task:five", "-", 200, "5") + item("task:one-later", "-", 300, "1") +
				item("task:one", "-", 300, "1") + item("task:zero-started", "-", 400, "0") +
				// Lines a hand left: the first of an item counts, a short and an unknown one none.
				item("task:five", "-", 900, "5") + "item\ttask:short\t-\t50\n# a note\nlater\tx\n",
		},
		"equal positions": {tasks: ids("", "b", "a"), queue: item("task:b", "-", 100, "2") + item("task:a", "-", 100, "2")},
		"an epic in the queue": {
			tasks: ids("", "top", "on", "on-too", "after"),
			files: map[string]string{"specs/s/roadmap.md": "Epic: epic/s\n"},
			queue: item("epic:s", "-", 50, "-") + item("task:top", "-", 100, "2") + item("task:after", "-", 200, "2") +
				item("task:on", "epic:s", 200, "2") + item("task:on-too", "epic:s", 100, "2"),
		},
		"an epic not queued": {
			tasks: ids("", "top", "on"),
			files: map[string]string{"specs/s/roadmap.md": "Epic: epic/s\n"},
			queue: item("task:top", "-", 900, "2") + item("task:on", "epic:s", 100, "2"),
		},
		"an epic that waits": {
			tasks: ids("", "first", "on", "on-too"),
			files: map[string]string{"specs/s/roadmap.md": "Epic: epic/s\n"},
			queue: item("epic:s", "-", 50, "-") + dep("epic:s", "task:first") + item("task:on", "epic:s", 100, "2") +
				item("task:on-too", "epic:s", 200, "1"),
		},
		"dependency states":       states,
		"epic dependencies":       epics,
		"what holds":              held,
		"behind a stop":           behind,
		"only a stop":             only,
		"a stop answered":         {tasks: map[string]string{"a": answered + begun, "b": ""}, queue: queueOf("a", "", "b", "task:a")},
		"answered, never started": one(answered),
		"in progress":             one(begun),
		"paused":                  one("paused: true\n"),
		"taken":                   with(one(""), map[string]string{"runtime/taken/a/s1": record}),
		"a stub":                  {tasks: ids("", "a"), briefs: map[string]string{"a": stubBrief}, queue: queueOf("a", "")},
		"a release":               one("notes_through: abc\n"),
		"not merged":              with(one("autopilot: done\n"+begun), map[string]string{"workspace/tasks/a/autopilot": journal("end\tnot merged")}),
		"a live hotfix": {
			tasks: map[string]string{"fix": inHotfix, "ready": "status: ready\nclass: T2\n" + inHotfix, "no-class": "class: x\n" + inHotfix, "a": ""},
			queue: queueOf("a", "", "fix", ""),
		},
		"no live hotfix": {
			tasks: map[string]string{"unstarted": "route_depth: hotfix\n", "large": "class: T3\n" + inHotfix, "critical": "class: T4\n" + inHotfix,
				"stopped": stoppedRun + inHotfix, "paused": "paused: true\n" + inHotfix, "decided": "knowledge_consolidated: true\n" + inHotfix,
				"closed": "status: consolidated\n" + inHotfix, "lean": "branch: task/x\nroute_depth: lean\n"},
			queue: queueOf("unstarted", "", "paused", ""),
		},
	}
}

func TestTheQueueReadsAsJigReadsIt(t *testing.T) {
	// A record of a session is as old as its file, by the real clock.
	now := time.Now()
	reel := Tasks{Now: time.Now}
	for name, s := range samples(now) {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			p := newJigProject(t, now)
			p.fill(s)
			wantLevels, want, listed := jigSaid(p)
			q, err := reel.Queue(p.root)
			if err != nil {
				t.Fatal(err)
			}
			levels, got := reelSaid(t, q)
			if g, w := fmt.Sprintf("%q", levels), fmt.Sprintf("%q", wantLevels); g != w {
				t.Errorf("the items:\n reel %s\n jig  %s", g, w)
			}
			if g, w := fmt.Sprintf("%+v", got), fmt.Sprintf("%+v", want); g != w {
				t.Errorf("next:\n reel %s\n jig  %s", g, w)
			}
			// The place of a task counts every item of its level, epics too.
			count, position := map[string]int{}, map[string]int{}
			for _, i := range listed {
				count[textOr(i.Level, "-")]++
				position[i.Ref] = i.Position
			}
			for _, i := range q.Items {
				rank := 1
				for _, o := range listed {
					if textOr(o.Level, "-") == i.Level && o.Position < position["task:"+i.ID] {
						rank++
					}
				}
				if i.Rank != rank || i.Count != count[i.Level] {
					t.Errorf("%s is %d of %d, want %d of %d", i.ID, i.Rank, i.Count, rank, count[i.Level])
				}
			}
		})
	}
}

// both is one change, as Reel makes it and as the command line says it.
type both struct {
	reel func(Tasks, string) error
	// first is a command of Jig that comes before jig, for a change Reel makes in one write.
	first, jig []string
}

// ask has Jig make the change.
func (c both) ask(p jigAt) {
	if c.first != nil {
		p.jig(append([]string{"queue"}, c.first...)...)
	}
	p.jig(append([]string{"queue"}, c.jig...)...)
}

// moveTo is a move into another priority: Jig's set and its move.
func moveTo(ref, place, anchor string, priority int) both {
	out := move(ref, place, anchor)
	c := nodes.QueueChange{Op: "move", Ref: ref, Place: place, Anchor: anchor, Priority: &priority}
	out.reel = func(a Tasks, root string) error { return a.ChangeQueue(root, c) }
	out.first = setPriority(strings.TrimPrefix(ref, "task:"), priority).jig
	return out
}

func change(c nodes.QueueChange, args ...string) both {
	return both{reel: func(a Tasks, root string) error { return a.ChangeQueue(root, c) }, jig: args}
}

func setPriority(id string, priority int) both {
	word := "none"
	if priority != nodes.NoPriority {
		word = strconv.Itoa(priority)
	}
	return both{reel: func(a Tasks, root string) error { return a.Enqueue(root, id, priority) }, jig: []string{"set", id, "--priority", word}}
}

func move(ref, place, anchor string) both {
	args := []string{"move", ref, "--" + place}
	if anchor != "" {
		args = append(args, anchor)
	}
	return change(nodes.QueueChange{Op: "move", Ref: ref, Place: place, Anchor: anchor}, args...)
}

func depend(ref, on, reason string) both {
	return change(nodes.QueueChange{Op: "depend", Ref: ref, On: on, Reason: reason}, "depend", ref, "--on", on, "--reason", reason)
}

func undepend(ref, on string) both {
	return change(nodes.QueueChange{Op: "undepend", Ref: ref, On: on}, "undepend", ref, "--on", on)
}

func remove(ref string) both {
	return change(nodes.QueueChange{Op: "remove", Ref: ref}, "remove", ref)
}

func request(ref, reason string) both {
	return change(nodes.QueueChange{Op: "request", Ref: ref, Reason: reason}, "request", ref, "pause", "--reason", reason)
}

func cancel(ref string) both {
	return change(nodes.QueueChange{Op: "cancel", Ref: ref}, "cancel", ref, "pause")
}

var prune = both{reel: func(a Tasks, root string) error { _, err := a.Prune(root, false, nil, nil); return err }, jig: []string{"prune"}}

// requests are the request lines of a queue file as Jig reads them: the first one of a pair.
func requests(t *testing.T, root string) string {
	t.Helper()
	var out []string
	seen := map[string]bool{}
	for line := range strings.SplitSeq(read(t, root), "\n") {
		line = strings.TrimSuffix(line, "\r")
		if c := strings.Split(line, "\t"); c[0] == "request" && len(c) >= 4 && !seen[c[1]+" "+c[2]] {
			seen[c[1]+" "+c[2]] = true
			out = append(out, line)
		}
	}
	slices.Sort(out)
	return strings.Join(out, "\n")
}

func TestWhatReelWritesJigReads(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	reel := Tasks{Now: func() time.Time { return now }}
	base := sample{
		tasks: map[string]string{"a": "", "b": "", "c": "", "d": "", "e": "", "p": "paused: true\n", "done": "status: consolidated\n",
			"gone-wait": "status: abandoned\n", "epic-queued": "", "epic-top": ""},
		briefs: map[string]string{
			"epic-queued": "# x\n\n## Goal\n\nDo it.\n\nSpec: .ai/specs/s/\n",
			"epic-top":    "# x\n\n## Goal\n\nDo it.\n\nSpec: .ai/specs/s/ — Phase 1\n",
		},
		files: map[string]string{"specs/s/roadmap.md": "Epic: epic/s\n",
			"runtime/housekeeping.log": "--- run x\n2026-10-21T10:00:01Z task=e remote=merged action=preserve\n"},
		queue: "# jig queue 1\n" + item("epic:s", "-", 100, "2") + item("task:a", "-", 200, "1") + item("task:b", "-", 300, "3") +
			item("task:c", "-", 301, "3") + item("task:done", "-", 400, "-") + item("task:epic-queued", "epic:s", 100, "2") +
			item("task:epic-top", "-", 500, "4") + item("task:gone-wait", "-", 600, "-") +
			dep("task:b", "task:a") + dep("task:b", "task:done") + dep("task:c", "task:done") + dep("task:c", "task:b") + dep("task:c", "task:e") +
			dep("task:done", "task:a") + "request\ttask:a\tpause\t2026-01-01T00:00:00Z\tlater\n" +
			"request\ttask:done\tpause\t2026-01-01T00:00:00Z\t\n",
	}
	// What a hand left: lines of an item and a pair twice, short and unknown ones, a note.
	odd := base
	odd.queue = base.queue + item("task:a", "-", 900, "5") + dep("task:b", "task:a") + "item\ttask:short\t-\t50\ndep\tx\n# a note\nlater\tx\ty\n\n" +
		item("task:b", "-", 950, "0") + "request\ttask:a\tpause\t2026-02-02T00:00:00Z\tagain\n"
	// No header and no last line ending.
	bare := base
	bare.queue = strings.TrimSuffix(strings.TrimPrefix(base.queue, "# jig queue 1\n"), "\n")

	changes := map[string]both{
		"set a new task":          setPriority("d", 2),
		"set it to none":          setPriority("a", nodes.NoPriority),
		"set a new task to none":  setPriority("d", nodes.NoPriority),
		"set on the epic":         setPriority("epic-top", 0),
		"move to the top":         move("c", "top", ""),
		"move to the bottom":      move("task:a", "bottom", ""),
		"move before, no room":    move("a", "before", "c"),
		"move after":              move("a", "after", "task:b"),
		"move a new item":         move("d", "before", "c"),
		"move a new item on top":  move("d", "top", ""),
		"move an epic":            move("epic:s", "bottom", ""),
		"move to the epic":        move("epic-top", "before", "epic-queued"),
		"move to a priority":      moveTo("c", "before", "a", 1),
		"move to an empty one":    moveTo("task:b", "bottom", "", 0),
		"move to no priority":     moveTo("a", "top", "", nodes.NoPriority),
		"move to the same one":    moveTo("c", "top", "", 3),
		"move a new item to one":  moveTo("d", "bottom", "", 5),
		"move to one on the epic": moveTo("epic-queued", "top", "", 4),
		"depend":                  depend("d", "a", "it needs a"),
		"depend again":            depend("b", "a", "another reason"),
		"depend on several lines": depend("d", "a", "one\ttwo\r\nthree"),
		"depend moves the level":  depend("epic-top", "a", "why"),
		"depend on an epic":       depend("d", "epic:s", "why"),
		"undepend":                undepend("b", "a"),
		"undepend a gone task":    undepend("c", "done"),
		"remove with waits":       remove("b"),
		"remove one asked of":     remove("a"),
		"request":                 request("b", "for a while"),
		"cancel":                  cancel("a"),
		"prune":                   prune,
	}
	for name, s := range map[string]sample{"": base, " by hand": odd, " bare": bare} {
		for what, c := range changes {
			t.Run(what+name, func(t *testing.T) {
				t.Parallel()
				ours, theirs := newJigProject(t, now), newJigProject(t, now)
				ours.fill(s)
				theirs.fill(s)
				if err := c.reel(reel, ours.root); err != nil {
					t.Fatal(err)
				}
				c.ask(theirs)
				// Jig reads both files.
				if got, want := string(ours.jig("queue", "list")), string(theirs.jig("queue", "list")); got != want {
					t.Errorf("the items:\n reel %s\n jig  %s", got, want)
				}
				if got, want := requests(t, ours.root), requests(t, theirs.root); got != want {
					t.Errorf("the requests:\n reel %q\n jig  %q", got, want)
				}
			})
		}
	}
	// A file with CRLF endings keeps them, and Jig reads it as the same file with LF.
	for what, c := range changes {
		t.Run(what+" CRLF", func(t *testing.T) {
			t.Parallel()
			ours, theirs := newJigProject(t, now), newJigProject(t, now)
			ours.fill(base)
			theirs.fill(base)
			put(t, ours.root, "runtime/queue", strings.ReplaceAll(base.queue, "\n", "\r\n"))
			if err := c.reel(reel, ours.root); err != nil {
				t.Fatal(err)
			}
			c.ask(theirs)
			got := read(t, ours.root)
			if strings.Count(got, "\r\n") != strings.Count(got, "\n") {
				t.Errorf("a line lost its ending: %q", got)
			}
			put(t, ours.root, "runtime/queue", strings.ReplaceAll(got, "\r\n", "\n"))
			if got, want := string(ours.jig("queue", "list")), string(theirs.jig("queue", "list")); got != want {
				t.Errorf("the items:\n reel %s\n jig  %s", got, want)
			}
			if got, want := requests(t, ours.root), requests(t, theirs.root); got != want {
				t.Errorf("the requests:\n reel %q\n jig  %q", got, want)
			}
		})
	}
}

// A priority out of range, or on anything but a move, is refused and nothing is written.
func TestAPriorityThatIsNoneIsNotWritten(t *testing.T) {
	for _, priority := range []int{-2, 6, 100} {
		for _, c := range []nodes.QueueChange{{Op: "move", Ref: "a", Place: "bottom"}, {Op: "request", Ref: "b"}} {
			root := queued(t)
			before := snapshot(t, root)
			c.Priority = &priority
			if err := tasks.ChangeQueue(root, c); !errors.Is(err, nodes.ErrRefused) || !mapsEqual(before, snapshot(t, root)) {
				t.Errorf("%s at %d: %v", c.Op, priority, err)
			}
		}
	}
	root, one := queued(t), 1
	before := snapshot(t, root)
	if err := tasks.ChangeQueue(root, nodes.QueueChange{Op: "depend", Ref: "b", On: "new", Reason: "r", Priority: &one}); !errors.Is(err, nodes.ErrRefused) || !mapsEqual(before, snapshot(t, root)) {
		t.Errorf("a priority on a wait: %v", err)
	}
}

// The default branch an epic is compared with is the team's, as the fetched commit has it: the
// working folder, which an agent writes, says nothing
// (adr-20261223-the-teams-settings-stand-in-jigs-file-and-a-persons-own-in-reel).
func TestTheBaseBranchOfAnEpicIsTheTeams(t *testing.T) {
	p := newJigProject(t, time.Unix(1_800_000_000, 0))
	p.fill(sample{tasks: map[string]string{"a": ""}, queue: queueOf("a", "epic:gone")})
	commit := func(base string) string {
		put(t, p.root, "config.yaml", "git.base_branch: "+base+"\n")
		p.git("add", "-f", ".ai/config.yaml")
		p.git("commit", "-q", "--allow-empty", "-m", base)
		return p.git("rev-parse", "HEAD")
	}
	onMain := commit("main")
	// The epic's work is in develop and not in main.
	work := p.git("commit-tree", "-p", onMain, "-m", "work", "HEAD^{tree}")
	p.git("update-ref", "refs/heads/epic/gone", work)
	p.git("update-ref", "refs/heads/develop", work)
	says := func(want, when string) {
		t.Helper()
		q, err := tasks.Queue(p.root)
		if err != nil || len(q.Items) != 1 || len(q.Items[0].Waits) != 1 || q.Items[0].Waits[0].State != want {
			t.Errorf("%s: %+v %v, want %s", when, q.Items, err, want)
		}
	}
	says(nodes.DepBroken, "nothing fetched")
	put(t, p.root, "config.yaml", "git.base_branch: develop\n")
	says(nodes.DepBroken, "nothing fetched and develop in the folder")
	onDevelop := commit("develop")
	says(nodes.DepBroken, "develop committed and not fetched")
	p.git("update-ref", "refs/remotes/origin/main", onMain)
	says(nodes.DepBroken, "origin's main says main")
	p.git("update-ref", "refs/remotes/origin/main", onDevelop)
	put(t, p.root, "config.yaml", "git.base_branch: main\n")
	says(nodes.DepFinished, "develop fetched")
	// The branch origin names as its default comes first.
	p.git("update-ref", "refs/remotes/origin/main", onMain)
	p.git("update-ref", "refs/remotes/origin/trunk", onDevelop)
	p.git("symbolic-ref", "refs/remotes/origin/HEAD", "refs/remotes/origin/trunk")
	says(nodes.DepFinished, "origin's HEAD says develop")
	// A roadmap that cannot be read is not one that says nothing.
	put(t, p.root, "specs/gone/roadmap.md", "Epic: epic/gone\n")
	loop(t, roadmapPath(p.root, "gone"))
	says(nodes.DepUnknown, "a roadmap that cannot be read")
}

// What `jig spec list` counts and `jig spec plan` decides of a roadmap, against Reel's reading of
// the same files: a dash item, CRLF, items outside the phases, a capital X, a purged task.
func TestSpecCountsAndWavesAsJig(t *testing.T) {
	t.Parallel()
	p := newJigProject(t, time.Now())
	const roadmap = "- [ ] `.x` — before the first phase\n- [ ] `-d` - dash id\n" +
		"## Phase 1 — Первая\r\n\r\n" +
		"- [X] `closed` — Capital\n- [ ] `closed-too` — Closed, unchecked\r\n- [ ] `seen` — Seen by housekeeping\n" +
		"- [ ] `purged` — Purged\n- [ ] `reused` — Id in use again\n- [ ] `going` — Going\n- [ ] `waiting-one` — Not started\n" +
		"- [ ] `gone` — No folder\n- [ ] Кириллица — цель (after: Capital — why)\n- [ ] Кириллица — цель (after: Capital — why)\n" +
		"- [ ] see [x] inside\n- [ ] <placeholder>\n- [ ] fog: туман\tс табом\n- [ ] `t-2` —\n  goal on the next line\n" +
		"## Notes\n- [ ] noted\n## Phase 2 -- Empty\n##\r\n- [ ] after a bare heading\n" +
		"## Waves\n1. Capital; Closed, unchecked; Seen by housekeeping; purged\n2. going; waiting-one; gone\n3. reused; ghost; t-2; going\n4. noted; `gone`\n"
	p.fill(sample{
		tasks: map[string]string{
			"closed-too":  "status: consolidated\n",
			"seen":        "status: ready\nbranch: task/seen\nbase_commit: abc\n",
			"reused":      "status: active\n",
			"going":       "status: active\nbranch: task/going\nbase_commit: abc\n",
			"waiting-one": "status: active\n",
		},
		files: map[string]string{
			"specs/demo/spec.md":    "# Demo\n\nSummary: One.\nTwo.\n",
			"specs/demo/roadmap.md": roadmap,
			"runtime/housekeeping.log": "--- run 2026-11-18T14:00:00Z forge=github\n" +
				"t task=purged status=consolidated remote=merged via=forge action=purge dest=x\n" +
				"t task=reused status=consolidated remote=merged via=forge action=purge dest=x\n" +
				"--- run 2026-11-19T09:00:00Z forge=github\n" +
				"t task=seen status=ready remote=merged via=ancestry action=preserve\n",
		},
	})
	standing, err := tasks.Standing(p.root)
	if err != nil {
		t.Fatal(err)
	}
	merged := map[string]bool{}
	for id, s := range standing {
		merged[id] = s.Merged
	}
	theirs := jigSpecs(p)
	ours := jigformat.ParseRoadmap([]byte(roadmap))
	if got, want := counted(ours, merged), theirs.Specs[0].rows(); !slices.Equal(got, want) {
		t.Errorf("counts:\n%s\nJig:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	spec, err := os.ReadFile(filepath.Join(p.root, ".ai/specs/demo/spec.md"))
	if err != nil || jigformat.SpecSummary(spec) != theirs.Specs[0].Summary {
		t.Errorf("summary %q, Jig %q", jigformat.SpecSummary(spec), theirs.Specs[0].Summary)
	}

	plan := ours.Plan()
	waves, next := plan.Decide(func(i jigformat.Planned) (string, bool) {
		s, state := standing[i.Task], ""
		switch {
		case i.Kind == "fog":
			state = "fog"
		case i.Task == "":
			state = "not-filed"
		case !s.There:
			state = "no-workspace"
		case s.Status == "active" && !s.Started:
			state = "not-started"
		default:
			state = s.Status
		}
		return state, i.Task != "" && s.Merged
	})
	// Jig's plan asks for a phase at a time and says the wave, the item and what it may do.
	repo, err := filepath.Abs("../../..")
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(filepath.Join(repo, ".ai/scripts/jig"), "spec", "plan", "demo", "--phase", "1", "--format", "tsv")
	cmd.Dir, cmd.Env = p.root, p.env()
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("%v %s", err, out)
	}
	var theirPlan, ourPlan, theirProblems, ourProblems []string
	for _, x := range plan.Problems {
		ourProblems = append(ourProblems, fmt.Sprintf("%d %s %s", x.Wave, x.Why, x.Entry))
	}
	for row := range strings.Lines(string(out)) {
		f := strings.Split(strings.TrimRight(row, "\n"), "\t")
		switch f[0] {
		case "wave":
			theirPlan = append(theirPlan, "wave "+f[1]+" "+f[2])
		case "problem":
			theirProblems = append(theirProblems, f[1]+" "+f[2]+" "+f[3])
		case "item":
			theirPlan = append(theirPlan, "item "+f[1]+" "+f[7]+" "+f[8])
		}
	}
	for _, w := range plan.Waves {
		// Jig lists the waves that hold items of the phase, each with its items.
		var items []string
		for n, i := range plan.Items {
			if i.Phase == 1 && i.Wave == w {
				items = append(items, fmt.Sprintf("item %d %s %s", w, next[n], i.Title))
			}
		}
		if len(items) > 0 {
			ourPlan = append(append(ourPlan, fmt.Sprintf("wave %d %s", w, waves[w])), items...)
		}
	}
	for n, i := range plan.Items {
		if i.Phase == 1 && i.Wave < 0 {
			ourPlan = append(ourPlan, fmt.Sprintf("item - %s %s", next[n], i.Title))
		}
	}
	if !slices.Equal(ourProblems, theirProblems) {
		t.Errorf("problems %q, Jig %q", ourProblems, theirProblems)
	}
	if !slices.Equal(ourPlan, theirPlan) {
		t.Errorf("plan:\n%s\nJig:\n%s", strings.Join(ourPlan, "\n"), strings.Join(theirPlan, "\n"))
	}
}

type jigSpec struct {
	ID, Summary string
	Phases      []struct {
		Phase                   *int
		Title                   *string
		Done, Total, Filed, Fog int
		Items                   []struct {
			ID      string
			Task    *string
			Checked bool
			Done    bool
		}
	}
}

// jigSpecs is what `jig spec list` says of the specifications.
func jigSpecs(p jigAt) (list struct{ Specs []jigSpec }) {
	p.t.Helper()
	if err := json.Unmarshal(p.jig("spec", "list"), &list); err != nil {
		p.t.Fatal(err)
	}
	return list
}

func row(phase int, title string, done, total, filed, fog int) string {
	return fmt.Sprintf("%d %q %d/%d filed %d fog %d:", phase, title, done, total, filed, fog)
}

func (s jigSpec) rows() (out []string) {
	for _, p := range s.Phases {
		phase := -1
		if p.Phase != nil {
			phase = *p.Phase
		}
		line := row(phase, textOr(p.Title, ""), p.Done, p.Total, p.Filed, p.Fog)
		for _, i := range p.Items {
			line += fmt.Sprintf(" %s,%s,%t,%t", i.ID, textOr(i.Task, ""), i.Checked, i.Done)
		}
		out = append(out, line)
	}
	return out
}

// counted is Reel's count of a roadmap in the same words.
func counted(r *jigformat.Roadmap, merged map[string]bool) (out []string) {
	for _, s := range r.Count(merged) {
		line := row(s.Phase, s.Title, s.Done, s.Total, s.Filed, s.Fog)
		for _, i := range s.Items {
			line += fmt.Sprintf(" %s,%s,%t,%t", i.Handle, i.Task, i.Checked, i.Done)
		}
		out = append(out, line)
	}
	return out
}

// The real roadmaps of the corpus are counted as Jig counts them.
func TestSpecCorpusCountsAsJig(t *testing.T) {
	t.Parallel()
	paths, err := filepath.Glob("../../../domain/jigformat/testdata/corpus/*/specs/*/roadmap.md")
	if err != nil || len(paths) < 5 {
		t.Fatalf("%v %v", paths, err)
	}
	p := newJigProject(t, time.Now())
	files, roadmaps, summaries := map[string]string{}, map[string][]byte{}, map[string]string{}
	for _, path := range paths {
		id := filepath.Base(filepath.Dir(path))
		roadmap, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		spec, err := os.ReadFile(filepath.Join(filepath.Dir(path), "spec.md"))
		if err != nil {
			spec = []byte("# " + id + "\n")
		}
		files["specs/"+id+"/spec.md"], files["specs/"+id+"/roadmap.md"] = string(spec), string(roadmap)
		roadmaps[id], summaries[id] = roadmap, jigformat.SpecSummary(spec)
	}
	p.fill(sample{files: files})
	theirs := jigSpecs(p)
	if len(theirs.Specs) != len(paths) {
		t.Fatalf("Jig lists %d specifications of %d", len(theirs.Specs), len(paths))
	}
	for _, s := range theirs.Specs {
		// An open epic's spec is counted from the epic, which this project has none of.
		if state, _ := jigformat.Epic(roadmaps[s.ID]); state == "open" {
			continue
		}
		if got, want := counted(jigformat.ParseRoadmap(roadmaps[s.ID]), nil), s.rows(); !slices.Equal(got, want) {
			t.Errorf("%s:\n%s\nJig:\n%s", s.ID, strings.Join(got, "\n"), strings.Join(want, "\n"))
		}
		if summaries[s.ID] != s.Summary {
			t.Errorf("%s: summary %q, Jig %q", s.ID, summaries[s.ID], s.Summary)
		}
	}
}

// The real script reads the plan Reel writes, its waits, and the task Reel gave up.
func TestJigReadsAReleasePlanAndADroppedOne(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	reel := Tasks{Now: func() time.Time { return now }}
	release := nodes.NewTask{ID: "release-notes-2027-01-15", Title: "Release notes 2027-01-15", Goal: "Write them.", Class: process.T2}
	const reason = "the release plan was dropped"
	// The state is as Reel creates it, or as Jig does.
	for name, create := range map[string]func(*testing.T, jigAt){
		"made by Reel": func(t *testing.T, p jigAt) {
			if err := reel.Create(p.root, release); err != nil {
				t.Fatal(err)
			}
		},
		"made by Jig": func(_ *testing.T, p jigAt) { p.jig("task", "new", release.ID, "--class", "T2") },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			ours, theirs := newJigProject(t, now), newJigProject(t, now)
			var states, queues [2]string
			for i, p := range []jigAt{ours, theirs} {
				p.fill(sample{tasks: map[string]string{"a": ""}, queue: "# jig queue 1\n" + item("task:a", "-", 100, "2")})
				if err := os.WriteFile(filepath.Join(p.root, ".gitignore"), []byte(".ai/workspace\n.ai/runtime\n"), 0o644); err != nil {
					t.Fatal(err)
				}
				create(t, p)
				if err := reel.EnqueueAll(p.root, []nodes.Queueing{{ID: release.ID, Priority: nodes.NoPriority, After: []nodes.After{{Task: "a", Reason: "the notes describe it"}}}}); err != nil {
					t.Fatal(err)
				}
				if list := string(p.jig("queue", "list")); !strings.Contains(list, release.ID) || !strings.Contains(list, "the notes describe it") {
					t.Fatalf("Jig does not read the plan: %s", list)
				}
				if i == 0 {
					if err := reel.ChangeQueue(p.root, nodes.QueueChange{Op: "remove", Ref: release.ID}); err != nil {
						t.Fatal(err)
					}
					if err := reel.Abandon(p.root, release.ID, reason); err != nil {
						t.Fatal(err)
					}
				} else {
					p.jig("task", "abandon", release.ID, "--reason", reason)
				}
				b, err := os.ReadFile(filepath.Join(tasksDir(p.root), release.ID, stateFile))
				if err != nil {
					t.Fatal(err)
				}
				states[i], queues[i] = string(b), string(p.jig("queue", "list"))
			}
			if states[0] != states[1] {
				t.Errorf("the state:\n reel %q\n jig  %q", states[0], states[1])
			}
			if queues[0] != queues[1] {
				t.Errorf("the queue:\n reel %s\n jig  %s", queues[0], queues[1])
			}
		})
	}
}

// A release that waits for a task which was given up keeps the wait, also after Jig's abandon has
// pruned the queue: the page must not say that everything is in. The autopilot takes no release.
func TestAPlanKeepsItsWaitForAGivenUpTask(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	reel := Tasks{Now: func() time.Time { return now }}
	p := newJigProject(t, now)
	const release = "release-notes-2027-01-15"
	p.fill(sample{tasks: map[string]string{"a": "", release: "class: T2\n"}, queue: "# jig queue 1\n" + item("task:a", "-", 100, "2")})
	if err := reel.EnqueueAll(p.root, []nodes.Queueing{{ID: release, Priority: nodes.NoPriority, After: []nodes.After{{Task: "a", Reason: "the notes describe it"}}}}); err != nil {
		t.Fatal(err)
	}
	waits := func() (said []string) {
		q, err := reel.Queue(p.root)
		if err != nil {
			t.Fatal(err)
		}
		for _, i := range q.Items {
			if i.ID != release {
				continue
			}
			said = append(said, "hold "+string(i.Hold))
			for _, w := range i.Waits {
				said = append(said, w.On+" "+w.State)
			}
		}
		return said
	}
	if got, want := waits(), []string{"hold version", "task:a " + nodes.DepNotStarted}; !slices.Equal(got, want) {
		t.Fatalf("%q, want %q", got, want)
	}
	p.jig("task", "abandon", "a", "--reason", "not needed")
	if got := waits(); !slices.Contains(got, "task:a "+nodes.DepBroken) {
		t.Errorf("after the abandon: %q\n%s", got, read(t, p.root))
	}
}
