package terminal_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/fapost-reel/reel/adapters/delivery/laravel/reeltest"
	"github.com/fapost-reel/reel/adapters/delivery/laravel/terminal"
	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/lead"
)

// End is how a project's conversation is told why it ends.
func (c *conversation) End(ctx context.Context, how string) error {
	c.mu.Lock()
	if c.ended == "" {
		c.ended = how
	}
	c.mu.Unlock()
	return c.Close(ctx)
}

// endedAs is the reason the conversation was closed with, once it is closed.
func (c *conversation) endedAs(t *testing.T) string {
	t.Helper()
	if !c.isClosed() {
		t.Fatal("not closed")
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.ended
}

// open reports that nobody closed it.
func (c *conversation) stillOpen(t *testing.T) {
	t.Helper()
	select {
	case <-c.closed:
		t.Fatal("the agent was stopped")
	default:
	}
}

func conversationName(n string) string { return executors.ConversationPrefix + n }

// ticketOf asks for a ticket of a new conversation of a project, or for one to a live conversation.
func (d *desk) ticketOf(project, name string) (string, error) {
	return d.terminals.Issue(terminal.What{Project: project, Name: conversationName(name), Conversation: true})
}

func (d *desk) returnTo(project, name string) (string, error) {
	return d.terminals.Issue(terminal.What{Project: project, Name: conversationName(name), Attach: true, Conversation: true})
}

// converse is a conversation of a project with its page.
func (d *desk) converse(project, name string) (*socket, *conversation) {
	d.Helper()
	id, err := d.ticketOf(project, name)
	if err != nil {
		d.Fatal(err)
	}
	s, status := d.dial(id)
	if s == nil {
		d.Fatalf("no terminal: %d", status)
	}
	if got := s.next(); got != `{"type":"started"}` {
		d.Fatalf("the first frame is %s", got)
	}
	return s, <-d.opened
}

// back is a page that returns to a live conversation.
func (d *desk) back(project, name string) *socket {
	d.Helper()
	id, err := d.returnTo(project, name)
	if err != nil {
		d.Fatal(err)
	}
	s, status := d.dial(id)
	if s == nil {
		d.Fatalf("no terminal: %d", status)
	}
	return s
}

// alone waits until the conversation has no page.
func (d *desk) alone(name string) {
	d.Helper()
	eventually(d.T, "the page is gone", func() bool {
		live, ok := d.terminals.Live(conversationName(name))
		return ok && !live.Attached
	})
}

// written makes the agent say something, which must not wait for anybody to read it.
func written(t *testing.T, c *conversation, text string) {
	t.Helper()
	done := make(chan error, 1)
	go func() {
		_, err := c.agent.Write([]byte(text))
		done <- err
	}()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the agent waits for somebody to read it")
	}
}

// shown reads the terminal's output until it ends with last.
func shown(t *testing.T, s *socket, last string) string {
	t.Helper()
	var all strings.Builder
	for !strings.HasSuffix(all.String(), last) {
		frame := s.next()
		text, ok := strings.CutPrefix(frame, "> ")
		if !ok {
			t.Fatalf("not output: %s, after %q", frame, tail(all.String()))
		}
		all.WriteString(text)
	}
	return all.String()
}

func tail(s string) string { return s[max(0, len(s)-100):] }

func TestALeftPageLeavesTheConversationOn(t *testing.T) {
	t.Run("a running one", func(t *testing.T) {
		d := newDesk(t)
		s, c := d.converse("p1", "one")
		_ = s.conn.CloseNow()
		d.alone("one")
		time.Sleep(100 * time.Millisecond)
		c.stillOpen(t)
	})
	// A page that leaves while the copy is made leaves the start to go on.
	t.Run("while it starts", func(t *testing.T) {
		d := newDesk(t)
		starting, go_ := make(chan struct{}), make(chan struct{})
		d.opening = func(ctx context.Context) error {
			close(starting)
			select {
			case <-go_:
				return nil
			case <-ctx.Done():
				return ctx.Err()
			}
		}
		id, err := d.ticketOf("p1", "one")
		if err != nil {
			t.Fatal(err)
		}
		s, _ := d.dial(id)
		<-starting
		_ = s.conn.CloseNow()
		d.alone("one")
		close(go_)
		c := <-d.opened
		time.Sleep(100 * time.Millisecond)
		c.stillOpen(t)
	})
}

func TestAReturningPageSeesWhatWasWrittenThenRedraws(t *testing.T) {
	d := newDesk(t)
	s, c := d.converse("p1", "one")
	written(t, c, "one\n")
	if got := shown(t, s, "one\n"); got != "one\n" {
		t.Fatalf("%q", got)
	}
	// The page that returns has the same size, so only a change forced by the daemon redraws.
	s.send(websocket.MessageText, `{"cols":90,"rows":20}`)
	for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(time.Millisecond) {
		if _, sizes := c.heard(); len(sizes) > 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("no size reached the agent")
		}
	}
	_ = s.conn.CloseNow()
	d.alone("one")
	written(t, c, "two\n")
	c.mu.Lock()
	c.redraws = "redrawn\n"
	c.mu.Unlock()
	back := d.back("p1", "one")
	back.send(websocket.MessageText, `{"cols":90,"rows":20}`)
	if got := back.next(); got != `{"type":"started"}` {
		t.Fatalf("the first frame is %s", got)
	}
	if got := shown(t, back, "redrawn\n"); got != "one\ntwo\nredrawn\n" {
		t.Errorf("shown %q", got)
	}
	// The page's own size is the one that stays.
	for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(time.Millisecond) {
		_, sizes := c.heard()
		if len(sizes) > 2 && sizes[len(sizes)-1] == [2]int{90, 20} {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("sizes %v", sizes)
		}
	}
	// What is said from now on follows.
	written(t, c, "three\n")
	if got := shown(t, back, "three\n"); got != "three\n" {
		t.Errorf("shown %q", got)
	}
}

func TestTheReplayIsBoundedAndStartsOnALine(t *testing.T) {
	d := newDesk(t)
	s, c := d.converse("p1", "one")
	_ = s.conn.CloseNow()
	d.alone("one")
	const limit = 1 << 20
	var all strings.Builder
	for i := 0; all.Len() < limit+limit/2; i++ {
		fmt.Fprintf(&all, "line %07d %s\n", i, strings.Repeat("x", 50))
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		for out := all.String(); out != ""; {
			n := min(len(out), 7000)
			if _, err := c.agent.Write([]byte(out[:n])); err != nil {
				return
			}
			out = out[n:]
		}
	}()
	select {
	case <-done:
	case <-time.After(20 * time.Second):
		t.Fatal("the agent is blocked by its output")
	}
	back := d.back("p1", "one")
	if got := back.next(); got != `{"type":"started"}` {
		t.Fatal(got)
	}
	got := shown(t, back, "\n")
	for !strings.HasSuffix(got, tail(all.String())) {
		got += shown(t, back, "\n")
	}
	if len(got) > limit || len(got) < limit/2 || !strings.HasPrefix(got, "line ") || !strings.HasSuffix(all.String(), got) {
		t.Errorf("replayed %d bytes beginning %q", len(got), got[:min(40, len(got))])
	}
}

func TestTwoConversationsOfAProjectRunApart(t *testing.T) {
	d := newDesk(t)
	first, one := d.converse("p1", "one")
	second, two := d.converse("p1", "two")
	first.send(websocket.MessageBinary, "for one")
	second.send(websocket.MessageBinary, "for two")
	eventually(t, "each its own", func() bool {
		a, _ := one.heard()
		b, _ := two.heard()
		return a == "for one" && b == "for two"
	})
	written(t, two, "from two")
	written(t, one, "from one")
	if got := shown(t, first, "from one"); got != "from one" {
		t.Errorf("the first shows %q", got)
	}
	if got := shown(t, second, "from two"); got != "from two" {
		t.Errorf("the second shows %q", got)
	}
}

func TestLiveConversationsAndTicketsAreCounted(t *testing.T) {
	d := newDesk(t)
	first, _ := d.converse("p1", "one")
	// Without its page it counts all the same.
	_ = first.conn.CloseNow()
	d.alone("one")
	d.converse("p2", "two")
	// A ticket that nobody used yet holds a place.
	if _, err := d.ticketOf("p1", "three"); err != nil {
		t.Fatal(err)
	}
	if _, err := d.ticketOf("p1", "four"); err == nil || !strings.Contains(err.Error(), "3") || !strings.Contains(err.Error(), "End") {
		t.Errorf("a fourth live: %v", err)
	}
	// A dialog is the fourth agent, and there is no fifth of any kind.
	if _, err := d.terminals.Issue(terminal.What{Project: "p1"}); err != nil {
		t.Fatalf("a dialog: %v", err)
	}
	if _, err := d.terminals.Issue(terminal.What{Project: "p1"}); err == nil || !strings.Contains(err.Error(), "4") {
		t.Errorf("a fifth agent: %v", err)
	}
	if d.terminals.Full() == "" {
		t.Error("not told as full")
	}
}

// A conversation that did not start holds no place.
func TestAFailedStartHoldsNoPlace(t *testing.T) {
	d := newDesk(t)
	d.opening = func(context.Context) error { return errors.New("no agent") }
	for i := range 6 {
		id, err := d.ticketOf("p1", fmt.Sprint(i))
		if err != nil {
			t.Fatal(err)
		}
		s, _ := d.dial(id)
		if why := s.ended(); why != "no agent" {
			t.Fatal(why)
		}
		if _, ok := d.terminals.Live(conversationName(fmt.Sprint(i))); ok {
			t.Fatal("still live")
		}
	}
}

func TestReturningNeedsNoFreeSlot(t *testing.T) {
	d := newDesk(t)
	s, c := d.converse("p1", "one")
	_ = s.conn.CloseNow()
	d.alone("one")
	for range 3 {
		d.open()
	}
	if _, err := d.terminals.Issue(terminal.What{Project: "p1"}); err == nil {
		t.Fatal("control: all places are taken")
	}
	for range 5 {
		if _, err := d.returnTo("p1", "one"); err != nil {
			t.Fatalf("a way back: %v", err)
		}
	}
	back := d.back("p1", "one")
	if got := back.next(); got != `{"type":"started"}` {
		t.Fatal(got)
	}
	c.stillOpen(t)
}

func TestASecondTabTakesTheConversationOver(t *testing.T) {
	d := newDesk(t)
	gate := make(chan struct{})
	d.prepare = func(c *conversation) { c.gate = gate }
	first, c := d.converse("p1", "one")
	first.send(websocket.MessageBinary, "old ")
	// The first write is under way while more waits.
	eventually(t, "a write is under way", func() bool { return c.writing() })
	first.send(websocket.MessageBinary, "lost ")
	time.Sleep(100 * time.Millisecond)
	second := d.back("p1", "one")
	if got := second.next(); got != `{"type":"started"}` {
		t.Fatal(got)
	}
	if got := first.next(); got != `{"type":"taken"}` {
		t.Errorf("the first is told %s", got)
	}
	if got := first.next(); got != "closed StatusNormalClosure" {
		t.Errorf("then %s", got)
	}
	close(gate)
	second.send(websocket.MessageBinary, "new")
	eventually(t, "the new one types", func() bool { typed, _ := c.heard(); return strings.HasSuffix(typed, "new") })
	if typed, _ := c.heard(); typed != "old new" {
		t.Errorf("typed %q", typed)
	}
	c.stillOpen(t)
}

func TestABadPageDisconnectsOnly(t *testing.T) {
	t.Run("a frame that is no size", func(t *testing.T) {
		d := newDesk(t)
		s, c := d.converse("p1", "one")
		s.send(websocket.MessageText, `{"command":"sh"}`)
		if got := s.next(); got != "closed StatusPolicyViolation" {
			t.Errorf("answered %s", got)
		}
		d.alone("one")
		c.stillOpen(t)
	})
	t.Run("more than the agent takes", func(t *testing.T) {
		d := newDesk(t)
		d.prepare = func(c *conversation) { c.deaf = true }
		s, c := d.converse("p1", "one")
		piece := strings.Repeat("a", 60<<10)
		for range 40 {
			s.send(websocket.MessageBinary, piece)
		}
		var told struct{ Type, Why string }
		for told.Type != "detached" {
			frame := s.next()
			if strings.HasPrefix(frame, "closed") {
				t.Fatal("closed with no word")
			}
			_ = json.Unmarshal([]byte(frame), &told)
		}
		if told.Why != "The agent does not take what is typed." {
			t.Error(told.Why)
		}
		d.alone("one")
		c.stillOpen(t)
	})
}

func TestALonelyConversationEnds(t *testing.T) {
	t.Run("an hour without a page", func(t *testing.T) {
		d := newDesk(t)
		d.terminals.Alone = 300 * time.Millisecond
		s, c := d.converse("p1", "one")
		// With a page it goes on.
		time.Sleep(600 * time.Millisecond)
		c.stillOpen(t)
		_ = s.conn.CloseNow()
		d.alone("one")
		if live, _ := d.terminals.Live(conversationName("one")); live.AloneEnds.IsZero() || time.Until(live.AloneEnds) > d.terminals.Alone {
			t.Errorf("it ends at %v", live.AloneEnds)
		}
		// Coming back takes the end away.
		back := d.back("p1", "one")
		time.Sleep(600 * time.Millisecond)
		c.stillOpen(t)
		if live, _ := d.terminals.Live(conversationName("one")); !live.AloneEnds.IsZero() || !live.Attached || live.Ends.IsZero() {
			t.Errorf("with a page: %+v", live)
		}
		_ = back.conn.CloseNow()
		if got := c.endedAs(t); got != lead.EndAlone {
			t.Errorf("ended as %q", got)
		}
		eventually(t, "it is gone", func() bool { _, ok := d.terminals.Live(conversationName("one")); return !ok })
	})
	t.Run("the limit of hours, with no page", func(t *testing.T) {
		d := newDesk(t)
		d.terminals.Limit = 300 * time.Millisecond
		s, c := d.converse("p1", "one")
		_ = s.conn.CloseNow()
		if got := c.endedAs(t); got != lead.EndLimit {
			t.Errorf("ended as %q", got)
		}
	})
	t.Run("the limit of hours, with a page", func(t *testing.T) {
		d := newDesk(t)
		d.terminals.Limit = 200 * time.Millisecond
		s, c := d.converse("p1", "one")
		if why := s.ended(); !strings.Contains(why, "hours") {
			t.Error(why)
		}
		if got := c.endedAs(t); got != lead.EndLimit {
			t.Errorf("ended as %q", got)
		}
	})
	t.Run("the agent", func(t *testing.T) {
		d := newDesk(t)
		s, c := d.converse("p1", "one")
		close(c.done)
		_ = c.agent.Close()
		if why := s.ended(); why != "" {
			t.Error(why)
		}
		if got := c.endedAs(t); got != lead.EndClosed {
			t.Errorf("ended as %q", got)
		}
	})
}

func TestWaitClosesLiveConversations(t *testing.T) {
	d := newDesk(t)
	d.prepare = func(c *conversation) { c.slow = 200 * time.Millisecond }
	s, c := d.converse("p1", "one")
	_ = s.conn.CloseNow()
	d.alone("one")
	d.stop()
	d.terminals.Wait()
	select {
	case <-c.closed:
	default:
		t.Fatal("Wait did not wait for the cleaning")
	}
	if got := c.endedAs(t); got != lead.EndStopped {
		t.Errorf("ended as %q", got)
	}
}

func TestAttachingIsToALiveConversationOfTheProject(t *testing.T) {
	d := newDesk(t)
	s, c := d.converse("p1", "one")
	_ = s.conn.CloseNow()
	d.alone("one")
	for name, tt := range map[string]struct{ project, name string }{
		"another project": {"p2", "one"},
		"no such one":     {"p1", "nobody"},
	} {
		if id, err := d.returnTo(tt.project, tt.name); err == nil || id != "" {
			t.Errorf("%s: %v", name, err)
		}
	}
	back := d.back("p1", "one")
	if got := back.next(); got != `{"type":"started"}` {
		t.Fatal(got)
	}
	if len(d.opened) != 0 {
		t.Error("an agent was started")
	}
	close(c.done)
	_ = c.agent.Close()
	back.ended()
	if _, err := d.returnTo("p1", "one"); err == nil {
		t.Error("back to an ended one")
	}
}

// One that is being closed takes no page.
func TestAClosingConversationTakesNoPage(t *testing.T) {
	d := newDesk(t)
	d.prepare = func(c *conversation) { c.slow = time.Second }
	s, c := d.converse("p1", "one")
	ticket, err := d.returnTo("p1", "one")
	if err != nil {
		t.Fatal(err)
	}
	close(c.done)
	_ = c.agent.Close()
	eventually(t, "the closing is told", func() bool {
		_, err := d.returnTo("p1", "one")
		return err != nil && strings.Contains(err.Error(), "still closing")
	})
	late, _ := d.dial(ticket)
	if why := late.ended(); !strings.Contains(why, "still closing") {
		t.Error(why)
	}
	s.ended()
}

func TestEndIsForALiveConversationOfTheProject(t *testing.T) {
	e := reeltest.New(t)
	deps := e.Deps()
	opened := make(chan *conversation, 1)
	deps.Talk = func(_ context.Context, what terminal.What) (executors.Conversation, error) {
		c := newConversation()
		c.what = what
		opened <- c
		return c, nil
	}
	url := e.Serve(deps)
	from := "/projects/" + e.Project.ID + "/conversations"
	ask := func(path, body string) (out struct{ ID, Talk, Error string }) {
		t.Helper()
		page := e.Post(from, path, body)
		if err := json.Unmarshal([]byte(page.HTML), &out); err != nil {
			t.Fatalf("%v: %d %s", err, page.Status, page.HTML)
		}
		return out
	}
	given := ask("/projects/"+e.Project.ID+"/conversations/talk", `{"continue":""}`)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	conn, _, err := websocket.Dial(ctx, url+"/terminals/"+given.ID, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.CloseNow() }()
	s := &socket{t, conn}
	if got := s.next(); got != `{"type":"started"}` {
		t.Fatal(got)
	}
	c := <-opened
	end := func(project, name string) string {
		return ask("/projects/"+project+"/conversations/"+name+"/end", `{}`).Error
	}
	if why := end("nowhere", given.Talk); why == "" {
		t.Error("ended for another project")
	}
	if why := end(e.Project.ID, "dialog-nobody"); why == "" {
		t.Error("ended one there is not")
	}
	c.stillOpen(t)
	// A page that asks to return is given a ticket, and nothing is started.
	back := ask("/projects/"+e.Project.ID+"/conversations/talk", `{"attach":"`+given.Talk+`"}`)
	if back.ID == "" || back.Talk != given.Talk || len(opened) != 0 {
		t.Errorf("%+v, %d started", back, len(opened))
	}
	if why := end(e.Project.ID, given.Talk); why != "" {
		t.Fatal(why)
	}
	if why := s.ended(); why != "" {
		t.Error(why)
	}
	if got := c.endedAs(t); got != lead.EndClosed {
		t.Errorf("ended as %q", got)
	}
	eventually(t, "it is over", func() bool { return end(e.Project.ID, given.Talk) != "" })
}

// The page asks for the view it has chosen by now; a conversation that lives keeps the one it was
// started with, and that is the one the page is told when it returns.
func TestAReturningPageIsToldTheViewOfTheLiveConversation(t *testing.T) {
	for name, short := range map[string]bool{"a short one": true, "a detailed one": false} {
		t.Run(name, func(t *testing.T) {
			e := reeltest.New(t)
			deps := e.Deps()
			opened := make(chan terminal.What, 1)
			deps.Talk = func(_ context.Context, what terminal.What) (executors.Conversation, error) {
				opened <- what
				return newConversation(), nil
			}
			url := e.Serve(deps)
			from := "/projects/" + e.Project.ID + "/conversations"
			type told struct {
				ID, Talk, Error string
				Short           bool
			}
			ask := func(body map[string]any) (out told) {
				t.Helper()
				sent, err := json.Marshal(body)
				if err != nil {
					t.Fatal(err)
				}
				page := e.Post(from, "/projects/"+e.Project.ID+"/conversations/talk", string(sent))
				if err := json.Unmarshal([]byte(page.HTML), &out); err != nil {
					t.Fatalf("%v: %d %s", err, page.Status, page.HTML)
				}
				return out
			}
			given := ask(map[string]any{"continue": "", "short": short})
			if given.Short != short {
				t.Errorf("a new conversation is told %+v", given)
			}
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			conn, _, err := websocket.Dial(ctx, url+"/terminals/"+given.ID, nil)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = conn.CloseNow() }()
			s := &socket{t, conn}
			if got := s.next(); got != `{"type":"started"}` {
				t.Fatal(got)
			}
			if what := <-opened; what.Short != short {
				t.Errorf("started with %+v", what)
			}
			if back := ask(map[string]any{"attach": given.Talk, "short": !short}); back.ID == "" || back.Short != short {
				t.Errorf("returned to, it is %+v", back)
			}
		})
	}
}
