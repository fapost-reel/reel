package nodes

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/fapost-reel/reel/domain/journal"
	"github.com/fapost-reel/reel/domain/process"
	"github.com/fapost-reel/reel/domain/reach"
)

// The two ways a run that was to be merged ends.
const (
	PullMerged = "pull.merged"
	PullLeft   = "pull.left"
)

// PullReady is written when the checks passed and a person is asked whether to merge. Its reason
// is the commit they are asked about.
const PullReady = "pull.ready"

// PullUpdated is written before the branch of a pull request is brought up to date. Its reason is
// "<commit> <base>", with " held" when a person has to say yes to merging the commit.
const PullUpdated = "pull.update"

// PullAgain is written when a pull request that was left open is looked at again: the wait begins anew.
// Its actor is the person who asked for it, or the autopilot where Reel does so by itself.
const PullAgain = "pull.again"

// What is written when a person switches the autopilot of a project or changes its level.
const (
	autopilotSwitched = "autopilot.switched"
	reachChanged      = "project.reach"
)

// pullLooks follows an end at which Reel means to look again by itself. An end of before Reel did so has
// none: the person was told then that it is theirs.
const pullLooks = "pull.looks"

// PullOpened is written when ship ends with a pull request, once for a run. Its reason is the
// address.
const PullOpened = "pull.opened"

// PullUnwatched ends the watch of a pull request that was not found merged with the run's work. Its
// reason says why.
const PullUnwatched = "pull.unwatched"

// PullsWatched is written once, when Reel first watches pull requests it does not merge: a merge the
// forge dates before it is older than the watch. It stands under no project.
const PullsWatched = "pull.watching"

// sentNearer ends the wait of a run whose work was sent while the level of its project was nearer than
// Merge. No later level and no press takes it back.
const sentNearer = "the level of the project was no longer Merge when the work was sent"

// The reasons of pull.left that more than their reader depends on.
const (
	// LeftLowered, LeftHeld and LeftChosen are a person's own word.
	LeftLowered = "the level of the project is no longer Merge"
	LeftHeld    = "you held it"
	LeftChosen  = "it was left open, as you chose"
	// LeftUnasked, LeftHeldUnsure and LeftUnproven begin with what the page tells an end by that is not certain.
	LeftUnasked    = maybeMerged + ": you held it, and %s could not be asked"
	LeftHeldUnsure = maybeMerged + ": you held it while Reel was to look again"
	LeftUnproven   = maybeMerged + ": what was merged does not hold the commit Reel sent, or went into another branch"
	// LeftStillMerging and LeftNotAsked follow the name of the forge.
	LeftStillMerging = " was still merging it when Reel stopped waiting: look there"
	LeftNotAsked     = " could not be asked"

	// LeftTooLate and LeftBehind begin theirs.
	LeftTooLate = "it could not be merged within "
	LeftBehind  = "it is behind its base branch"

	// LeftMoved ends the merge of a release whose notes no longer tell all that is on the branch.
	LeftMoved = "more was merged into the default branch after the notes"

	maybeMerged = "it may have been merged"
	leftClosed  = " was closed"
)

// MayBeMerged reports whether an end of a merge leaves it open that it went through.
func MayBeMerged(reason string) bool {
	return strings.HasPrefix(reason, maybeMerged) || strings.HasSuffix(reason, LeftStillMerging) || strings.HasSuffix(reason, LeftNotAsked)
}

// MaxPullUpdates is how often the branch of one run's pull request is brought up to date: a default
// branch that never rests must not keep a run updating for ever.
const MaxPullUpdates = 3

// PullUpdate is a commit that was made to bring the branch of a pull request up to date.
type PullUpdate struct {
	// Commit joins the one before with Base, a commit of the default branch.
	Commit, Base string
	// Held says that it raises the version, or that this is not known.
	Held bool
	At   time.Time
}

// UpdatePull records that the branch of a run's pull request, which holds from, is to hold commit.
// It comes before the push, so that whatever the push came to is known for Reel's own. The same
// record again writes nothing.
func (e *Engine) UpdatePull(ctx context.Context, run, from, commit, base string, held bool) error {
	refused := func(why string) error { return fmt.Errorf("%w: %s", ErrRefused, why) }
	for _, word := range []string{commit, base} {
		if len(strings.Fields(word)) != 1 || strings.Fields(word)[0] != word {
			return refused("the update names no commit")
		}
	}
	return e.write(ctx, journal.Reel, func(c *change) error {
		r, err := c.Run(run)
		if err != nil {
			return err
		}
		p, err := PullOf(c, run)
		if err != nil {
			return err
		}
		n := len(p.Updates)
		switch {
		case p.Ended:
			return refused("the wait for the merge has ended")
		case p.Held:
			return refused("the merge is held")
		case n > 0 && p.Updates[n-1].Commit == commit && p.Updates[n-1].Base == base:
			return nil
		case n > 0 && p.Updates[n-1].Commit != from:
			return refused("the branch was brought up to date since")
		case p.Tries >= MaxPullUpdates:
			return refused("the branch was brought up to date as often as it may be")
		}
		reason := commit + " " + base
		if held {
			reason += " held"
		}
		return c.event(runScope(&r), PullUpdated, reason)
	})
}

// Pull records how the pull request of a run that was to be merged ended: merged, or left open
// with the reason. The first word stands, until it is looked at again.
func (e *Engine) Pull(ctx context.Context, run string, merged bool, reason string) error {
	kind := PullLeft
	if merged {
		kind = PullMerged
	}
	return e.write(ctx, journal.Reel, func(c *change) error {
		r, err := c.Run(run)
		if err != nil {
			return err
		}
		if p, err := PullOf(c, run); err != nil || p.Ended {
			return err
		}
		if err := c.event(runScope(&r), kind, reason); err != nil {
			return err
		}
		if merged {
			return toClose(c, r)
		}
		p, err := PullOf(c, run)
		if err != nil {
			return err
		}
		left, ok, err := LeftPullOf(c, r, p)
		if err != nil || !ok {
			return err
		}
		if at, _, err := mayLook(c, r, p, left); err != nil || at.IsZero() {
			return err
		}
		return c.event(runScope(&r), pullLooks, "")
	})
}

// Landed records that the pull request of a run is found merged on the forge, whoever merged it, at
// the time the forge says: the end of ship, the earliest it can be, when it says none. It is written
// once, whatever other end the run has.
func (e *Engine) Landed(ctx context.Context, run string, at time.Time) error {
	return e.write(ctx, journal.Reel, func(c *change) error {
		r, err := c.Run(run)
		if err != nil {
			return err
		}
		if _, done, err := eventOf(c, run, PullMerged); err != nil || done {
			return err
		}
		// A look that began before the request was handed over: its merge is the next run's to record.
		last, _, err := eventOf(c, run, PullUnwatched)
		if err != nil || last.Reason == HandedOver {
			return err
		}
		if at.IsZero() {
			if at, err = shippedAt(c, run); err != nil {
				return err
			}
		}
		if at.IsZero() || at.After(c.now) {
			at = c.now
		}
		if err := c.AppendEvent(journal.Event{Scope: runScope(&r), Type: PullMerged, Actor: journal.Reel,
			OccurredAt: at.UTC(), RecordedAt: c.now}); err != nil {
			return err
		}
		if err := toClose(c, r); err != nil {
			return err
		}
		return c.dropResolution(r, "the pull request was merged before its resolution was recorded")
	})
}

// toClose says with the merge of a run a person started that Reel closes its task; that of an
// autopilot run needs no saying.
func toClose(c *change, r Run) error {
	if r.Mode.Autopilot() {
		return nil
	}
	return c.event(runScope(&r), TaskToClose, "")
}

// shippedAt is when the node of ship ended, zero when the run has none.
func shippedAt(tx Tx, run string) (at time.Time, err error) {
	made, err := tx.Nodes(run)
	if err != nil {
		return at, err
	}
	events, err := tx.RunEvents(EventFilter{Run: run, Types: []string{"node." + string(NodeCompleted)}})
	for _, e := range events {
		for _, n := range made {
			if n.Stage == process.Ship && e.Node == n.ID {
				at = e.RecordedAt
			}
		}
	}
	return at, err
}

// Unwatch ends the watch of the pull request of a run for the reason: it was closed, or what was
// merged is not known to hold the run's work. A run that is asked about the merge is left open with
// it, or it would keep its place. Nothing is written of a pull request that is merged or that the
// wait for the merge looks at.
func (e *Engine) Unwatch(ctx context.Context, run, reason string) error {
	return e.write(ctx, journal.Reel, func(c *change) error {
		r, err := c.Run(run)
		if err != nil {
			return err
		}
		p, err := PullOf(c, run)
		if err != nil || p.Unwatched || p.Ended && !p.Left || r.Reach == reach.Merge && !p.Ended && !p.Waits() {
			return err
		}
		if p.Waits() {
			if err := c.event(runScope(&r), PullLeft, reason); err != nil {
				return err
			}
		}
		if err := c.event(runScope(&r), PullUnwatched, reason); err != nil {
			return err
		}
		return c.dropResolution(r, reason)
	})
}

// BeginWatch records, once, since when pull requests are watched.
func (e *Engine) BeginWatch(ctx context.Context) error {
	return e.write(ctx, journal.Reel, func(c *change) error {
		said, err := c.RunEvents(EventFilter{Types: []string{PullsWatched}, Limit: 1})
		if err != nil || len(said) > 0 {
			return err
		}
		return c.event(journal.Scope{}, PullsWatched, "")
	})
}

// CheckAgain is a person's word to look again at the pull request of a run that was left open: the
// wait begins anew, by the same rules. left is the number of the end they were shown.
func (e *Engine) CheckAgain(ctx context.Context, run string, left int64) error {
	return e.checkAgain(ctx, run, left, false)
}

// LetGo is CheckAgain at the end of a conversation that held the merge. That is no press: without stops it is
// refused where something else made the pull request the person's since the hold.
func (e *Engine) LetGo(ctx context.Context, run string, left int64) error {
	return e.checkAgain(ctx, run, left, true)
}

func (e *Engine) checkAgain(ctx context.Context, run string, left int64, talked bool) error {
	refused := func(why string) error { return fmt.Errorf("%w: %s", ErrRefused, why) }
	return e.write(ctx, journal.Person, func(c *change) error {
		r, err := c.Run(run)
		if err != nil {
			return err
		}
		if err := trusted(c, r.Project, ""); err != nil {
			return err
		}
		p, err := PullOf(c, run)
		if err != nil {
			return err
		}
		if !p.Left || p.End != left {
			return refused("the pull request was not left open as it was shown")
		}
		if talked && r.Mode == AutopilotFree {
			held, _, err := eventOf(c, run, pullHeld)
			if err != nil {
				return err
			}
			if theirs, err := theirsSince(c, r, held.Seq); err != nil || theirs {
				return errors.Join(err, refused("the level, the autopilot, the trust or files of git changed during the conversation, so press \"Check again\" to have it merged"))
			}
		}
		ends, err := c.RunEvents(EventFilter{Run: run, Types: []string{PullLeft}, Limit: 1})
		if err != nil {
			return err
		}
		runs, err := c.Runs(RunFilter{Project: r.Project, Task: r.Task})
		if err != nil {
			return err
		}
		why, err := againRefused(c, r, ends[0].Reason, runs)
		if err != nil {
			return err
		}
		if why != "" {
			return refused(why)
		}
		return c.event(runScope(&r), PullAgain, "")
	})
}

// againRefused says why a pull request left open for the reason is not looked at again, "" when it is.
// runs are those of the run's task.
func againRefused(tx Tx, r Run, reason string, runs []Run) (string, error) {
	if reason == sentNearer {
		return "the work was sent while the level of the project was not Merge, so Reel does not merge it", nil
	}
	project, err := tx.Project(r.Project)
	if err != nil {
		return "", err
	}
	if to, _ := reach.Effective(r.Reach, project.Reach); to != reach.Merge {
		return "the level of the project is not Merge", nil
	}
	if last, err := LastCounted(tx, runs); err != nil || last.ID != r.ID {
		return "the task has a later run", err
	}
	// The autopilot would take the task anew, and both pull requests would be merged.
	if given, err := (&change{Tx: tx}).returned(runs); err != nil || given {
		return "the task was given back to the autopilot", err
	}
	return "", nil
}

// TakesCheckAgain says whether "Check again" would be taken for the pull request of a run that was left
// open for the reason.
func TakesCheckAgain(tx Tx, r Run, reason string) (bool, error) {
	runs, err := tx.Runs(RunFilter{Project: r.Project, Task: r.Task})
	if err != nil {
		return false, err
	}
	why, err := againRefused(tx, r, reason, runs)
	return why == "", err
}

// LeftPull is a pull request that was sent, that Reel stopped leading and that is still open as far as
// it knows.
type LeftPull struct {
	// Reason is that of the end of the wait, URL the address of the pull request, "" when it is not known.
	Reason, URL string
	// End is the number of that end, which "Check again" names, and At its time.
	End int64
	At  time.Time
	// Looks is when Reel looks at it again by itself, zero when it does not. With Talked it waits for the
	// end of a conversation besides.
	Looks  time.Time
	Talked bool
	// Waits says that a person is waited for: the end was not their own word, Reel does not look again by
	// itself, and no later run of the task goes on with it.
	Waits bool
}

// LeftPullOf reads the pull request of a finished run that Reel stopped leading. p is how it stands.
func LeftPullOf(tx Tx, r Run, p PullStanding) (left LeftPull, ok bool, err error) {
	if r.Status != RunCompleted || !p.Left || !p.Open() {
		return left, false, nil
	}
	ends, err := tx.RunEvents(EventFilter{Run: r.ID, Types: []string{PullLeft}, Limit: 1})
	if err != nil || len(ends) == 0 {
		return left, false, err
	}
	end := ends[0]
	left = LeftPull{Reason: end.Reason, End: p.End, At: end.OccurredAt}
	if left.URL, err = pullOpened(tx, r.ID); err != nil {
		return left, false, err
	}
	runs, err := tx.Runs(RunFilter{Project: r.Project, Task: r.Task})
	if err != nil {
		return left, false, err
	}
	own, _, err := personsWord(tx, r, end)
	if err != nil {
		return left, false, err
	}
	later := runs[slices.IndexFunc(runs, func(o Run) bool { return o.ID == r.ID })+1:]
	left.Waits = !own && !slices.ContainsFunc(later, func(o Run) bool {
		return o.Status != RunCancelled && o.Status != RunFailed && o.Status != RunSuperseded
	})
	means, err := looksSince(tx, r.ID, p.End)
	if err != nil || !means {
		return left, true, err
	}
	if left.Looks, left.Talked, err = mayLook(tx, r, p, left); !left.Looks.IsZero() {
		left.Waits = false
	}
	return left, true, err
}

// ownLooks is how often Reel looks again by itself at a pull request it left, since a person last had it looked at.
const ownLooks = 3

// mayPass reports a reason that may be gone at another look: time ran out, the forge was silent or still
// merging, or the base moved on again. What a person chose, and what the work itself met, may not.
func mayPass(reason string) bool {
	switch {
	case strings.HasSuffix(reason, LeftStillMerging):
		return true
	// It ends in the words of a silent forge, and is a person's hold.
	case strings.HasPrefix(reason, maybeMerged):
		return false
	}
	return strings.HasPrefix(reason, LeftTooLate) || strings.HasSuffix(reason, LeftNotAsked) ||
		strings.HasPrefix(reason, LeftBehind+" again after")
}

// looksSince reports whether Reel meant to look again after the end of a wait with this number.
func looksSince(tx Tx, run string, end int64) (bool, error) {
	said, err := tx.RunEvents(EventFilter{Run: run, Types: []string{pullLooks}, After: end, Limit: 1})
	return len(said) > 0, err
}

// theirsSince reports whether anything since the event made the pull request of a run the person's. What was
// once theirs comes back to Reel by "Check again" alone, so the records are asked, and not how things stand
// now: a switch, a level or a trust that was taken back and given again, files of git that changed, a
// conversation that broke off.
func theirsSince(tx Tx, r Run, event int64) (bool, error) {
	said, err := tx.RunEvents(EventFilter{Types: []string{autopilotSwitched, reachChanged, projectTrusted, projectUntrusted, projectDisconnected, gitChanged}, After: event})
	if err != nil || slices.ContainsFunc(said, func(e journal.Event) bool { return e.Project == r.Project }) {
		return err == nil, err
	}
	said, err = tx.RunEvents(EventFilter{Run: r.ID, Types: []string{talkEnded}, After: event})
	return slices.ContainsFunc(said, func(e journal.Event) bool { return strings.HasSuffix(e.Reason, " "+string(TalkBroke)) }), err
}

// mayLook is when Reel may look again by itself at a pull request it left, zero when it may not: only
// without stops, while a person would be waited for, and while nothing they said of the project or the
// run since the end could mean no. It is after 30 min, 1 h and 2 h since a person last had it looked at.
// talked says that somebody talks about the run, so not yet.
func mayLook(tx Tx, r Run, p PullStanding, left LeftPull) (at time.Time, talked bool, err error) {
	if !left.Waits || p.Held || r.Mode != AutopilotFree || r.Reach != reach.Merge || !mayPass(left.Reason) {
		return at, false, nil
	}
	project, err := tx.Project(r.Project)
	if err != nil || project.Autopilot != Free || project.Tampered != "" || project.Trust.Allows() != nil {
		return at, false, err
	}
	if takes, err := TakesCheckAgain(tx, r, left.Reason); err != nil || !takes {
		return at, false, err
	}
	if theirs, err := theirsSince(tx, r, left.End); err != nil || theirs {
		return at, false, err
	}
	talk, _, err := newestTalk(tx, r.ID)
	if err != nil {
		return at, false, err
	}
	again, err := tx.RunEvents(EventFilter{Run: r.ID, Types: []string{PullAgain}})
	looked := 0
	for _, e := range again {
		if looked++; e.Actor != journal.Autopilot {
			looked = 0
		}
	}
	if err != nil || looked >= ownLooks {
		return at, false, err
	}
	return left.At.Add(30 * time.Minute << looked), talk.Type == talkStarted, nil
}

// DueLooks are the left pull requests that Reel is to look at again now, with the number of the end of
// each. One that cannot be read keeps none of the others back.
func (e *Engine) DueLooks(ctx context.Context) (due map[string]int64, err error) {
	due = map[string]int64{}
	err = e.Store.Read(ctx, func(tx Tx) error {
		runs, err := tx.Runs(RunFilter{Status: RunCompleted, Reach: reach.Merge})
		for _, r := range runs {
			if r.Mode != AutopilotFree {
				continue
			}
			left, e2 := looksAt(tx, r, e.Now())
			// The runs of a project that was taken out of Reel stay.
			if e2 != nil && !errors.Is(e2, ErrNotFound) {
				err = errors.Join(err, e2)
			}
			if left != 0 {
				due[r.ID] = left
			}
		}
		return err
	})
	return due, err
}

// looksAt is the number of the end after which Reel is to look again at a run's pull request now, 0 for none.
func looksAt(tx Tx, r Run, now time.Time) (int64, error) {
	p, err := PullOf(tx, r.ID)
	if err != nil {
		return 0, err
	}
	left, ok, err := LeftPullOf(tx, r, p)
	if err != nil || !ok || left.Looks.IsZero() || left.Talked || left.Looks.After(now) {
		return 0, err
	}
	return left.End, nil
}

// LookAgain is CheckAgain by Reel itself: everything is asked again in the write that does it.
func (e *Engine) LookAgain(ctx context.Context, run string, end int64) error {
	return e.write(ctx, journal.Autopilot, func(c *change) error {
		r, err := c.Run(run)
		if err != nil {
			return err
		}
		if now, err := looksAt(c, r, c.now); err != nil || now == 0 || now != end {
			return err
		}
		return c.event(runScope(&r), PullAgain, "")
	})
}

// personsWord reports whether an end of a merge is what a person chose: to leave it open, to lower the
// level, to send under a nearer one or to hold it. A hold that a conversation which broke off made is
// nobody's choice; talk is then the end of that conversation.
func personsWord(tx Tx, r Run, e journal.Event) (own bool, talk journal.Event, err error) {
	switch e.Reason {
	case sentNearer, LeftChosen, LeftLowered:
		return true, talk, nil
	case LeftHeld:
		ours, err := heldLeft(tx, r, e)
		if err != nil || !ours {
			return true, talk, err
		}
		talk, broke, err := newestTalk(tx, r.ID)
		return !broke, talk, err
	}
	return false, talk, nil
}

// AskMerge records that the checks passed and a person is asked whether to merge commit. It is
// asked once for a commit, only about the last one of the branch, and not about a run whose wait has
// ended.
func (e *Engine) AskMerge(ctx context.Context, run, commit string) error {
	return e.write(ctx, journal.Reel, func(c *change) error {
		r, err := c.Run(run)
		if err != nil {
			return err
		}
		p, err := PullOf(c, run)
		if err != nil {
			return err
		}
		if n := len(p.Updates); p.Ended || p.Held || p.Commit != "" || n > 0 && p.Updates[n-1].Commit != commit {
			return nil
		}
		return c.event(runScope(&r), PullReady, commit)
	})
}

// The answer to that question is a decision of the run.
const (
	mergeDecision = "merge"
	leaveOpen     = "leave"
)

// AllowMerge is a person's yes to merging the commit they were shown.
func (e *Engine) AllowMerge(ctx context.Context, run, commit string) error {
	return e.answerMerge(ctx, run, commit, mergeDecision)
}

// LeaveOpen is a person's no: the pull request stays as it is.
func (e *Engine) LeaveOpen(ctx context.Context, run, commit string) error {
	return e.answerMerge(ctx, run, commit, leaveOpen)
}

func (e *Engine) answerMerge(ctx context.Context, run, commit, choice string) error {
	return e.write(ctx, journal.Person, func(c *change) error {
		r, err := c.Run(run)
		if err != nil {
			return err
		}
		// Said in a project without a yes, it would be done at the next one.
		if choice == mergeDecision {
			if err := trusted(c, r.Project, ""); err != nil {
				return err
			}
		}
		asked, err := PullOf(c, run)
		if err != nil {
			return err
		}
		if !asked.Waits() || asked.Commit != commit {
			return fmt.Errorf("%w: no question about merging that commit waits for an answer", ErrRefused)
		}
		if choice == mergeDecision && asked.Held {
			talk, err := HeldByTalk(c, run)
			if err != nil {
				return err
			}
			if !talk {
				return fmt.Errorf("%w: the merge is held: have the pull request checked again first", ErrRefused)
			}
		}
		if err := c.decide(Decision{Scope: runScope(&r), Kind: mergeDecision, Question: "Merge the pull request?", Options: []string{mergeDecision, leaveOpen}, Choice: choice, Reason: commit}); err != nil {
			return err
		}
		if choice == mergeDecision {
			return nil
		}
		return c.event(runScope(&r), PullLeft, LeftChosen)
	})
}

// PullStanding is what the records say of the pull request of a run that is to be merged.
type PullStanding struct {
	// Commit is the one a person was asked about, "" until then.
	Commit string
	// Yes is when they said to merge it, zero before.
	Yes time.Time
	// Updates are the commits made since the run sent its pull request, the oldest first, and
	// Tries how many of them count towards MaxPullUpdates. Answered is when a person last said yes
	// about whichever commit, or the pull request was looked at again, or Reel took its question back:
	// the wait counts from it.
	Updates  []PullUpdate
	Tries    int
	Answered time.Time
	// Held says that a person holds the merge: the forge is asked only how the pull request stands.
	Held bool
	// Again says that the last look that began anew was Reel's own: nobody else waits for its end.
	Again bool
	// Ended says that the run has said how the wait ended.
	Ended bool
	// Left says that it ended with the pull request left open, End is the number of that event.
	Left bool
	End  int64
	// Unwatched says that Reel does not watch it for a merge by somebody else any more.
	Unwatched bool
	// Sent says that there is a pull request: a wait also ends where none was opened.
	Sent bool
}

// Open reports whether the pull request still waits for a merge: it was sent, is watched, and is
// neither merged nor closed as far as Reel knows.
func (p PullStanding) Open() bool { return p.Sent && !p.Unwatched && (!p.Ended || p.Left) }

// Waits reports whether it is a person that is waited for.
func (p PullStanding) Waits() bool { return p.Commit != "" && p.Yes.IsZero() && !p.Ended }

// PullOf reads how the pull request of a run stands. An update takes back the question and the yes:
// they were about the commit before. "Check again" takes back the end of the wait too, and counts the
// time and the updates anew; the commits that were made for the branch stay known.
func PullOf(tx Tx, run string) (p PullStanding, err error) {
	const answered = "decision." + mergeDecision
	events, err := tx.RunEvents(EventFilter{Run: run, Types: []string{PullOpened, PullReady, PullUpdated, PullAgain, PullUnasked, pullHeld, PullMerged, PullLeft, PullUnwatched, answered}})
	if err != nil {
		return p, err
	}
	for _, e := range events {
		switch e.Type {
		case PullOpened:
			p.Sent = true
		case PullReady:
			p.Commit, p.Yes, p.Sent = e.Reason, time.Time{}, true
		case PullUpdated:
			words := strings.Fields(e.Reason)
			if len(words) < 2 {
				return p, fmt.Errorf("an update of a pull request cannot be read: %q", e.Reason)
			}
			p.Updates = append(p.Updates, PullUpdate{Commit: words[0], Base: words[1], Held: len(words) > 2, At: e.RecordedAt})
			p.Tries++
			p.Commit, p.Yes, p.Sent = "", time.Time{}, true
		case pullHeld:
			p.Held = true
		case PullUnwatched:
			p.Unwatched = true
		case PullAgain:
			p = PullStanding{Updates: p.Updates, Answered: e.RecordedAt, Sent: p.Sent, Again: e.Actor == journal.Autopilot}
		case PullUnasked:
			p.Commit, p.Yes, p.Answered = "", time.Time{}, e.RecordedAt
		case answered:
			// An answer is taken only about the commit that was asked about last (answerMerge).
			if e.Reason == mergeDecision {
				p.Yes, p.Answered = e.RecordedAt, e.RecordedAt
			}
		case PullMerged, PullLeft:
			p.Ended, p.Left, p.End = true, e.Type == PullLeft, e.Seq
		}
	}
	return p, nil
}

// TalkHold is the reason of a merge held for a conversation: what such a talk held, its end may let
// go, and nothing else of a person's.
const TalkHold = "for a conversation"

// HeldByTalk reports whether the last hold of a run's merge was for a conversation.
func HeldByTalk(tx Tx, run string) (bool, error) {
	held, err := tx.RunEvents(EventFilter{Run: run, Types: []string{pullHeld}, Limit: 1})
	return len(held) == 1 && held[0].Reason == TalkHold, err
}

// holdForPause holds the merge of a run that finished while a pause was asked of it: the merge comes
// after the run, so this is where it is held.
func (c *change) holdForPause(r *Run) error {
	if r.Reach != reach.Merge {
		return nil
	}
	asked, stands, err := PauseOf(c, *r)
	if err != nil || !stands {
		return err
	}
	why := ""
	if talkPause(asked) {
		why = TalkHold
	}
	said, err := c.RunEvents(EventFilter{Run: r.ID, Types: []string{PullLeft}, Limit: 1})
	if err != nil || len(said) > 0 {
		return err
	}
	return c.AppendEvent(journal.Event{Scope: runScope(r), Type: pullHeld, Actor: journal.Reel, Reason: why, OccurredAt: c.now, RecordedAt: c.now})
}

// pauseForStop asks for a pause in Reel's name when a stop came too late to stop anything.
func (c *change) pauseForStop(r *Run, n *Node) error {
	if _, stands, err := PauseOf(c, *r); err != nil || stands {
		return err
	}
	return c.askPause(r, n, pauseDecision, "the stage finished before it could be stopped")
}
