package sqlite

import (
	"testing"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/nodes"
)

// What a publication leaves behind: the artifact, the statuses and the events.
func (f *fixture) traces(run, attempt string) (artifactCount, eventCount int, node nodes.NodeStatus, state nodes.AttemptStatus) {
	f.Helper()
	f.read(func(tx nodes.Tx) error {
		list, err := tx.Artifacts(f.project.ID, "a")
		if err != nil {
			return err
		}
		events, err := tx.Events(0, 0)
		if err != nil {
			return err
		}
		a, err := tx.Attempt(attempt)
		artifactCount, eventCount, state = len(list), len(events), a.Status
		return err
	})
	return artifactCount, eventCount, f.node(run).Status, state
}

func TestAPublicationHappensAsAWholeOrNotAtAll(t *testing.T) {
	f := newFixture(t)
	run := f.manual("a")
	attempt := f.claim(run.ID)
	artifactsBefore, eventsBefore, nodeBefore, attemptBefore := f.traces(run.ID, attempt.ID)

	// The last step of a publication is the next node: its failure comes after the envelope, the
	// statuses and their events were written.
	_, err := f.store.db.ExecContext(f.ctx, "create trigger broken before insert on nodes begin select raise(abort, 'broken'); end")
	f.must(err)
	if err := f.engine.Finish(f.ctx, attempt.ID, output(artifacts.Specification)); err == nil {
		t.Fatal("the publication did not fail")
	}
	artifactsAfter, eventsAfter, nodeAfter, attemptAfter := f.traces(run.ID, attempt.ID)
	if artifactsAfter != artifactsBefore || eventsAfter != eventsBefore || nodeAfter != nodeBefore || attemptAfter != attemptBefore {
		t.Fatalf("left behind: %d artifacts (was %d), %d events (was %d), node %s, attempt %s",
			artifactsAfter, artifactsBefore, eventsAfter, eventsBefore, nodeAfter, attemptAfter)
	}

	_, err = f.store.db.ExecContext(f.ctx, "drop trigger broken")
	f.must(err)
	f.must(f.engine.Finish(f.ctx, attempt.ID, output(artifacts.Specification)))
	if n, _, _, state := f.traces(run.ID, attempt.ID); n != artifactsBefore+1 || state != nodes.AttemptCompleted || f.node(run.ID).Stage != "implement" {
		t.Errorf("%d artifacts, attempt %s", n, state)
	}
	// The failed publication left no gap in the numbers a reader follows.
	f.read(func(tx nodes.Tx) error {
		events, err := tx.Events(0, 0)
		for i, e := range events {
			if e.Seq != int64(i+1) {
				t.Errorf("the event %d has the number %d", i+1, e.Seq)
			}
		}
		return err
	})
}
