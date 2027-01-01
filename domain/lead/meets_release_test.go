package lead_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/fapost-reel/reel/domain/nodes"
)

// A release holds the merges of its own project and of no other.
func TestAReleaseHoldsNoOtherProject(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p, _, _, l, stop := led(t, nil)
		defer func() { stop() }()
		other, err := p.engine(p.store).AddProject(p.ctx, t.TempDir())
		p.must(err)
		p.must(p.engine(p.store).SetTrust(p.ctx, other.ID, "", true))
		if _, held, err := l.HeldMerges(p.ctx, p.project); err != nil || !held {
			t.Fatalf("its own: held %v, %v", held, err)
		}
		if _, held, err := l.HeldMerges(p.ctx, other.ID); err != nil || held {
			t.Errorf("another: held %v, %v", held, err)
		}
	})
}

// The notes are not written again under a conversation about the run they would replace.
func TestAddingIsRefusedUnderAConversation(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p, r, tip, l, stop := led(t, nil)
		defer func() { stop() }()
		p.mergedSince(tip)
		l.Engine.Talking = func(run string) bool { return run == r.ID }
		_, err := l.AddToNotes(p.ctx, p.project, r.ID, nil)
		if !errors.Is(err, nodes.ErrRefused) || !strings.Contains(err.Error(), "a conversation about the run is open") {
			t.Errorf("%v", err)
		}
		p.untouched(r, nodes.RunWaiting)
	})
}

// A forge that does not answer a yes does not keep every other press waiting: within a minute it is
// not known, and nothing is sent.
func TestAYesDoesNotWaitForASilentForge(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p, r, _, _, stop := led(t, nil)
		defer func() { stop() }()
		e := p.engine(p.store)
		e.Branch = func(ctx context.Context, _, _ string) (string, error) {
			select {
			case <-ctx.Done():
				return "", ctx.Err()
			case <-time.After(time.Hour):
				return base, nil
			}
		}
		started := time.Now()
		err := e.Send(p.ctx, r.ID, digest, true)
		if waited := time.Since(started); !errors.Is(err, nodes.ErrRefused) || !strings.Contains(err.Error(), "not known") || waited > time.Minute {
			t.Errorf("after %v: %v", waited, err)
		}
		if got := p.run(r.ID); got.Need != nodes.NeedSend {
			t.Errorf("%s", p.state(r.ID))
		}
	})
}
