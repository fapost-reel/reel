package sqlite

import (
	"context"
	"testing"
	"time"

	"github.com/fapost-reel/reel/domain/nodes"
)

// within fails the test when what it waits for is stuck behind a lock.
func within(t *testing.T, what string, done <-chan error) {
	t.Helper()
	select {
	case err := <-done:
		if err != nil {
			t.Errorf("%s: %v", what, err)
		}
	case <-time.After(2 * time.Second):
		t.Errorf("%s is waiting for a lock", what)
	}
}

func TestAReadDoesNotWaitForAWrite(t *testing.T) {
	f := newFixture(t)
	other, _ := engineOn(t, f.dir)
	held, release, written := make(chan struct{}), make(chan struct{}), make(chan error, 1)
	go func() {
		written <- f.store.Write(f.ctx, func(nodes.Tx) error {
			close(held)
			<-release
			return nil
		})
	}()
	<-held
	read := make(chan error, 1)
	go func() {
		read <- other.Read(context.Background(), func(tx nodes.Tx) error {
			_, err := tx.Project(f.project.ID)
			return err
		})
	}()
	within(t, "a read beside an open write", read)
	// The daemon has one Store, so the pool itself must not queue them either.
	go func() {
		read <- f.store.Read(context.Background(), func(tx nodes.Tx) error {
			_, err := tx.Project(f.project.ID)
			return err
		})
	}()
	within(t, "a read on the writer's own store", read)
	close(release)
	within(t, "the write", written)
}

func TestAReadSeesOneState(t *testing.T) {
	f := newFixture(t)
	_, engine := engineOn(t, f.dir)
	f.read(func(tx nodes.Tx) error {
		before, err := tx.Project(f.project.ID)
		if err != nil {
			return err
		}
		written := make(chan error, 1)
		go func() { written <- engine.SetAutopilot(f.ctx, f.project.ID, nodes.Stops) }()
		within(t, "a write beside an open read", written)
		after, err := tx.Project(f.project.ID)
		if before.Autopilot != nodes.Free || after.Autopilot != nodes.Free {
			t.Errorf("one read saw %s and then %s", before.Autopilot, after.Autopilot)
		}
		return err
	})
	f.read(func(tx nodes.Tx) error {
		p, err := tx.Project(f.project.ID)
		if p.Autopilot != nodes.Stops {
			t.Errorf("the next read sees %s", p.Autopilot)
		}
		return err
	})
}
