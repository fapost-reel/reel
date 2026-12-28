package external

import (
	"slices"
	"testing"
	"time"

	"github.com/fapost-reel/reel/domain/forge"
	"github.com/fapost-reel/reel/domain/journal"
)

// noon is n minutes after noon.
func noon(n int) time.Time { return time.Date(2026, 12, 1, 12, n, 0, 0, time.UTC) }

func TestWhatAPullRequestAsksOfThePerson(t *testing.T) {
	me := forge.Reviewer{Name: "Olena", Kind: forge.ReviewerPerson}
	other := forge.Reviewer{Name: "bob", Kind: forge.ReviewerPerson}
	team := forge.Reviewer{Name: "olena", Kind: forge.ReviewerTeam}
	asks := func(who forge.Reviewer, at int) forge.Request { return forge.Request{Who: who, At: noon(at)} }
	says := func(who forge.Reviewer, at int, verdict forge.Verdict, commit string) forge.Review {
		return forge.Review{Who: who, At: noon(at), Verdict: verdict, Commit: commit}
	}
	push := func(at int, from, to string) forge.Push { return forge.Push{At: noon(at), Before: from, After: to} }
	mention := func(at int) *Mention { return &Mention{At: noon(at), Link: "https://acme.slack.com/archives/C1/p1"} }
	for name, c := range map[string]struct {
		reviews forge.Reviews
		mention *Mention
		// state is "-" for no request.
		state    State
		since    int
		reviewed int
		// mentioned says that the mention is what makes it a request.
		mentioned bool
	}{
		"nothing asks":                         {reviews: forge.Reviews{Author: "ada"}, state: "-"},
		"asked on the forge":                   {reviews: forge.Reviews{Author: "ada", Requests: []forge.Request{asks(me, 3)}, Asked: []forge.Reviewer{me}}, state: New, since: 3},
		"a team is asked":                      {reviews: forge.Reviews{Author: "ada", Requests: []forge.Request{asks(team, 3)}, Asked: []forge.Reviewer{team}}, state: "-"},
		"somebody else is":                     {reviews: forge.Reviews{Author: "ada", Requests: []forge.Request{asks(other, 3)}, Asked: []forge.Reviewer{other}}, state: "-"},
		"named in the channel alone":           {reviews: forge.Reviews{Author: "ada"}, mention: mention(4), state: New, since: 4, mentioned: true},
		"by both ways":                         {reviews: forge.Reviews{Author: "ada", Requests: []forge.Request{asks(me, 3)}, Asked: []forge.Reviewer{me}}, mention: mention(4), state: New, since: 3},
		"their own":                            {reviews: forge.Reviews{Author: "olena", Requests: []forge.Request{asks(me, 3)}, Asked: []forge.Reviewer{me}}, mention: mention(4), state: "-"},
		"reviewed though nobody asked":         {reviews: forge.Reviews{Author: "ada", Reviews: []forge.Review{says(me, 5, forge.VerdictChanges, "a")}}, state: "-"},
		"taken back before a review":           {reviews: forge.Reviews{Author: "ada", Requests: []forge.Request{asks(me, 3)}}, state: Done},
		"taken back, and named in the channel": {reviews: forge.Reviews{Author: "ada", Requests: []forge.Request{asks(me, 3)}}, mention: mention(4), state: Done},
		"asked again after it was taken back":  {reviews: forge.Reviews{Author: "ada", Requests: []forge.Request{asks(me, 3), asks(me, 9)}, Asked: []forge.Reviewer{me}}, state: New, since: 9},
		"their review is the last": {reviews: forge.Reviews{Author: "ada", Requests: []forge.Request{asks(me, 3)}, Reviews: []forge.Review{says(me, 5, forge.VerdictChanges, "a")}},
			state: Author, since: 5, reviewed: 5},
		"taken back after a review": {reviews: forge.Reviews{Author: "ada", Requests: []forge.Request{asks(me, 3)}, Reviews: []forge.Review{says(me, 5, forge.VerdictCommented, "a")},
			Pushes: []forge.Push{push(7, "a", "b")}}, state: FollowUp, since: 7, reviewed: 5},
		"fixes came": {reviews: forge.Reviews{Author: "ada", Requests: []forge.Request{asks(me, 3)}, Reviews: []forge.Review{says(me, 5, forge.VerdictChanges, "a")},
			Pushes: []forge.Push{push(7, "a", "b")}}, state: FollowUp, since: 7, reviewed: 5},
		"approved": {reviews: forge.Reviews{Author: "ada", Requests: []forge.Request{asks(me, 3)}, Reviews: []forge.Review{says(me, 5, forge.VerdictApproved, "a")}}, state: Done, reviewed: 5},
		"approved, then a push": {reviews: forge.Reviews{Author: "ada", Requests: []forge.Request{asks(me, 3)}, Reviews: []forge.Review{says(me, 5, forge.VerdictApproved, "a")},
			Pushes: []forge.Push{push(7, "a", "b")}}, state: Done, reviewed: 5},
		"an approval the push took back": {reviews: forge.Reviews{Author: "ada", Requests: []forge.Request{asks(me, 3)}, Reviews: []forge.Review{says(me, 5, forge.VerdictDismissed, "a")},
			Pushes: []forge.Push{push(7, "a", "b")}}, state: FollowUp, since: 7, reviewed: 5},
		"approved, then asked again": {reviews: forge.Reviews{Author: "ada", Requests: []forge.Request{asks(me, 3), asks(me, 8)}, Asked: []forge.Reviewer{me},
			Reviews: []forge.Review{says(me, 5, forge.VerdictApproved, "a")}}, state: FollowUp, since: 8, reviewed: 5},
		"thanked in the channel after the approval": {reviews: forge.Reviews{Author: "ada", Requests: []forge.Request{asks(me, 3)}, Reviews: []forge.Review{says(me, 5, forge.VerdictApproved, "a")}},
			mention: mention(9), state: Done, reviewed: 5},
		"thanked in the channel after a review nobody asked for": {reviews: forge.Reviews{Author: "ada", Reviews: []forge.Review{says(me, 5, forge.VerdictApproved, "a")}},
			mention: mention(9), state: Done, reviewed: 5, mentioned: true},
		"fixes came, then asked again": {reviews: forge.Reviews{Author: "ada", Requests: []forge.Request{asks(me, 3), asks(me, 9)}, Asked: []forge.Reviewer{me},
			Reviews: []forge.Review{says(me, 5, forge.VerdictChanges, "a")}, Pushes: []forge.Push{push(7, "a", "b")}}, state: FollowUp, since: 9, reviewed: 5},
		"the pushes are not read": {reviews: forge.Reviews{Author: "ada", Requests: []forge.Request{asks(me, 3)}, Reviews: []forge.Review{says(me, 5, forge.VerdictChanges, "a")}, PushesUnread: true},
			state: "", reviewed: 5},
		"the pushes are not read, and asked again": {reviews: forge.Reviews{Author: "ada", Requests: []forge.Request{asks(me, 3), asks(me, 8)}, Asked: []forge.Reviewer{me},
			Reviews: []forge.Review{says(me, 5, forge.VerdictChanges, "a")}, PushesUnread: true}, state: FollowUp, since: 8, reviewed: 5},
		"merged":                           {reviews: forge.Reviews{Author: "ada", Ended: noon(20), Requests: []forge.Request{asks(me, 3)}, Asked: []forge.Reviewer{me}}, state: Done},
		"merged, and named in the channel": {reviews: forge.Reviews{Author: "ada", Ended: noon(20)}, mention: mention(30), state: Done, mentioned: true},
		"a reviewer who is gone":           {reviews: forge.Reviews{Author: "ada", Reviews: []forge.Review{says(forge.Reviewer{Kind: forge.ReviewerPerson}, 5, forge.VerdictChanges, "a")}}, state: "-"},
	} {
		c.reviews.Opened = []time.Time{noon(0)}
		// An account is found in whatever case it was written.
		got, asked := AskedOf("olena", c.reviews, c.mention)
		if asked != (c.state != "-") {
			t.Errorf("%s: asked %v, %+v", name, asked, got)
			continue
		}
		if !asked {
			continue
		}
		var since, reviewed time.Time
		if c.since != 0 {
			since = noon(c.since)
		}
		if c.reviewed != 0 {
			reviewed = noon(c.reviewed)
		}
		if got.State != c.state || !got.Since.Equal(since) || !got.Reviewed.Equal(reviewed) || (got.Mention != nil) != c.mentioned || (got.Unread != "") != (c.state == "") || got.As != "olena" {
			t.Errorf("%s: %+v", name, got)
		}
	}
	// An account that is not known is nobody, not the one the forge does not name.
	gone := forge.Reviewer{Kind: forge.ReviewerPerson}
	if got, asked := AskedOf("", forge.Reviews{Requests: []forge.Request{asks(gone, 1)}, Asked: []forge.Reviewer{gone}}, nil); asked {
		t.Errorf("nobody is asked: %+v", got)
	}
}

func TestTheNewestEventOfARequestStands(t *testing.T) {
	event := func(seq int64, project string, in Incoming) journal.Event {
		reason, err := in.Reason()
		if err != nil {
			t.Fatal(err)
		}
		return journal.Event{Seq: seq, Scope: journal.Scope{Project: project}, Type: IncomingRequest, Reason: reason}
	}
	one := Incoming{Pull: "https://github.com/o/r/pull/1", Number: 1, As: "olena", State: New}
	two := Incoming{Pull: "https://github.com/o/r/pull/2", Number: 2, As: "olena", State: New}
	done := one
	done.State, done.As = Done, "Olena"
	taras := one
	taras.As = "taras"
	got, err := IncomingOf([]journal.Event{event(1, "p", one), event(2, "p", two), event(3, "q", done), event(4, "p", taras)})
	var said []string
	for _, k := range got {
		said = append(said, k.As+" "+k.Pull[len(k.Pull)-1:]+" "+string(k.State)+" "+k.Project)
	}
	if err != nil || !slices.Equal(said, []string{"olena 2 new p", "Olena 1 done q", "taras 1 new p"}) {
		t.Errorf("%q %v", said, err)
	}
	if _, err := IncomingOf([]journal.Event{{Seq: 9, Type: IncomingRequest, Reason: `{"schema":2}`}}); err == nil {
		t.Error("a record of another schema was read")
	}
}

func TestARequestInASentence(t *testing.T) {
	in := Incoming{Number: 12, Title: "Fix the parser", Author: "Ada", State: New}
	back := in
	back.State = FollowUp
	nobody := in
	nobody.Author, nobody.Title = "", ""
	for want, in := range map[string]Incoming{
		"Ada asks for your review: #12 Fix the parser":     in,
		"Back for your review: #12 Fix the parser, by Ada": back,
		"Somebody asks for your review: #12":               nobody,
	} {
		if got := in.Said(); got != want {
			t.Errorf("%q, want %q", got, want)
		}
	}
}
