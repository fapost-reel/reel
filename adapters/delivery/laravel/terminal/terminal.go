// Package terminal serves the terminal of a conversation with an agent: the page asks the
// application for a ticket, and with it opens a WebSocket beside the application's router
// (adr-20261222-interactive-nodes-run-in-a-terminal-inside-reel). For a dialog about a new task and a
// conversation about a step, one socket is one terminal and one agent: nothing is left to come back to,
// and everything that ends the socket ends the agent. A conversation about a project is held by the
// daemon, and a socket only connects to it.
//
// Who reaches either address has passed the daemon's door. The page says what it types and how
// large its window is; a program, its arguments or a folder are in no message.
package terminal

import (
	"context"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"github.com/coder/websocket"

	"github.com/fapost-reel/reel/domain/executors"
)

// Terminals serves the terminals of a daemon. Its fields are set before the first request.
type Terminals struct {
	// Open starts a conversation; nil where none can be, and No says why.
	Open func(context.Context, What) (executors.Conversation, error)
	No   string
	// Can says why no terminal can be opened about a step of a run of the project, "" when one can; nil
	// where none is.
	Can func(ctx context.Context, project, run, node string) string
	// Readable is the real name of a folder an agent may be asked to read, or why it may not; nil where
	// no folder is read.
	Readable func(ctx context.Context, path string) (string, error)
	// Known fails for a project Reel does not have.
	Known func(ctx context.Context, project string) error
	// Stop ends with the daemon.
	Stop context.Context
	Log  *slog.Logger
	// Limit is how long a conversation may last, and Life how long a ticket waits to be used; a
	// test shortens them.
	Limit, Life, Alone time.Duration

	mu      sync.Mutex
	tickets map[string]ticket
	// open are the sockets of dialogs and steps being served, each with an agent of its own.
	open    int
	stopped bool
	// lives are the live conversations about projects by name, and named the running terminals by the
	// name of their conversation.
	lives  map[string]*live
	named  map[string]executors.Conversation
	served sync.WaitGroup
}

// ServeHTTP serves the terminal of one ticket, until it ends.
func (t *Terminals) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	tk, l, ok := t.take(r.PathValue("id"))
	if !ok {
		http.NotFound(w, r)
		return
	}
	defer t.release(tk.what)
	starts := tk.what.Conversation && !tk.what.Attach
	// The library compares the origin with the host once more, behind the door.
	conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{CompressionMode: websocket.CompressionDisabled})
	if err != nil {
		if starts {
			l.leave()
			t.served.Done()
		}
		return
	}
	t.serve(conn, tk, l)
}

// Wait refuses new terminals and returns when every conversation is cleaned up. Stop has ended.
func (t *Terminals) Wait() {
	t.mu.Lock()
	t.stopped = true
	t.mu.Unlock()
	t.served.Wait()
}
