package lead

import (
	"context"
	"time"

	"github.com/fapost-reel/reel/domain/forge"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/reach"
)

// resendLooks is how often what is out there is looked at for one stop of a sending.
const resendLooks = 10

// resending looks at the sendings that did not get through and repeats those that may be: after 1, 3, 7,
// 15… minutes, since a push may still be on its way into the forge at first. asked is how many looks each
// stop has had: it is in memory, so a restart counts anew. Looks a sleep of the Mac passed over are made
// one by one, for the network comes back later than the clock.
func (l *Leader) resending(ctx context.Context, asked map[nodes.Unsent]int) map[nodes.Unsent]int {
	stops, back, err := l.Engine.Unsent(ctx)
	if err != nil {
		if ctx.Err() == nil {
			l.log().Error("which sendings are to be repeated cannot be read", "error", err)
		}
		return asked
	}
	for _, u := range back {
		l.leave(ctx, u)
	}
	now := map[nodes.Unsent]int{}
	for u, at := range stops {
		now[u] = asked[u]
		if l.Engine.Now().Before(at.Add((1<<(now[u]+1) - 1) * time.Minute)) {
			continue
		}
		l.resend(ctx, u.Run)
		// A look that the end of Reel cut off is none.
		if ctx.Err() != nil {
			return now
		}
		if now[u]++; now[u] >= resendLooks {
			l.leave(ctx, u)
		}
	}
	return now
}

func (l *Leader) leave(ctx context.Context, u nodes.Unsent) {
	if err := l.Engine.LeaveUnsent(ctx, u); err != nil {
		l.log().Error("a sending cannot be left to the person", "run", u.Run, "error", err)
	}
}

// resend looks at what is out there of a run's sending, as the page does, and has it repeated where
// nothing there stands in the way. What stands there for good leaves it to the person.
func (l *Leader) resend(ctx context.Context, run string) {
	// As in Outcome: the recovery of a start asks about the same tree.
	if !l.swept.Load() || l.Talking(run) {
		return
	}
	// A script of the project may outlive a sending that came back.
	if gone, err := l.stopLost(ctx, run); !gone {
		l.log().Warn("a sending may still have a process", "run", run, "error", err)
		return
	}
	var at standing
	out, err := l.inTree(ctx, lookOutcome, run, func(ctx context.Context, id string) (_ standing, err error) {
		at, err = l.waitingAt(ctx, id, nodes.NeedAttempts, nodes.NeedUnknown, nodes.NeedAccess)
		return at, err
	}, l.lookAtOutcome)
	seen, ok := out.(Outcome)
	if err != nil || !ok || seen.Sent == nil || seen.Stop != at.stop || ctx.Err() != nil {
		return
	}
	live, held := context.WithoutCancel(ctx), seen.Sent.Remote
	if at.run.Reach == reach.Commit {
		held = seen.Sent.Local
	}
	// Without the record a branch taken away later would be made anew, whosever it was.
	before, err := l.Engine.SawBranch(live, run, held == forge.HeldOurs || held == forge.HeldOther || held == forge.HeldThere)
	if err != nil {
		l.log().Warn("a sending cannot be looked at", "run", run, "error", err)
		return
	}
	switch goes, settled := goesOn(held, seen.Sent.Pull, at.run.Reach == reach.Commit, before); {
	case settled:
		l.leave(live, nodes.Unsent{Run: run, Stop: at.stop})
	case goes:
		if err := l.Engine.Resend(live, run, at.stop, at.run.Need); err != nil {
			l.log().Warn("a sending is not repeated", "run", run, "error", err)
		}
	}
}

// goesOn says whether a repeat of the sending stands in nobody's way. It names what lets it: whatever
// else the look gave, a silence included, is the person's. settled says that the look was answered by what
// no later one changes: work of somebody else, a branch that was taken away, a pull request that is over.
// before says that the branch was there once, here that nothing goes to the forge.
func goesOn(held forge.Held, pull forge.PullState, here, before bool) (goes, settled bool) {
	switch {
	case held == forge.HeldOurs && (here || pull == forge.PullNone || pull == forge.PullOpen),
		held == forge.HeldNone && !before && (here || pull == forge.PullNone):
		return true, false
	}
	return false, held == forge.HeldOther || held == forge.HeldNone && before ||
		!here && (pull == forge.PullMerged || pull == forge.PullClosed)
}

// lookAtLeft begins anew the wait for the pull requests Reel left whose time to be looked at has come.
func (l *Leader) lookAtLeft(ctx context.Context) {
	due, err := l.Engine.DueLooks(ctx)
	if err != nil && ctx.Err() == nil {
		l.log().Error("which pull requests are to be looked at again cannot be read", "error", err)
	}
	for run, end := range due {
		if err := l.Engine.LookAgain(context.WithoutCancel(ctx), run, end); err != nil {
			l.log().Warn("a pull request is not looked at again", "run", run, "error", err)
		}
	}
}
