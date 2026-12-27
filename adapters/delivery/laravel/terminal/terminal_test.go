package terminal_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/fapost-reel/reel/adapters/delivery/acts"
	"github.com/fapost-reel/reel/adapters/delivery/laravel/handlers/runs"
	"github.com/fapost-reel/reel/adapters/delivery/laravel/reeltest"
	"github.com/fapost-reel/reel/adapters/delivery/laravel/terminal"
	"github.com/fapost-reel/reel/domain/attach"
	"github.com/fapost-reel/reel/domain/executors"
)

// conversation is an agent of a test.
type conversation struct {
	project, opening string
	what             terminal.What
	output           *io.PipeReader
	agent            *io.PipeWriter
	notices          chan string
	done             chan struct{}
	closed           chan struct{}
	// deaf takes nothing of what is typed; slow is how long the cleaning takes.
	deaf bool
	slow time.Duration
	// spent is what it says it has cost so far, redraws what a new size makes it write, and gate holds
	// its first write until it is closed.
	spent   float64
	redraws string
	gate    chan struct{}
	inWrite bool
	ended   string

	mu     sync.Mutex
	typed  string
	sizes  [][2]int
	result []byte
	err    error
	closes int
	// pasted are the images laid for the agent; refuses is why the next is not.
	pasted  []string
	refuses error
}

func (c *conversation) Paste(image []byte) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.refuses != nil {
		return "", c.refuses
	}
	c.pasted = append(c.pasted, string(image))
	return "/reel/state/" + c.what.Name + "/tmp/paste-" + strconv.Itoa(len(c.pasted)) + ".png", nil
}

func newConversation() *conversation {
	c := &conversation{notices: make(chan string, 4), done: make(chan struct{}), closed: make(chan struct{})}
	c.output, c.agent = io.Pipe()
	return c
}

func (c *conversation) Read(p []byte) (int, error) { return c.output.Read(p) }

func (c *conversation) Write(p []byte) (int, error) {
	if c.deaf {
		<-c.closed
		return 0, errors.New("gone")
	}
	c.mu.Lock()
	gate, first := c.gate, !c.inWrite
	c.inWrite = true
	c.mu.Unlock()
	if gate != nil && first {
		<-gate
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.typed += string(p)
	return len(p), nil
}

func (c *conversation) writing() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.inWrite
}

func (c *conversation) Cost() (float64, bool)   { return 0, false }
func (c *conversation) Spent() (float64, bool)  { return c.spent, c.spent > 0 }
func (c *conversation) Waits() bool             { return false }
func (c *conversation) Topic() string           { return "" }
func (c *conversation) Memory() ([]byte, error) { return nil, nil }

func (c *conversation) Resize(cols, rows int) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	// As a pty: the agent hears of a size only when it changes.
	changed := len(c.sizes) == 0 || c.sizes[len(c.sizes)-1] != [2]int{cols, rows}
	c.sizes = append(c.sizes, [2]int{cols, rows})
	if changed && c.redraws != "" {
		go func(text string) { _, _ = c.agent.Write([]byte(text)) }(c.redraws)
		c.redraws = ""
	}
	return nil
}

func (c *conversation) Notices() <-chan string  { return c.notices }
func (c *conversation) Done() <-chan struct{}   { return c.done }
func (c *conversation) Result() ([]byte, error) { return c.result, c.err }

func (c *conversation) Close(ctx context.Context) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	time.Sleep(c.slow)
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closes == 0 {
		close(c.closed)
		_ = c.agent.Close()
	}
	c.closes++
	return nil
}

func (c *conversation) heard() (string, [][2]int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.typed, slices.Clone(c.sizes)
}

func (c *conversation) isClosed() bool {
	select {
	case <-c.closed:
		return true
	case <-time.After(5 * time.Second):
		return false
	}
}

type desk struct {
	*testing.T
	terminals *terminal.Terminals
	url       string
	stop      context.CancelFunc
	// opened gets each conversation that was started.
	opened chan *conversation
	// prepare changes a conversation before it is handed over, opening runs while it starts.
	prepare func(*conversation)
	opening func(context.Context) error
}

func newDesk(t *testing.T) *desk {
	ctx, stop := context.WithCancel(context.Background())
	d := &desk{T: t, stop: stop, opened: make(chan *conversation, 16)}
	d.terminals = &terminal.Terminals{
		Open: func(ctx context.Context, what terminal.What) (executors.Conversation, error) {
			if d.opening != nil {
				if err := d.opening(ctx); err != nil {
					return nil, err
				}
			}
			c := newConversation()
			c.project, c.opening, c.what = what.Project, what.Opening, what
			if d.prepare != nil {
				d.prepare(c)
			}
			d.opened <- c
			return c, nil
		},
		Stop: ctx, Log: slog.New(slog.NewTextHandler(t.Output(), nil)),
	}
	mux := http.NewServeMux()
	mux.Handle("GET /terminals/{id}", d.terminals)
	server := httptest.NewServer(mux)
	t.Cleanup(func() {
		stop()
		d.terminals.Wait()
		server.Close()
	})
	d.url = server.URL
	return d
}

func (d *desk) ticket() string {
	d.Helper()
	id, err := d.terminals.Issue(terminal.What{Project: "p1", Opening: "Title: t\n"})
	if err != nil {
		d.Fatal(err)
	}
	return id
}

// socket is a page's end of a terminal.
type socket struct {
	*testing.T
	conn *websocket.Conn
}

func (d *desk) dial(id string, header ...string) (*socket, int) {
	d.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	options := &websocket.DialOptions{HTTPHeader: http.Header{}}
	for i := 0; i+1 < len(header); i += 2 {
		options.HTTPHeader.Set(header[i], header[i+1])
	}
	conn, res, err := websocket.Dial(ctx, d.url+"/terminals/"+id, options)
	if err != nil {
		if res == nil {
			d.Fatal(err)
		}
		return nil, res.StatusCode
	}
	conn.SetReadLimit(1 << 20)
	d.Cleanup(func() { _ = conn.CloseNow() })
	return &socket{d.T, conn}, res.StatusCode
}

// open is a terminal that runs.
func (d *desk) open() (*socket, *conversation) {
	d.Helper()
	s, status := d.dial(d.ticket())
	if s == nil {
		d.Fatalf("no terminal: %d", status)
	}
	if got := s.next(); got != `{"type":"started"}` {
		d.Fatalf("the first frame is %s", got)
	}
	return s, <-d.opened
}

// next is the next frame: a text one as it is, a binary one after "> ". A closed socket is "closed"
// and its status.
func (s *socket) next() string {
	s.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	kind, data, err := s.conn.Read(ctx)
	switch {
	case ctx.Err() != nil:
		s.Fatal("no frame came")
	case err != nil:
		return "closed " + websocket.CloseStatus(err).String()
	case kind == websocket.MessageBinary:
		return "> " + string(data)
	}
	return string(data)
}

func (s *socket) send(kind websocket.MessageType, data string) {
	s.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := s.conn.Write(ctx, kind, []byte(data)); err != nil {
		s.Log(err)
	}
}

func (s *socket) ended() (why string) {
	s.Helper()
	for {
		frame := s.next()
		if strings.HasPrefix(frame, "closed") {
			s.Fatal("closed with no end")
		}
		var said struct{ Type, Why string }
		if json.Unmarshal([]byte(frame), &said) == nil && said.Type == "ended" {
			return said.Why
		}
	}
}

func eventually(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for deadline := time.Now().Add(5 * time.Second); !ok(); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("never: %s", what)
		}
	}
}

func TestATerminalFromStartToResult(t *testing.T) {
	d := newDesk(t)
	started := make(chan struct{})
	d.opening = func(context.Context) error { <-started; return nil }
	s, _ := d.dial(d.ticket())
	// The size and the keys that come while the agent starts wait for it.
	s.send(websocket.MessageText, `{"cols":90,"rows":20}`)
	s.send(websocket.MessageBinary, "early ")
	time.Sleep(50 * time.Millisecond)
	close(started)
	if got := s.next(); got != `{"type":"started"}` {
		t.Fatalf("the first frame is %s", got)
	}
	c := <-d.opened
	if c.project != "p1" || c.opening != "Title: t\n" {
		t.Errorf("opened for %q with %q", c.project, c.opening)
	}
	s.send(websocket.MessageBinary, "later")
	eventually(t, "the size and the keys", func() bool {
		typed, sizes := c.heard()
		return typed == "early later" && slices.Equal(sizes, [][2]int{{90, 20}})
	})
	s.send(websocket.MessageText, `{"cols":500,"rows":300}`)
	eventually(t, "the new size", func() bool { _, sizes := c.heard(); return len(sizes) == 2 && sizes[1] == [2]int{500, 300} })

	_, _ = c.agent.Write([]byte("hello \x1b[1m"))
	if got := s.next(); got != "> hello \x1b[1m" {
		t.Errorf("the output is %q", got)
	}
	c.notices <- "The brief has no goal."
	if got := s.next(); got != `{"type":"notice","text":"The brief has no goal."}` {
		t.Errorf("the notice is %s", got)
	}
	c.result = []byte(`{"title":"t","goal":"g"}`)
	go func() {
		close(c.done)
		// What is still on the way comes before the result.
		time.Sleep(50 * time.Millisecond)
		_, _ = c.agent.Write([]byte("bye"))
		_ = c.agent.Close()
	}()
	for _, want := range []string{"> bye", `{"type":"result","result":{"title":"t","goal":"g"}}`, `{"type":"ended","why":""}`, "closed StatusNormalClosure"} {
		if got := s.next(); got != want {
			t.Errorf("%s, want %s", got, want)
		}
	}
	if !c.isClosed() {
		t.Error("the conversation was not closed")
	}
}

func TestWhyATerminalEnded(t *testing.T) {
	d := newDesk(t)
	s, c := d.open()
	c.err = errors.New("the agent's brief could not be read")
	close(c.done)
	_ = c.agent.Close()
	if why := s.ended(); why != "the agent's brief could not be read" {
		t.Error(why)
	}

	d.opening = func(context.Context) error { return errors.New("No token is saved.") }
	s, _ = d.dial(d.ticket())
	if why := s.ended(); why != "No token is saved." {
		t.Error(why)
	}
}

// A frame says a size or is typed text: nothing else, and nothing of a program or a folder.
func TestAFrameThatIsNotASizeClosesTheTerminal(t *testing.T) {
	for name, frame := range map[string]string{
		"a command":        `{"command":"sh"}`,
		"a command beside": `{"cols":80,"rows":24,"command":"sh"}`,
		"a folder":         `{"cols":80,"rows":24,"dir":"/"}`,
		"no columns":       `{"cols":0,"rows":24}`,
		"too many columns": `{"cols":501,"rows":24}`,
		"too many rows":    `{"cols":80,"rows":301}`,
		"half a size":      `{"cols":80}`,
		"two sizes":        `{"cols":80,"rows":24}{"cols":1,"rows":1}`,
		"text":             `ls -la`,
		"null":             `null`,
		"over 64 KiB":      `{"cols":80,"rows":24}` + strings.Repeat(" ", 64<<10),
	} {
		t.Run(name, func(t *testing.T) {
			d := newDesk(t)
			s, c := d.open()
			s.send(websocket.MessageText, frame)
			got := s.next()
			if got != "closed StatusPolicyViolation" && got != "closed StatusMessageTooBig" {
				t.Errorf("answered %s", got)
			}
			if typed, sizes := c.heard(); !c.isClosed() || typed != "" || len(sizes) != 0 {
				t.Errorf("the agent got %q %v", typed, sizes)
			}
		})
	}
}

func TestTwoTerminalsDoNotMix(t *testing.T) {
	d := newDesk(t)
	first, one := d.open()
	second, two := d.open()
	first.send(websocket.MessageBinary, "one")
	second.send(websocket.MessageBinary, "two")
	eventually(t, "each its own", func() bool {
		a, _ := one.heard()
		b, _ := two.heard()
		return a == "one" && b == "two"
	})
}

func TestATicketServesOnce(t *testing.T) {
	d := newDesk(t)
	id := d.ticket()
	if s, status := d.dial("invented"); s != nil || status != http.StatusNotFound {
		t.Errorf("an invented one: %d", status)
	}
	if s, _ := d.dial(id); s == nil {
		t.Fatal("control: the ticket was refused")
	}
	<-d.opened
	if s, status := d.dial(id); s != nil || status != http.StatusNotFound {
		t.Errorf("a used one: %d", status)
	}
	d.terminals.Life = time.Millisecond
	old := d.ticket()
	time.Sleep(10 * time.Millisecond)
	if s, status := d.dial(old); s != nil || status != http.StatusNotFound {
		t.Errorf("an old one: %d", status)
	}
	if len(d.opened) != 0 {
		t.Error("a refused ticket started an agent")
	}
}

func TestAPageOfAnotherOriginGetsNoTerminal(t *testing.T) {
	d := newDesk(t)
	if s, status := d.dial(d.ticket(), "Origin", "http://elsewhere.example"); s != nil || status != http.StatusForbidden {
		t.Errorf("answered %d", status)
	}
	if len(d.opened) != 0 {
		t.Error("an agent was started")
	}
}

func TestFourTerminalsAndNoFifth(t *testing.T) {
	d := newDesk(t)
	first, c := d.open()
	d.open()
	d.ticket()
	d.ticket()
	if _, err := d.terminals.Issue(terminal.What{Project: "p1"}); err == nil || !strings.Contains(err.Error(), "4") {
		t.Errorf("a fifth: %v", err)
	}
	_ = first.conn.Close(websocket.StatusNormalClosure, "")
	if !c.isClosed() {
		t.Fatal("not closed")
	}
	eventually(t, "a place is free", func() bool { _, err := d.terminals.Issue(terminal.What{Project: "p1"}); return err == nil })
}

func TestAClosedPageClosesTheConversation(t *testing.T) {
	for name, prepare := range map[string]func(*conversation){
		"an agent that listens": nil,
		// What is typed stands in the way, and the page is still seen to go.
		"an agent that takes nothing": func(c *conversation) { c.deaf = true },
	} {
		t.Run(name, func(t *testing.T) {
			d := newDesk(t)
			d.prepare = prepare
			s, c := d.open()
			s.send(websocket.MessageBinary, "one")
			s.send(websocket.MessageBinary, "two")
			_ = s.conn.CloseNow()
			if !c.isClosed() {
				t.Error("not closed")
			}
		})
	}
}

func TestAPageThatGoesWhileTheAgentStarts(t *testing.T) {
	for name, comesAll := range map[string]bool{"the start gives up": false, "the agent comes all the same": true} {
		t.Run(name, func(t *testing.T) {
			d := newDesk(t)
			starting := make(chan struct{})
			cancelled := make(chan struct{})
			d.opening = func(ctx context.Context) error {
				close(starting)
				select {
				case <-ctx.Done():
				case <-time.After(5 * time.Second):
					t.Error("the start was not cancelled")
				}
				close(cancelled)
				if comesAll {
					return nil
				}
				return ctx.Err()
			}
			s, _ := d.dial(d.ticket())
			<-starting
			_ = s.conn.CloseNow()
			<-cancelled
			if comesAll {
				if c := <-d.opened; !c.isClosed() {
					t.Error("not closed")
				}
			}
		})
	}
}

func TestAnAgentThatDoesNotTakeWhatIsTyped(t *testing.T) {
	d := newDesk(t)
	d.prepare = func(c *conversation) { c.deaf = true }
	s, c := d.open()
	piece := strings.Repeat("a", 60<<10)
	for range 40 {
		s.send(websocket.MessageBinary, piece)
	}
	if why := s.ended(); !strings.Contains(why, "typed") {
		t.Error(why)
	}
	if !c.isClosed() {
		t.Error("not closed")
	}
}

func TestAConversationHasAnEnd(t *testing.T) {
	d := newDesk(t)
	d.terminals.Limit = 100 * time.Millisecond
	s, c := d.open()
	if why := s.ended(); !strings.Contains(why, "hours") {
		t.Error(why)
	}
	if !c.isClosed() {
		t.Error("not closed")
	}
}

func TestReelStopping(t *testing.T) {
	d := newDesk(t)
	d.prepare = func(c *conversation) { c.slow = 200 * time.Millisecond }
	s, c := d.open()
	ticket := d.ticket()
	d.stop()
	if why := s.ended(); why != "Reel stopped." {
		t.Error(why)
	}
	d.terminals.Wait()
	// Wait returns once the cleaning is over, not before.
	select {
	case <-c.closed:
	default:
		t.Error("Wait did not wait for the cleaning")
	}
	if s, status := d.dial(ticket); s != nil || status != http.StatusNotFound {
		t.Errorf("a terminal after the stop: %d", status)
	}
}

// The page asks for a terminal and is told why it gets none. Nothing is started by the asking.
func TestAskingForATerminal(t *testing.T) {
	type answer struct{ ID, Error string }
	for name, tt := range map[string]struct {
		machine bool
		project string
		want    string
		asks    int
	}{
		"no machine":         {false, "", "This data directory shows a demo.", 1},
		"an unknown project": {true, "nowhere", "Reel does not know this project.", 1},
		"a fifth":            {true, "", "4", 5},
	} {
		t.Run(name, func(t *testing.T) {
			e := reeltest.New(t)
			deps := e.Deps()
			started := false
			deps.NoRuns = "This data directory shows a demo."
			if tt.machine {
				deps.NoRuns = ""
				deps.Talk = func(context.Context, terminal.What) (executors.Conversation, error) {
					started = true
					return nil, errors.New("no")
				}
			}
			e.Serve(deps)
			project := tt.project
			if project == "" {
				project = e.Project.ID
			}
			var got answer
			for i := range tt.asks {
				page := e.Post("/projects/"+e.Project.ID+"/tasks/new", "/projects/"+project+"/tasks/dialog", `{"title":"t","id":"","goal":"g"}`)
				got = answer{}
				if err := json.Unmarshal([]byte(page.HTML), &got); err != nil {
					t.Fatalf("%v: %s", err, page.HTML)
				}
				if i < tt.asks-1 && (got.ID == "" || got.Error != "") {
					t.Fatalf("control: %+v", got)
				}
			}
			if got.ID != "" || !strings.Contains(got.Error, tt.want) || started {
				t.Errorf("%+v, started %v", got, started)
			}
		})
	}
}

// The page says what the form holds, and the agent is given it as the opening of the conversation.
func TestTheFormIsTheOpening(t *testing.T) {
	e := reeltest.New(t)
	deps := e.Deps()
	got := make(chan string, 1)
	deps.Talk = func(_ context.Context, what terminal.What) (executors.Conversation, error) {
		got <- what.Project + "|" + what.Opening
		return nil, errors.New("Enough.")
	}
	url := e.Serve(deps)
	page := e.Post("/projects/"+e.Project.ID+"/tasks/new", "/projects/"+e.Project.ID+"/tasks/dialog",
		`{"title":"A filter","id":"runs-filter","goal":"Find the runs.\n\nMany of them."}`)
	var ticket struct{ ID, Talk string }
	if err := json.Unmarshal([]byte(page.HTML), &ticket); err != nil || ticket.ID == "" || !strings.HasPrefix(ticket.Talk, executors.ConversationPrefix) {
		t.Fatalf("%v: %s", err, page.HTML)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	conn, _, err := websocket.Dial(ctx, url+"/terminals/"+ticket.ID, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.CloseNow() }()
	select {
	case said := <-got:
		for _, want := range []string{e.Project.ID + "|", "Title: A filter\n", "Id: runs-filter\n", "Find the runs.\n\nMany of them."} {
			if !strings.Contains(said, want) {
				t.Errorf("the opening lacks %q: %q", want, said)
			}
		}
	case <-ctx.Done():
		t.Fatal("nothing was started")
	}
}

// steps answers what a terminal asks of the conversations about steps.
type steps struct {
	runs.Talks
	why   string
	asked []string
}

func (s *steps) CanDiscuss(_ context.Context, run, node string) string {
	s.asked = append(s.asked, run+" "+node)
	return s.why
}

// A terminal about a step is opened for the step the page named, under the name the page was told.
func TestATerminalAboutAStep(t *testing.T) {
	for name, tt := range map[string]struct {
		run, why, want string
	}{
		"it can be opened":  {"", "", ""},
		"it cannot":         {"", "The runtime cannot talk.", "The runtime cannot talk."},
		"a run of no place": {"nowhere", "", "Reel does not know this run."},
	} {
		t.Run(name, func(t *testing.T) {
			e := reeltest.New(t)
			r := e.Start("a")
			node := e.Node(r.ID).ID
			deps := e.Deps()
			got := make(chan terminal.What, 1)
			deps.Talk = func(_ context.Context, what terminal.What) (executors.Conversation, error) {
				got <- what
				return nil, errors.New("Enough.")
			}
			talks := &steps{why: tt.why}
			deps.Talks = talks
			url := e.Serve(deps)
			run := tt.run
			if run == "" {
				run = r.ID
			}
			page := e.Post("/projects/"+e.Project.ID+"/tasks/new", "/projects/"+e.Project.ID+"/runs/"+run+"/talk", `{"node":"`+node+`"}`)
			var answer struct{ ID, Talk, Error string }
			if err := json.Unmarshal([]byte(page.HTML), &answer); err != nil {
				t.Fatalf("%v: %s", err, page.HTML)
			}
			if tt.want != "" {
				if answer.ID != "" || answer.Error != tt.want {
					t.Errorf("%+v", answer)
				}
				return
			}
			if answer.ID == "" || answer.Talk == "" || !slices.Equal(talks.asked, []string{r.ID + " " + node}) {
				t.Fatalf("%+v, asked %q", answer, talks.asked)
			}
			// Asking starts nothing: the socket does.
			if len(got) != 0 {
				t.Fatal("started by the asking")
			}
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			conn, _, err := websocket.Dial(ctx, url+"/terminals/"+answer.ID, nil)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = conn.CloseNow() }()
			select {
			case what := <-got:
				if what != (terminal.What{Project: e.Project.ID, Run: r.ID, Node: node, Name: answer.Talk}) {
					t.Errorf("%+v", what)
				}
			case <-ctx.Done():
				t.Fatal("nothing was started")
			}
		})
	}
}

// noted says something as its terminal opens.
type noted struct{ *conversation }

func (noted) Opening() []string { return []string{"A snapshot."} }

func TestWhatAConversationSaysAsItOpens(t *testing.T) {
	d := newDesk(t)
	d.terminals.Open = func(context.Context, terminal.What) (executors.Conversation, error) {
		return noted{newConversation()}, nil
	}
	s, _ := d.dial(d.ticket())
	for _, want := range []string{`{"type":"started"}`, `{"type":"notice","text":"A snapshot."}`} {
		if got := s.next(); got != want {
			t.Errorf("%s, want %s", got, want)
		}
	}
}

// The dialog about a new task and a conversation about a step end with their page, as before.
func TestOtherTerminalsStillEndWithTheirPage(t *testing.T) {
	for name, what := range map[string]terminal.What{
		"a dialog":                 {Project: "p1"},
		"a conversation of a step": {Project: "p1", Run: "r", Node: "n"},
	} {
		t.Run(name, func(t *testing.T) {
			d := newDesk(t)
			id, err := d.terminals.Issue(what)
			if err != nil {
				t.Fatal(err)
			}
			s, _ := d.dial(id)
			if got := s.next(); got != `{"type":"started"}` {
				t.Fatal(got)
			}
			c := <-d.opened
			_ = s.conn.CloseNow()
			if !c.isClosed() {
				t.Error("the agent was not stopped")
			}
		})
	}
}

// free is a folder Reel may start git in, unless held says why not.
type free struct {
	attach.Folder
	held error
}

func (f free) Free(context.Context, string) error { return f.held }

// A folder being connected is named by the person; the server finds it, and the socket carries the
// ticket alone.
func TestAskingForAnAgentThatReadsAFolder(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(root, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(root, link); err != nil {
		t.Fatal(err)
	}
	for name, tt := range map[string]struct {
		path, want string
		held       error
		asks       int
	}{
		"a repository":    {path: link, asks: 1},
		"no repository":   {path: t.TempDir(), want: "not a git repository", asks: 1},
		"git is held off": {path: root, held: errors.New("git is held off the project"), want: "held off", asks: 1},
		"one too many":    {path: root, want: "terminals at once", asks: 5},
	} {
		t.Run(name, func(t *testing.T) {
			e := reeltest.New(t)
			deps := e.Deps()
			got := make(chan terminal.What, 1)
			deps.NoRuns = ""
			deps.Talk = func(_ context.Context, what terminal.What) (executors.Conversation, error) {
				got <- what
				return nil, errors.New("Enough.")
			}
			deps.Acts = acts.New(e.Engine, nil, "")
			deps.Acts.Folder = free{held: tt.held}
			url := e.Serve(deps)
			var answer struct{ ID, Talk, Error string }
			for range tt.asks {
				page := e.Post("/connect", "/connect/read", `{"path":`+strconv.Quote(tt.path)+`}`)
				answer.ID, answer.Talk, answer.Error = "", "", ""
				if err := json.Unmarshal([]byte(page.HTML), &answer); err != nil {
					t.Fatalf("%v: %s", err, page.HTML)
				}
			}
			if tt.want != "" {
				if answer.ID != "" || !strings.Contains(answer.Error, tt.want) || len(got) != 0 {
					t.Errorf("%+v", answer)
				}
				return
			}
			if answer.ID == "" || !strings.HasPrefix(answer.Talk, executors.ConversationPrefix) || len(got) != 0 {
				t.Fatalf("%+v", answer)
			}
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			conn, _, err := websocket.Dial(ctx, url+"/terminals/"+answer.ID, nil)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = conn.CloseNow() }()
			select {
			case what := <-got:
				if what != (terminal.What{Folder: root, Name: answer.Talk}) {
					t.Errorf("%+v", what)
				}
			case <-ctx.Done():
				t.Fatal("nothing was started")
			}
		})
	}
}
