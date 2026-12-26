package terminal

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"sync"
	"time"

	"github.com/coder/websocket"

	"github.com/fapost-reel/reel/domain/executors"
)

const (
	// frameLimit bounds a frame of the page; the page cuts a paste into smaller pieces.
	frameLimit = 64 << 10
	// inputLimit is how much may wait for an agent that does not take what is typed.
	inputLimit  = 1 << 20
	sendWithin  = 30 * time.Second
	drainWithin = 5 * time.Second
	colsLimit   = 500
	rowsLimit   = 300
	stopped     = "Reel stopped."
	tooLong     = "The conversation reached its limit of hours."
	notTaken    = "The agent does not take what is typed."
)

type size struct{ cols, rows int }

// parseSize reads the one text frame a page sends, strictly.
func parseSize(frame []byte) (size, error) {
	var said struct {
		Cols *int `json:"cols"`
		Rows *int `json:"rows"`
	}
	decoder := json.NewDecoder(bytes.NewReader(frame))
	decoder.DisallowUnknownFields()
	err := decoder.Decode(&said)
	if err == nil {
		if _, more := decoder.Token(); more != io.EOF {
			err = errors.New("more than a size")
		}
	}
	if err != nil || said.Cols == nil || said.Rows == nil ||
		*said.Cols < 1 || *said.Cols > colsLimit || *said.Rows < 1 || *said.Rows > rowsLimit {
		return size{}, errors.New("not a size")
	}
	return size{*said.Cols, *said.Rows}, nil
}

// page is the socket of one terminal and what came from it.
type page struct {
	conn *websocket.Conn
	// gone is closed when nothing more can come from the page.
	gone chan struct{}
	// size holds the latest one not yet given to the agent.
	size chan size
	// full is closed when more waits to be typed than inputLimit.
	full chan struct{}

	mu    sync.Mutex
	typed []byte
	more  chan struct{}
	// left is called once nothing more can come from the page; nil for none.
	left func()
}

// listen reads the socket from the start to its end, whatever the agent does, so that a page that
// goes is always seen.
func (p *page) listen() {
	defer close(p.gone)
	if p.left != nil {
		defer p.left()
	}
	over := false
	for {
		// The reading ends with the socket, never with a context: ending one would close it.
		kind, data, err := p.conn.Read(context.Background())
		if err != nil {
			return
		}
		if kind == websocket.MessageText {
			s, err := parseSize(data)
			if err != nil {
				_ = p.conn.Close(websocket.StatusPolicyViolation, "a text frame is a size alone")
				return
			}
			select {
			case <-p.size:
			default:
			}
			p.size <- s
			continue
		}
		p.mu.Lock()
		if !over && len(p.typed)+len(data) > inputLimit {
			over = true
			close(p.full)
		}
		if !over {
			p.typed = append(p.typed, data...)
		}
		p.mu.Unlock()
		select {
		case p.more <- struct{}{}:
		default:
		}
	}
}

// typeInto gives the agent what is typed, until it takes no more or the terminal ends. A write to
// an agent that does not read waits until the agent is stopped.
func (p *page) typeInto(c executors.Conversation, end <-chan struct{}) {
	for {
		p.mu.Lock()
		piece := p.typed
		p.typed = nil
		p.mu.Unlock()
		if len(piece) > 0 {
			if _, err := c.Write(piece); err != nil {
				return
			}
			continue
		}
		select {
		case <-p.more:
		case <-end:
			return
		}
	}
}

func (p *page) write(kind websocket.MessageType, data []byte) {
	ctx, cancel := context.WithTimeout(context.Background(), sendWithin)
	defer cancel()
	// A page that does not take it is closed by the failed write, and listen sees that.
	_ = p.conn.Write(ctx, kind, data)
}

// message is a text frame to the page.
type message struct {
	Type   string          `json:"type"`
	Text   string          `json:"text,omitempty"`
	Why    *string         `json:"why,omitempty"`
	Result json.RawMessage `json:"result,omitempty"`
}

func (p *page) say(m message) error {
	data, err := json.Marshal(m)
	if err == nil {
		p.write(websocket.MessageText, data)
	}
	return err
}

// end tells the page why the terminal ended, "" when the agent did, and closes the socket.
func (p *page) end(why string) {
	_ = p.say(message{Type: "ended", Why: &why})
	_ = p.conn.Close(websocket.StatusNormalClosure, "")
}

// started is what Open came to.
type started struct {
	conversation executors.Conversation
	err          error
}

// serve starts the agent for a socket and carries the terminal between them until either ends.
func (t *Terminals) serve(conn *websocket.Conn, tk ticket) {
	conn.SetReadLimit(frameLimit)
	p := &page{conn: conn, gone: make(chan struct{}), size: make(chan size, 1), full: make(chan struct{}), more: make(chan struct{}, 1)}
	// free gives up the place of a project's conversation, once the agent is cleaned up and before the
	// page hears of the end: it may ask again at once.
	free, closing, why := func() {}, func() {}, ""
	if tk.what.Conversation {
		free, closing, why = t.hold(tk.what.Project)
		p.left = closing
	}
	go p.listen()
	defer func() { _ = conn.CloseNow() }()
	if why != "" {
		p.end(why)
		return
	}
	defer free()

	lasts := t.Limit
	if lasts == 0 {
		lasts = executors.ConversationLimit
	}
	limit := time.NewTimer(lasts)
	defer limit.Stop()

	ctx, cancel := context.WithCancel(t.Stop)
	defer cancel()
	opening := make(chan started, 1)
	go func() {
		c, err := t.Open(ctx, tk.what)
		opening <- started{c, err}
	}()
	var got started
	left := false
	select {
	case got = <-opening:
	case <-p.gone:
		left = true
	case <-p.full:
		why = notTaken
	case <-limit.C:
		why = tooLong
	case <-t.Stop.Done():
		why = stopped
	}
	if left || why != "" {
		cancel()
		got = <-opening
	}
	if t.Stop.Err() != nil {
		why = stopped
	}
	switch {
	case left || why != "":
		if got.conversation != nil {
			closing()
			t.close(got.conversation)
		}
		free()
		p.end(why)
	case got.err != nil:
		free()
		p.end(got.err.Error())
	default:
		t.name(tk.what.Name, got.conversation)
		t.relay(p, got.conversation, limit.C, func() {
			closing()
			t.name(tk.what.Name, nil)
			t.close(got.conversation)
			free()
		})
	}
}

// close ends a conversation with a time of its own: neither the page nor the daemon's stop takes
// it away.
func (t *Terminals) close(c executors.Conversation) {
	if err := c.Close(context.Background()); err != nil {
		t.Log.Error("a conversation could not be cleaned up", "error", err)
	}
}

// relay carries a running terminal.
func (t *Terminals) relay(p *page, c executors.Conversation, limit <-chan time.Time, cleanUp func()) {
	_ = p.say(message{Type: "started"})
	if opened, ok := c.(interface{ Opening() []string }); ok {
		for _, text := range opened.Opening() {
			_ = p.say(message{Type: "notice", Text: text})
		}
	}
	end := make(chan struct{})
	output := make(chan []byte)
	go func() {
		defer close(output)
		buffer := make([]byte, 32<<10)
		for {
			n, err := c.Read(buffer)
			if n > 0 {
				select {
				case output <- bytes.Clone(buffer[:n]):
				case <-end:
					return
				}
			}
			if err != nil {
				return
			}
		}
	}()
	go p.typeInto(c, end)
	finish := sync.OnceFunc(func() {
		close(end)
		cleanUp()
	})
	defer finish()

	why := ""
	for {
		select {
		case piece, ok := <-output:
			if !ok {
				output = nil
				continue
			}
			p.write(websocket.MessageBinary, piece)
			continue
		case s := <-p.size:
			_ = c.Resize(s.cols, s.rows)
			continue
		case text := <-c.Notices():
			_ = p.say(message{Type: "notice", Text: text})
			continue
		case <-c.Done():
			t.report(p, c, output)
			result, err := c.Result()
			if result != nil {
				if err := p.say(message{Type: "result", Result: result}); err != nil {
					t.Log.Error("a brief could not be sent to the page", "error", err)
				}
			}
			if err != nil {
				why = err.Error()
			}
			finish()
			p.end(why)
			return
		case <-p.gone:
			return
		case <-p.full:
			why = notTaken
		case <-limit:
			why = tooLong
		case <-t.Stop.Done():
			why = stopped
		}
		finish()
		p.end(why)
		return
	}
}

// report sends what an ended agent left: the rest of its output, its last notices and its result.
// The reason why there is no result is said by end.
func (t *Terminals) report(p *page, c executors.Conversation, output <-chan []byte) {
	// An agent that could not be stopped keeps its terminal open.
	waited := time.After(drainWithin)
	for output != nil {
		select {
		case piece, ok := <-output:
			if !ok {
				output = nil
				continue
			}
			p.write(websocket.MessageBinary, piece)
		case <-waited:
			output = nil
		}
	}
	for {
		select {
		case text := <-c.Notices():
			_ = p.say(message{Type: "notice", Text: text})
			continue
		default:
		}
		break
	}
}
