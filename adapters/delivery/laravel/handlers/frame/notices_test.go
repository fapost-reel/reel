package frame_test

import (
	"testing"
	"time"

	"github.com/fapost-reel/reel/adapters/delivery/laravel/reeltest"
	"github.com/fapost-reel/reel/domain/nodes"
)

type notice struct {
	State, Reason, Where string
	At                   time.Time
}

// Jig: autopilot-run 213 and 251: a message that did not go out stands over every page until a later one
// gets through; the newest by its event counts, and with no chat there is nothing to warn of.
func TestAWarningStandsUntilAMessageGetsThrough(t *testing.T) {
	e := reeltest.New(t)
	r := e.Start("fix-login")
	e.Serve(e.Deps())
	at := time.Date(2026, 12, 25, 14, 2, 0, 0, time.UTC)
	banner := func() (got *notice) {
		t.Helper()
		e.Get("/projects/"+e.Project.ID).Prop(t, "notice", &got)
		return got
	}
	ended := func(event int64, channel nodes.Channel, state nodes.NoticeState, note string) {
		t.Helper()
		n := nodes.Notice{Event: event, Channel: channel, Project: e.Project.ID, Task: r.Task, Run: r.ID, Kind: "stop", State: nodes.NoticeDue, At: at, Updated: at}
		e.Must(e.Store.Write(e.Ctx, func(tx nodes.Tx) error {
			if err := tx.InsertNotice(n); err != nil {
				return err
			}
			n.State = nodes.NoticeSending
			if err := tx.UpdateNotice(n); err != nil {
				return err
			}
			if state == nodes.NoticeSending {
				return nil
			}
			n.State, n.Note = state, note
			return tx.UpdateNotice(n)
		}))
	}
	e.Must(e.Engine.SetChat(e.Ctx, "42", "Ada"))
	if got := banner(); got != nil {
		t.Fatalf("with no message: %+v", got)
	}
	ended(10, nodes.ChannelTelegram, nodes.NoticeFailed, "no connection to Telegram")
	want := notice{State: "failed", Reason: "no connection to Telegram", Where: "app · fix-login", At: at}
	if got := banner(); got == nil || *got != want {
		t.Fatalf("%+v", got)
	}
	// One that is under way, and what the Mac did, say nothing of Telegram.
	ended(11, nodes.ChannelTelegram, nodes.NoticeSending, "")
	ended(12, nodes.ChannelMac, nodes.NoticeSent, "")
	if got := banner(); got == nil || *got != want {
		t.Errorf("%+v", got)
	}
	ended(13, nodes.ChannelTelegram, nodes.NoticeSent, "")
	ended(9, nodes.ChannelTelegram, nodes.NoticeFailed, "older")
	if got := banner(); got != nil {
		t.Errorf("after one got through: %+v", got)
	}
	ended(14, nodes.ChannelTelegram, nodes.NoticeUnknown, "no answer")
	if got := banner(); got == nil || got.State != "unknown" {
		t.Errorf("%+v", got)
	}
	e.Must(e.Engine.SetChat(e.Ctx, "", ""))
	if got := banner(); got != nil {
		t.Errorf("with no chat: %+v", got)
	}
}
