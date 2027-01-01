package lead

import (
	"context"
	"errors"
	"fmt"
	"path"
	"slices"
	"strings"
	"sync/atomic"
	"time"
	"uuid"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/process"
	"github.com/fapost-reel/reel/domain/reach"
	"github.com/fapost-reel/reel/domain/settings"
	"github.com/fapost-reel/reel/domain/workspace"
)

// Taking is what a project's autopilot does on its own: while it is on, the next task of the queue
// gets a tree and a run when a place is free. The queue is a file of Jig's, so a change of it
// leaves no event and is found by looking; the file is never written here.
//
// A mistake here repeats itself and spends tokens with nobody watching. So what would hit every next
// task suspends the autopilot, a start that is refused leaves its task alone for a while, and
// anything else waits a pause. Without stops a suspension is tried again by itself.

// taker is what the looks at one project's queue remember. None of it outlives the daemon.
type taker struct {
	// busy holds while a look is under way, which alone touches the rest.
	busy atomic.Bool
	// granted says that the last look was given a place of the machine; only the loop touches it.
	granted bool
	// later is when a project that failed is looked at again, aside when a task whose start was
	// refused is, by task.
	later time.Time
	aside map[string]time.Time
	// read is the process at the base it was last read at.
	read atBase
	// mended is the base the copy was last made anew for.
	mended string
	// gone is when a fetch first did not bring back the base of a ready run, by run; ask is when the
	// forge may next be asked for such a base, and said that the log was told it cannot be.
	gone map[string]time.Time
	ask  time.Time
	said bool
	// held is what was last said of a queue nothing can be taken from.
	held string
	// unrouted are the open tasks none of which had a route: until again the forge is not asked for
	// the same ones.
	unrouted string
	again    time.Time
}

type atBase struct {
	base string
	proc process.Process
}

// taking looks at the queue of every project, at once and then every QueuePoll, until ctx ends. Each
// project has a goroutine of its own for a look, so that a long first fetch of one holds up no other.
func (l *Leader) taking(ctx context.Context) {
	ticker := time.NewTicker(orElse(l.QueuePoll, 5*time.Second))
	defer ticker.Stop()
	takers := map[string]*taker{}
	for ctx.Err() == nil {
		projects, err := l.inTurn(ctx)
		if err == nil {
			projects, err = l.grants(ctx, projects, takers)
		}
		if err != nil && ctx.Err() == nil {
			l.log().Error("the projects cannot be read", "error", err)
		}
		for _, p := range projects {
			if ctx.Err() != nil {
				return
			}
			t := takers[p.ID]
			if time.Now().Before(t.later) {
				continue
			}
			granted := t.granted
			t.busy.Store(true)
			l.wg.Go(func() {
				defer t.busy.Store(false)
				if err := l.take(ctx, t, p, granted); err != nil && ctx.Err() == nil {
					l.log().Error("the next task cannot be taken", "project", p.Path, "error", err)
					t.later = time.Now().Add(orElse(l.Pause, 30*time.Second))
				}
			})
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// takes reports a project that may be looked at for a task: one that is not suspended, or whose try is due.
func takes(tx nodes.Tx, p nodes.Project) (bool, error) {
	if p.Suspended == "" {
		return true, nil
	}
	return nodes.TryDue(tx, p, time.Now())
}

// wants reports whether a project's autopilot would take a task now: it is on, nothing suspends it but
// what is due to be tried again, and no run that was answered waits for a place, which goes first (nodes.Engine.GoesFirst).
func (l *Leader) wants(ctx context.Context, project string) (p nodes.Project, wants bool, err error) {
	err = l.Engine.Store.Read(ctx, func(tx nodes.Tx) error {
		if p, err = tx.Project(project); err != nil {
			return err
		}
		ready, err := tx.Runs(nodes.RunFilter{Project: project, Status: nodes.RunReady})
		if err != nil {
			return err
		}
		idle, err := takes(tx, p)
		wants = p.Autopilot != nodes.Off && idle && !l.Engine.GoesFirst(p, ready)
		return err
	})
	return p, wants, err
}

// open reads the queue and gives the tasks of it that a new run could be started for now, and what
// is said of those Jig holds back.
func (l *Leader) open(ctx context.Context, t *taker, p nodes.Project) (queue []nodes.Queued, open, held []string, err error) {
	all, err := l.Engine.Queue(ctx, p.ID)
	if err != nil {
		return nil, nil, nil, err
	}
	queue = all.Items
	for _, q := range queue {
		switch {
		case q.Hold != "":
			held = append(held, q.ID+": "+q.Why)
		case !time.Now().Before(t.aside[q.ID]):
			open = append(open, q.ID)
		}
	}
	// A project with a live hotfix takes nothing new, and so claims no place of the machine either.
	if len(all.Alone) > 0 && len(open) > 0 {
		held, open = append(held, "a hotfix runs alone: "+strings.Join(all.Alone, ", ")), nil
	}
	return queue, open, held, nil
}

// take starts at most one task of a project, and none unless it was granted a place. It asks the
// cheapest first: the database, the queue file, the forge for the base, git, GitHub, and then makes
// the tree. An error is one that may pass by itself.
func (l *Leader) take(ctx context.Context, t *taker, project nodes.Project, granted bool) error {
	// While the gate is shut, or without a yes to the project, nothing is fetched and no tree is made.
	if l.Engine.MayBegin(ctx, nodes.WorkRun, project.ID) != nil {
		return nil
	}
	// Before anything starts git in the project.
	if held, err := l.project(ctx, project.ID); err != nil {
		return err
	} else if held.Tampered != "" {
		if held.Autopilot == nodes.Off || held.Suspended != "" {
			return nil
		}
		return l.suspend(ctx, held, nodes.GitFilesChanged, nil,
			"Look at them and press \"I have looked\" in the project's settings")
	}
	if err := l.rescue(ctx, t, project.ID); err != nil {
		return err
	}
	p, wants, err := l.wants(ctx, project.ID)
	if err != nil || !wants {
		return err
	}
	// The try of a suspension goes to a run that was refused access, before any new task.
	if p.Suspended != "" {
		if err := l.Engine.Drivable(ctx, p.Path); err != nil {
			l.sayHeld(t, p, []string{err.Error()})
			return nil
		}
		there, look, err := l.Engine.TryAccess(ctx, p.ID)
		if look != "" {
			l.resend(ctx, look)
		}
		if there || err != nil {
			return err
		}
	}
	queue, open, held, err := l.open(ctx, t, p)
	if errors.Is(err, nodes.ErrUnreadable) {
		return l.suspend(ctx, p, "The queue of this project cannot be read", err, "Update Reel")
	}
	if err != nil {
		return fmt.Errorf("the queue cannot be read: %w", err)
	}
	if len(open) == 0 {
		l.sayHeld(t, p, held)
		return nil
	}
	// The other Reel of this Mac may keep the project from this one. That passes by itself, so it
	// suspends nothing and sets no task aside.
	if err := l.Engine.Drivable(ctx, p.Path); err != nil {
		l.sayHeld(t, p, []string{err.Error()})
		return nil
	}
	// At the level commit nothing leaves the machine, so nothing is asked of the forge either.
	level, _ := reach.Effective(p.Reach, p.Reach)
	fetching := l.Bases != nil && level != reach.Commit
	// The places were counted before the base is asked for: one that a merge frees during the fetch is
	// taken at the next look, with a base that has that work. Without one the forge is asked nothing.
	if fetching && !granted {
		return nil
	}
	asked := strings.Join(open, " ")
	var base string
	// Said only where a suspension names it, since the forge's name may take a program to tell.
	mend := func() string { return mendProcess }
	if fetching {
		if asked == t.unrouted && time.Now().Before(t.again) {
			return nil
		}
		mend = func() string { return "Put the fix in the default branch on " + l.Outbox.Words(ctx, p.Path).Service }
		base, err = l.Bases.Fresh(ctx, p.Path, p.Account)
		switch {
		case ctx.Err() != nil:
			return nil
		case err == nil:
		case passes(executors.FailureOf(err).Kind):
			return fmt.Errorf("the default branch cannot be fetched: %w", err)
		default:
			return l.suspend(ctx, p, "The default branch on "+l.Outbox.Words(ctx, p.Path).Service+" could not be fetched", err, "Put that right")
		}
	} else {
		base, err = l.Base(ctx, p.Path)
		if ctx.Err() != nil {
			return nil
		}
		if errors.Is(err, nodes.ErrNotFound) {
			return l.suspend(ctx, p, "There is no commit to start from in "+p.Path, nil, "Commit")
		}
		if err != nil {
			return fmt.Errorf("the commit to start from cannot be had: %w", err)
		}
	}
	proc, err := l.processAt(ctx, t, p, base)
	if errors.Is(err, process.ErrInvalid) {
		return l.suspend(ctx, p, "The process of this project cannot be used", err, mend())
	}
	if err != nil {
		if l.mend(ctx, t, p, base) {
			return nil
		}
		return fmt.Errorf("the process cannot be read: %w", err)
	}
	team, err := l.Engine.Team(ctx, p.ID, base)
	if errors.Is(err, settings.ErrInvalid) {
		return l.suspend(ctx, p, "The team's settings of this project cannot be used", err, mend())
	}
	if err != nil {
		if l.mend(ctx, t, p, base) {
			return nil
		}
		return fmt.Errorf("the team's settings cannot be read: %w", err)
	}
	// What stops every run, whatever its level.
	if err := team.Permits(reach.Commit, "", ""); err != nil {
		return l.suspend(ctx, p, "The team's settings allow no run", err, mend())
	}

	// The first with a route: the others wait for a process that has one for their class.
	var task string
	var class process.Class
	for _, id := range open {
		at := slices.IndexFunc(queue, func(q nodes.Queued) bool { return q.ID == id })
		class = queue[at].Class
		r, ok := proc.Route(class, process.Full)
		if !ok {
			held = append(held, id+": there is no route for its class "+string(class))
		} else if err := r.Startable(); err != nil {
			held = append(held, id+": "+err.Error())
		} else {
			task = id
			break
		}
	}
	if task == "" {
		t.unrouted, t.again = asked, time.Now().Add(time.Minute)
		l.sayHeld(t, p, held)
		return nil
	}
	t.held, t.unrouted = "", ""
	if _, err := team.Branch(task); err != nil {
		return l.suspend(ctx, p, "A run cannot be given a branch", err, mend())
	}
	if !granted {
		return nil
	}
	// Before the first token: whether the work could be sent as far as it is to go.
	// Without a class it is not known which route the work takes, so any that sends counts.
	if proc.Ships(class) {
		level := p.Reach
		if err := team.Permits(level, "", ""); err != nil {
			return l.suspend(ctx, p, "The work could not be sent", err, "Put that right")
		}
		to, _ := reach.Effective(level, level)
		err := l.Outbox.Ready(ctx, p.Path, p.Account, base, to)
		if err == nil {
			err = l.baseAllows(ctx, p, team, level)
		}
		if ctx.Err() != nil {
			return nil
		}
		switch {
		case err == nil:
		case passes(executors.FailureOf(err).Kind):
			return fmt.Errorf("whether the work could be sent is not known: %w", err)
		default:
			return l.suspend(ctx, p, "The work could not be sent", err, "Put that right")
		}
	}
	// Before the tree: a task whose checks have nowhere to run, or cannot pass there, is not started.
	contained, programs, err := l.surroundings(ctx, p, base, team)
	switch {
	case ctx.Err() != nil:
		return nil
	case errors.Is(err, nodes.ErrRefused):
		return l.suspend(ctx, p, "No task was started", err, "See the settings of the project")
	case err != nil:
		return err
	}
	derived, err := l.Engine.Source.Derived(ctx, p.Path, base, team.Profiles)
	if err != nil {
		if l.mend(ctx, t, p, base) {
			return nil
		}
		return fmt.Errorf("what the profiles ask a tree to be given cannot be read: %w", err)
	}
	return l.start(ctx, t, p, task, base, mend, team.Carry, beyond(derived, team.Carry), contained, nodes.Begun{Level: p.Reach, Programs: programs})
}

// beyond is what the profiles ask a tree to be given but for what the team names itself, which Create
// takes with all that lies below it.
func beyond(derived settings.Derived, carry []string) settings.Derived {
	derived.Carry = slices.DeleteFunc(slices.Clone(derived.Carry), func(d settings.DerivedPath) bool {
		return slices.ContainsFunc(carry, func(named string) bool {
			named = path.Clean(named)
			return d.Path == named || strings.HasPrefix(d.Path, named+"/")
		})
	})
	return derived
}

// removeTree removes a tree that no run has. On a context of its own: a daemon that stops, or a call
// that was given up, leaves no tree without a run either.
func (l *Leader) removeTree(ctx context.Context, tree workspace.Tree) {
	removing, done := context.WithTimeout(context.WithoutCancel(ctx), finishing)
	defer done()
	if err := l.Trees.Remove(removing, tree); err != nil {
		l.log().Error("a tree could not be removed", "tree", tree.Path, "error", err)
	}
}

// start makes a tree and the run in it. Making the tree takes a while, so Jig's files are read
// once more, and StartAutopilot asks what the database knows once more in one transaction: whatever
// changed since is refused, and the tree goes.
func (l *Leader) start(ctx context.Context, t *taker, p nodes.Project, task, base string, mend func() string, carry []string, derived settings.Derived, contained bool, begun nodes.Begun) error {
	// The tree is made from the repository that has the base.
	from := p.Path
	if l.Bases != nil {
		var err error
		if from, err = l.Bases.Holding(ctx, p.Path, base); ctx.Err() != nil {
			return nil
		} else if err != nil {
			return fmt.Errorf("the commit to start from cannot be had: %w", err)
		}
	}
	tree, err := l.Trees.Create(ctx, uuid.NewV7().String(), from, p.Path, base, carry)
	// A daemon that stops meets no failure: suspend writes nothing then.
	if err != nil {
		// The next look fetches anew and tries again.
		if l.mend(ctx, t, p, base) {
			return nil
		}
		return l.suspend(ctx, p, "A tree for "+task+" could not be made", err, "Put that right")
	}
	remove := func() { l.removeTree(ctx, tree) }
	// Before the queue is read again, so that the look at it covers the time of the copy too.
	left, err := l.Trees.Fill(ctx, tree, p.Path, derived)
	if err != nil {
		remove()
		if ctx.Err() != nil {
			return nil
		}
		return l.suspend(ctx, p, "A tree for "+task+" could not be made", err, "Put that right")
	}
	var without []string
	for _, x := range left {
		l.log().Warn("a tree is made without something", "project", p.Path, "task", task, "what", x.What, "error", x.Err)
		without = append(without, x.What)
	}
	// Filled first: until then git works there outside a sandbox, and the container must not see it.
	if contained {
		placed, err := l.Trees.Place(ctx, tree, runsBeside(p.Path))
		if err != nil {
			remove()
			if ctx.Err() != nil {
				return nil
			}
			return l.suspend(ctx, p, "A tree for "+task+" could not be put beside the project", err, "Put that right")
		}
		tree = placed
	}
	queue, err := l.Engine.Queue(ctx, p.ID)
	if err != nil {
		remove()
		return fmt.Errorf("the queue cannot be read: %w", err)
	}
	// Taken up or paused meanwhile, or a hotfix began: the task is left, and is taken at once when
	// it is free again.
	if len(queue.Alone) > 0 || !slices.ContainsFunc(queue.Items, func(q nodes.Queued) bool { return q.ID == task && q.Hold == "" }) {
		remove()
		return nil
	}
	started, err := l.Engine.StartAutopilot(ctx, p.ID, task, base, tree.Path, begun)
	if err == nil {
		if len(without) > 0 {
			// The run is under way and keeps its tree, whatever becomes of the words.
			if err := l.Engine.LeftOut(context.WithoutCancel(ctx), started.ID, without); err != nil {
				l.log().Error("what a tree was not given is not in the journal", "run", started.ID, "error", err)
			}
		}
		return nil
	}
	remove()
	var fault interface{ Fault() executors.Failure }
	switch {
	// A level that moved says nothing of the task: the next look chooses a base for the new one.
	// Nor does a gate that was shut while the tree was made, or the other line taking the project.
	case ctx.Err() != nil, errors.Is(err, nodes.ErrNoSlot), errors.Is(err, nodes.ErrLevelMoved), errors.Is(err, nodes.ErrShut),
		errors.Is(err, nodes.ErrElsewhere):
		return nil
	case errors.Is(err, process.ErrInvalid):
		return l.suspend(ctx, p, "The process of this project cannot be used", err, mend())
	case errors.Is(err, settings.ErrInvalid):
		return l.suspend(ctx, p, "A run cannot be given a branch", err, mend())
	// The forge did not say which branches it has: that says nothing of the task.
	case errors.As(err, &fault) && passes(fault.Fault().Kind):
		return fmt.Errorf("%s cannot be started: %w", task, err)
	case errors.As(err, &fault):
		return l.suspend(ctx, p, "The work could not be sent", err, "Put that right")
	}
	// A switch moved or a run answered in the meantime refuses any task, and says nothing of this one.
	if _, wants, failed := l.wants(ctx, p.ID); failed == nil && !wants {
		return nil
	}
	t.aside[task] = time.Now().Add(orElse(l.Aside, 10*time.Minute))
	if errors.Is(err, nodes.ErrRefused) {
		l.log().Warn("a task cannot be started and is left alone for a while", "project", p.Path, "task", task, "error", err)
		return nil
	}
	return fmt.Errorf("%s cannot be started: %w", task, err)
}

func (l *Leader) processAt(ctx context.Context, t *taker, p nodes.Project, base string) (process.Process, error) {
	if t.read.base == base {
		return t.read.proc, nil
	}
	proc, err := l.Engine.Process(ctx, p.ID, base)
	if err == nil {
		t.read = atBase{base, proc}
	}
	return proc, err
}

// mend has a copy that did not give what stands on the base made anew, once for each base. It reports
// whether it did, so that the failure is left to the next look.
func (l *Leader) mend(ctx context.Context, t *taker, p nodes.Project, base string) bool {
	if l.Bases == nil || t.mended == base {
		return false
	}
	// The person's repository is not Reel's to mend.
	if from, err := l.Bases.Holding(ctx, p.Path, base); err != nil || from == p.Path {
		return false
	}
	mended, err := l.Bases.Mend(ctx, p.Path, base)
	if err != nil {
		l.log().Error("Reel's copy of the default branch cannot be checked", "project", p.Path, "error", err)
	}
	if mended {
		t.mended = base
		l.log().Warn("Reel's copy of the default branch is damaged and is made anew", "project", p.Path)
	}
	return mended
}

// rescue looks after the ready runs of a project whose base no repository gives: their process cannot
// be read, so they would not go on, and no new task goes before them. A fetch may bring the base back,
// at whatever level, since it starts nothing. A run is closed only when a fetch that succeeded did not
// bring it, and another one at least a pause later did not either, with both repositories answering
// that it is not there. In every other case the run stays as it is.
func (l *Leader) rescue(ctx context.Context, t *taker, project string) error {
	if l.Bases == nil {
		return nil
	}
	var p nodes.Project
	var ready []nodes.Run
	var idle bool
	err := l.Engine.Store.Read(ctx, func(tx nodes.Tx) (err error) {
		if p, err = tx.Project(project); err != nil {
			return err
		}
		if idle, err = takes(tx, p); err != nil {
			return err
		}
		ready, err = tx.Runs(nodes.RunFilter{Project: project, Status: nodes.RunReady})
		return err
	})
	if err != nil {
		return err
	}
	// held reports false with no error only when the base is in neither repository.
	held := func(r nodes.Run) (bool, error) {
		_, err := l.Bases.Holding(ctx, p.Path, r.BaseCommit)
		if errors.Is(err, nodes.ErrNotFound) {
			return false, nil
		}
		return err == nil, err
	}
	// It goes on before a new task is taken, and nothing else tells the leader to look at it.
	back := func(r nodes.Run) {
		delete(t.gone, r.ID)
		if l.Engine.BaseBack(r.ID) {
			l.lookAgain()
		}
	}
	var lost []nodes.Run
	for _, r := range ready {
		if has, _ := held(r); has {
			back(r)
		} else {
			lost = append(lost, r)
		}
	}
	if len(lost) == 0 {
		t.said = false
		return nil
	}
	// The reason it was suspended for stands on the page; a resume tries again.
	if ctx.Err() != nil || !idle || time.Now().Before(t.ask) {
		return nil
	}
	pause := orElse(l.Pause, 30*time.Second)
	t.ask = time.Now().Add(max(pause, time.Minute))
	cannot := func(why error) {
		if !t.said {
			t.said = true
			l.log().Warn("a ready run waits for a base that cannot be had", "project", p.Path, "error", why)
		}
	}
	// It also makes a damaged copy anew.
	_, err = l.Bases.Fresh(ctx, p.Path, p.Account)
	switch {
	case ctx.Err() != nil:
		return nil
	case err == nil:
	case passes(executors.FailureOf(err).Kind):
		t.ask = time.Time{}
		return fmt.Errorf("the base of a ready run cannot be fetched: %w", err)
	case p.Autopilot != nodes.Off:
		return l.suspend(ctx, p, "The commit a run was to go on from is not there and cannot be fetched", err, "Put that right")
	default:
		cannot(err)
		return nil
	}
	for _, r := range lost {
		has, err := held(r)
		first, seen := t.gone[r.ID]
		switch {
		case ctx.Err() != nil:
			return nil
		case has:
			back(r)
		case err != nil:
			cannot(err)
		case !seen:
			t.gone[r.ID], t.ask = time.Now(), time.Now().Add(pause)
		case time.Since(first) >= pause:
			reason := "The commit " + r.BaseCommit[:min(len(r.BaseCommit), 12)] + " it was to go on from is neither in the project's repository nor in Reel's copy of its default branch. Give the task back to the autopilot to start it anew."
			l.log().Warn("a ready run is closed", "run", r.ID, "reason", reason)
			if err := l.Engine.Abandon(ctx, r.ID, reason); err != nil {
				return err
			}
			delete(t.gone, r.ID)
		}
	}
	return nil
}

// suspend suspends a project's autopilot with a reason that says what happened and what to do.
func (l *Leader) suspend(ctx context.Context, p nodes.Project, happened string, cause error, todo string) error {
	if ctx.Err() != nil {
		return nil
	}
	if cause != nil {
		why := cause.Error()
		for _, prefix := range []error{nodes.ErrRefused, nodes.ErrUnreadable, process.ErrInvalid, settings.ErrInvalid} {
			why = strings.ReplaceAll(why, prefix.Error()+": ", "")
		}
		happened += ": " + strings.ReplaceAll(why, "ship: ", "")
	}
	reason := string(artifacts.Redact([]byte(happened + ". " + todo + ", then resume the autopilot.")))
	l.log().Warn("the autopilot is suspended", "project", p.Path, "reason", reason)
	return l.Engine.SuspendAutopilot(ctx, p.ID, reason)
}

// sayHeld logs why nothing of a queue can be taken, once until that changes.
func (l *Leader) sayHeld(t *taker, p nodes.Project, held []string) {
	said := strings.Join(held, "; ")
	if said != t.held && said != "" {
		l.log().Info("nothing of the queue can be taken", "project", p.Path, "held", said)
	}
	t.held = said
}

// mendProcess says where the fix of a process has to be when nothing is fetched: a run starts from
// what Reel fetches from the forge, or else from what was last fetched, and never from what a person
// has checked out.
const mendProcess = "Put the fix in the default branch of origin and fetch it into this clone (commit it here when there is no origin)"

// passes reports a failure that goes by itself, so that the next try may succeed. Whatever else the
// forge or the setup answers, a kind added later or none at all included, a repeat would meet
// again, all night and with nobody looking.
func passes(kind executors.ErrorKind) bool {
	switch kind {
	case executors.Network, executors.ProviderLimit, executors.Timeout, executors.Cancelled:
		return true
	}
	return false
}
