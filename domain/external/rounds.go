package external

import (
	"cmp"
	"slices"
	"time"

	"github.com/fapost-reel/reel/domain/forge"
)

// State is whose turn a reviewer's row says it is. It is "" when that hangs on pushes nobody read.
type State string

const (
	New      State = "new"
	FollowUp State = "follow_up"
	Author   State = "author"
	Done     State = "done"
)

// Why says why the time of a wait is not known.
type Why string

const (
	// NotAsked: nobody asked them by name before they reviewed.
	NotAsked Why = "not_asked"
	// Untold: the forge did not let Reel read when it began or ended.
	Untold Why = "untold"
	// Overlapped: the fixes were pushed while the round still went on.
	Overlapped Why = "overlapped"
)

// Span is a wait. To is zero while it goes on, and both are zero where nobody waited or, with Why, where
// that is not known.
type Span struct {
	From, To time.Time
	Why      Why
}

// Round is the reviews of one commit, First to Last. Its last one in a list may hold no review yet: then
// First and Last are zero, and Review is the wait for it.
type Round struct {
	First, Last time.Time
	// Verdict is the last word of the round, one that wants changes before all others.
	Verdict forge.Verdict
	// Review is the wait for the first review, Fixes the one for the first push after the last.
	Review, Fixes Span
}

// Reviewed is what one reviewer did, or all the people together. Count leaves out a round with no review.
type Reviewed struct {
	Who    forge.Reviewer
	State  State
	Count  int
	Rounds []Round
}

// Rounds is the review of a pull request: of all its people together, and of each who reviewed or is
// still asked, the bots last. The first has neither a name nor a state, and no round of a bot's.
type Rounds struct {
	Pull      Reviewed
	Reviewers []Reviewed
}

// RoundsOf counts the rounds as Jig does: a review of another commit than the one before begins the next,
// and the author's own are none. updates are the commits by which Reel itself brought the branch up to
// date: each counts as the commit it was made on.
func RoundsOf(r forge.Reviews, updates []string) Rounds {
	r.Reviews = slices.DeleteFunc(slices.Clone(r.Reviews), func(v forge.Review) bool {
		return r.Author != "" && v.Who.Kind == forge.ReviewerPerson && v.Who.Name == r.Author
	})
	c := count{r, updates}
	out := Rounds{Pull: c.of(func(w forge.Reviewer) bool { return w.Kind != forge.ReviewerBot }, r.Opened)}
	who := slices.Clone(r.Asked)
	for _, v := range r.Reviews {
		who = append(who, v.Who)
	}
	for i, w := range who {
		if slices.Index(who, w) == i {
			row := c.of(func(other forge.Reviewer) bool { return other == w }, nil)
			row.Who = w
			out.Reviewers = append(out.Reviewers, row)
		}
	}
	slices.SortStableFunc(out.Reviewers, func(a, b Reviewed) int {
		return cmp.Compare(rank(a.Who), rank(b.Who))
	})
	out.Pull.State = ""
	return out
}

// Fixed is when the newest review was given that a push has answered since, by the last round of each reviewer who
// is no bot; zero for none. A reviewer who was only asked again got no fixes.
func (r Rounds) Fixed() (at time.Time) {
	for _, one := range r.Reviewers {
		if one.Count == 0 || one.Who.Kind == forge.ReviewerBot {
			continue
		}
		if last := one.Rounds[one.Count-1]; !last.Fixes.To.IsZero() && last.Last.After(at) {
			at = last.Last
		}
	}
	return at
}

func rank(w forge.Reviewer) int {
	if w.Kind == forge.ReviewerBot {
		return 1
	}
	return 0
}

// count is a pull request whose rounds are counted, without the reviews of its author.
type count struct {
	forge.Reviews
	updates []string
}

// of counts the rounds of those that are his: of one reviewer, or, with since, of all the people. Where
// nobody was asked before them, those began to wait at the last of since.
func (c count) of(his func(forge.Reviewer) bool, since []time.Time) (out Reviewed) {
	var reviews []forge.Review
	// from is where the reviews of the last round begin, and settled says of each round that no fixes are
	// waited for after it.
	var from int
	var settled []bool
	var last string
	for _, v := range c.Reviews.Reviews {
		if !his(v.Who) {
			continue
		}
		commit := c.read(v.Commit, last)
		if n := len(out.Rounds); n == 0 || commit != "" && last != "" && commit != last {
			from = len(reviews)
			out.Rounds, settled = append(out.Rounds, Round{First: v.At}), append(settled, false)
		}
		reviews, last = append(reviews, v), cmp.Or(commit, last)
		round := &out.Rounds[len(out.Rounds)-1]
		round.Last, round.Verdict = v.At, cmp.Or(word(reviews[from:]), v.Verdict)
		settled[len(settled)-1] = settles(round.Verdict, reviews, from)
	}
	out.Count = len(out.Rounds)

	var requests []time.Time
	for _, q := range c.Requests {
		if his(q.Who) {
			requests = append(requests, q.At)
		}
	}
	stillAsked := slices.ContainsFunc(c.Asked, his)
	if out.Count == 0 {
		if stillAsked {
			out.State = New
			wait := Span{Why: Untold}
			if len(requests) > 0 {
				wait = c.open(requests[0])
			}
			out.Rounds = []Round{{Review: wait}}
		}
		if !c.Ended.IsZero() {
			out.State = Done
		}
		return out
	}

	first := &out.Rounds[0]
	first.Review = Span{Why: NotAsked}
	if len(requests) > 0 && !requests[0].After(first.First) {
		first.Review = Span{From: requests[0], To: first.First}
	} else if i := lastBefore(since, first.First); i >= 0 {
		first.Review = Span{From: since[i], To: first.First}
	}
	for i := range out.Rounds[:out.Count-1] {
		round, next := &out.Rounds[i], &out.Rounds[i+1]
		fixed := c.fixed(round.Last)
		switch {
		case c.PushesUnread:
			round.Fixes, next.Review = Span{Why: Untold}, Span{Why: Untold}
		case fixed.IsZero() || fixed.After(next.First):
			round.Fixes, next.Review = Span{Why: Overlapped}, Span{Why: Overlapped}
		default:
			round.Fixes, next.Review = Span{From: round.Last, To: fixed}, Span{From: fixed, To: next.First}
		}
		if settled[i] {
			round.Fixes = Span{}
		}
	}

	end := &out.Rounds[out.Count-1]
	fixed := c.fixed(end.Last)
	// again is when they were asked once more, and that stands.
	var again time.Time
	if i := slices.IndexFunc(requests, end.Last.Before); i >= 0 && stillAsked && since == nil {
		again = requests[i]
	}
	pending := func(wait Span) { out.Rounds = append(out.Rounds, Round{Review: wait}) }
	switch {
	case settled[out.Count-1] && again.IsZero():
		out.State = Done
	case settled[out.Count-1]:
		out.State = FollowUp
		pending(c.open(again))
	case c.PushesUnread:
		end.Fixes = Span{Why: Untold}
		if !again.IsZero() {
			out.State = FollowUp
			pending(Span{Why: Untold})
		}
	case !fixed.IsZero():
		out.State = FollowUp
		end.Fixes = Span{From: end.Last, To: fixed}
		pending(c.open(fixed))
	case !again.IsZero():
		out.State = FollowUp
		pending(c.open(again))
	default:
		out.State = Author
		if c.Ended.IsZero() {
			end.Fixes = Span{From: end.Last}
		}
	}
	if !c.Ended.IsZero() {
		out.State = Done
	}
	return out
}

// open is a wait since then that the end of the pull request ends.
func (c count) open(from time.Time) Span { return Span{From: from, To: c.Ended} }

// fixed is the first push after then that was not Reel's own update, while the pull request was open.
func (c count) fixed(after time.Time) time.Time {
	for _, p := range c.Pushes {
		if p.At.After(after) && !slices.Contains(c.updates, p.After) && (c.Ended.IsZero() || !p.At.After(c.Ended)) {
			return p.At
		}
	}
	return time.Time{}
}

// read is the commit a review of it counts for: of an update of Reel's the one it was made on, or, where
// no push says which that was, the one read before.
func (c count) read(commit, before string) string {
	for range c.updates {
		if !slices.Contains(c.updates, commit) {
			break
		}
		i := slices.IndexFunc(c.Pushes, func(p forge.Push) bool { return p.After == commit })
		if i < 0 {
			return cmp.Or(before, commit)
		}
		commit = c.Pushes[i].Before
	}
	return commit
}

// words are what each reviewer says of the change. A comment changes nobody's word, and one that was
// taken back is none.
func words(reviews []forge.Review) map[forge.Reviewer]forge.Verdict {
	said := map[forge.Reviewer]forge.Verdict{}
	for _, v := range reviews {
		if v.Verdict == forge.VerdictApproved || v.Verdict == forge.VerdictChanges {
			said[v.Who] = v.Verdict
		}
	}
	return said
}

// word is what the reviews come to: that somebody wants changes, else that somebody approved, else "".
func word(reviews []forge.Review) (said forge.Verdict) {
	for _, w := range words(reviews) {
		if said != forge.VerdictChanges {
			said = w
		}
	}
	return said
}

// settles reports whether a round, which begins at from, leaves nothing to fix: it approved, or whoever
// reviewed in it had approved before and only comments.
func settles(verdict forge.Verdict, reviews []forge.Review, from int) bool {
	said := words(reviews)
	return verdict == forge.VerdictApproved || !slices.ContainsFunc(reviews[from:], func(v forge.Review) bool {
		return said[v.Who] != forge.VerdictApproved
	})
}

// lastBefore is the index of the last of the times that is not after then, -1 when all are.
func lastBefore(times []time.Time, then time.Time) int {
	for i, at := range slices.Backward(times) {
		if !at.After(then) {
			return i
		}
	}
	return -1
}
