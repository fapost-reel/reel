package sqlite

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"go.laravel.com/db"

	"github.com/fapost-reel/reel/domain/process"
	"github.com/fapost-reel/reel/domain/process/processtest"
)

// A build that knows no "unproven" would take such a verification for one that did not fail, so it does not
// open the records.
func TestABuildFromBeforeUnprovenRefusesTheRecords(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	known := slices.DeleteFunc(migrations(), func(m db.Migration) bool { return m.Name == "0022_unproven" })
	if _, err := open(context.Background(), f.dir, known, hooks{}); !errors.Is(err, ErrNewer) {
		t.Error("an older build opened the records", err)
	}
}

// A build that knows no press would run a verification again without the person's word, so it does not open the
// records.
func TestABuildFromBeforeThePressRefusesTheRecords(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	known := slices.DeleteFunc(migrations(), func(m db.Migration) bool { return m.Name == "0036_criterion" })
	if _, err := open(context.Background(), f.dir, known, hooks{}); !errors.Is(err, ErrNewer) {
		t.Error("an older build opened the records", err)
	}
}

// A build that does not know what a person left out could write that document again and send it, so it does not
// open the records.
func TestABuildFromBeforeLeavingOutRefusesTheRecords(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	known := slices.DeleteFunc(migrations(), func(m db.Migration) bool { return m.Name == "0043_leave_out" })
	if _, err := open(context.Background(), f.dir, known, hooks{}); !errors.Is(err, ErrNewer) {
		t.Error("an older build opened the records", err)
	}
}

// The mark that holds an open row to what the documents named is kept with the route of its run.
func TestTheNamedMarkIsStored(t *testing.T) {
	t.Parallel()
	route := processtest.Route(process.T1)
	route.Stages[2].Named = true
	kept := encodeRoute(route)
	got, err := decodeRoute(kept)
	if err != nil || !got.Stages[2].Named || got.Stages[0].Named || strings.Count(kept, `"named":true`) != 1 {
		t.Errorf("%+v, %v\n%s", got.Stages, err, kept)
	}
}
