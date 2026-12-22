package live_test

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"slices"
	"testing"

	"github.com/fapost-reel/reel/adapters/delivery/laravel/live"
	"github.com/fapost-reel/reel/adapters/delivery/laravel/reeltest"
	"github.com/fapost-reel/reel/domain/nodes"
)

var errDown = errors.New("down")

type flaky struct {
	nodes.Store
	down bool
}

func (s *flaky) Read(ctx context.Context, fn func(nodes.Tx) error) error {
	if s.down {
		return errDown
	}
	return s.Store.Read(ctx, fn)
}

type sender struct {
	down bool
	sent []live.Message
}

func (s *sender) send(_ context.Context, m live.Message) error {
	if s.down {
		return errDown
	}
	s.sent = append(s.sent, m)
	return nil
}

func (s *sender) take() []live.Message {
	out := s.sent
	s.sent = nil
	return out
}

func last(e *reeltest.Env) (seq int64) {
	e.Helper()
	e.Must(e.Store.Read(e.Ctx, func(tx nodes.Tx) (err error) {
		seq, err = tx.LastEvent()
		return err
	}))
	return seq
}

// AC-03: a store or a Reverb that fails for a while costs a delay, never an event.
func TestFollowerGoesOnAfterAFailure(t *testing.T) {
	e := reeltest.New(t)
	store, to := &flaky{Store: e.Store, down: true}, &sender{}
	f := &live.Follower{Store: store, Send: to.send, Log: slog.New(slog.DiscardHandler)}
	poll := func() error { return f.Poll(e.Ctx) }

	if poll() == nil {
		t.Error("a store that is down is no success")
	}
	store.down = false
	e.Must(poll()) // takes the place where the journal ends
	if got := to.take(); len(got) != 0 {
		t.Errorf("what was there before is not sent: %+v", got)
	}

	e.Must(e.Engine.SetAutopilot(e.Ctx, e.Project.ID, nodes.Stops))
	switched := live.Message{Project: e.Project.ID, Seq: last(e)}
	store.down = true
	if poll() == nil {
		t.Error("a store that is down is no success")
	}
	store.down, to.down = false, true
	if poll() == nil {
		t.Error("a message that was not sent is no success")
	}
	to.down = false
	e.Must(poll())
	if got := to.take(); !slices.Equal(got, []live.Message{switched}) {
		t.Errorf("after the failures: %+v, want %+v", got, switched)
	}
	e.Must(poll())
	if got := to.take(); len(got) != 0 {
		t.Errorf("sent again: %+v", got)
	}
}

// Events of one poll make one message for each run, and one for what belongs to no run.
func TestOneMessageForEachRun(t *testing.T) {
	e := reeltest.New(t)
	to := &sender{}
	f := &live.Follower{Store: e.Store, Send: to.send, Log: slog.New(slog.DiscardHandler)}
	e.Must(f.Poll(e.Ctx))
	first := e.Start("first")
	e.Must(e.Engine.SetAutopilot(e.Ctx, e.Project.ID, nodes.Free))
	e.Claim(first.ID)
	e.Must(f.Poll(e.Ctx))

	got := to.take()
	if len(got) != 2 || got[0].Run != "" || got[1].Run != first.ID || got[1].Seq != last(e) || got[0].Seq >= got[1].Seq {
		t.Fatalf("%+v", got)
	}
	// Nothing of the events themselves goes out.
	raw, err := json.Marshal(got[1])
	e.Must(err)
	var fields map[string]any
	e.Must(json.Unmarshal(raw, &fields))
	if len(fields) != 3 || fields["project"] != e.Project.ID || fields["run"] != first.ID || fields["seq"] == nil {
		t.Errorf("%s", raw)
	}
}

// A journal that grew by more than one read holds is followed in parts, one a poll.
func TestFollowerReadsInParts(t *testing.T) {
	e := reeltest.New(t)
	to := &sender{}
	f := &live.Follower{Store: e.Store, Send: to.send, Log: slog.New(slog.DiscardHandler)}
	e.Must(f.Poll(e.Ctx))
	for range 300 {
		e.Must(e.Engine.SetAutopilot(e.Ctx, e.Project.ID, nodes.Free))
		e.Must(e.Engine.SetAutopilot(e.Ctx, e.Project.ID, nodes.Off))
	}
	e.Must(f.Poll(e.Ctx))
	if got := to.take(); len(got) != 1 || got[0].Seq >= last(e) {
		t.Fatalf("the first part: %+v", got)
	}
	e.Must(f.Poll(e.Ctx))
	if got := to.take(); len(got) != 1 || got[0].Seq != last(e) {
		t.Errorf("the rest: %+v", got)
	}
}
