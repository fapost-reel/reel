package terminal

import (
	"bytes"
	"context"
	"encoding/json"
	"slices"
	"sync"
	"time"

	"github.com/coder/websocket"

	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/lead"
)

// A conversation about a project is held by the daemon and not by a socket: a page only connects to
// it, gets what was written and goes on from there. It ends when the person ends it, when the agent
// does, after its hours, after an hour with no page and with the daemon, and by nothing a page does
// besides End.
const (
	// liveLimit is how many conversations about projects live at once, among the daemon's agents.
	liveLimit = 3
	// aloneLimit is how long one runs with no page.
	aloneLimit = time.Hour
	// replayLimit is how much of what the agent wrote is kept, in memory alone, for a page that
	// returns, and replayPiece how much of it goes in one frame.
	replayLimit = 1 << 20
	replayPiece = 32 << 10
	// behindLimit is how much may wait for a page that does not take it before it is disconnected.
	behindLimit = 4 << 20
	// noticesKept are those a page that returns is told again.
	noticesKept = 20
	// redrawPause is how long the agent of a page that returns has another size before the page's, so
	// that it reads a change and draws anew.
	redrawPause = 100 * time.Millisecond
)

// What a page is told when a conversation is not there to return to.
const (
	over         = "This conversation is over."
	stillClosing = "This conversation is still closing."
)

// Live is how a live conversation about a project stands.
type Live struct {
	// Attached says that a page has it.
	Attached bool
	// AloneEnds is when it ends for want of a page, zero while it has one; Ends when its hours do.
	AloneEnds, Ends time.Time
	// Spent is what it has cost so far, as the runtime estimates it, Known false where it cannot say.
	Spent float64
	Known bool
	// Waits says that the agent waits for the person's word.
	Waits bool
	// Topic is the beginning of what the person first said, "" while they said nothing.
	Topic string
}

// ender is a conversation that can be told why it ends.
type ender interface {
	End(context.Context, string) error
}

// live is one conversation about a project, from the ticket that was used to the end of its
// cleaning.
type live struct {
	t             *Terminals
	name, project string
	ends          time.Time
	// short is the view the agent was started with.
	short bool
	// ending is closed when it has to end, started once the agent runs.
	ending, started chan struct{}
	// writing is held while the agent is given what is typed, so that there is one writer.
	writing sync.Mutex

	mu           sync.Mutex
	conversation executors.Conversation
	// said is the latest of what the agent wrote, cut says that something before it was dropped.
	said    []byte
	cut     bool
	notices []string
	page    *link
	alone   *time.Timer
	// aloneEnds is when alone fires, and lonely counts the times the page went.
	aloneEnds time.Time
	lonely    int
	// closing says that it is ending: how is what the journal says, why what the page is told.
	closing  bool
	how, why string
}

// end asks for the conversation to be closed; the first reason stands.
func (l *live) end(how, why string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.endHeld(how, why)
}

// endHeld is end for a caller that holds mu.
func (l *live) endHeld(how, why string) {
	if l.closing {
		return
	}
	l.closing, l.how, l.why = true, how, why
	l.stopAlone()
	close(l.ending)
}

// stopAlone takes away the end for want of a page. The caller holds mu.
func (l *live) stopAlone() {
	if l.alone != nil {
		l.alone.Stop()
		l.alone, l.aloneEnds = nil, time.Time{}
	}
}

func (l *live) isClosing() bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.closing
}

// link is one socket of a live conversation: what waits to be written to it, in order.
type link struct {
	p *page

	mu     sync.Mutex
	queue  []outgoing
	queued int
	more   chan struct{}
	// stop is closed when the link is not the conversation's page any more.
	stop chan struct{}
	stopped,
	// shown is closed once the replay is written, done when nothing more is.
	shown, done chan struct{}
	// replayed says that there was something to replay; set before shown is closed.
	replayed bool
}

type outgoing struct {
	kind websocket.MessageType
	data []byte
	// shown marks the end of the replay, last the end of the socket.
	shown, last bool
}

func (k *link) push(o outgoing) {
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.queued > behindLimit {
		return
	}
	k.queue = append(k.queue, o)
	k.queued += len(o.data)
	if k.queued > behindLimit {
		// A page that does not take it is disconnected; it can return and get the replay.
		go func() { _ = k.p.conn.CloseNow() }()
	}
	select {
	case k.more <- struct{}{}:
	default:
	}
}

func (k *link) say(m message) {
	data, err := json.Marshal(m)
	if err == nil {
		k.push(outgoing{kind: websocket.MessageText, data: data})
	}
}

// finish says one last thing and closes the socket.
func (k *link) finish(m message) {
	k.say(m)
	k.push(outgoing{last: true})
}

// write writes what waits until the socket is closed.
func (k *link) write() {
	defer close(k.done)
	for {
		k.mu.Lock()
		var next outgoing
		found := len(k.queue) > 0
		if found {
			next, k.queue = k.queue[0], k.queue[1:]
			k.queued -= len(next.data)
		}
		k.mu.Unlock()
		if !found {
			select {
			case <-k.more:
				continue
			case <-k.p.gone:
				return
			}
		}
		switch {
		case next.shown:
			close(k.shown)
		case next.last:
			_ = k.p.conn.Close(websocket.StatusNormalClosure, "")
			return
		default:
			k.p.write(next.kind, next.data)
		}
	}
}

// drop makes the link no page of the conversation: what it typed and did not reach the agent is
// thrown away. The caller holds l.mu.
func (k *link) drop() {
	select {
	case <-k.stop:
	default:
		close(k.stop)
	}
}

// greet tells a page that the conversation runs, and gives it what was written before. The caller
// holds l.mu, so that nothing written meanwhile is missed or comes twice.
func (l *live) greet(k *link) {
	k.say(message{Type: "started"})
	for _, text := range l.notices {
		k.say(message{Type: "notice", Text: text})
	}
	replay := l.replay()
	k.replayed = len(replay) > 0
	for len(replay) > 0 {
		n := min(len(replay), replayPiece)
		k.push(outgoing{kind: websocket.MessageBinary, data: replay[:n]})
		replay = replay[n:]
	}
	k.push(outgoing{shown: true})
}

// replay is what a page that returns is shown, from the beginning of a line where something was
// dropped. The caller holds mu.
func (l *live) replay() []byte {
	said, cut := l.said, l.cut
	if len(said) > replayLimit {
		said, cut = said[len(said)-replayLimit:], true
	}
	if cut {
		_, said, _ = bytes.Cut(said, []byte("\n"))
	}
	return bytes.Clone(said)
}

// wrote keeps what the agent wrote and hands it to the page.
func (l *live) wrote(piece []byte) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.said = append(l.said, piece...)
	// Cut in halves, so that a long output is not moved at each piece.
	if len(l.said) > 2*replayLimit {
		l.said, l.cut = slices.Clone(l.said[len(l.said)-replayLimit:]), true
	}
	if l.page != nil && l.conversation != nil {
		l.page.push(outgoing{kind: websocket.MessageBinary, data: bytes.Clone(piece)})
	}
}

func (l *live) notice(text string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if len(l.notices) < noticesKept {
		l.notices = append(l.notices, text)
	}
	if l.page != nil {
		l.page.say(message{Type: "notice", Text: text})
	}
}

// attach makes a socket the conversation's page, taking it from the one before, or says why it
// cannot.
func (l *live) attach(p *page) (*link, string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.closing {
		return nil, stillClosing
	}
	if old := l.page; old != nil {
		old.drop()
		old.finish(message{Type: "taken"})
	}
	k := &link{p: p, more: make(chan struct{}, 1), stop: make(chan struct{}), shown: make(chan struct{}), done: make(chan struct{})}
	l.page = k
	l.stopAlone()
	if l.conversation != nil {
		l.greet(k)
	}
	return k, ""
}

// detach takes the page away, and starts the hour the conversation runs without one.
func (l *live) detach(k *link) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.page != k {
		return
	}
	k.drop()
	l.page = nil
	if l.closing {
		return
	}
	after := l.t.Alone
	if after == 0 {
		after = aloneLimit
	}
	l.lonely++
	mine := l.lonely
	l.aloneEnds = time.Now().Add(after)
	l.alone = time.AfterFunc(after, func() {
		l.mu.Lock()
		defer l.mu.Unlock()
		if l.page == nil && l.lonely == mine {
			l.endHeld(lead.EndAlone, "")
		}
	})
}

// current is the conversation, when k is its page.
func (l *live) current(k *link) (executors.Conversation, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.conversation, l.page == k && l.conversation != nil
}

// typeInto gives the agent what this page types, while it is the conversation's page.
func (l *live) typeInto(k *link) {
	select {
	case <-l.started:
	case <-k.stop:
		return
	}
	for {
		k.p.mu.Lock()
		piece := k.p.typed
		k.p.typed = nil
		k.p.mu.Unlock()
		if len(piece) > 0 {
			l.writing.Lock()
			c, mine := l.current(k)
			var err error
			if mine {
				_, err = c.Write(piece)
			}
			l.writing.Unlock()
			if !mine || err != nil {
				return
			}
			continue
		}
		select {
		case <-k.p.more:
		case <-k.stop:
			return
		}
	}
}

// connect carries one socket of a live conversation until the socket or the conversation ends.
func (t *Terminals) connect(p *page, l *live, k *link) {
	go k.write()
	go l.typeInto(k)
	// The size comes after the replay, so that what the agent draws anew follows it.
	var sizes chan size
	redraw := false
	shown, full := k.shown, p.full
	for {
		select {
		case <-shown:
			shown, sizes, redraw = nil, p.size, k.replayed
		case s := <-sizes:
			if c, mine := l.current(k); mine {
				if redraw {
					redraw = false
					nudge(c, s)
				}
				_ = c.Resize(s.cols, s.rows)
			}
		case <-full:
			full = nil
			l.detach(k)
			why := notTaken
			k.finish(message{Type: "detached", Why: &why})
		case <-p.gone:
			l.detach(k)
			<-k.done
			return
		case <-k.done:
			l.detach(k)
			return
		}
	}
}

// nudge gives the agent a size next to the page's for a moment. A pty tells of a size only when it
// changes, and a page often returns at the size it left.
func nudge(c executors.Conversation, s size) {
	rows := s.rows - 1
	if rows < 1 {
		rows = s.rows + 1
	}
	_ = c.Resize(s.cols, rows)
	time.Sleep(redrawPause)
}

// run starts the agent of a conversation and holds it to its end.
func (l *live) run(what What) {
	t := l.t
	defer t.served.Done()
	limit := time.NewTimer(time.Until(l.ends))
	defer limit.Stop()

	ctx, cancel := context.WithCancel(t.Stop)
	defer cancel()
	opening := make(chan started, 1)
	go func() {
		c, err := t.Open(ctx, what)
		opening <- started{c, err}
	}()
	var got started
	arrived := false
	select {
	case got = <-opening:
		arrived = true
	case <-l.ending:
	case <-limit.C:
		l.end(lead.EndLimit, tooLong)
	case <-t.Stop.Done():
	}
	if t.Stop.Err() != nil {
		l.end(lead.EndStopped, stopped)
	}
	if !arrived {
		cancel()
		got = <-opening
	}
	c := got.conversation
	if got.err != nil {
		l.end(lead.EndClosed, got.err.Error())
		c = nil
	}
	var read chan struct{}
	if c != nil && !l.isClosing() {
		read = l.begin(c)
		l.follow(c, limit.C, read)
	}
	if c != nil {
		l.close(c)
	}
	l.leave()
}

// begin makes the running agent known, and reads what it writes until it is closed.
func (l *live) begin(c executors.Conversation) (read chan struct{}) {
	l.t.name(l.name, c)
	l.mu.Lock()
	l.conversation = c
	if opened, ok := c.(interface{ Opening() []string }); ok {
		l.notices = append(l.notices, opened.Opening()...)
	}
	if l.page != nil {
		l.greet(l.page)
	}
	l.mu.Unlock()
	close(l.started)
	read = make(chan struct{})
	go func() {
		defer close(read)
		buffer := make([]byte, 32<<10)
		for {
			n, err := c.Read(buffer)
			if n > 0 {
				l.wrote(buffer[:n])
			}
			if err != nil {
				return
			}
		}
	}()
	return read
}

// follow waits for the end of a running conversation.
func (l *live) follow(c executors.Conversation, limit <-chan time.Time, read <-chan struct{}) {
	for {
		select {
		case <-l.ending:
			return
		case <-limit:
			l.end(lead.EndLimit, tooLong)
		case <-l.t.Stop.Done():
			l.end(lead.EndStopped, stopped)
		case text := <-c.Notices():
			l.notice(text)
		case <-c.Done():
			// The rest of its output, which an agent that could not be stopped keeps open.
			select {
			case <-read:
			case <-time.After(drainWithin):
			}
			for drained := false; !drained; {
				select {
				case text := <-c.Notices():
					l.notice(text)
				default:
					drained = true
				}
			}
			why := ""
			if _, err := c.Result(); err != nil {
				why = err.Error()
			}
			l.end(lead.EndClosed, why)
			return
		}
	}
}

// close stops the agent and cleans up, with a time of its own: neither a page nor the daemon's stop
// takes it away.
func (l *live) close(c executors.Conversation) {
	l.mu.Lock()
	how := l.how
	l.mu.Unlock()
	l.t.name(l.name, nil)
	var err error
	if told, ok := c.(ender); ok {
		err = told.End(context.Background(), how)
	} else {
		err = c.Close(context.Background())
	}
	if err != nil {
		l.t.Log.Error("a conversation could not be cleaned up", "error", err)
	}
}

// leave gives up the conversation's place, and only then tells its page: it may ask again at once.
func (l *live) leave() {
	l.t.mu.Lock()
	if l.t.lives[l.name] == l {
		delete(l.t.lives, l.name)
	}
	l.t.mu.Unlock()
	l.mu.Lock()
	defer l.mu.Unlock()
	if k := l.page; k != nil {
		why := l.why
		k.drop()
		k.finish(message{Type: "ended", Why: &why})
	}
}

// find is the live conversation of the name, nil for none.
func (t *Terminals) find(name string) *live {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.lives[name]
}

// Live says how the live conversation of the name stands; false when there is none or it is closing.
func (t *Terminals) Live(name string) (Live, bool) {
	l := t.find(name)
	if l == nil {
		return Live{}, false
	}
	l.mu.Lock()
	out := Live{Attached: l.page != nil, AloneEnds: l.aloneEnds, Ends: l.ends}
	c, closing := l.conversation, l.closing
	l.mu.Unlock()
	if closing {
		return Live{}, false
	}
	if c != nil {
		out.Spent, out.Known = c.Spent()
		out.Waits, out.Topic = c.Waits(), c.Topic()
	}
	return out, true
}

// endOf ends the live conversation of the name, of the project alone; false when there is none.
func (t *Terminals) endOf(project, name string) bool {
	l := t.find(name)
	if l == nil || l.project != project {
		return false
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.closing {
		return false
	}
	l.endHeld(lead.EndClosed, "")
	return true
}
