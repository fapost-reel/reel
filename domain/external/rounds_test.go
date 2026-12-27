package external_test

import (
	"testing"
	"time"

	"github.com/fapost-reel/reel/domain/external"
	"github.com/fapost-reel/reel/domain/forge"
)

func person(name string) forge.Reviewer {
	return forge.Reviewer{Name: name, Kind: forge.ReviewerPerson}
}

var (
	alice   = person("alice")
	bob     = person("bob")
	copilot = forge.Reviewer{Name: "copilot", Kind: forge.ReviewerBot}
	team    = forge.Reviewer{Name: "core", Kind: forge.ReviewerTeam}
	hidden  = forge.Reviewer{Kind: forge.ReviewerTeam}
)

// at is minutes after the pull request was opened.
func at(minutes int) time.Time { return began.Add(time.Duration(minutes) * time.Minute) }

func review(who forge.Reviewer, minutes int, verdict forge.Verdict, commit string) forge.Review {
	return forge.Review{Who: who, At: at(minutes), Verdict: verdict, Commit: commit}
}

func asked(who forge.Reviewer, minutes int) forge.Request {
	return forge.Request{Who: who, At: at(minutes)}
}

func push(minutes int, before, after string) forge.Push {
	return forge.Push{At: at(minutes), Before: before, After: after}
}

// opened is a pull request of author, with what is added to it.
func opened(with func(*forge.Reviews)) forge.Reviews {
	r := forge.Reviews{Author: "author", Opened: []time.Time{at(0)}}
	with(&r)
	return r
}

// span is the minutes a wait began and ended at, -1 for an end that has not come.
func span(from, to int) external.Span {
	s := external.Span{From: at(from)}
	if to >= 0 {
		s.To = at(to)
	}
	return s
}

func row(t *testing.T, got external.Rounds, who forge.Reviewer) external.Reviewed {
	t.Helper()
	for _, r := range got.Reviewers {
		if r.Who == who {
			return r
		}
	}
	t.Fatalf("no row of %+v in %+v", who, got.Reviewers)
	return external.Reviewed{}
}

// The rules taken over from Jig (test/metrics-external-review.test.ts).

func TestAReviewOfAnotherCommitIsTheNextRound(t *testing.T) {
	got := external.RoundsOf(opened(func(r *forge.Reviews) {
		r.Reviews = []forge.Review{
			review(alice, 20, forge.VerdictChanges, "A"),
			// The author's reply in a thread is a review of the author: it is nobody else's.
			review(person("author"), 30, forge.VerdictCommented, "A"),
			review(bob, 60, forge.VerdictApproved, "B"),
		}
		r.Pushes = []forge.Push{push(50, "A", "B")}
	}), nil)
	if got.Pull.Count != 2 || len(got.Reviewers) != 2 {
		t.Errorf("%d rounds of %d reviewers", got.Pull.Count, len(got.Reviewers))
	}
	if first := got.Pull.Rounds[0]; first.Verdict != forge.VerdictChanges || first.Review != span(0, 20) || first.Fixes != span(20, 50) {
		t.Errorf("the first: %+v", first)
	}
	if second := got.Pull.Rounds[1]; second.Verdict != forge.VerdictApproved || second.Review != span(50, 60) || second.Fixes != (external.Span{}) {
		t.Errorf("the second: %+v", second)
	}
}

func TestTwoReviewsOfOneCommitAreOneRound(t *testing.T) {
	got := external.RoundsOf(opened(func(r *forge.Reviews) {
		r.Reviews = []forge.Review{review(alice, 20, forge.VerdictCommented, "A"), review(bob, 40, forge.VerdictApproved, "A"), review(bob, 45, forge.VerdictCommented, "")}
	}), nil)
	if got.Pull.Count != 1 || len(got.Pull.Rounds) != 1 || got.Pull.Rounds[0].Last != at(45) {
		t.Errorf("%+v", got.Pull)
	}
}

func TestNobodyReviewed(t *testing.T) {
	got := external.RoundsOf(opened(func(r *forge.Reviews) {
		r.Reviews = []forge.Review{review(person("author"), 30, forge.VerdictCommented, "A")}
		r.Pushes = []forge.Push{push(50, "A", "B")}
	}), nil)
	if got.Pull.Count != 0 || len(got.Pull.Rounds) != 0 || len(got.Reviewers) != 0 {
		t.Errorf("%+v", got)
	}
}

func TestTheFirstReviewIsWaitedForSinceThePullRequestWasLastReadyBeforeIt(t *testing.T) {
	got := external.RoundsOf(opened(func(r *forge.Reviews) {
		r.Opened = []time.Time{at(0), at(5), at(10), at(25)}
		r.Reviews = []forge.Review{review(alice, 20, forge.VerdictApproved, "A")}
	}), nil)
	if wait := got.Pull.Rounds[0].Review; wait != span(10, 20) {
		t.Errorf("%+v", wait)
	}
}

func TestADismissedReviewCountsAndSaysNothing(t *testing.T) {
	got := external.RoundsOf(opened(func(r *forge.Reviews) {
		r.Reviews = []forge.Review{review(alice, 20, forge.VerdictDismissed, "A")}
	}), nil)
	if a := row(t, got, alice); a.Count != 1 || a.Rounds[0].Verdict != forge.VerdictDismissed || a.State != external.Author {
		t.Errorf("%+v", a)
	}
}

// What Reel counts apart from Jig.

func TestABotHasRowsOfItsOwnAndNoRoundOfThePullRequest(t *testing.T) {
	got := external.RoundsOf(opened(func(r *forge.Reviews) {
		r.Requests = []forge.Request{asked(copilot, 1), asked(alice, 5)}
		r.Reviews = []forge.Review{review(copilot, 10, forge.VerdictCommented, "A"), review(copilot, 30, forge.VerdictCommented, "B"), review(alice, 50, forge.VerdictApproved, "C")}
		r.Pushes = []forge.Push{push(20, "A", "B"), push(40, "B", "C")}
	}), nil)
	if got.Pull.Count != 1 || got.Pull.Rounds[0].Review != span(5, 50) {
		t.Errorf("the pull request: %+v", got.Pull)
	}
	if c := row(t, got, copilot); c.Count != 2 || c.Rounds[1].Review != span(20, 30) {
		t.Errorf("the bot: %+v", c)
	}
	if last := got.Reviewers[len(got.Reviewers)-1]; last.Who != copilot {
		t.Errorf("the bot does not stand last: %+v", got.Reviewers)
	}
}

func TestReelsOwnUpdateOpensNoRoundAndIsNoFix(t *testing.T) {
	updates := []string{"U1", "U2"}
	reviews := []forge.Review{review(alice, 10, forge.VerdictCommented, "A"), review(alice, 30, forge.VerdictCommented, "U2"), review(alice, 60, forge.VerdictApproved, "B")}
	got := external.RoundsOf(opened(func(r *forge.Reviews) {
		r.Reviews = reviews
		r.Pushes = []forge.Push{push(15, "A", "U1"), push(20, "U1", "U2"), push(50, "U2", "B")}
	}), updates)
	a := row(t, got, alice)
	if a.Count != 2 || a.Rounds[0].Last != at(30) || a.Rounds[0].Fixes != span(30, 50) || a.Rounds[1].Review != span(50, 60) {
		t.Errorf("%+v", a)
	}
	// Somebody pushed before the update: the update stands for that push, which nobody had read.
	got = external.RoundsOf(opened(func(r *forge.Reviews) {
		r.Reviews = []forge.Review{review(alice, 10, forge.VerdictCommented, "A"), review(alice, 30, forge.VerdictApproved, "U1")}
		r.Pushes = []forge.Push{push(15, "A", "B"), push(20, "B", "U1")}
	}), updates)
	if a := row(t, got, alice); a.Count != 2 || a.Rounds[0].Fixes != span(10, 15) {
		t.Errorf("over a fix: %+v", a)
	}
	// Without the pushes the update counts as what was read before it.
	got = external.RoundsOf(opened(func(r *forge.Reviews) { r.Reviews, r.PushesUnread = reviews, true }), updates)
	if a := row(t, got, alice); a.Count != 2 || a.Rounds[0].Last != at(30) {
		t.Errorf("with the pushes unread: %+v", a)
	}
}

func TestOnlyARequestBeforeTheFirstReviewIsWhatItAnswers(t *testing.T) {
	got := external.RoundsOf(opened(func(r *forge.Reviews) {
		r.Requests = []forge.Request{asked(team, 5), asked(bob, 15), asked(bob, 18), asked(alice, 40)}
		r.Reviews = []forge.Review{review(alice, 20, forge.VerdictCommented, "A"), review(bob, 30, forge.VerdictCommented, "A")}
	}), nil)
	if wait := row(t, got, alice).Rounds[0].Review; wait != (external.Span{Why: external.NotAsked}) {
		t.Errorf("asked after the review: %+v", wait)
	}
	if wait := row(t, got, bob).Rounds[0].Review; wait != span(15, 30) {
		t.Errorf("asked twice before it: %+v", wait)
	}
	if wait := got.Pull.Rounds[0].Review; wait != span(5, 20) {
		t.Errorf("the pull request: %+v", wait)
	}
}

func TestWhatThePushesWouldTellIsNotKnownWithoutThem(t *testing.T) {
	got := external.RoundsOf(opened(func(r *forge.Reviews) {
		r.PushesUnread = true
		r.Requests = []forge.Request{asked(alice, 5)}
		r.Reviews = []forge.Review{review(alice, 20, forge.VerdictChanges, "A"), review(alice, 60, forge.VerdictChanges, "B")}
	}), nil)
	a, unread := row(t, got, alice), external.Span{Why: external.Untold}
	if a.Count != 2 || a.Rounds[0].Review != span(5, 20) || a.Rounds[0].Fixes != unread || a.Rounds[1].Review != unread || a.Rounds[1].Fixes != unread {
		t.Errorf("%+v", a)
	}
	// Whose turn it is depends on a push too.
	if a.State != "" {
		t.Errorf("the state is taken for known: %q", a.State)
	}
}

func TestAPushDuringARoundGivesNoTime(t *testing.T) {
	got := external.RoundsOf(opened(func(r *forge.Reviews) {
		r.Reviews = []forge.Review{review(alice, 10, forge.VerdictChanges, "A"), review(alice, 30, forge.VerdictCommented, "A"), review(alice, 40, forge.VerdictCommented, "B")}
		r.Pushes = []forge.Push{push(20, "A", "B"), push(50, "B", "C")}
	}), nil)
	a, unclear := row(t, got, alice), external.Span{Why: external.Overlapped}
	if a.Count != 2 || a.Rounds[0].Fixes != unclear || a.Rounds[1].Review != unclear || a.Rounds[1].Fixes != span(40, 50) {
		t.Errorf("%+v", a)
	}
}

func TestWhoseTurnItIs(t *testing.T) {
	for name, c := range map[string]struct {
		with  func(*forge.Reviews)
		state external.State
		// next is the wait for a review that has not come, the last round of the row.
		next external.Span
	}{
		"asked": {
			with: func(r *forge.Reviews) {
				r.Requests, r.Asked = []forge.Request{asked(alice, 5)}, []forge.Reviewer{alice}
			},
			state: external.New, next: span(5, -1),
		},
		"asked, and it ended": {
			with: func(r *forge.Reviews) {
				r.Requests, r.Asked, r.Ended = []forge.Request{asked(alice, 5)}, []forge.Reviewer{alice}, at(90)
			},
			state: external.Done, next: span(5, 90),
		},
		"asked again with no push": {
			with: func(r *forge.Reviews) {
				r.Reviews = []forge.Review{review(alice, 20, forge.VerdictApproved, "A")}
				r.Requests, r.Asked = []forge.Request{asked(alice, 5), asked(alice, 30)}, []forge.Reviewer{alice}
			},
			state: external.FollowUp, next: span(30, -1),
		},
		"asked again, and that was taken back": {
			with: func(r *forge.Reviews) {
				r.Reviews = []forge.Review{review(alice, 20, forge.VerdictCommented, "A")}
				r.Requests = []forge.Request{asked(alice, 5), asked(alice, 30)}
			},
			state: external.Author,
		},
		"approved": {
			with:  func(r *forge.Reviews) { r.Reviews = []forge.Review{review(alice, 20, forge.VerdictApproved, "A")} },
			state: external.Done,
		},
		"approved, then a comment and a push": {
			with: func(r *forge.Reviews) {
				r.Reviews = []forge.Review{review(alice, 20, forge.VerdictApproved, "A"), review(alice, 25, forge.VerdictCommented, "A")}
				r.Pushes = []forge.Push{push(30, "A", "B")}
			},
			state: external.Done,
		},
		"wants changes": {
			with:  func(r *forge.Reviews) { r.Reviews = []forge.Review{review(alice, 20, forge.VerdictChanges, "A")} },
			state: external.Author,
		},
		"wants changes, then comments": {
			with: func(r *forge.Reviews) {
				r.Reviews = []forge.Review{review(alice, 20, forge.VerdictChanges, "A"), review(alice, 25, forge.VerdictCommented, "A")}
			},
			state: external.Author,
		},
		"wants changes, and they were pushed": {
			with: func(r *forge.Reviews) {
				r.Reviews = []forge.Review{review(alice, 20, forge.VerdictChanges, "A")}
				r.Pushes = []forge.Push{push(30, "A", "B"), push(35, "B", "C")}
			},
			state: external.FollowUp, next: span(30, -1),
		},
		"a word nobody knows": {
			with:  func(r *forge.Reviews) { r.Reviews = []forge.Review{review(alice, 20, "", "A")} },
			state: external.Author,
		},
		"an approval that was taken back, and a push": {
			with: func(r *forge.Reviews) {
				r.Reviews = []forge.Review{review(alice, 20, forge.VerdictDismissed, "A")}
				r.Pushes = []forge.Push{push(30, "A", "B")}
			},
			state: external.FollowUp, next: span(30, -1),
		},
	} {
		t.Run(name, func(t *testing.T) {
			got := row(t, external.RoundsOf(opened(c.with), nil), alice)
			if got.State != c.state {
				t.Errorf("%q, want %q", got.State, c.state)
			}
			last := got.Rounds[len(got.Rounds)-1]
			if pending := last.First.IsZero(); pending != (c.next != external.Span{}) || pending && last.Review != c.next {
				t.Errorf("the last round: %+v, want a wait %+v", last, c.next)
			}
			if want := len(got.Rounds) - map[bool]int{true: 1}[last.First.IsZero()]; got.Count != want {
				t.Errorf("%d rounds counted of %+v", got.Count, got.Rounds)
			}
		})
	}
}

// A comment changes no word: who approved has approved, and who wants changes wants them.
func TestACommentKeepsTheWordOfTheRound(t *testing.T) {
	for _, word := range []forge.Verdict{forge.VerdictApproved, forge.VerdictChanges} {
		got := row(t, external.RoundsOf(opened(func(r *forge.Reviews) {
			r.Reviews = []forge.Review{review(alice, 20, word, "A"), review(alice, 25, forge.VerdictCommented, "A")}
		}), nil), alice)
		if got.Rounds[0].Verdict != word {
			t.Errorf("%s became %s", word, got.Rounds[0].Verdict)
		}
	}
	// One of two still wants changes, so the round does.
	both := external.RoundsOf(opened(func(r *forge.Reviews) {
		r.Reviews = []forge.Review{review(alice, 20, forge.VerdictChanges, "A"), review(bob, 25, forge.VerdictApproved, "A")}
	}), nil)
	if both.Pull.Rounds[0].Verdict != forge.VerdictChanges || both.Pull.Rounds[0].Fixes != span(25, -1) {
		t.Errorf("%+v", both.Pull.Rounds[0])
	}
}

// Alice only comments on what she had approved: that leaves nothing to fix.
func TestARoundThatSettlesWaitsForNoFixes(t *testing.T) {
	got := external.RoundsOf(opened(func(r *forge.Reviews) {
		r.Reviews = []forge.Review{review(alice, 20, forge.VerdictApproved, "A"), review(alice, 40, forge.VerdictCommented, "B")}
		r.Pushes = []forge.Push{push(30, "A", "B")}
	}), nil)
	a := row(t, got, alice)
	if a.State != external.Done || a.Count != 2 || a.Rounds[1].Fixes != (external.Span{}) || a.Rounds[1].Review != span(30, 40) || a.Rounds[1].Verdict != forge.VerdictCommented {
		t.Errorf("%+v", a)
	}
}

func TestATeamIsARowWhileItIsAsked(t *testing.T) {
	got := external.RoundsOf(opened(func(r *forge.Reviews) {
		r.Requests = []forge.Request{asked(team, 5), asked(hidden, 6), asked(bob, 7)}
		r.Asked = []forge.Reviewer{hidden}
		r.Reviews = []forge.Review{review(alice, 20, forge.VerdictCommented, "A")}
	}), nil)
	if len(got.Reviewers) != 2 {
		t.Fatalf("%+v", got.Reviewers)
	}
	if h := row(t, got, hidden); h.State != external.New || h.Rounds[0].Review != span(6, -1) || h.Count != 0 {
		t.Errorf("%+v", h)
	}
}

func TestAWaitThatThePullRequestEndedIsOver(t *testing.T) {
	got := external.RoundsOf(opened(func(r *forge.Reviews) {
		r.Ended = at(90)
		r.Reviews = []forge.Review{review(alice, 20, forge.VerdictChanges, "A"), review(bob, 30, forge.VerdictCommented, "A")}
		r.Pushes = []forge.Push{push(25, "A", "B")}
	}), nil)
	if a := row(t, got, alice); a.State != external.Done || a.Rounds[0].Fixes != span(20, 25) || a.Rounds[1].Review != span(25, 90) {
		t.Errorf("%+v", a)
	}
	// Nothing was pushed after bob, and nobody waits for it now.
	if b := row(t, got, bob); b.State != external.Done || b.Rounds[0].Fixes != (external.Span{}) {
		t.Errorf("%+v", b)
	}
}
