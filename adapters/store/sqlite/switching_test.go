package sqlite

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"testing"

	"go.laravel.com/db"

	"github.com/fapost-reel/reel/domain/external"
	"github.com/fapost-reel/reel/domain/forge"
	"github.com/fapost-reel/reel/domain/journal"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/process"
)

// A copy that is gone is refused before anything is noted, so that the records stay in use.
func TestAMissingCopyIsNotPutBack(t *testing.T) {
	ctx, dir := context.Background(), kept(t)
	if err := Rewind(ctx, dir, "reel-gone.db"); err == nil {
		t.Fatal("a copy that is not there was put back")
	}
	s, err := Open(ctx, dir)
	if err != nil {
		t.Fatalf("the records cannot be opened any more: %v", err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	if projects, _ := projectsIn(t, filepath.Join(dir, File)); !slices.Equal(projects, []string{"one"}) {
		t.Fatal(projects)
	}
}

// The reviews are read by themselves right after an update: that is no work which going back would lose.
// The end of a stage is.
func TestAReadingOfReviewsIsNoWorkToLose(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	source := outsideSource()
	route := source.Proc.Routes[process.T1]
	route.External = []external.Stage{{Name: "team-review", Signal: external.Approved}}
	source.Proc.Routes[process.T1] = route
	f.engine.Source = source
	run := f.manual("a")
	for _, stage := range run.Route.Stages {
		f.must(f.engine.Finish(f.ctx, f.claim(run.ID).ID, output(stage.Output)))
	}
	last := func() int64 {
		n, err := LastWork(f.ctx, f.dir)
		f.must(err)
		return n
	}
	before := last()
	f.must(f.engine.RecordReviews(f.ctx, run.ID, forge.Reviews{Author: "author"}))
	f.must(f.engine.ReviewsUnread(f.ctx, run.ID, "no account", true))
	if got := last(); before == 0 || got != before {
		t.Errorf("after two readings the last is %d, it was %d", got, before)
	}
	f.must(f.engine.RecordReviews(f.ctx, run.ID, forge.Reviews{Author: "author", Approved: f.waits(run.ID)[0].Began}))
	if got := last(); got <= before {
		t.Errorf("the end of the stage is not counted: %d, it was %d", got, before)
	}
}

// A build that knows no readings of reviews would take one for the last move of a run, so it does not open
// the records.
func TestABuildFromBeforeReviewsRefusesTheRecords(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	known := slices.DeleteFunc(migrations(), func(m db.Migration) bool { return m.Name == "0026_reviews" })
	if _, err := open(context.Background(), f.dir, known, hooks{}); !errors.Is(err, ErrNewer) {
		t.Error("an older build opened the records", err)
	}
}

// Where a card was read is no work which going back would lose: it is read again. A move is.
func TestAReadingOfACardIsNoWorkToLose(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	d := external.DeclaredBoard{Server: external.BoardServer{Command: []string{"tracker-mcp"}}, Columns: []string{"Open", "Doing"},
		Policy: external.Forward, Moves: external.BoardMoves{Started: "Doing"}}
	d.Read.Tool, d.Read.Arguments, d.Read.Column = "get", map[string]any{"id": "{issue}"}, "state"
	d.Move.Tool, d.Move.Arguments = "set", map[string]any{"id": "{issue}", "state": "{column}"}
	setup, err := external.BuildBoard(d, nil)
	f.must(err)
	f.must(f.engine.AllowBoard(f.ctx, f.project.ID, setup))
	run := f.manual("FP-1")
	look := nodes.CardLook{Project: f.project.ID, Issue: "FP-1", Setup: setup, Files: nodes.BoardFiles{Open: map[string]string{"FP-1": "FP-1"}}}
	last := func() int64 {
		n, err := LastWork(f.ctx, f.dir)
		f.must(err)
		return n
	}
	before := last()
	f.must(f.engine.CardUnread(f.ctx, look, "no answer"))
	look.Column = "Doing"
	if to, err := f.engine.CardRead(f.ctx, look); to != "" || err != nil {
		t.Fatalf("%q %v", to, err)
	}
	if got := last(); before == 0 || got != before {
		t.Errorf("after a reading the last is %d, it was %d", got, before)
	}
	f.must(f.engine.Cancel(f.ctx, run.ID, ""))
	f.manual("FP-1")
	before = last()
	look.Column = "Open"
	if _, err := f.engine.CardRead(f.ctx, look); err != nil {
		t.Fatal(err)
	}
	if got := last(); got <= before {
		t.Errorf("a question about the card is not counted: %d, it was %d", got, before)
	}
}

// A build that knows no messages to the team would take one for the last move of a run.
func TestABuildFromBeforeTheTeamsChannelRefusesTheRecords(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	known := slices.DeleteFunc(migrations(), func(m db.Migration) bool { return m.Name == "0029_channel" })
	if _, err := open(context.Background(), f.dir, known, hooks{}); !errors.Is(err, ErrNewer) {
		t.Error("an older build opened the records", err)
	}
}

// A question to the person and what is read of the channel are made again. Going back past a message that was sent
// would have it go out twice.
func TestOnlyWhatWentToTheTeamIsWorkToLose(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	run := f.manual("a")
	last := func() int64 {
		n, err := LastWork(f.ctx, f.dir)
		f.must(err)
		return n
	}
	record := func(kind string) {
		f.must(f.store.Write(f.ctx, func(tx nodes.Tx) error {
			return tx.AppendEvent(journal.Event{Scope: journal.Scope{Project: f.project.ID, Task: "a", Run: run.ID}, Type: kind, Actor: journal.Reel, Version: "test", OccurredAt: run.CreatedAt, RecordedAt: run.CreatedAt})
		}))
	}
	before := last()
	for kind, work := range map[string]bool{external.MessageAsks: false, external.ChannelHeard: false, external.ChannelUnread: false,
		external.MessageSending: true, external.MessageSent: true, external.MessageFailed: true, external.MessageUnknown: true, external.MessageSkipped: true} {
		record(kind)
		if got := last(); (got != before) != work {
			t.Errorf("%s: the last work is %d, it was %d", kind, got, before)
		}
		before = last()
	}
}
