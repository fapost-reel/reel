package conversations_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/fapost-reel/reel/adapters/delivery/acts"
	"github.com/fapost-reel/reel/adapters/delivery/laravel/reeltest"
	"github.com/fapost-reel/reel/adapters/delivery/laravel/terminal"
	"github.com/fapost-reel/reel/adapters/delivery/tools"
	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/journal"
	"github.com/fapost-reel/reel/domain/lead"
	"github.com/fapost-reel/reel/domain/nodes"
)

// held stands for the leader: which conversations have their words kept, and which are open.
type held struct{ kept, open []string }

func (h held) Kept(_ context.Context, _, name string) bool { return slices.Contains(h.kept, name) }
func (h held) Open(name string) bool                       { return slices.Contains(h.open, name) }

type session struct {
	Name, Previous, ContinuedIn, End, Why string
	Live, Continue                        bool
	Cost                                  *float64
	Links                                 []struct{ Kind, Task, Run, Place string }
	Alive                                 *struct {
		Attached            bool
		AloneEndsAt, EndsAt *time.Time
		Spent               *float64
		Waits               bool
		Topic               string
	}
}

type page struct {
	Sessions []session
	Spent    struct {
		USD     float64
		Counted int
		Missing int
	}
}

func shown(t *testing.T, e *reeltest.Env) page {
	t.Helper()
	got := e.Get("/projects/" + e.Project.ID + "/conversations")
	if got.Component != "Conversations" {
		t.Fatalf("%d %q", got.Status, got.Component)
	}
	var p page
	got.Prop(t, "sessions", &p.Sessions)
	got.Prop(t, "spent", &p.Spent)
	return p
}

func byName(t *testing.T, p page, name string) session {
	t.Helper()
	for _, s := range p.Sessions {
		if s.Name == name {
			return s
		}
	}
	t.Fatalf("no conversation %s: %+v", name, p.Sessions)
	return session{}
}

// Past conversations are listed with what each cost apart from the runs, whether it can be gone on
// with and why not, and what the agent acted on; the live one stands first.
func TestTheListOfConversations(t *testing.T) {
	e := reeltest.New(t)
	deps := e.Deps()
	deps.Acts = acts.New(e.Engine, nil, "")
	deps.Conversations = held{kept: []string{"dialog-kept", "dialog-old"}, open: []string{"dialog-live"}}
	e.Serve(deps)

	start := func(name, previous string) {
		t.Helper()
		e.Must(e.Engine.ConversationStarted(e.Ctx, e.Project.ID, name, previous))
	}
	end := func(name, reason string, usd float64, known bool) {
		t.Helper()
		e.Must(e.Engine.ConversationEnded(e.Ctx, e.Project.ID, name, reason, usd, known))
	}
	start("dialog-old", "")
	end("dialog-old", "closed", 0.25, true)
	start("dialog-secret", "")
	// The agent of this one proposes a specification's edits, which stand on the page of the specifications.
	e.Must(e.Store.Write(e.Ctx, func(tx nodes.Tx) error {
		now := time.Now()
		return tx.AppendEvent(journal.Event{Scope: journal.Scope{Project: e.Project.ID}, Type: "proposal.made", Actor: journal.Agent,
			Client: lead.ConversationClient, Conversation: "dialog-secret", Reason: string(nodes.ProposeSpec) + ": clearer", Version: "t", OccurredAt: now, RecordedAt: now})
	}))
	end("dialog-secret", "closed; not kept: secret", 0, false)
	start("dialog-first", "")
	end("dialog-first", "closed", 0.5, true)
	start("dialog-kept", "dialog-first")
	// The agent of this one files a task.
	call := httptest.NewRequest(http.MethodPost, "/tool/file_tasks", strings.NewReader(`{"tasks":[{"id":"filed","title":"Filed","goal":"By talk."}]}`))
	said := httptest.NewRecorder()
	(&tools.Handler{Acts: deps.Acts}).Bound(e.Project, "dialog-kept").ServeHTTP(said, call)
	if !strings.Contains(said.Body.String(), `"error":false`) {
		t.Fatal(said.Body.String())
	}
	end("dialog-kept", "closed", 1, true)
	start("dialog-lost", "")
	start("dialog-live", "")
	// A run of the project has a cost of its own, which is none of a conversation's.
	r := e.Start("a")
	a := e.Claim(r.ID)
	usd := 9.0
	e.Finish(a.ID, "analysis", []byte("# Analysis\n"), journal.Measurement{Metric: "cost", Unit: "usd", Source: "result", Availability: journal.Estimated, Value: &usd, MethodVersion: "1"})

	got := shown(t, e)
	if got.Sessions[0].Name != "dialog-live" || !got.Sessions[0].Live || got.Sessions[0].Continue {
		t.Errorf("the live one: %+v", got.Sessions[0])
	}
	for name, want := range map[string]struct {
		canGoOn bool
		why     string
	}{
		"dialog-kept":   {true, ""},
		"dialog-old":    {true, ""},
		"dialog-secret": {false, "It held what looks like a secret, so nothing of it was kept."},
		"dialog-first":  {false, "It was continued in a later conversation."},
		"dialog-lost":   {false, "Reel stopped before it ended, so nothing of it was kept."},
	} {
		s := byName(t, got, name)
		if s.Continue != want.canGoOn || s.Why != want.why {
			t.Errorf("%s: %v %q", name, s.Continue, s.Why)
		}
	}
	first := byName(t, got, "dialog-first")
	if first.ContinuedIn != "dialog-kept" || byName(t, got, "dialog-kept").Previous != "dialog-first" {
		t.Errorf("continued: %+v", first)
	}
	if c := byName(t, got, "dialog-old").Cost; c == nil || *c != 0.25 {
		t.Errorf("cost %v", c)
	}
	if c := byName(t, got, "dialog-secret").Cost; c != nil {
		t.Errorf("a cost nobody knows: %v", *c)
	}
	// 0.25 + 0.5 + 1 of the conversations, not the run's 9.
	if got.Spent.USD != 1.75 || got.Spent.Missing != 1 || got.Spent.Counted != 4 {
		t.Errorf("spent %+v", got.Spent)
	}
	var observations []journal.Observation
	e.Must(e.Store.Read(e.Ctx, func(tx nodes.Tx) (err error) { observations, err = tx.Observations(r.ID); return err }))
	for _, o := range observations {
		if o.Value != nil && *o.Value != usd {
			t.Errorf("a conversation's cost is the run's: %+v", o)
		}
	}
	links := byName(t, got, "dialog-kept").Links
	if len(links) != 1 || links[0].Task != "filed" {
		t.Errorf("links %+v", links)
	}
	if links := byName(t, got, "dialog-secret").Links; len(links) != 1 || links[0].Kind != "proposal" || links[0].Place != "specs" {
		t.Errorf("a proposed edit: %+v", links)
	}
	if raw, _ := json.Marshal(byName(t, got, "dialog-old").Links); string(raw) != "[]" {
		t.Errorf("links of none: %s", raw)
	}
}

// Where the project keeps no conversations none can be gone on with, and the page says so.
func TestNoneIsGoneOnWithWhereNoneIsKept(t *testing.T) {
	e := reeltest.New(t)
	deps := e.Deps()
	deps.Conversations = held{kept: []string{"dialog-a"}}
	e.Serve(deps)
	e.Must(e.Engine.ConversationStarted(e.Ctx, e.Project.ID, "dialog-a", ""))
	e.Must(e.Engine.ConversationEnded(e.Ctx, e.Project.ID, "dialog-a", "closed", 0, false))
	e.Must(e.Engine.SetConversations(e.Ctx, e.Project.ID, nodes.NewConversation))
	s := byName(t, shown(t, e), "dialog-a")
	if s.Continue || s.Why != "This project keeps no conversations: Flow → Process → Conversations." {
		t.Errorf("%+v", s)
	}
}

// agent is a live conversation's agent that says nothing and has spent what it says.
type agent struct {
	executors.Conversation
	closed chan struct{}
}

func (a agent) Read([]byte) (int, error) { <-a.closed; return 0, io.EOF }
func (a agent) Spent() (float64, bool)   { return 0.07, true }
func (a agent) Waits() bool              { return true }
func (a agent) Topic() string            { return "Search is slow" }
func (a agent) Done() <-chan struct{}    { return nil }
func (a agent) Notices() <-chan string   { return nil }
func (a agent) Close(context.Context) error {
	close(a.closed)
	return nil
}

// open names the conversations that are open once the daemon has made them.
type open struct{ names *[]string }

func (o open) Kept(context.Context, string, string) bool { return false }
func (o open) Open(name string) bool                     { return slices.Contains(*o.names, name) }

// A live conversation says whether it has a page, when it ends for want of one and when by its
// hours, and what it has cost so far; an ended one says none of it.
func TestLiveConversationsShowTheirEndAndSpend(t *testing.T) {
	e := reeltest.New(t)
	deps := e.Deps()
	var names []string
	deps.Conversations = open{&names}
	deps.Talk = func(context.Context, terminal.What) (executors.Conversation, error) {
		return agent{closed: make(chan struct{})}, nil
	}
	url := e.Serve(deps)
	var ticket struct{ ID, Talk string }
	page := e.Post("/projects/"+e.Project.ID+"/conversations", "/projects/"+e.Project.ID+"/conversations/talk", `{"continue":""}`)
	if err := json.Unmarshal([]byte(page.HTML), &ticket); err != nil || ticket.ID == "" {
		t.Fatalf("%v %s", err, page.HTML)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	conn, _, err := websocket.Dial(ctx, url+"/terminals/"+ticket.ID, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.CloseNow() }()
	if _, frame, err := conn.Read(ctx); err != nil || string(frame) != `{"type":"started"}` {
		t.Fatalf("%v %s", err, frame)
	}
	names = []string{ticket.Talk}
	e.Must(e.Engine.ConversationStarted(e.Ctx, e.Project.ID, ticket.Talk, ""))
	e.Must(e.Engine.ConversationStarted(e.Ctx, e.Project.ID, "dialog-past", ""))
	e.Must(e.Engine.ConversationEnded(e.Ctx, e.Project.ID, "dialog-past", "closed", 0, false))

	got := byName(t, shown(t, e), ticket.Talk)
	if got.Alive == nil || !got.Alive.Attached || got.Alive.AloneEndsAt != nil || got.Alive.EndsAt == nil ||
		got.Alive.Spent == nil || *got.Alive.Spent != 0.07 || !got.Alive.Waits || got.Alive.Topic != "Search is slow" {
		t.Fatalf("with a page: %+v", got.Alive)
	}
	if left := time.Until(*got.Alive.EndsAt); left < 3*time.Hour || left > executors.ConversationLimit {
		t.Errorf("it ends by its hours in %v", left)
	}
	if past := byName(t, shown(t, e), "dialog-past"); past.Alive != nil {
		t.Errorf("an ended one: %+v", past.Alive)
	}
	_ = conn.CloseNow()
	deadline := time.Now().Add(5 * time.Second)
	for {
		got = byName(t, shown(t, e), ticket.Talk)
		if got.Alive != nil && !got.Alive.Attached {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("still with a page: %+v", got.Alive)
		}
		time.Sleep(10 * time.Millisecond)
	}
	if got.Alive.AloneEndsAt == nil {
		t.Fatalf("without a page: %+v", got.Alive)
	}
	if left := time.Until(*got.Alive.AloneEndsAt); left < 55*time.Minute || left > time.Hour {
		t.Errorf("it ends without a page in %v", left)
	}
}
