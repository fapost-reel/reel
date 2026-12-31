package lead_test

import (
	"testing"
	"testing/synctest"

	"github.com/fapost-reel/reel/domain/lead"
	"github.com/fapost-reel/reel/domain/nodes"
)

// The page reads of the run what a person decides by: the number, the notes, and whether they may
// be written again. A cancelled run says nothing.
func TestTheRunOfAReleaseIsRead(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p, r, tip, l, stop := led(t, nil)
		defer func() { stop() }()
		read := func() lead.Release {
			p.t.Helper()
			got, err := l.ReadRelease(p.ctx, p.project, nil, nil)
			p.must(err)
			return got
		}
		got := read()
		if got.Run == nil || got.Run.Run.ID != r.ID || got.Run.Stage != "ship" || got.Run.Number != "1.1.0" || got.Run.Report == nil ||
			len(got.Run.Told.Changes) != 2 || !got.Run.Again || got.Held == nil || !got.Held.Until.IsZero() && got.Run.Run.Status != nodes.RunWaiting {
			t.Fatalf("%+v %+v", got.Run, got.Held)
		}
		p.mergedSince(tip)
		next := p.again(l, r)
		p.waitingToSend(next)
		if got = read(); got.Run.Run.ID != next.ID || len(got.Run.Changed) != 0 || len(got.Run.Told.Changes) != 3 {
			t.Errorf("%+v", got.Run)
		}
		p.must(p.engine(p.store).Cancel(p.ctx, next.ID, ""))
		settle()
		if got = read(); got.Run != nil {
			t.Errorf("a cancelled run is shown: %+v", got.Run)
		}
	})
}

// A run that failed is named while its task is still the plan: the page would else say nothing of it.
func TestAFailedRunOfAReleaseIsNamed(t *testing.T) {
	p := newPreparing(t)
	run, err := p.prepare(lead.ReleaseAsk{})
	p.must(err)
	p.must(p.store.Write(p.ctx, func(tx nodes.Tx) error {
		r, err := tx.Run(run.ID)
		if err != nil {
			return err
		}
		r.Status, r.Reason = nodes.RunFailed, "no attempt is left"
		return tx.UpdateRun(r)
	}))
	l := p.leading()
	got, err := l.ReadRelease(p.ctx, p.project, nil, nil)
	p.must(err)
	if got.Run != nil || got.Failed == nil || *got.Failed != (lead.ReleaseFailed{ID: run.ID, Reason: "no attempt is left"}) {
		t.Fatalf("%+v %+v", got.Run, got.Failed)
	}
	p.must(l.DropRelease(p.ctx, p.project, run.Task, got.Revision))
	got, err = l.ReadRelease(p.ctx, p.project, nil, nil)
	p.must(err)
	if got.Failed != nil {
		t.Errorf("of a dropped release: %+v", got.Failed)
	}
}
