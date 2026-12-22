// Package live follows the journal and tells the pages that there is something new. A message
// carries no content: the page reads what it shows from the database.
package live

import (
	"context"
	"log/slog"
	"time"

	"github.com/fapost-reel/reel/domain/journal"
	"github.com/fapost-reel/reel/domain/nodes"
)

// Name is what the page listens for.
const Name = "journal"

const (
	every = 250 * time.Millisecond
	batch = 500
)

// Message says that a run of a project has events up to Seq. Run is "" for those of the project
// itself, such as the autopilot's switch.
type Message struct {
	Project string `json:"project"`
	Run     string `json:"run"`
	Seq     int64  `json:"seq"`
}

// Follower reads the journal as any process writes it. It is used by one goroutine at a time.
type Follower struct {
	Store nodes.Store
	Send  func(context.Context, Message) error
	Log   *slog.Logger

	cursor  int64
	started bool
}

// Run polls until the context ends. A failure is logged and tried again.
func (f *Follower) Run(ctx context.Context) {
	tick := time.NewTicker(every)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
		if err := f.Poll(ctx); err != nil && ctx.Err() == nil {
			f.Log.Error("the page is not told about new events yet", "error", err)
		}
	}
}

// Poll sends one message for each run that has new events, among a bounded number of them: the
// next call goes on from there. The first call only takes the place
// where the journal ends. The cursor moves past a batch only when all its messages were sent: a
// message sent twice costs a page one reload, a lost one leaves it stale.
func (f *Follower) Poll(ctx context.Context) error {
	if !f.started {
		err := f.Store.Read(ctx, func(tx nodes.Tx) (err error) {
			f.cursor, err = tx.LastEvent()
			return err
		})
		f.started = err == nil
		return err
	}
	var events []journal.Event
	if err := f.Store.Read(ctx, func(tx nodes.Tx) (err error) {
		events, err = tx.Events(f.cursor, batch)
		return err
	}); err != nil || len(events) == 0 {
		return err
	}
	for _, m := range group(events) {
		if err := f.Send(ctx, m); err != nil {
			return err
		}
	}
	f.cursor = events[len(events)-1].Seq
	return nil
}

// group makes one message of each run, in the order the runs first appear.
func group(events []journal.Event) []Message {
	var out []Message
	at := map[[2]string]int{}
	for _, e := range events {
		// Without a project there is no channel to send on.
		if e.Project == "" {
			continue
		}
		key := [2]string{e.Project, e.Run}
		i, seen := at[key]
		if !seen {
			i, at[key] = len(out), len(out)
			out = append(out, Message{Project: e.Project, Run: e.Run})
		}
		out[i].Seq = e.Seq
	}
	return out
}
