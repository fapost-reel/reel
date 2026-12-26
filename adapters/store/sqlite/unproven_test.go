package sqlite

import (
	"context"
	"errors"
	"slices"
	"testing"

	"go.laravel.com/db"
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
