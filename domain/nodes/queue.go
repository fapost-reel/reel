package nodes

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/fapost-reel/reel/domain/journal"
	"github.com/fapost-reel/reel/domain/process"
	"github.com/fapost-reel/reel/domain/reach"
)

// The queue is Jig's: its order, what a task waits for and why one is not taken follow `jig queue
// next`. An adapter says what Jig's files say, and the engine lays Reel's own runs over it.

// NoPriority is the priority of a task that has none; it goes after 5.
const NoPriority = -1

// Hold says why a queued task is not to be taken now, "" when it may be.
type Hold string

const (
	HoldWaiting    Hold = "waiting"
	HoldTaken      Hold = "taken"
	HoldInProgress Hold = "in_progress"
	HoldAnswered   Hold = "answered"
	HoldStopped    Hold = "stopped"
	HoldNotMerged  Hold = "not_merged"
	HoldStub       Hold = "stub"
	HoldVersion    Hold = "version"
	HoldPaused     Hold = "paused"
	// HoldBehind is of a task whose every wait is on a stop, so that no time resolves it.
	HoldBehind Hold = "behind"
	HoldClosed Hold = "closed"
	HoldGone   Hold = "gone"
	// The last three are Reel's own: Jig has no such reason.
	HoldEpic   Hold = "epic"
	HoldHadRun Hold = "had_run"
	// HoldUnreadable is of a task whose files are there and cannot be read.
	HoldUnreadable Hold = "unreadable"
)

// The states of a wait, as `jig queue next` names them. A task whose work is merged is finished,
// closed or not.
const (
	DepFinished   = "finished"
	DepBroken     = "broken"
	DepWaiting    = "waiting"
	DepOpen       = "open"
	DepNotStarted = "not_started"
	DepUnknown    = "unknown"
)

// Dependency is one thing a queued task waits for.
type Dependency struct {
	// Ref is the item that waits: the task itself or its epic.
	Ref, On, Reason, State string
	// Stop is the stop the wait stands behind, HoldStopped, HoldStub, HoldVersion or
	// HoldUnreadable, "" when it resolves itself.
	Stop Hold
}

// Holder is a live session of Jig that works on a task.
type Holder struct{ Checkout, Since string }

// Queued is a task of the queue as the autopilot sees it.
type Queued struct {
	ID string
	// Level is "-" on the top level or the epic the item is on, Priority "0" to "5" or "-".
	Level, Priority, Position string
	// Rank is the place among the Count items of the level.
	Rank, Count int
	Class       process.Class
	// Waits are its own, then those of its epic.
	Waits []Dependency
	Taken *Holder
	Hold  Hold
	// Why says Hold in words.
	Why string
	// Title is the heading of task.md, Goal its text under "## Goal", "" for none.
	Title, Goal string
	// Started says that the task is under way, in Jig or as an unfinished run of Reel.
	Started bool
	// Finished says that a prune would take the task out.
	Finished bool
	// PauseAsked says that a pause was asked for, which a cancel takes back.
	PauseAsked bool
	// RunPaused says that a person's or an agent's pause stands for its run, honoured or not yet.
	RunPaused bool
	// Parked is where the task stands on Jig's staging flow once its work was sent there: ParkedReview,
	// ParkedStaging or "".
	Parked string
	// Run is the unfinished run of Reel, "" for none, and Mode the mode it goes in.
	Run  string
	Mode Mode
}

// Where a task whose work was sent to the staging branch waits.
const (
	ParkedReview  = "review"
	ParkedStaging = "staging"
)

// Queue is the queued tasks of a project, in the order Jig advises them.
type Queue struct {
	Items []Queued
	// Beside are the tasks with an unfinished run of Reel that no item names: a person started them. The
	// advice does not speak of them.
	Beside []Queued
	// NotQueued counts the active tasks, paused ones aside, that no item names.
	NotQueued int
	// Alone are the tasks that run alone: a live hotfix.
	Alone []string
	// Staging says that the project is on Jig's staging flow.
	Staging bool
	// Revision is Jig's revision of the files the queue was read from, for a write.
	Revision int64
}

// Blocked is a task a person has to do something about.
type Blocked struct {
	ID   string
	Kind Hold
}

// Advice is what `jig queue next` answers: the task to take, or why there is none.
type Advice struct {
	Next *Queued
	// Reason is "waiting", "taken", "in_progress", "blocked", "paused" or "empty" when there is no
	// next task.
	Reason     string
	Waiting    []Dependency
	Taken      []Queued
	InProgress []Queued
	Blocked    []Blocked
}

// Waiting is the hold of a task by its waits, with its words: HoldWaiting while something of them
// resolves itself, HoldBehind when everything unfinished stands behind a stop, "" when nothing is
// left.
func Waiting(waits []Dependency) (Hold, string) {
	var first *Dependency
	hold := HoldBehind
	for _, w := range waits {
		if w.State == DepFinished {
			continue
		}
		if first == nil {
			first = &w
		}
		if w.Stop == "" {
			hold = HoldWaiting
		}
	}
	if first == nil {
		return "", ""
	}
	return hold, "it waits for " + first.On
}

// Next is the first task nothing holds, or why there is none.
func (q Queue) Next() Advice {
	var a Advice
	blocked, said := map[string]bool{}, map[[2]string]bool{}
	block := func(id string, kind Hold) {
		if !blocked[id] {
			blocked[id] = true
			a.Blocked = append(a.Blocked, Blocked{id, kind})
		}
	}
	waiting, paused := 0, 0
	for _, i := range q.Items {
		switch i.Hold {
		case "":
			if a.Next == nil {
				a.Next = &i
			}
		case HoldWaiting, HoldBehind:
			if i.Hold == HoldWaiting {
				waiting++
			}
			for _, w := range i.Waits {
				if w.State == DepFinished {
					continue
				}
				if i.Hold == HoldBehind {
					block(strings.TrimPrefix(w.On, "task:"), w.Stop)
				}
				if pair := [2]string{w.Ref, w.On}; !said[pair] {
					said[pair] = true
					a.Waiting = append(a.Waiting, w)
				}
			}
		case HoldTaken:
			a.Taken = append(a.Taken, i)
		case HoldInProgress:
			a.InProgress = append(a.InProgress, i)
		case HoldStopped, HoldNotMerged, HoldStub, HoldVersion, HoldUnreadable:
			block(i.ID, i.Hold)
		case HoldPaused:
			paused++
		}
	}
	switch {
	case a.Next != nil:
	case waiting > 0:
		a.Reason = "waiting"
	case len(a.Taken) > 0:
		a.Reason = "taken"
	case len(a.InProgress) > 0:
		a.Reason = "in_progress"
	case len(a.Blocked) > 0:
		a.Reason = "blocked"
	case paused > 0:
		a.Reason = "paused"
	default:
		a.Reason = "empty"
	}
	return a
}

// QueueChange is one edit of the queue a person makes, with the words of `jig queue`.
type QueueChange struct {
	// Op is "move", "depend", "undepend", "remove", "request" or "cancel". A request is a pause.
	Op string
	// Ref is "task:<id>", "epic:<spec>" or a task id.
	Ref string
	// Place is "top", "bottom", "before" or "after", the last two beside Anchor.
	Place, Anchor string
	On, Reason    string
	// Priority, on a move alone, is written with it: 0 to 5 or NoPriority.
	Priority *int
	// Revision, when set, is the one the queue was read at; another one refuses the change.
	Revision *int64
}

// Pruned is what a prune takes out of the queue, or would.
type Pruned struct {
	Removed []PrunedItem
	Met     []PrunedDependency
}

type PrunedItem struct{ Ref, Status string }

type PrunedDependency struct{ Ref, On string }

// Queue is the project's queue with Reel's runs over what Jig's files say: Jig does not see them.
func (e *Engine) Queue(ctx context.Context, project string) (Queue, error) {
	p, err := e.project(ctx, project)
	if err != nil {
		return Queue{}, err
	}
	q, err := e.Tasks.Queue(p.Path)
	if err != nil {
		return Queue{}, err
	}
	// live are the unfinished runs by task, kept the tasks the autopilot does not take again, merged
	// those waited for whose work Reel merged, which Jig's files do not say.
	live, kept, merged := map[string]Run{}, map[string]bool{}, map[string]bool{}
	paused := map[string]bool{}
	waited := map[string]bool{}
	for _, i := range q.Items {
		for _, w := range i.Waits {
			waited[w.On] = true
		}
	}
	// At the level commit a run starts from what was fetched last, which may lack the merge.
	level, _ := reach.Effective(p.Reach, p.Reach)
	err = e.Store.Read(ctx, func(tx Tx) error {
		runs, err := tx.Runs(RunFilter{Project: project})
		if err != nil {
			return err
		}
		// Only the queued tasks and those waited for are asked about: each takes a read or two.
		of := map[string][]Run{}
		for _, r := range runs {
			if waited["task:"+r.Task] || slices.ContainsFunc(q.Items, func(i Queued) bool { return i.ID == r.Task }) {
				of[r.Task] = append(of[r.Task], r)
			}
			if !r.Status.Finished() {
				live[r.Task] = r
				asked, stands, err := PauseOf(tx, r)
				if err != nil {
					return err
				}
				paused[r.Task] = stands && !talkPause(asked)
			}
		}
		for task, runs := range of {
			returned, err := (&change{Tx: tx}).returned(runs)
			if err != nil {
				return err
			}
			kept[task] = !MayTake(runs, returned)
			if waited["task:"+task] && !returned && level != reach.Commit {
				last, err := LastCounted(tx, runs)
				if err != nil {
					return err
				}
				events, err := tx.RunEvents(EventFilter{Run: last.ID, Types: []string{PullMerged}, Limit: 1})
				if err != nil {
					return err
				}
				merged[task] = len(events) > 0
			}
		}
		return nil
	})
	if err != nil {
		return Queue{}, err
	}
	for n := range q.Items {
		q.Items[n].overlay(live, kept, merged)
		q.Items[n].RunPaused = paused[q.Items[n].ID]
	}
	for task, r := range live {
		if slices.ContainsFunc(q.Items, func(i Queued) bool { return i.ID == task }) {
			continue
		}
		beside := Queued{ID: task, Level: "-", Priority: "-", Class: r.Class}
		beside.overlay(live, kept, merged)
		beside.RunPaused = paused[task]
		q.Beside = append(q.Beside, beside)
	}
	slices.SortFunc(q.Beside, func(a, b Queued) int { return live[b.ID].CreatedAt.Compare(live[a.ID].CreatedAt) })
	// A running hotfix of Reel runs alone, as one of Jig does.
	for _, r := range live {
		if r.Status != RunRunning || slices.Contains(q.Alone, r.Task) {
			continue
		}
		if files, err := e.Tasks.Read(p.Path, r.Task); err == nil && process.DepthFor(files.Depth, "", files.Class) == process.Hotfix {
			q.Alone = append(q.Alone, r.Task)
		}
	}
	return q, nil
}

// overlay lays Reel's runs over what the files say of one task.
func (q *Queued) overlay(live map[string]Run, kept, merged map[string]bool) {
	for n := range q.Waits {
		w := &q.Waits[n]
		id, task := strings.CutPrefix(w.On, "task:")
		if !task {
			continue
		}
		run, runs := live[id]
		switch {
		// A task given up in Jig stays broken, as it does there.
		case w.State == DepBroken:
		case runs && run.Status == RunWaiting:
			w.State, w.Stop = DepWaiting, HoldStopped
		case runs:
			w.State, w.Stop = DepOpen, ""
		case merged[id]:
			w.State, w.Stop = DepFinished, ""
		}
	}
	// A run of Reel is under way whatever the files call the task.
	if run, ok := live[q.ID]; ok {
		q.Started, q.Finished, q.Run, q.Mode = true, false, run.ID, run.Mode
	}
	// What the files hold for another reason stays held by it.
	free := q.Hold == "" || q.Hold == HoldWaiting || q.Hold == HoldBehind
	if free {
		q.Hold, q.Why = Waiting(q.Waits)
	}
	// A task Reel marked ready reads as closed, and its run is still under way.
	if q.Hold == HoldGone || q.Hold == HoldClosed && live[q.ID].Status == "" {
		return
	}
	switch run := live[q.ID]; {
	case run.Status == RunRunning:
		q.Hold, q.Why = HoldInProgress, "Reel works on it"
	case run.Status == RunWaiting && run.Need == NeedPaused:
		q.Hold, q.Why = HoldPaused, "its run is paused"
	case run.Status == RunWaiting:
		q.Hold, q.Why = HoldStopped, "its run waits for a person"
	case run.Status == RunReady:
		q.Hold, q.Why = HoldAnswered, "its run was answered and waits for a place"
	case free && q.Level != "-":
		q.Hold, q.Why = HoldEpic, "it stands on an epic"
	case free && kept[q.ID]:
		q.Hold, q.Why = HoldHadRun, "it has had a run: give it back to take it again"
	}
}

// ChangeQueue edits the project's queue. A person does.
func (e *Engine) ChangeQueue(ctx context.Context, project string, edit QueueChange) error {
	p, err := e.project(ctx, project)
	if err != nil {
		return err
	}
	task, epic := strings.CutPrefix(edit.Ref, "epic:")
	if epic {
		task = ""
	}
	task = strings.TrimPrefix(task, "task:")
	said := edit.Op + " " + edit.Ref
	if p := edit.Priority; p != nil {
		if edit.Op != "move" || *p < NoPriority || *p > 5 {
			return fmt.Errorf("%w: a move alone takes a priority, 0 to 5 or none", ErrRefused)
		}
		word := "none"
		if *p != NoPriority {
			word = strconv.Itoa(*p)
		}
		said += " priority " + word
	}
	if edit.Op == "request" && !epic {
		var runs []Run
		if err := e.Store.Read(ctx, func(tx Tx) (err error) {
			runs, err = tx.Runs(RunFilter{Project: project, Task: task})
			return err
		}); err != nil {
			return err
		}
		// A queue pause is Jig's, which does not reach a run of Reel.
		if slices.ContainsFunc(runs, func(r Run) bool { return !r.Status.Finished() }) {
			return fmt.Errorf("%w: Reel has a run of %s under way: pause the run on its page", ErrRefused, task)
		}
	}
	if err := e.Tasks.ChangeQueue(p.Path, edit); err != nil {
		return err
	}
	return e.write(ctx, journal.Person, func(c *change) error {
		return c.event(journal.Scope{Project: project, Task: task}, queueSaid, said)
	})
}

// PruneQueue takes finished tasks out of the project's queue, or with dry says which. A person does.
func (e *Engine) PruneQueue(ctx context.Context, project string, dry bool, revision *int64) (Pruned, error) {
	p, err := e.project(ctx, project)
	if err != nil {
		return Pruned{}, err
	}
	working, err := e.working(ctx, project)
	if err != nil {
		return Pruned{}, err
	}
	out, err := e.Tasks.Prune(p.Path, dry, revision, working)
	if err != nil || dry || len(out.Removed)+len(out.Met) == 0 {
		return out, err
	}
	return out, e.write(ctx, journal.Person, func(c *change) error {
		return c.event(journal.Scope{Project: project}, "queue.pruned", fmt.Sprintf("%d tasks, %d waits", len(out.Removed), len(out.Met)))
	})
}

// working are the tasks of the project with an unfinished run of Reel. A prune leaves them alone,
// since Jig's files may call one finished while the run goes on.
func (e *Engine) working(ctx context.Context, project string) (tasks []string, err error) {
	err = e.Store.Read(ctx, func(tx Tx) error {
		runs, err := tx.Runs(RunFilter{Project: project})
		for _, r := range runs {
			if !r.Status.Finished() {
				tasks = append(tasks, r.Task)
			}
		}
		return err
	})
	return tasks, err
}
