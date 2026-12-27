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
