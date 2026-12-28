package runs

import (
	"context"
	"errors"
	"strings"
	"time"

	"go.laravel.com/web"

	"github.com/fapost-reel/reel/adapters/delivery/laravel/handlers/frame"
	"github.com/fapost-reel/reel/domain/external"
	"github.com/fapost-reel/reel/domain/nodes"
)

// Team sends a message to the channel of a project's team on a person's press; lead.Leader does.
type Team interface {
	SendMessage(ctx context.Context, run string, seq int64, text string) error
}

// Channel is what was and is to be said to the team about the pull request of the run.
type Channel struct {
	// Ask is the message nobody has decided about yet, or one on its way; null for none.
	Ask  *ChannelMessage  `json:"ask"`
	Sent []ChannelMessage `json:"sent"`
	// Over says that the pull request ended: nobody reads the thread any more.
	Over bool `json:"over"`
	// Read says that the thread of the request was read, and what follows is what the team did there. More says that there
	// are more replies than were read; then nobody knows the last.
	Read      bool       `json:"read"`
	Replies   int        `json:"replies"`
	More      bool       `json:"more"`
	LastReply *time.Time `json:"lastReply"`
	Reactions []reaction `json:"reactions"`
	Unread    string     `json:"unread"`
	Since     *time.Time `json:"unreadAt"`
}

type reaction struct {
	Name  string `json:"name"`
	Count int    `json:"count"`
}

// ChannelMessage is one message; Seq names its question for the answer.
type ChannelMessage struct {
	Seq     int64  `json:"seq"`
	Moment  string `json:"moment"`
	State   string `json:"state"`
	Text    string `json:"text"`
	Channel string `json:"channel"`
	Team    string `json:"team"`
	As      string `json:"as"`
	Private bool   `json:"private"`
	Shared  bool   `json:"shared"`
	// Place is the address of the channel, Link that of the message, "" while it is not known.
	Place  string    `json:"place"`
	Link   string    `json:"link"`
	Why    string    `json:"why"`
	Looked bool      `json:"looked"`
	At     time.Time `json:"at"`
}

// loadChannel leaves the channel out while nothing of it is to be seen: a message that was skipped is in the journal.
func (l *loaded) loadChannel(tx nodes.Tx, run nodes.Run) error {
	t, found, err := nodes.TalkOfRun(tx, run)
	if err != nil || !found {
		return err
	}
	shown := func(m external.Message) ChannelMessage {
		return ChannelMessage{Seq: m.Seq, Moment: string(m.Moment), State: strings.TrimPrefix(m.State, external.ChannelEvents), Text: m.Text,
			Channel: m.Place.Name, Team: m.Place.Team, As: m.Place.As, Private: m.Place.Private, Shared: m.Place.Shared, Place: m.Place.Link,
			Link: m.Link, Why: m.Why, Looked: m.Looked, At: m.At}
	}
	out := &Channel{Sent: []ChannelMessage{}, Over: t.Ended, Read: t.Read, Replies: t.Heard.Replies, More: t.Heard.More, Reactions: []reaction{}, Unread: t.Unread}
	for _, m := range t.All {
		if m.State == external.MessageSent {
			out.Sent = append(out.Sent, shown(m))
		}
	}
	if m := t.Open(); m != nil {
		ask := shown(*m)
		out.Ask = &ask
	}
	for _, r := range t.Heard.Reactions {
		out.Reactions = append(out.Reactions, reaction(r))
	}
	if !t.Heard.Last.IsZero() && !t.Heard.More {
		out.LastReply = &t.Heard.Last
	}
	if t.Unread != "" {
		out.Since = &t.UnreadAt
	}
	if out.Ask != nil || len(out.Sent) > 0 || out.Unread != "" {
		l.Channel = out
	}
	return nil
}

type messageForm struct {
	// Ask is the question the page showed.
	Ask  int64  `json:"ask"`
	Do   string `json:"do"`
	Text string `json:"text"`
}

// Message is the person's word on a message to the team. It takes no lock of the actions: Slack may take its time,
// and the records let one press through.
func (h *Handler) Message(r *web.Request) *web.Response {
	form, err := r.Bind[messageForm]()
	if err != nil {
		return web.Fail(err)
	}
	project, run := r.PathValue("project"), r.PathValue("run")
	if err := h.Store.Read(r, func(tx nodes.Tx) error {
		of, err := tx.Run(run)
		if err == nil && of.Project != project {
			err = nodes.ErrNotFound
		}
		return err
	}); err != nil {
		return frame.Fail(err)
	}
	switch form.Do {
	case "send":
		if h.Team == nil {
			return web.Invalid("action", "Nothing was done. This Reel sends no messages.")
		}
		// A field of a page ends its lines as a form does.
		err = h.Team.SendMessage(r, run, form.Ask, strings.ReplaceAll(form.Text, "\r\n", "\n"))
	case "skip":
		err = h.Engine.SkipMessage(r, run, form.Ask)
	case "arrived", "lost":
		err = h.Engine.AnswerMessage(r, run, form.Ask, form.Do == "arrived")
	default:
		return web.Invalid("action", "Nothing was done. Choose what to do with the message.")
	}
	switch {
	case errors.Is(err, nodes.ErrRefused):
		return web.Invalid("action", "Nothing was done. "+said(err))
	case err != nil:
		return frame.Fail(err)
	}
	return web.Back()
}
