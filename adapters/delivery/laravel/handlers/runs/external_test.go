package runs_test

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/fapost-reel/reel/adapters/delivery/laravel/reeltest"
	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/external"
	"github.com/fapost-reel/reel/domain/forge"
	"github.com/fapost-reel/reel/domain/process"
	"github.com/fapost-reel/reel/domain/process/processtest"
)

// goesOutside has the runs of T1 end in two stages outside Reel.
func goesOutside(e *reeltest.Env) {
	route := processtest.Shipping(process.T1)
	route.External = []external.Stage{{Name: "team-review", Signal: external.Person}, {Name: "qa", Signal: external.Person}}
	source := processtest.New()
	source.Proc.Routes[process.T1] = route
	e.Engine.Source = source
}

type shownWait struct {
	From, To *time.Time
	Why      string
}

type shownReview struct {
	Read, Over    bool
	Error, Unread string
	UnreadAt      *time.Time
	Rounds        int
	Reviewers     []struct {
		Name, Kind, State string
		Rounds            []struct {
			Verdict       string
			Reviewed      bool
			Review, Fixes *shownWait
		}
	}
}

// The review of the pull request is on the page from the moment there is one: as not read yet, as it was
// read, and as it was read before with why it is not any more.
func TestThePageShowsTheReviewOfThePullRequest(t *testing.T) {
	t.Parallel()
	e := reeltest.New(t)
	goesOutside(e)
	source := e.Engine.Source.(*processtest.Source)
	route := source.Proc.Routes[process.T1]
	route.External[0].Signal = external.Approved
	source.Proc.Routes[process.T1] = route
	serveWith(e, &machine{e: e})
	r := e.Start("a")
	show := func() (run struct {
		Review  *shownReview
		Outside []struct{ Signal, Stuck string }
	}) {
		e.Get(path(e, r)).Prop(e, "run", &run)
		return run
	}
	if got := show(); got.Review != nil {
		t.Fatalf("before there is a pull request: %+v", got.Review)
	}
	upToShip(e, r)
	pull, err := artifacts.EncodePullRequest(artifacts.PullRequestContent{
		URL: "https://example.invalid/pull/1", Number: 1, Branch: "b", Commit: strings.Repeat("0", 40),
	})
	e.Must(err)
	e.Finish(e.Claim(r.ID).ID, artifacts.PullRequest, pull)
	if got := show(); got.Review == nil || got.Review.Read || got.Review.Unread != "" || got.Outside[0].Signal != "approved" || got.Outside[0].Stuck != "" {
		t.Fatalf("not read yet: %+v", got)
	}

	opened := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	at := func(minutes int) time.Time { return opened.Add(time.Duration(minutes) * time.Minute) }
	alice := forge.Reviewer{Name: "alice", Kind: forge.ReviewerPerson}
	read := forge.Reviews{Author: "author", Opened: []time.Time{opened},
		Requests: []forge.Request{{Who: forge.Reviewer{Kind: forge.ReviewerTeam}, At: at(1)}}, Asked: []forge.Reviewer{{Kind: forge.ReviewerTeam}},
		Reviews: []forge.Review{{Who: alice, At: at(20), Verdict: forge.VerdictChanges, Commit: "A"}}, PushesUnread: true}
	e.Must(e.Engine.RecordReviews(e.Ctx, r.ID, read))
	got := show().Review
	if !got.Read || got.Over || got.Rounds != 1 || len(got.Reviewers) != 2 {
		t.Fatalf("%+v", got)
	}
	team, person := got.Reviewers[0], got.Reviewers[1]
	if team.Name != "" || team.Kind != "team" || team.State != "new" || team.Rounds[0].Reviewed || !team.Rounds[0].Review.From.Equal(at(1)) || team.Rounds[0].Review.To != nil || team.Rounds[0].Fixes != nil {
		t.Errorf("the team: %+v", team)
	}
	if one := person.Rounds[0]; person.Name != "alice" || person.State != "" || !one.Reviewed || one.Verdict != "changes_requested" || one.Review.Why != "not_asked" || one.Review.From != nil || one.Fixes.Why != "untold" {
		t.Errorf("the person: %+v %+v %+v", person, one.Review, one.Fixes)
	}

	e.Must(e.Engine.ReviewsUnread(e.Ctx, r.ID, "github: first may not read the reviews of owner/name", true))
	broken := show()
	if got := broken.Review; !got.Read || got.Rounds != 1 || got.Unread != "first may not read the reviews of owner/name" || got.UnreadAt == nil || broken.Outside[0].Stuck != "unread" || broken.Outside[1].Stuck != "" {
		t.Errorf("no longer read: %+v %+v", got, broken.Outside)
	}
	read.Ended = at(60)
	e.Must(e.Engine.RecordReviews(e.Ctx, r.ID, read))
	if last := show(); !last.Review.Over || last.Review.Unread != "" || last.Review.UnreadAt != nil || last.Review.Reviewers[1].State != "done" || last.Outside[0].Stuck != "over" {
		t.Errorf("over: %+v %+v", last.Review, last.Outside)
	}
}

type shownOutside struct {
	Status  string
	Outside []struct {
		Name, Signal string
		Wait         int64
		Span         *struct{ Open bool }
	}
	History []struct{ By, Kind, Stage string }
	Stages  []struct{ Name string }
}

// The page shows the stages outside in their order, ends the one that waits and is refused what it
// showed before. The run of another project is not this one's to end.
func TestTheWaitOutsideIsEndedOnThePage(t *testing.T) {
	t.Parallel()
	e := reeltest.New(t)
	goesOutside(e)
	serveWith(e, &machine{e: e})
	r := e.Start("a")
	address := path(e, r)
	show := func() (run shownOutside) {
		e.Get(address).Prop(e, "run", &run)
		if len(run.Outside) != 2 {
			t.Fatalf("the stages outside: %+v", run)
		}
		return run
	}
	if got := show(); got.Outside[0].Span != nil || got.Outside[0].Wait != 0 || len(got.Stages) != 5 {
		t.Fatalf("before the end of the run: %+v", got)
	}
	upToShip(e, r)
	pull, err := artifacts.EncodePullRequest(artifacts.PullRequestContent{
		URL: "https://example.invalid/pull/1", Number: 1, Branch: "b", Commit: strings.Repeat("0", 40),
	})
	e.Must(err)
	e.Finish(e.Claim(r.ID).ID, artifacts.PullRequest, pull)

	first := show()
	if o := first.Outside; first.Status != "completed" || o[0].Name != "team-review" || o[0].Signal != "person" ||
		o[0].Wait == 0 || o[0].Span == nil || !o[0].Span.Open || o[1].Wait != 0 || o[1].Span != nil {
		t.Fatalf("after the end of the run: %+v", first)
	}
	end := func(project string) reeltest.Page {
		return e.Post(address, "/projects/"+project+"/runs/"+r.ID+"/end-external", fmt.Sprintf(`{"wait":%d}`, first.Outside[0].Wait))
	}
	if page := end(e.AddProject("other").ID); page.Status != 404 || !show().Outside[0].Span.Open {
		t.Errorf("from another project: %d", page.Status)
	}
	if said := refusal(e, end(e.Project.ID), "action"); said != "" {
		t.Fatal(said)
	}
	second := show()
	if o := second.Outside; o[0].Span.Open || o[1].Span == nil || !o[1].Span.Open {
		t.Fatalf("after the first press: %+v", o)
	}
	if said := refusal(e, end(e.Project.ID), "action"); !strings.Contains(said, "ended already") {
		t.Errorf("the second press: %q", said)
	}
	if !show().Outside[1].Span.Open {
		t.Error("the second press ended the next stage")
	}
	if h := second.History; len(h) != 1 || h[0].By != "person" || h[0].Kind != external.Ended || h[0].Stage != "team-review" {
		t.Errorf("decisions: %+v", h)
	}
}
