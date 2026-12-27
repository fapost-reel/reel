package jig

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/fapost-reel/reel/domain/jigformat"
	"github.com/fapost-reel/reel/domain/nodes"
)

// What `jig queue next` reads beside the queue, and what it makes of it: the state of each task,
// the journal of its run, the records of sessions, the last housekeeping run and the specifications.

// facts is what the files of a project say, each task's state read once.
type facts struct {
	root string
	// ids are the folders of the tasks by their exact names: a case-insensitive disk would open
	// "a" for "A".
	ids    []string
	states map[string]*jigformat.Flat
	// unreadable says of a task whose state is there and cannot be read why it cannot; unread is
	// the first such error.
	unreadable map[string]string
	// folders are the names under the tasks' folder as they are written, with a state or without.
	folders map[string]bool
	unread  error
	// merged and open are what the last housekeeping run saw of a task's work.
	merged, open map[string]bool
}

func readFacts(root string) (*facts, error) {
	f := &facts{root: root, states: map[string]*jigformat.Flat{}, unreadable: map[string]string{}, folders: map[string]bool{}}
	entries, err := os.ReadDir(tasksDir(root))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	for _, e := range entries {
		if !taskID.MatchString(e.Name()) {
			continue
		}
		f.folders[e.Name()] = true
		path := filepath.Join(tasksDir(root), e.Name(), stateFile)
		b, err := os.ReadFile(path)
		switch {
		// No state, or a file among the folders, is no task.
		case errors.Is(err, fs.ErrNotExist) || errors.Is(err, syscall.ENOTDIR):
		// One that is there and cannot be read is not one that is gone: it holds its own task.
		case err != nil:
			// The words name the file from the project's root, not where the project stands.
			file, _ := filepath.Rel(root, path)
			f.unreadable[e.Name()] = fmt.Sprintf("its state cannot be read: %s: %v", file, errors.Unwrap(err))
			f.unread = cmp.Or(f.unread, err)
		default:
			f.ids, f.states[e.Name()] = append(f.ids, e.Name()), jigformat.ParseFlat(b)
		}
	}
	log, err := os.ReadFile(filepath.Join(root, ".ai", "runtime", "housekeeping.log"))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	f.merged, f.open = lastRun(string(log))
	return f, nil
}

// lastRun is what the last run of housekeeping wrote of the tasks: those whose work it saw merged,
// and those it saw still open. A pull request that was closed leaves the work open.
func lastRun(log string) (merged, open map[string]bool) {
	merged, open = map[string]bool{}, map[string]bool{}
	for line := range strings.SplitSeq(log, "\n") {
		if strings.HasPrefix(line, "--- run ") {
			clear(merged)
			clear(open)
			continue
		}
		var into map[string]bool
		switch {
		case hasField(line, "remote=merged"):
			into = merged
		case strings.Contains(line, " remote=open "), strings.Contains(line, " remote=closed "):
			into = open
		default:
			continue
		}
		for _, field := range strings.Fields(line) {
			if id, ok := strings.CutPrefix(field, "task="); ok {
				into[id] = true
			}
		}
	}
	return merged, open
}

// of is a value of a task's state, "" when there is none.
func (f *facts) of(id, key string) string {
	if s := f.states[id]; s != nil {
		return value(s, key)
	}
	return ""
}

func (f *facts) live(id string) bool {
	status := f.of(id, "status")
	return status == "active" || status == "ready"
}

func (f *facts) started(id string) bool {
	return f.of(id, "branch") != "" && f.of(id, "base_commit") != ""
}

// answered reports a stopped run that a person answered: no stop anybody waits on for ever.
func (f *facts) answered(id string) bool {
	return f.live(id) && f.of(id, "autopilot") == "stopped" && f.of(id, "autopilot_answered") != ""
}

// leaves says whether a prune takes a queued task out, and as what: one that is closed, and one
// with no state where the folder of the tasks is seen.
func (f *facts) leaves(id string, seen bool) (status string, ok bool) {
	if f.states[id] == nil {
		return "gone", seen && f.unreadable[id] == ""
	}
	status = f.of(id, "status")
	return status, status == "consolidated" || status == "abandoned" || status == "archived"
}

// isRelease tells a release's task, as Jig's planning of a release names it or its state marks it.
func isRelease(id, through string) bool {
	return strings.HasPrefix(id, "release-notes-") || through != ""
}

// stop is why a watcher could not start or go on with a task: stopped, not merged, a stub, a
// release, or "".
func (f *facts) stop(id string) nodes.Hold {
	live, run := f.live(id), f.of(id, "autopilot")
	switch {
	case live && run == "stopped" && f.of(id, "autopilot_answered") == "":
		return nodes.HoldStopped
	// A run that ended with its change not merged, until housekeeping saw it merged.
	case live && run == "done" && !f.merged[id] && f.notMerged(id):
		return nodes.HoldNotMerged
	case f.of(id, "status") != "active" || f.started(id):
		return ""
	case isRelease(id, f.of(id, "notes_through")):
		return nodes.HoldVersion
	}
	if brief, err := os.ReadFile(filepath.Join(tasksDir(f.root), id, briefFile)); err == nil && !hasGoal(brief) {
		return nodes.HoldStub
	}
	return ""
}

// notMerged reports whether the last run in a task's journal ended "not merged": a later start or
// resume is a new run.
func (f *facts) notMerged(id string) bool {
	journal, err := os.ReadFile(filepath.Join(tasksDir(f.root), id, "autopilot"))
	if err != nil {
		// What cannot be read may say "not merged", so it holds.
		return !errors.Is(err, fs.ErrNotExist)
	}
	ended := ""
	for line := range strings.SplitSeq(string(journal), "\n") {
		// "<at>\t<event>\t<text>", a run of tabs being one separator.
		c := strings.FieldsFunc(line, func(r rune) bool { return r == '\t' })
		switch {
		case len(c) < 2:
		case c[1] == "start" || c[1] == "resume":
			ended = ""
		case c[1] == "end":
			ended = strings.Join(c[2:], "\t")
		}
	}
	return strings.HasPrefix(ended, "not merged")
}

// hotfix reports whether a task's state puts it on the hotfix route, as Jig reads its depth: the
// route stops at T2. A person's own route.depth is not read, so only a task's own depth counts.
func hotfix(state *jigformat.Flat) bool {
	class := value(state, "class")
	return value(state, "route_depth") == "hotfix" && class != "T3" && class != "T4"
}

// liveHotfix reports a hotfix that Jig works on now: it runs alone.
func (f *facts) liveHotfix(id string) bool {
	return f.live(id) && f.of(id, "branch") != "" && f.of(id, "paused") != "true" &&
		f.of(id, "autopilot") != "stopped" && f.of(id, "knowledge_consolidated") != "true" && hotfix(f.states[id])
}

// dependency is what the target of a wait stands at.
func (f *facts) dependency(on string) string {
	kind, id, found := strings.Cut(on, ":")
	if !found {
		kind, id = "", on
	}
	switch {
	case !taskID.MatchString(id):
		return nodes.DepUnknown
	case kind == "epic":
		return f.epic(id)
	case kind != "task":
		return nodes.DepUnknown
	case f.unreadable[id] != "":
		return nodes.DepUnknown
	case f.states[id] == nil:
		return nodes.DepBroken
	}
	switch f.of(id, "status") {
	case "consolidated":
		return nodes.DepFinished
	case "abandoned", "archived":
		return nodes.DepBroken
	}
	switch {
	case f.merged[id]:
		return nodes.DepFinished
	// What is waited for is the person, not a pull request.
	case f.of(id, "autopilot") == "stopped":
		return nodes.DepWaiting
	case f.open[id]:
		return nodes.DepOpen
	case f.of(id, "branch") == "" && f.of(id, "base_commit") == "":
		return nodes.DepNotStarted
	}
	return nodes.DepUnknown
}

// epic is what the epic of a specification stands at: as its roadmap says, and for a
// specification the checkout does not have, as its branch does.
func (f *facts) epic(spec string) string {
	roadmap, err := os.ReadFile(roadmapPath(f.root, spec))
	switch {
	case err == nil:
		switch state, conflict := jigformat.Epic(roadmap); {
		case conflict:
			return nodes.DepUnknown
		case state != "":
			return state
		}
	// One that cannot be read may say anything.
	case !errors.Is(err, fs.ErrNotExist):
		return nodes.DepUnknown
	}
	ctx, done := context.WithTimeout(context.Background(), 10*time.Second)
	defer done()
	base, err := baseBranch(ctx, f.root)
	if err != nil {
		return nodes.DepUnknown
	}
	// The branch as origin has it, else the repository's own.
	ref := func(name string) string {
		for _, full := range []string{"refs/remotes/origin/" + name, "refs/heads/" + name} {
			if git(ctx, f.root, "show-ref", "--verify", "--quiet", full).Run() == nil {
				return full
			}
		}
		return ""
	}
	branch, onto := ref("epic/"+spec), ref(base)
	if branch == "" || onto == "" {
		return nodes.DepUnknown
	}
	if git(ctx, f.root, "merge-base", "--is-ancestor", branch, onto).Run() == nil {
		return nodes.DepFinished
	}
	return nodes.DepBroken
}

// baseBranch is the team's git.base_branch, and "main" where it says none.
func baseBranch(ctx context.Context, root string) (string, error) {
	c, err := teamConfig(ctx, root)
	if err != nil {
		return "", err
	}
	return cmp.Or(c.Value("git.base_branch"), "main"), nil
}

// teamConfig is the team's file as the default branch of origin has it, as last fetched, and an empty one
// where there is no such branch or no file. The working folder is not asked
// (adr-20261223-the-teams-settings-stand-in-jigs-file-and-a-persons-own-in-reel).
func teamConfig(ctx context.Context, root string) (*jigformat.Config, error) {
	for _, ref := range []string{"refs/remotes/origin/HEAD", "refs/remotes/origin/main"} {
		out, err := git(ctx, root, "rev-parse", "--verify", "--quiet", "--end-of-options", ref+"^{commit}").Output()
		if exit := (*exec.ExitError)(nil); errors.As(err, &exit) && exit.ExitCode() == 1 {
			continue
		}
		if err != nil {
			return nil, err
		}
		commit := strings.TrimSpace(string(out))
		there, err := git(ctx, root, "ls-tree", commit, "--", ".ai/config.yaml").Output()
		if err != nil {
			return nil, err
		}
		if len(there) == 0 {
			break
		}
		b, err := git(ctx, root, "cat-file", "blob", commit+":./.ai/config.yaml").Output()
		if err != nil {
			return nil, err
		}
		return jigformat.ParseConfig(b)
	}
	return jigformat.ParseConfig(nil)
}

func roadmapPath(root, spec string) string {
	return filepath.Join(root, ".ai", "specs", spec, "roadmap.md")
}

// Queue is the tasks of the queue, in the order Jig advises them, with what Jig's files say of
// each.
func (a Tasks) Queue(root string) (nodes.Queue, error) {
	var out nodes.Queue
	// The revision first: a write that lands after it makes it stale. A queue whose revisions cannot
	// be listed is still read; a write of it fails.
	revision, _, _ := revisions(root)
	q, _, err := readQueue(root)
	if err != nil {
		return out, err
	}
	f, err := readFacts(root)
	if err != nil {
		return out, err
	}
	ttl, err := busyTTL(root)
	if err != nil {
		return out, err
	}
	flow, err := stagingOf(root)
	if err != nil {
		return out, err
	}
	out.Revision, out.Staging = revision, flow != nil

	items := q.Items()
	queued := map[string]bool{}
	for _, i := range items {
		queued[i.Ref] = true
	}
	// The first line of a pair says why.
	waits, seen := map[string][]jigformat.Dep{}, map[[2]string]bool{}
	for _, d := range q.Deps() {
		if pair := [2]string{d.Ref, d.On}; !seen[pair] {
			seen[pair] = true
			waits[d.Ref] = append(waits[d.Ref], d)
		}
	}
	states := map[string]string{}
	dependency := func(d jigformat.Dep) nodes.Dependency {
		if _, known := states[d.On]; !known {
			states[d.On] = f.dependency(d.On)
		}
		w := nodes.Dependency{Ref: d.Ref, On: d.On, Reason: d.Reason, State: states[d.On]}
		id, task := strings.CutPrefix(d.On, "task:")
		if w.State == nodes.DepFinished {
			return w
		}
		// Behind a stop: a stopped run nobody answered, or a queued stub or release, which starts
		// by itself never.
		if w.State == nodes.DepWaiting && !f.answered(id) {
			w.Stop = nodes.HoldStopped
		}
		// Nor does what cannot be read resolve itself, queued or not.
		if task && f.unreadable[id] != "" {
			w.Stop = nodes.HoldUnreadable
		}
		if task && queued[d.On] {
			if stop := f.stop(id); stop == nodes.HoldStub || stop == nodes.HoldVersion {
				w.Stop = stop
			}
		}
		return w
	}
	asked := map[string]bool{}
	for _, r := range q.Requests() {
		asked[r.Ref] = asked[r.Ref] || r.Kind == "pause"
	}

	// Where the folder of the tasks cannot be seen, no task is known to be gone.
	_, err = os.Stat(tasksDir(root))
	listed := err == nil
	for _, item := range q.Ordered() {
		id, task := strings.CutPrefix(item.Ref, "task:")
		if !task {
			continue
		}
		position := jigformat.Position(item.Position)
		entry := nodes.Queued{ID: id, Level: item.Level, Priority: item.Priority, Position: strconv.FormatFloat(position, 'f', -1, 64), Rank: 1}
		for _, other := range items {
			if other.Level == item.Level {
				entry.Count++
				if jigformat.Position(other.Position) < position {
					entry.Rank++
				}
			}
		}
		for _, d := range waits[item.Ref] {
			entry.Waits = append(entry.Waits, dependency(d))
		}
		// An epic's tasks wait for what it waits for.
		if item.Level != "-" && queued[item.Level] {
			for _, d := range waits[item.Level] {
				entry.Waits = append(entry.Waits, dependency(d))
			}
		}
		if s := f.states[id]; s != nil {
			entry.Class = classOf(value(s, "class"))
			entry.Taken = a.holder(root, id, ttl)
		}
		if brief, err := os.ReadFile(filepath.Join(tasksDir(root), id, briefFile)); err == nil && taskID.MatchString(id) {
			entry.Title, entry.Goal = title(brief, ""), goalOf(brief)
		}
		entry.Started = f.live(id) && f.started(id) || entry.Taken != nil
		if _, leaves := f.leaves(id, listed); leaves && taskID.MatchString(id) {
			entry.Finished = true
		}
		// A cancel takes back a request, not what Jig's state says.
		entry.PauseAsked = asked[item.Ref] && f.of(id, "paused") != "true"
		entry.Hold, entry.Why = f.hold(entry, asked[item.Ref])
		entry.Parked = flow.parked(f, id)
		out.Items = append(out.Items, entry)
	}
	for _, id := range f.ids {
		if f.of(id, "status") == "active" && f.of(id, "paused") != "true" && !queued["task:"+id] {
			out.NotQueued++
		}
		if f.liveHotfix(id) {
			out.Alone = append(out.Alone, id)
		}
	}
	return out, nil
}

// hold is why a queued task is not to be taken, in the order `jig queue next` asks.
func (f *facts) hold(q nodes.Queued, asked bool) (nodes.Hold, string) {
	if why := f.unreadable[q.ID]; why != "" {
		return nodes.HoldUnreadable, why
	}
	if f.states[q.ID] == nil {
		return nodes.HoldGone, "there is no task folder that can be read"
	}
	status, stop := f.of(q.ID, "status"), f.stop(q.ID)
	why := map[nodes.Hold]string{
		nodes.HoldStopped:   "its run in Jig is stopped and waits for a person",
		nodes.HoldNotMerged: "its run in Jig ended not merged",
		nodes.HoldStub:      "it has no goal yet",
		nodes.HoldVersion:   "it is a release",
	}
	switch {
	// A run that stopped is a stop in whatever status it stopped.
	case status == "ready" && (stop == nodes.HoldStopped || stop == nodes.HoldNotMerged):
		return stop, why[stop]
	case status != "active":
		return nodes.HoldClosed, "its status is " + status
	case f.of(q.ID, "paused") == "true":
		return nodes.HoldPaused, "it is paused"
	case asked:
		return nodes.HoldPaused, "a pause was asked for"
	case q.Taken != nil:
		return nodes.HoldTaken, "a session of Jig works on it"
	case f.started(q.ID) && f.answered(q.ID):
		return nodes.HoldAnswered, "its run in Jig was answered and waits to go on"
	case stop != "":
		return stop, why[stop]
	case f.started(q.ID):
		return nodes.HoldInProgress, "it was started in Jig"
	}
	// A stage gets its brief from the file.
	if _, err := os.ReadFile(filepath.Join(tasksDir(f.root), q.ID, briefFile)); err != nil {
		return nodes.HoldGone, "there is no task.md that can be read"
	}
	return nodes.Waiting(q.Waits)
}

// busyTTL is how long a session's record holds, by the project's file as it stands in the checkout.
func busyTTL(root string) (time.Duration, error) {
	config, err := readConfig(root)
	return jigformat.BusyTTL(config), err
}

// holder is the live session of Jig that works on the task, the one that touched its record last,
// or nil. As Jig does it: the age of a record is that of its file, in whole seconds, what cannot be
// listed holds nothing and a record that cannot be read holds.
func (a Tasks) holder(root, id string, ttl time.Duration) *nodes.Holder {
	dir := filepath.Join(root, ".ai", "runtime", "taken", id)
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	now := a.Now().Unix()
	var holder *nodes.Holder
	var last int64
	// ReadDir gives them sorted by name: of two as new, the first one holds.
	for _, e := range slices.DeleteFunc(entries, func(e fs.DirEntry) bool { return !sessionName.MatchString(e.Name()) }) {
		path := filepath.Join(dir, e.Name())
		info, err := os.Stat(path)
		if err != nil || !info.Mode().IsRegular() || now-info.ModTime().Unix() > int64(ttl/time.Second) {
			continue
		}
		record, err := os.ReadFile(path)
		if err == nil && jigformat.Ended(record) {
			continue
		}
		if at := info.ModTime().Unix(); holder == nil || at > last {
			last = at
			holder = &nodes.Holder{Checkout: jigformat.RecordValue(record, "checkout"), Since: jigformat.RecordValue(record, "since")}
		}
	}
	return holder
}

// Standing is what Jig's files say of each task a roadmap may name, by id. A task has merged as
// `jig spec list` judges it (spec_merged_task_ids): it is closed, the last housekeeping run saw its
// work merged, or a purge line says so and no folder has its id again.
func (a Tasks) Standing(root string) (map[string]nodes.TaskStanding, error) {
	f, err := readFacts(root)
	if err != nil {
		return nil, err
	}
	out := map[string]nodes.TaskStanding{}
	for _, id := range f.ids {
		out[id] = nodes.TaskStanding{
			There: true, Status: f.of(id, "status"), Started: f.started(id), Paused: f.of(id, "paused") == "true",
			Autopilot: f.of(id, "autopilot"), Answered: f.of(id, "autopilot_answered") != "",
			Merged: f.of(id, "status") == "consolidated" || f.merged[id],
		}
	}
	for id, why := range f.unreadable {
		out[id] = nodes.TaskStanding{There: true, Unreadable: why}
	}
	for id := range f.merged {
		s := out[id]
		s.Merged = true
		out[id] = s
	}
	log, err := os.ReadFile(filepath.Join(root, ".ai", "runtime", "housekeeping.log"))
	if err != nil && !os.IsNotExist(err) {
		return nil, err
	}
	for line := range strings.SplitSeq(string(log), "\n") {
		if !hasField(line, "action=purge") || !hasField(line, "remote=merged") {
			continue
		}
		for _, field := range strings.Fields(line) {
			id, ok := strings.CutPrefix(field, "task=")
			if !ok {
				continue
			}
			// An id in use again says nothing of the task that was purged.
			if taskID.MatchString(id) && !f.folders[id] {
				s := out[id]
				s.Merged = true
				out[id] = s
			}
			break
		}
	}
	return out, nil
}

// hasField reports a word of a log line that stands between blanks.
func hasField(line, field string) bool { return strings.Contains(line+" ", " "+field+" ") }
