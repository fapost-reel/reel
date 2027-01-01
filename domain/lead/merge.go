package lead

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/forge"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/process"
	"github.com/fapost-reel/reel/domain/reach"
	"github.com/fapost-reel/reel/domain/settings"
)

// The two ways a run that was to be merged ends.
const (
	PullMerged = nodes.PullMerged
	PullLeft   = nodes.PullLeft
)

// Merging comes after a run and is no stage of it: it holds no process, though the autopilot takes no
// new task into its place until it has ended, or without stops until a person is asked about it
// (nodes.PlacesTaken). All there is to know of it is read from the store, so a restart or a failed
// write loses nothing: what has no event yet is looked at again.
//
// A merge made by somebody else is found by watch.go where this wait is not.
//
// A manual run's pull request is merged only after a person's yes, and so is one of the autopilot
// that raises the version or cannot be told not to. With stops so is one that left a check to CI or
// that Reel did not check itself: a green CI does not say what it ran. Without stops such a one is merged
// once its checks pass, and what did not run here is recorded first. Where a person is asked, the forge
// is left alone until they answer, and after a yes the checks are looked at anew, for as long as after
// ship.
//
// A branch that fell behind its base, where the base's rules want it up to date, is brought up to
// date and its checks are waited for again. From then on the pull request is waited for by the new
// commit: a yes, a green look and a check that passed were about the one before. Neither an update
// nor the wait that follows it makes the limit longer.

// merging looks at what waits to be merged, at once and then every MergePoll, until ctx ends.
func (l *Leader) merging(ctx context.Context) {
	ticker := time.NewTicker(orElse(l.MergePoll, 30*time.Second))
	defer ticker.Stop()
	seen, asked := map[string]look{}, map[nodes.Unsent]int{}
	for ctx.Err() == nil {
		asked = l.resending(ctx, asked)
		due, err := l.due(ctx)
		if err != nil && ctx.Err() == nil {
			l.log().Error("what waits to be merged cannot be read", "error", err)
		}
		// Only the runs that are still due are kept, and a failed read makes every look the first.
		before := seen
		seen = map[string]look{}
		for _, d := range due {
			if ctx.Err() != nil {
				return
			}
			// A yes and a "Check again" begin a wait, and a look of the one before says nothing in it.
			key := d.run.ID + " " + d.pull.Answered.String()
			seen[key] = l.merge(ctx, d, before[key])
		}
		// A wait that a conversation held and that has just ended begins anew.
		l.release(ctx)
		// Asked anew each turn: what waits to be merged passes over a run that has been.
		l.closing(ctx)
		l.forget(ctx)
		var changes []nodes.FileChange
		if l.Publisher != nil {
			if changes, err = l.changes(ctx, nodes.ChangeWaiting); err != nil && ctx.Err() == nil {
				l.log().Error("what waits to be merged cannot be read", "error", err)
			}
		}
		for _, c := range changes {
			if ctx.Err() != nil {
				return
			}
			// A key of its own: no run is ever under it.
			key := "change " + c.ID
			seen[key] = l.mergeChange(ctx, c, before[key])
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// closing closes the tasks of the runs that were merged and takes back from ready those of runs that
// will not be. What could not be written now is asked about again at the next turn.
func (l *Leader) closing(ctx context.Context) {
	runs, err := l.Engine.Unclosed(ctx)
	if err != nil && ctx.Err() == nil {
		l.log().Error("which tasks are to be closed cannot be read", "error", err)
	}
	for _, run := range runs {
		if ctx.Err() != nil {
			return
		}
		// A task closed is said so, though the daemon stops in between.
		if err := l.Engine.CloseTask(context.WithoutCancel(ctx), run); err != nil {
			l.log().Warn("the task could not be closed yet", "run", run, "error", err)
		}
	}
	if runs, err = l.Engine.Unready(ctx); err != nil && ctx.Err() == nil {
		l.log().Error("which tasks are to be taken back cannot be read", "error", err)
	}
	for _, run := range runs {
		if ctx.Err() != nil {
			return
		}
		if err := l.Engine.ReopenTask(context.WithoutCancel(ctx), run); err != nil {
			l.log().Warn("the task could not be taken back yet", "run", run, "error", err)
		}
	}
}

// due is a completed run that was to be merged and has not said how that ended.
type due struct {
	run     nodes.Run
	root    string
	account string
	// now is the level that held for the run when this was read.
	now reach.Level
	// output is the digest of what ship wrote, shipped when its node ended.
	output  string
	shipped time.Time
	// manual says that a person started the run and is asked before any merge of it, pull how far the
	// question about one got.
	manual bool
	// oneYes says that their yes to sending was to the merge of that commit too.
	oneYes bool
	pull   nodes.PullStanding
	// left are the names of what its verification left to CI.
	left []string
	// named are the criteria that only a check of the pull request proves.
	named []artifacts.CIRow
	// open are the criteria that could not be proven here.
	open []nodes.OpenRow
	// own is what is known of the checks Reel ran itself.
	own nodes.OwnChecks
	// macOnly names the tests built for macOS alone that did not run here.
	macOnly []string
	// within is the project's wait for checks, freed when a release last let go of the merges: the
	// wait of what it held begins there.
	within time.Duration
	freed  time.Time
}

func (l *Leader) due(ctx context.Context) (out []due, err error) {
	err = l.Engine.Store.Read(ctx, func(tx nodes.Tx) error {
		runs, err := tx.Runs(nodes.RunFilter{Status: nodes.RunCompleted})
		if err != nil {
			return err
		}
		for _, r := range runs {
			if r.Reach != reach.Merge {
				continue
			}
			standing, err := nodes.PullOf(tx, r.ID)
			if err != nil {
				return err
			}
			if standing.Ended {
				continue
			}
			p, err := tx.Project(r.Project)
			if errors.Is(err, nodes.ErrNotFound) {
				continue
			} else if err != nil {
				return err
			}
			// Nothing of the forge is asked from a folder git is held off, or for a project without a yes.
			if p.Tampered != "" || p.Trust.Allows() != nil {
				continue
			}
			d := due{run: r, root: p.Path, account: p.Account, now: p.Reach, manual: !r.Mode.Autopilot(), pull: standing,
				within: time.Duration(p.ChecksWait) * time.Minute}
			if d.oneYes, err = nodes.OneYes(tx, r.ID, standing); err != nil {
				return err
			}
			if d.left, err = nodes.LeftOf(tx, r.ID); err != nil {
				return err
			}
			if d.named, err = nodes.NamedOf(tx, r.ID); err != nil {
				return err
			}
			if d.open, err = nodes.OpenOf(tx, r.ID); err != nil {
				return err
			}
			if d.own, err = nodes.OwnChecksOf(tx, r.ID); err != nil {
				return err
			}
			if d.macOnly, err = nodes.MacOnlyOf(tx, r.ID); err != nil {
				return err
			}
			made, err := tx.Nodes(r.ID)
			if err != nil {
				return err
			}
			at, output, err := sentBy(tx, made)
			if err != nil {
				return err
			}
			if at < 0 {
				continue
			}
			events, err := tx.RunEvents(nodes.EventFilter{Run: r.ID, Types: []string{"node." + string(nodes.NodeCompleted)}})
			if err != nil {
				return err
			}
			for _, e := range events {
				if e.Node == made[at].ID {
					d.shipped = e.RecordedAt
				}
			}
			d.output = output.Digest
			out = append(out, d)
		}
		return nil
	})
	return out, err
}

// asks reports whether a person is asked before pull is merged; held says that its last update raises
// the version, or that this is not known.
func (d due) asks(pull artifacts.PullRequestContent, held bool) bool {
	// A release raises the version by what it is, and the yes to its notes was to that.
	raised := pull.Version.Holds() && !(d.run.Release && d.oneYes)
	switch {
	case d.manual && !d.oneYes, raised, held:
		return true
	case d.run.Mode == nodes.AutopilotFree:
		return false
	}
	// With stops, work that Reel did not all check itself is the person's.
	return len(d.left) > 0 || !d.own.All() || len(d.open) > 0
}

// unrecorded reports whether something did not run here that the autopilot without stops records before
// it merges.
func (d due) unrecorded() bool {
	return d.run.Mode == nodes.AutopilotFree && (len(d.left) > 0 || !d.own.All() || len(d.macOnly) > 0 || len(d.open) > 0)
}

// unask takes back the question about a merge that would not be asked now, such as one of before the
// rule changed. What was sent that cannot be read leaves the question.
func (l *Leader) unask(ctx context.Context, d due) {
	content, err := l.Engine.Content.Get(ctx, d.output)
	var pull artifacts.PullRequestContent
	if err == nil {
		pull, err = artifacts.ParsePullRequest(content)
	}
	n := len(d.pull.Updates)
	if err != nil || d.asks(pull, n > 0 && d.pull.Updates[n-1].Held) || ctx.Err() != nil {
		return
	}
	if err := l.Engine.Unask(context.WithoutCancel(ctx), d.run.ID, d.pull.Commit); err != nil {
		l.log().Error("the question about a merge could not be taken back", "run", d.run.ID, "error", err)
	}
}

// required are the names of the checks that have to pass before the run's pull request is merged.
func (d due) required() (out []string) {
	for _, row := range d.named {
		if !slices.Contains(out, row.Check) {
			out = append(out, row.Check)
		}
	}
	return out
}

// resolves reports whether a conflict of the run's pull request is taken up by another run, which a
// route with no reader for the resolution never is.
func (d due) resolves() bool { return !d.manual && !d.run.Release && d.run.Route.HasReReview() }

// notProven is why a pull request is left open whose named check did not pass.
func notProven(check string, named []artifacts.CIRow) string {
	var what []string
	for _, row := range named {
		if row.Check == check {
			what = append(what, row.What)
		}
	}
	return "`" + check + "` did not pass on this commit, so " + strings.Join(what, ", ") + " is not proven"
}

// look is what one look at a pull request came to that the next one has to know; "" is anything else.
type look string

const (
	green   look = "green"
	blocked look = "blocked"
	// tried is a green look whose merge did not settle.
	tried  look = "tried"
	behind look = "behind"
	// silent is a look the forge did not answer.
	silent look = "silent"
	// underway is a look that found the forge merging.
	underway look = "underway"
	// conflicted is a look that found a conflict with the base, which no run has taken up yet.
	conflicted look = "conflicted"
)

// told reports whether the forge answered with something that would settle the pull request at a
// second look.
func (k look) told() bool { return k != "" && k != silent }

// merge is one look at one pull request of a run: it writes how the wait ended, merges, or leaves it
// for the next look.
func (l *Leader) merge(ctx context.Context, d due, before look) look {
	if d.pull.Held {
		return l.heldBack(ctx, d, before)
	}
	// Nothing is merged, and no limit runs out, while somebody talks about the run.
	if l.Talking(d.run.ID) {
		return ""
	}
	// While it is a person who is waited for, the forge is not asked about.
	if d.pull.Waits() {
		switch {
		case d.now != reach.Merge:
			l.ended(ctx, d.run.ID, false, lowered)
		case d.run.Mode == nodes.AutopilotFree:
			l.unask(ctx, d)
		}
		return ""
	}
	// Nothing else is merged while a release is under way, and no limit runs out meanwhile.
	if !d.run.Release {
		held, ended := l.heldNow(ctx, d.run.Project, d.within)
		if held {
			return ""
		}
		d.freed = ended
	}
	content, err := l.Engine.Content.Get(ctx, d.output)
	var pull artifacts.PullRequestContent
	if err == nil {
		pull, err = artifacts.ParsePullRequest(content)
	}
	// What was sent is what a merge is proved by, whatever updates join it later.
	sent := pull
	w := l.waitFor(ctx, d)
	// After an update the branch holds its commit and no longer the one that was sent.
	var last nodes.PullUpdate
	if n := len(d.pull.Updates); n > 0 {
		last = d.pull.Updates[n-1]
		w.previous, w.updates = pull.Commit, d.pull.Tries
		if n > 1 {
			w.previous = d.pull.Updates[n-2].Commit
		}
		pull.Commit = last.Commit
		w.quiet = min(w.quiet, l.Engine.Now().Sub(last.At))
	}
	// A release's branch is never brought up to date: its notes would not tell what joined it.
	w.renews = !d.run.Release
	w.resolves = d.resolves()
	if err != nil {
		l.log().Error("what a run sent cannot be read", "run", d.run.ID, "error", err)
		if w.over() {
			l.ended(ctx, d.run.ID, false, "what was sent cannot be read, so it was not merged")
		}
		return ""
	}
	// A run that went no further than a branch has nothing to merge, and says so: until then it keeps
	// its place in the autopilot.
	if pull.Number == 0 {
		l.ended(ctx, d.run.ID, false, "no "+l.Outbox.Words(ctx, d.root).Request+" was opened")
		return ""
	}
	state, err := l.Outbox.State(ctx, d.root, d.account, pull, d.required())
	if ctx.Err() != nil {
		return ""
	}
	if err != nil && d.now == reach.Merge {
		l.log().Warn("the pull request cannot be asked about", "run", d.run.ID, "error", err)
	}
	var proof forge.Ending
	if err == nil && state.Merged {
		proof, err = l.proof(ctx, d, sent)
	}
	w.commit, w.named = pull.Commit, d.named
	v := judge(w, state, err, before)
	// Before the end is written, so that the journal says of which checks it speaks.
	if err == nil && v.act != leave {
		l.sawChecks(ctx, d.run.ID, state)
	}
	switch v.act {
	case end:
		if v.merged {
			l.landed(ctx, d.run.ID, proof)
		} else {
			if d.run.Release && (v.reason == isBehind || v.reason == conflicts) {
				v.reason = nodes.LeftMoved
			}
			l.ended(ctx, d.run.ID, false, v.reason)
		}
	case mergeIt:
		if d.pull.Yes.IsZero() && d.asks(pull, last.Held) {
			l.ask(ctx, d.run.ID, pull.Commit)
			// The looks after the yes are counted anew.
			return ""
		}
		if d.unrecorded() {
			// Nothing is merged without its record: the next look tries again.
			if err := l.Engine.RecordUnchecked(context.WithoutCancel(ctx), d.run.ID, pull.Commit); err != nil {
				l.log().Error("what did not run here could not be written, so nothing is merged yet", "run", d.run.ID, "error", err)
				return before
			}
		}
		l.mergeNow(ctx, d, pull)
	case renew:
		base, recorded := "", ""
		// The update is recorded and the branch does not hold it: it is done again as it was.
		if state.Head != pull.Commit {
			base, recorded, pull.Commit = last.Base, pull.Commit, w.previous
		}
		return l.update(ctx, d, pull, state.Base, base, recorded, v.next, w.over() && before == conflicted)
	}
	return v.next
}

// waitFor is the wait for the pull request of a run. What a person took to answer, or to have it
// looked at again, is no part of it.
func (l *Leader) waitFor(ctx context.Context, d due) wait {
	since := d.shipped
	if !d.pull.Answered.IsZero() {
		since = d.pull.Answered
	}
	if d.freed.After(since) {
		since = d.freed
	}
	w := l.waiting(d.within, since, d.now)
	w.words = func() forge.Words { return l.Outbox.Words(ctx, d.root) }
	return w
}

// heldBack ends the wait of a pull request a person held. The forge is asked first, however long it is
// silent: a merge whose answer was lost may have gone through. What does not go by itself, a fault of
// the setup or a level that was lowered, ends the wait too, or the run would keep its place for good.
func (l *Leader) heldBack(ctx context.Context, d due, before look) look {
	content, err := l.Engine.Content.Get(ctx, d.output)
	var pull artifacts.PullRequestContent
	if err == nil {
		pull, err = artifacts.ParsePullRequest(content)
	}
	switch {
	case err != nil:
		l.log().Error("what a run sent cannot be read", "run", d.run.ID, "error", err)
		l.ended(ctx, d.run.ID, false, youHeld)
		return ""
	case pull.Number == 0:
		l.ended(ctx, d.run.ID, false, "no "+l.Outbox.Words(ctx, d.root).Request+" was opened")
		return ""
	}
	state, err := l.Outbox.State(ctx, d.root, d.account, pull, nil)
	var proof forge.Ending
	if err == nil && state.Merged {
		proof, err = l.proof(ctx, d, pull)
	}
	switch {
	case ctx.Err() != nil:
		return ""
	case errors.Is(err, forge.ErrMerging):
		v := l.waitFor(ctx, d).underway(before)
		if v.act == end {
			l.ended(ctx, d.run.ID, false, v.reason)
		}
		return v.next
	// A forge that will not merge it has not.
	case errors.Is(err, forge.ErrRefused):
		l.ended(ctx, d.run.ID, false, youHeld)
	case err != nil:
		l.log().Warn("the pull request cannot be asked about", "run", d.run.ID, "error", err)
		var fault interface{ Fault() executors.Failure }
		lasting := errors.As(err, &fault) && !passes(fault.Fault().Kind)
		if before == silent && (lasting || d.now != reach.Merge) {
			l.ended(ctx, d.run.ID, false, fmt.Sprintf(unasked, l.Outbox.Words(ctx, d.root).Service))
		}
		return silent
	case state.Merged:
		l.landed(ctx, d.run.ID, proof)
	default:
		l.ended(ctx, d.run.ID, false, youHeld)
	}
	return ""
}

// proof asks what was merged, once the forge says that a pull request is. pull names the commit the
// run sent. A forge that no longer says it is merged is asked again.
func (l *Leader) proof(ctx context.Context, d due, pull artifacts.PullRequestContent) (forge.Ending, error) {
	end, err := l.Outbox.Ending(ctx, d.root, d.account, pull)
	if err == nil && !end.Merged {
		err = errors.New("lead: the forge shows the pull request as merged and as not merged")
	}
	return end, err
}

// landed writes what a merge found on the forge comes to: the run's work is in, or that is not known.
func (l *Leader) landed(ctx context.Context, run string, end forge.Ending) {
	if !end.Holds {
		l.ended(ctx, run, false, unproven)
		return
	}
	if ctx.Err() != nil {
		return
	}
	if err := l.Engine.Landed(context.WithoutCancel(ctx), run, end.At); err != nil {
		l.log().Error("that a pull request is merged could not be written", "run", run, "error", err)
	}
}

// update brings the branch of a run's pull request, which holds pull.Commit, up to date with into.
// base and recorded are those of an update that is done again, "" of a new one. A conflict is taken up
// by another run where that may be. What it does not settle is for the next look, which next says: a
// conflict that stands stays known, and with last no further look waits for it.
func (l *Leader) update(ctx context.Context, d due, pull artifacts.PullRequestContent, into, base, recorded string, next look, last bool) look {
	// With the gate shut the next look does it.
	leave, err := l.Engine.Enter(ctx, nodes.Work{Kind: nodes.WorkUpdate, Run: d.run.ID})
	if err != nil {
		return next
	}
	defer leave()
	record := func(commit, base string, held bool) error {
		// Asked right before the push, as before a merge.
		to, _, _, err := l.Engine.Sending(ctx, d.run.ID)
		switch {
		case err != nil:
			return err
		case to != reach.Merge:
			return fmt.Errorf("%w: %s", errMeanwhile, lowered)
		case recorded != "" && commit != recorded:
			return fmt.Errorf("%w: the commit cannot be built again as it was recorded: has the name or e-mail git commits under changed?", forge.ErrRefused)
		}
		return l.Engine.UpdatePull(ctx, d.run.ID, pull.Commit, commit, base, held)
	}
	err = l.Outbox.Update(ctx, d.root, d.account, pull, into, base, record)
	switch {
	case err == nil || ctx.Err() != nil:
		return ""
	case errors.Is(err, forge.ErrConflict):
		if d.resolves() {
			return l.resolve(ctx, d, pull, into, last)
		}
		l.ended(ctx, d.run.ID, false, conflicts)
		return ""
	case errors.Is(err, nodes.ErrRefused) && d.pull.Tries >= nodes.MaxPullUpdates:
		l.ended(ctx, d.run.ID, false, behindAgain(d.pull.Tries))
		return ""
	case errors.Is(err, forge.ErrRefused), lasting(err):
		l.ended(ctx, d.run.ID, false, "its branch could not be brought up to date: "+cause(err))
		return ""
	}
	// A hold or a lowered level ends the wait in the person's own words at the next look.
	if last && (errors.Is(err, errMeanwhile) || errors.Is(err, nodes.ErrRefused)) {
		return next
	}
	if last {
		l.ended(ctx, d.run.ID, false, nodes.ConflictIn(nil)+": "+cause(err))
		return ""
	}
	l.log().Warn("the branch could not be brought up to date", "run", d.run.ID, "error", err)
	// A conflict that was seen is still there as far as anybody knows.
	if next == conflicted {
		return next
	}
	return ""
}

// lasting reports a fault of the setup, or a push that a rule of the forge refuses: either would meet
// the same again.
func lasting(err error) bool {
	var fault interface{ Fault() executors.Failure }
	return !errors.Is(err, forge.ErrUnknown) && errors.As(err, &fault) &&
		(fault.Fault().Kind == executors.Validation || fault.Fault().Kind == executors.Configuration)
}

// cause is an error as the reason of an end says it.
func cause(err error) string {
	said := err.Error()
	for _, port := range []string{forge.ErrRefused.Error() + ": ", nodes.ErrRefused.Error() + ": ", "ship: "} {
		said = strings.TrimPrefix(said, port)
	}
	return string(artifacts.Redact([]byte(said)))
}

func behindAgain(updates int) string {
	return fmt.Sprintf("%s again after it was brought up to date %d times", isBehind, updates)
}

const (
	lowered   = nodes.LeftLowered
	conflicts = "it conflicts with its base branch"
	isBehind  = "it is behind its base branch"
	youHeld   = nodes.LeftHeld
	// The page tells an end by these first words from one that is certain.
	unasked  = nodes.LeftUnasked
	unproven = nodes.LeftUnproven
)

// wait is what a look judges a pull request by.
type wait struct {
	// named are the criteria that wait for a check, whose names the look was asked about.
	named []artifacts.CIRow
	// commit is the one the branch is to hold, previous the one it held before the last update, "" when
	// there was none, level the project's level when the look began.
	commit, previous string
	level            reach.Level
	// renews says that a branch that fell behind is brought up to date, updates how often it was, and
	// resolves that a conflict is taken up by another run.
	renews   bool
	resolves bool
	updates  int
	// quiet is since commit has been waited for.
	quiet time.Duration
	// waited is since the pull request is waited for, within how long it may be, noChecks after how
	// long with no check at all it is taken that none runs.
	waited, within, noChecks time.Duration
	// unchecked says that a pull request on which no check runs is merged all the same: the person
	// saw everything it changes.
	unchecked bool
	// words are those of the forge, asked only where a reason names it.
	words func() forge.Words
}

func (w wait) over() bool { return w.waited >= w.within }

// mergesFor is how long past the limit a forge that is merging is asked how it ended.
const mergesFor = 10 * time.Minute

// underway is what a look comes to that found the forge merging.
func (w wait) underway(before look) verdict {
	if before == underway && w.waited >= w.within+mergesFor {
		return over(w.words().Service + nodes.LeftStillMerging)
	}
	return verdict{next: underway}
}

func (l *Leader) waiting(within time.Duration, since time.Time, level reach.Level) wait {
	waited := l.Engine.Now().Sub(since)
	return wait{level: level, waited: waited, quiet: waited,
		within:   orElse(l.MergeWithin, orElse(within, settings.DefaultChecksWait*time.Minute)),
		noChecks: orElse(l.MergeNoChecks, 2*time.Minute)}
}

// verdict is what a look comes to: nothing yet, the end of the wait, the merge, or an update of the branch.
type verdict struct {
	act    action
	merged bool
	reason string
	// next is what the next look has to know of this one.
	next look
}

type action int

const (
	leave action = iota
	end
	mergeIt
	// renew brings the branch up to date with its base.
	renew
)

func over(reason string) verdict { return verdict{act: end, reason: reason} }

// judge is the one decision about a pull request that is to be merged, whatever opened it. That it is
// green, behind or blocked counts at the second look in a row: a check that waits for another one is listed
// only after that one has ended. The limit ends a wait for what does not come. It never beats a pull
// request that is green: a daemon that was stopped or a machine that slept past it looks as at any
// other time.
func judge(w wait, state forge.State, err error, before look) verdict {
	tooLate := "it could not be merged within " + span(w.within)
	switch {
	// Reel's own request may be what it carries out: neither the level nor the limit makes that undone.
	case errors.Is(err, forge.ErrMerging):
		return w.underway(before)
	case err != nil && w.level != reach.Merge:
		return over(lowered)
	// A forge that says it will not is not asked again.
	case errors.Is(err, forge.ErrRefused):
		return over(refusal(err))
	case err != nil:
		// One is not enough: a machine that has just woken up has no network yet.
		if w.over() && before == silent {
			return verdict{act: end, reason: w.words().Service + nodes.LeftNotAsked, next: silent}
		}
		return verdict{next: silent}
	case state.Merged:
		return verdict{act: end, merged: true}
	case state.Closed:
		return over("the " + w.words().Request + " was closed")
	case state.Draft:
		return over("the " + w.words().Request + " is a draft")
	case state.Head != w.commit:
		switch {
		case w.previous == "" || state.Head != w.previous:
			return over("the branch holds another commit than the one that was verified")
		case w.level != reach.Merge:
			return over(lowered)
		case w.over():
			return over(tooLate)
		}
		return verdict{act: renew}
	case w.level != reach.Merge:
		return over(lowered)
	case state.Conflict && !w.resolves:
		return over(conflicts)
	// A clean update may settle it, and else another run does: the limit of updates and that of the wait
	// are not asked here, so that what ends it names the conflict.
	case state.Conflict:
		return verdict{act: renew, next: conflicted}
	case state.Failed > 0:
		return over("a check failed")
	// The forge may say of a conflict that it found before only that the branch is behind.
	case state.Behind && before == conflicted:
		return verdict{act: renew, next: conflicted}
	// Before the checks are waited for: those of a commit that cannot be merged need not end, and
	// waiting for them could leave too little time for the next one's.
	case state.Behind:
		// One look may be of a forge that has not caught up with an update.
		if before != behind && !(w.over() && before.told()) {
			return verdict{next: behind}
		}
		switch {
		case !w.renews:
			return over(isBehind)
		case w.updates >= nodes.MaxPullUpdates:
			return over(behindAgain(w.updates))
		case w.over():
			return over(tooLate)
		}
		return verdict{act: renew}
	// A named check is the proof of a criterion: without it nothing is merged and nobody is asked.
	case len(state.Missing) > 0:
		if w.over() {
			return over(notProven(state.Missing[0], w.named))
		}
	case state.Passed == 0 && state.Pending == 0 && (!w.unchecked || w.quiet < w.noChecks):
		if !w.unchecked && w.quiet >= w.noChecks {
			return over("no check ran")
		}
	case state.Pending > 0:
		if w.over() {
			return over(tooLate)
		}
	case state.Blocked:
		// One look may be of a forge that has not made up its mind. Past the limit another answer before
		// it will do, or a pull request that flips between two of them would never end; a look the
		// forge did not answer says nothing of it.
		if before == blocked || w.over() && before.told() {
			return verdict{act: end, reason: "the repository asks for a review or another rule", next: blocked}
		}
		return verdict{next: blocked}
	case before != green && before != tried:
		return verdict{next: green}
	// The look after a merge that did not answer found it not merged. It is asked for again only while
	// there is time.
	case before == tried && w.over():
		return over(tooLate)
	default:
		return verdict{act: mergeIt, next: tried}
	}
	return verdict{}
}

// movedOn reports whether the default branch holds anything after the commit, as the forge gives it
// in this very call. An error says that it is not known, which is never "nothing".
func (l *Leader) movedOn(ctx context.Context, root, account, commit string) (bool, error) {
	if l.Bases == nil {
		return false, errors.New("this Reel cannot ask the forge for the default branch")
	}
	tip, err := l.Bases.Fresh(ctx, root, account)
	if err != nil {
		return false, err
	}
	return tip != commit, nil
}

// mergeNow merges, unless the level was lowered while the forge was asked. Whatever the answer does
// not settle is for the next look, which asks how the pull request stands before anything else.
func (l *Leader) mergeNow(ctx context.Context, d due, pull artifacts.PullRequestContent) {
	// The forge is asked about a release's branch first: what can change while it answers, the level and
	// a person's hold, is asked after it, and nothing slow comes between them and the merge.
	if d.run.Release {
		switch moved, err := l.movedOn(ctx, d.root, d.account, d.run.BaseCommit); {
		case ctx.Err() != nil:
			return
		case err != nil:
			l.log().Warn("a release is not merged: it is not known what its branch holds", "run", d.run.ID, "error", err)
			return
		case moved:
			l.ended(ctx, d.run.ID, false, nodes.LeftMoved)
			return
		}
	}
	to, _, _, err := l.Engine.Sending(ctx, d.run.ID)
	if err != nil || ctx.Err() != nil {
		return
	}
	if to != reach.Merge {
		return
	}
	// With the gate shut the next look does it.
	leave, err := l.Engine.Enter(ctx, nodes.Work{Kind: nodes.WorkMerge, Run: d.run.ID})
	if err != nil {
		return
	}
	defer leave()
	// Asked right before the merge, as the level is.
	var standing nodes.PullStanding
	if err := l.Engine.Store.Read(ctx, func(tx nodes.Tx) (err error) {
		standing, err = nodes.PullOf(tx, d.run.ID)
		return err
	}); err != nil || standing.Held || standing.Ended || l.Talking(d.run.ID) {
		return
	}
	// A release may have been pressed since the look began.
	if !d.run.Release {
		if held, _ := l.heldNow(ctx, d.run.Project, d.within); held {
			return
		}
	}
	switch err := l.Outbox.Merge(ctx, d.root, d.account, pull, d.required()); {
	case err == nil:
		l.ended(ctx, d.run.ID, true, "")
	// Nothing ends here: the next look sees the conflict.
	case errors.Is(err, forge.ErrConflict):
		l.log().Warn("the merge met a conflict", "run", d.run.ID, "error", err)
	case errors.Is(err, forge.ErrRefused):
		// What was refused may be a check that turned red since the look.
		if state, again := l.Outbox.State(ctx, d.root, d.account, pull, nil); again == nil {
			l.sawChecks(ctx, d.run.ID, state)
		}
		l.ended(ctx, d.run.ID, false, l.Outbox.Words(ctx, d.root).Service+" refused to merge it: "+refusal(err))
	default:
		l.log().Warn("the merge did not answer", "run", d.run.ID, "error", err)
	}
}

// sawChecks records the checks a look saw. Nothing is decided by the record, so one that cannot be
// written changes nothing.
func (l *Leader) sawChecks(ctx context.Context, run string, state forge.State) {
	if ctx.Err() != nil || state.Passed+state.Failed+state.Pending == 0 {
		return
	}
	if err := l.Engine.SawChecks(context.WithoutCancel(ctx), run, state); err != nil {
		l.log().Warn("what the checks of a pull request say could not be written", "run", run, "error", err)
	}
}

// refusal is why a forge refused, without the words of the port.
func refusal(err error) string { return strings.TrimPrefix(err.Error(), forge.ErrRefused.Error()+": ") }

// ask asks the person whether the pull request of their run is merged.
func (l *Leader) ask(ctx context.Context, run, commit string) {
	if ctx.Err() != nil {
		return
	}
	if err := l.Engine.AskMerge(context.WithoutCancel(ctx), run, commit); err != nil {
		l.log().Error("that the checks passed could not be written", "run", run, "error", err)
	}
}

func (l *Leader) ended(ctx context.Context, run string, merged bool, reason string) {
	// A daemon that stops writes nothing: the next one looks again.
	if ctx.Err() != nil {
		return
	}
	if err := l.Engine.Pull(context.WithoutCancel(ctx), run, merged, reason); err != nil {
		l.log().Error("how a merge ended could not be written", "run", run, "error", err)
	}
}

// span is a duration as a reason says it.
func span(d time.Duration) string {
	if d >= time.Minute && d%time.Minute == 0 {
		return fmt.Sprintf("%d minutes", int(d/time.Minute))
	}
	return d.String()
}

// sentBy is the node of ship among those of a run that sent its work, -1 when none did, with what it
// wrote. A refusal of the project's scripts sent nothing.
func sentBy(tx nodes.Tx, made []nodes.Node) (int, artifacts.Envelope, error) {
	for i, n := range made {
		if n.Stage != process.Ship || n.Output == "" {
			continue
		}
		output, err := tx.Artifact(n.Output)
		if err != nil || output.Kind == artifacts.PullRequest {
			return i, output, err
		}
	}
	return -1, artifacts.Envelope{}, nil
}
