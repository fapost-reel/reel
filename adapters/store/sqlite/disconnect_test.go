package sqlite

import (
	"context"
	"errors"
	"testing"

	"github.com/fapost-reel/reel/domain/nodes"
)

func TestADisconnectedProjectIsStored(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	other, err := f.engine.AddProject(f.ctx, "/work/other")
	f.must(err)
	f.must(f.engine.DisconnectProject(f.ctx, other.ID))
	stored := func(connected, away int) {
		t.Helper()
		f.read(func(tx nodes.Tx) error {
			projects, err := tx.Projects()
			if err != nil {
				return err
			}
			gone, err := tx.Disconnected()
			if len(projects) != connected || len(gone) != away {
				t.Errorf("%d connected, %d away", len(projects), len(gone))
			}
			_, missing := tx.Project(other.ID)
			if errors.Is(missing, nodes.ErrNotFound) != (away == 1) {
				t.Errorf("asked for by its id: %v", missing)
			}
			return err
		})
	}
	stored(1, 1)
	back, err := f.engine.AddProject(f.ctx, "/work/other")
	f.must(err)
	if back.ID != other.ID {
		t.Errorf("%s came back as %s", other.ID, back.ID)
	}
	stored(2, 0)
}

// A build that knows no disconnected project would lead it on, so it leaves the records alone.
func TestABuildFromBeforeDisconnectingRefusesTheRecords(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	known := migrations()
	for i, m := range known {
		if m.Name == "0023_disconnected" {
			known = known[:i]
			break
		}
	}
	if _, err := open(context.Background(), f.dir, known, hooks{}); !errors.Is(err, ErrNewer) {
		t.Error("an older build opened the records", err)
	}
}
