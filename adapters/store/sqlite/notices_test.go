package sqlite

import (
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/nodes"
)

// The database itself keeps one event to one message on a channel, and keeps a message from going back.
func TestAnEventHasOneMessageOnAChannel(t *testing.T) {
	f := newFixture(t)
	at := time.Date(2026, 12, 25, 10, 0, 0, 0, time.UTC)
	n := nodes.Notice{Event: 7, Channel: nodes.ChannelTelegram, Project: f.project.ID, Task: "a", Run: "r", Kind: "stop", State: nodes.NoticeDue, At: at, Updated: at}
	write := func(fn func(nodes.Tx) error) error { return f.store.Write(f.ctx, fn) }
	list := func(filter nodes.NoticeFilter) (out []nodes.Notice) {
		f.read(func(tx nodes.Tx) (err error) { out, err = tx.Notices(filter); return err })
		return out
	}
	f.must(write(func(tx nodes.Tx) error { return tx.InsertNotice(n) }))
	again := n
	again.Kind = "other"
	f.must(write(func(tx nodes.Tx) error { return tx.InsertNotice(again) }))
	mac := n
	mac.Channel = nodes.ChannelMac
	f.must(write(func(tx nodes.Tx) error { return tx.InsertNotice(mac) }))
	if got := list(nodes.NoticeFilter{Channel: nodes.ChannelTelegram}); len(got) != 1 || got[0] != n {
		t.Fatalf("%+v", got)
	}

	// What a message is of is written once, on one that has not ended too.
	if _, err := f.store.db.Pool().ExecContext(f.ctx, "update notices set task_id = 'c' where state = 'due'"); err == nil {
		t.Error("the task of a message was changed")
	}

	move := func(state nodes.NoticeState) error {
		moved := n
		moved.State = state
		return write(func(tx nodes.Tx) error { return tx.UpdateNotice(moved) })
	}
	if err := move(nodes.NoticeSent); !errors.Is(err, nodes.ErrRefused) {
		t.Errorf("sent before it was claimed: %v", err)
	}
	f.must(move(nodes.NoticeSending))
	if err := move(nodes.NoticeDue); !errors.Is(err, nodes.ErrRefused) {
		t.Errorf("due again: %v", err)
	}
	f.must(move(nodes.NoticeUnknown))
	for _, state := range []nodes.NoticeState{nodes.NoticeSending, nodes.NoticeSent, nodes.NoticeDue} {
		if err := move(state); !errors.Is(err, nodes.ErrRefused) {
			t.Errorf("after its end, %s: %v", state, err)
		}
	}
	if got := list(nodes.NoticeFilter{States: []nodes.NoticeState{nodes.NoticeDue}, Newest: true, Limit: 1}); len(got) != 1 || got[0].Channel != nodes.ChannelMac {
		t.Errorf("due: %+v", got)
	}
}

// The settings of the machine keep their defaults and what was set.
func TestWhatTheMachineTellsIsKept(t *testing.T) {
	f := newFixture(t)
	read := func() (m nodes.Machine) {
		f.read(func(tx nodes.Tx) (err error) { m, err = tx.Machine(); return err })
		return m
	}
	if m := read(); !m.NotifyMac || !m.NotifyAutopilot || m.NotifyManual || m.Chat != "" {
		t.Fatalf("%+v", m)
	}
	f.must(f.engine.SetChat(f.ctx, "-100", "Ada, group"))
	f.must(f.engine.SetNotify(f.ctx, nodes.NotifyMac, false))
	f.must(f.engine.SetNotify(f.ctx, nodes.NotifyManual, true))
	if m := read(); m.NotifyMac || !m.NotifyManual || m.Chat != "-100" || m.ChatName != "Ada, group" {
		t.Errorf("%+v", m)
	}
}

// The whole way of a message on the real store: selected from the journal, claimed, ended and swept, and
// a decision read back is still of its event's time, or the message about it would be empty.
func TestAMessageGoesItsWayOnTheDatabase(t *testing.T) {
	f := newFixture(t)
	f.must(f.engine.SetChat(f.ctx, "1", "Ada"))
	f.must(f.engine.SetNotify(f.ctx, nodes.NotifyManual, true))
	ask := executors.Result{Status: executors.Completed, Kind: artifacts.Questions, Artifact: []byte(
		`{"questions":[{"id":"q1","text":"Which store?","options":["sqlite","postgres"],"recommended":"sqlite","reason":"one machine"}]}`)}
	answer := func(r nodes.Run) {
		a := f.claim(r.ID)
		f.must(f.engine.Started(f.ctx, a.ID))
		f.must(f.engine.Finish(f.ctx, a.ID, ask))
	}
	answer(f.manual("a"))
	free, err := f.auto("b", 1)
	f.must(err)
	answer(free)

	_, skipped, err := f.engine.SelectNotices(f.ctx)
	if err != nil || len(skipped) != 0 {
		t.Fatal(skipped, err)
	}
	var said []string
	for {
		n, _, ok, err := f.engine.ClaimNotice(f.ctx, nodes.ChannelTelegram)
		f.must(err)
		if !ok {
			break
		}
		m, err := f.engine.NoticeMessage(f.ctx, n)
		f.must(err)
		said = append(said, m.Mark+" "+m.Task+" "+m.Body)
		f.must(f.engine.EndNotice(f.ctx, n, nodes.NoticeSent, ""))
	}
	if want := []string{"⏸ a Which store?", "🤖 b Which store? sqlite"}; !slices.Equal(said, want) {
		t.Errorf("%q", said)
	}
	if _, _, ok, err := f.engine.ClaimNotice(f.ctx, nodes.ChannelMac); !ok || err != nil {
		t.Fatal(ok, err)
	}
	f.must(f.engine.SweepNotices(f.ctx))
	f.read(func(tx nodes.Tx) error {
		list, err := tx.Notices(nodes.NoticeFilter{Channel: nodes.ChannelMac})
		if len(list) != 1 || list[0].State != nodes.NoticeUnknown {
			t.Errorf("%+v", list)
		}
		return err
	})

	// The database keeps every row and what it is of.
	for _, statement := range []string{"delete from notices", "update notices set task_id = 'c' where state = 'unknown'", "update notices set kind = 'x'"} {
		if _, err := f.store.db.Pool().ExecContext(f.ctx, statement); err == nil {
			t.Errorf("%s was taken", statement)
		}
	}
}
