package acts

import (
	"context"
	"slices"
	"time"

	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/reach"
)

// AsksMerge reports whether a finished run waits for a person's answer about its merge: a manual run
// that was to be merged, or one of the autopilot whose change raises the version or
// was not all checked here.
func AsksMerge(tx nodes.Tx, r nodes.Run) (bool, error) {
	if r.Status != nodes.RunCompleted || r.Reach != reach.Merge {
		return false, nil
	}
	p, err := nodes.PullOf(tx, r.ID)
	return err == nil && MergeAsked(r, p), err
}

// MergeAsked is AsksMerge for whoever has read how the pull request stands.
func MergeAsked(r nodes.Run, p nodes.PullStanding) bool {
	return r.Status == nodes.RunCompleted && r.Reach == reach.Merge && p.Waits()
}

// Left is a pull request Reel stopped leading, as a page shows it (nodes.LeftPull).
type Left struct {
	Reason string `json:"reason"`
	URL    string `json:"url"`
	// Do is what the person can do about it, as the lists say it, and Here the same for whoever is on the
	// page of the run already.
	Do    string `json:"do"`
	Here  string `json:"here"`
	Waits bool   `json:"waits"`
	// Again says that "Check again" is offered: it would be taken and may help.
	Again bool `json:"again"`
	// Looks says that Reel looks at it again by itself, which Do tells.
	Looks bool  `json:"looks"`
	End   int64 `json:"end"`
	at    time.Time
}

// Says is the reason as a sentence of the lists.
func (l Left) Says() string { return "Reel stopped waiting for its merge: " + l.Reason }

// ReadLeft is the pull request of a run that Reel stopped leading, nil when there is none.
func ReadLeft(tx nodes.Tx, r nodes.Run, p nodes.PullStanding) (*Left, error) {
	left, ok, err := nodes.LeftPullOf(tx, r, p)
	if err != nil || !ok {
		return nil, err
	}
	again, err := OffersAgain(tx, r, left.Reason)
	if err != nil {
		return nil, err
	}
	do := "Reel does not look at it again: merge it yourself, or close it."
	here := do
	if again {
		do, here = checkAgain(" on the page of its run"), checkAgain("")
		// What one of the autopilot comes to is told as before: it may be merged with no question.
		if nodes.LeftForConflict(left.Reason) && !r.Mode.Autopilot() && nodes.Resolvable(r) {
			do, here = resolveAgain(" on the page of its run"), resolveAgain("")
		}
	}
	switch {
	// Another look ends the same way, and a merge by hand would publish notes that leave something out.
	case left.Reason == nodes.LeftMoved:
		do = `Press "Add them to the notes" on the page of the release.`
		here = do
	case nodes.MayBeMerged(left.Reason):
		const first = "See first whether it was merged. "
		do, here = first+do, first+here
	}
	if !left.Looks.IsZero() {
		when := "after " + left.Looks.Local().Format("15:04")
		if left.Talked {
			when = "once the conversation about its run is over"
		}
		looks := "Reel looks at it again by itself " + when + " and merges it if the reason is gone. "
		do, here = looks+do, looks+here
	}
	return &Left{Reason: left.Reason, URL: left.URL, Do: do, Here: here, Waits: left.Waits, Again: again, Looks: !left.Looks.IsZero(), End: left.End, at: left.At}, nil
}

// checkAgain advises the press of "Check again". where says which page has it, "" to whoever is there.
func checkAgain(where string) string {
	return `Once the reason is gone, press "Check again"` + where + `: Reel merges it while its branch holds the commit Reel sent or made. Or merge it yourself, or close it.`
}

// resolveAgain is checkAgain for a conflict that the press has resolved.
func resolveAgain(where string) string {
	return `Press "Check again"` + where + `: Reel has an agent resolve the conflict, sends the result into the same pull request and asks you before the merge. Or resolve and merge it yourself, or close it.`
}

// OffersAgain says whether "Check again" is offered for a pull request left open for the reason: Reel
// would take the press, and another look may end otherwise.
func OffersAgain(tx nodes.Tx, r nodes.Run, reason string) (bool, error) {
	// A release whose notes fell behind the branch ends the same way again.
	if reason == nodes.LeftMoved {
		return false, nil
	}
	return nodes.TakesCheckAgain(tx, r, reason)
}

// LeftBy is the left pull request that speaks for a task, and the run it is of.
type LeftBy struct {
	Run string
	Left
}

// LeftPulls is, by task, the pull request Reel stopped leading: that of the task's newest run that was not
// called off and is not over with no pull request still open. Any other such run speaks for its task too,
// and says nothing of one.
func LeftPulls(tx nodes.Tx, project string) (map[string]LeftBy, error) {
	runs, err := tx.Runs(nodes.RunFilter{Project: project})
	if err != nil {
		return nil, err
	}
	out, spoken := map[string]LeftBy{}, map[string]bool{}
	for _, r := range slices.Backward(runs) {
		if spoken[r.Task] || r.Status == nodes.RunCancelled || r.Status == nodes.RunFailed || r.Status == nodes.RunSuperseded {
			continue
		}
		p, err := nodes.PullOf(tx, r.ID)
		if err != nil {
			return nil, err
		}
		if r.Status == nodes.RunCompleted && !p.Open() {
			continue
		}
		spoken[r.Task] = true
		left, err := ReadLeft(tx, r, p)
		if err != nil {
			return nil, err
		}
		if left != nil {
			out[r.Task] = LeftBy{Run: r.ID, Left: *left}
		}
	}
	return out, nil
}

// Pull does one thing to the pull request of a finished run of the project, if it still stands as
// whoever asks saw it. The run has ended, so no stop names what is answered.
func (a *Acts) Pull(ctx context.Context, project, run string, shown func(nodes.PullStanding) bool, do func(context.Context, string) error) error {
	defer a.Acting()()
	return a.pull(ctx, project, run, shown, do)
}

// pull is Pull with the lock of the actions held.
func (a *Acts) pull(ctx context.Context, project, run string, shown func(nodes.PullStanding) bool, do func(context.Context, string) error) error {
	var now nodes.PullStanding
	if err := a.Engine.Store.Read(ctx, func(tx nodes.Tx) error {
		r, err := tx.Run(run)
		if err != nil {
			return err
		}
		if r.Project != project {
			return nodes.ErrNotFound
		}
		now, err = nodes.PullOf(tx, run)
		return err
	}); err != nil {
		return err
	}
	if !shown(now) {
		return ErrMoved
	}
	return do(ctx, run)
}

// Merge is the person's answer to whether the pull request of a finished run is merged. The commit
// names the question: another one, or a question that was answered, is refused like any stale page.
func (a *Acts) Merge(ctx context.Context, project, run, commit string, merge bool) error {
	defer a.Acting()()
	return a.merge(ctx, project, run, commit, merge)
}

func (a *Acts) merge(ctx context.Context, project, run, commit string, merge bool) error {
	do := a.Engine.LeaveOpen
	if merge {
		do = a.Engine.AllowMerge
	}
	return a.pull(ctx, project, run, func(p nodes.PullStanding) bool { return p.Waits() && p.Commit == commit },
		func(ctx context.Context, run string) error { return do(ctx, run, commit) })
}
