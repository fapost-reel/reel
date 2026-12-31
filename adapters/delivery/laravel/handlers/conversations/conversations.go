// Package conversations shows the conversations of a project: those that were held, what each cost
// apart from the runs, which can be gone on with and why not, what the agent acted on, and beside
// them what waits for the person.
package conversations

import (
	"context"
	"log/slog"
	"slices"
	"strings"
	"time"

	"go.laravel.com/inertia"
	"go.laravel.com/web"

	"github.com/fapost-reel/reel/adapters/delivery/acts"
	"github.com/fapost-reel/reel/adapters/delivery/laravel/handlers/frame"
	"github.com/fapost-reel/reel/adapters/delivery/laravel/terminal"
	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/journal"
	"github.com/fapost-reel/reel/domain/lead"
	"github.com/fapost-reel/reel/domain/nodes"
)

const (
	// client is what the journal names the agent of a conversation on the page.
	client = lead.ConversationClient
	// spentWindow is what the sum of the conversations' cost covers.
	spentWindow = 30 * 24 * time.Hour
)

// Talks says which conversations of a project have their words kept and which are open.
type Talks interface {
	Kept(ctx context.Context, project, name string) bool
	Open(name string) bool
}

// Lives says how the live conversations stand.
type Lives interface {
	Live(name string) (terminal.Live, bool)
}

type Handler struct {
	Store nodes.Store
	// Talks is nil where no conversation is held, and No says why.
	Talks Talks
	// Lives is nil where no conversation is held.
	Lives Lives
	No    string
	Now   func() time.Time
	Log   *slog.Logger
}

// Link is something the agent of a conversation acted on.
type Link struct {
	// Kind is "task", "run" or "proposal".
	Kind string `json:"kind"`
	Task string `json:"task"`
	Run  string `json:"run"`
	// Place is the page a proposal stands on, "" for the other kinds.
	Place acts.Place `json:"place"`
}

// Session is one conversation.
type Session struct {
	Name        string     `json:"name"`
	Previous    string     `json:"previous"`
	ContinuedIn string     `json:"continuedIn"`
	Live        bool       `json:"live"`
	StartedAt   time.Time  `json:"startedAt"`
	EndedAt     *time.Time `json:"endedAt"`
	// End is how it ended: "closed", "not cleaned up", "not started", "cut off" where the daemon
	// stopped before it could say, "" while it is open.
	End      string `json:"end"`
	Continue bool   `json:"continue"`
	// Why says why it cannot be gone on with.
	Why string `json:"why"`
	// Cost is the runtime's estimate, null where it said none.
	Cost  *float64 `json:"cost"`
	Links []Link   `json:"links"`
	// Alive is how a live one stands, null for an ended one.
	Alive *Alive `json:"alive"`
	// notKept is the word of the journal for why nothing was kept.
	notKept string
}

// Alive is how a live conversation stands.
type Alive struct {
	// Attached says that a page has it.
	Attached bool `json:"attached"`
	// AloneEndsAt is when it ends for want of a page, null while one has it; EndsAt when its hours do.
	AloneEndsAt *time.Time `json:"aloneEndsAt"`
	EndsAt      time.Time  `json:"endsAt"`
	// Spent is what it cost so far, as the runtime estimates it, null where it said none.
	Spent *float64 `json:"spent"`
	// Waits says that the agent waits for the person's word.
	Waits bool `json:"waits"`
	// Topic is the beginning of what the person first said. It is told while the conversation is
	// open and written nowhere.
	Topic string `json:"topic"`
}

// alive is how the live conversation of the name stands, nil when there is none.
func (h *Handler) alive(name string) *Alive {
	if h.Lives == nil {
		return nil
	}
	live, ok := h.Lives.Live(name)
	if !ok {
		return nil
	}
	out := &Alive{Attached: live.Attached, EndsAt: live.Ends, Waits: live.Waits, Topic: live.Topic}
	if !live.AloneEnds.IsZero() {
		out.AloneEndsAt = &live.AloneEnds
	}
	if live.Known {
		out.Spent = &live.Spent
	}
	return out
}

// Spent is what the conversations of the last 30 days cost, apart from the runs.
type Spent struct {
	USD float64 `json:"usd"`
	// Counted are the conversations with a cost told or missing, Missing those without one.
	Counted int `json:"counted"`
	Missing int `json:"missing"`
}

const cutOff = "cut off"

// Show is the page of a project's conversations.
func (h *Handler) Show(r *web.Request) *web.Response {
	var (
		f        frame.Frame
		sessions []*Session
		spent    Spent
		keeps    bool
	)
	now := h.Now()
	err := h.Store.Read(r, func(tx nodes.Tx) (err error) {
		if f, err = frame.Load(tx, r.PathValue("project"), now); err != nil {
			return err
		}
		p, err := tx.Project(f.Project.ID)
		if err != nil {
			return err
		}
		keeps = p.Conversations != nodes.NewConversation
		events, err := tx.ProjectEvents(p.ID, []string{nodes.ConversationStartedEvent, nodes.ConversationEndedEvent})
		if err != nil {
			return err
		}
		observed, err := tx.ProjectObservations(p.ID)
		if err != nil {
			return err
		}
		acted, err := tx.ClientEvents(p.ID, client)
		if err != nil {
			return err
		}
		sessions, spent = read(events, observed, acted, now)
		return nil
	})
	if err != nil {
		return frame.Fail(err)
	}
	out := make([]Session, 0, len(sessions))
	// The newest first, an open one before all.
	for _, s := range slices.Backward(sessions) {
		h.judge(r, f.Project.ID, keeps, now, s)
		out = append(out, *s)
	}
	slices.SortStableFunc(out, func(a, b Session) int {
		switch {
		case a.Live == b.Live:
			return 0
		case a.Live:
			return -1
		}
		return 1
	})
	props := f.Props()
	props["sessions"], props["spent"], props["unavailable"] = out, spent, h.No
	return inertia.Render("Conversations", props)
}

// read makes the conversations of the journal's records, the oldest first.
func read(events []journal.Event, observed []journal.Observation, acted []journal.Event, now time.Time) ([]*Session, Spent) {
	var out []*Session
	byName := map[string]*Session{}
	for _, e := range events {
		name := e.Attempt
		switch s := byName[name]; {
		case e.Type == nodes.ConversationStartedEvent && s == nil:
			s = &Session{Name: name, Previous: e.Reason, StartedAt: e.OccurredAt, End: cutOff, Links: []Link{}}
			byName[name], out = s, append(out, s)
		case e.Type == nodes.ConversationEndedEvent && s != nil:
			at := e.OccurredAt
			s.EndedAt = &at
			s.End, s.notKept, _ = strings.Cut(e.Reason, lead.NotKept)
		}
	}
	for _, s := range out {
		if before := byName[s.Previous]; before != nil && s.End != lead.EndNotStarted {
			before.ContinuedIn = s.Name
		}
	}
	var spent Spent
	for _, o := range observed {
		s := byName[o.Attempt]
		if s == nil || o.Metric != "cost" || !strings.HasPrefix(o.Attempt, executors.ConversationPrefix) {
			continue
		}
		s.Cost = o.Value
		if now.Sub(o.OccurredAt) >= spentWindow {
			continue
		}
		spent.Counted++
		if o.Value == nil {
			spent.Missing++
		} else {
			spent.USD += *o.Value
		}
	}
	for _, e := range acted {
		s := byName[e.Conversation]
		if s == nil {
			continue
		}
		link := Link{Kind: "task", Task: e.Task, Run: e.Run}
		switch {
		case e.Type == "proposal.made":
			// The record begins with the kind of the step.
			kind, _, _ := strings.Cut(e.Reason, ":")
			link.Kind, link.Place = "proposal", acts.PlaceOf(nodes.ProposalKind(kind))
		case strings.HasPrefix(e.Type, "proposal."):
			continue
		case e.Run != "":
			link.Kind = "run"
		case e.Task == "":
			continue
		}
		if !slices.Contains(s.Links, link) {
			s.Links = append(s.Links, link)
		}
	}
	return out, spent
}

// judge says whether a conversation is open and whether it can be gone on with, and why not.
func (h *Handler) judge(ctx context.Context, project string, keeps bool, now time.Time, s *Session) {
	kept := false
	if h.Talks != nil {
		s.Live = s.EndedAt == nil && h.Talks.Open(s.Name)
		kept = h.Talks.Kept(ctx, project, s.Name)
	}
	switch {
	case s.Live:
		s.End = ""
		s.Alive = h.alive(s.Name)
	case s.ContinuedIn != "":
		s.Why = "It was continued in a later conversation."
	case s.End == lead.EndNotStarted:
		s.Why = "It did not start."
	case !keeps:
		s.Why = "This project keeps no conversations: Flow → Process → Conversations."
	case s.notKept == lead.NotKeptSecret:
		s.Why = "It held what looks like a secret, so nothing of it was kept."
	case s.notKept == lead.NotKeptFailed:
		s.Why = "What was said could not be kept."
	case s.notKept == lead.NotKeptSetting:
		s.Why = "This project kept no conversations when it ended."
	case kept:
		s.Continue = true
	case s.End == cutOff:
		s.Why = "Reel stopped before it ended, so nothing of it was kept."
	case s.End == lead.EndNotCleaned:
		s.Why = "It was not cleaned up, so nothing of it was kept."
	case s.EndedAt != nil && now.Sub(*s.EndedAt) >= spentWindow:
		s.Why = "What was said is kept for 30 days, and that time is over."
	default:
		s.Why = "Nothing was said in it, so there is nothing to go on with."
	}
}
