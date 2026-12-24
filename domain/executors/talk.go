package executors

import (
	"context"
	"io"
	"time"
)

// ConversationLimit is the longest a conversation may last. What a runtime needs for one, such as a
// token, has to live that long.
const ConversationLimit = 4 * time.Hour

// ConversationPrefix begins the name of every conversation. Whatever bears it is cleaned up by
// the rules of a conversation, never by those of a run.
const ConversationPrefix = "dialog-"

// Talker is what a runtime offers a conversation: an agent in a terminal that a person talks with,
// until it leaves its result (adr-20261222-interactive-nodes-run-in-a-terminal-inside-reel).
type Talker interface {
	// Talk starts the agent. ctx bounds the start and not the conversation.
	Talk(context.Context, Talk) (Conversation, error)
	// Left names the conversations whose state directory is still there.
	Left(context.Context) ([]string, error)
	// Discard removes what a lost conversation left outside its tree, as Salvager's does.
	Discard(ctx context.Context, attempt string) error
}

// Talk is everything a runtime is told about a conversation.
type Talk struct {
	// Attempt is the name the conversation's processes and files are kept under.
	Attempt  string
	Executor Executor
	// Tree is where the agent works.
	Tree string
	// Instruction is what the agent is told, Opening what it is given to read before the person says
	// anything: data, not instructions.
	Instruction, Opening []byte
	// Check says why a result cannot be taken, in words for the person and the agent; nil takes it.
	Check func(context.Context, []byte) error
}

// Conversation is one started agent: what it writes to its terminal is read from it, and what the
// person types is written to it.
type Conversation interface {
	io.Reader
	io.Writer
	Resize(cols, rows int) error
	// Notices are reasons the person should see: why a result the agent left was not taken.
	Notices() <-chan string
	// Done is closed when the agent has ended, by itself or because its result was taken.
	Done() <-chan struct{}
	// Result is valid after Done: nil when no result was left.
	Result() ([]byte, error)
	// Close ends the conversation. It returns nil only when no process and no file of it outside its
	// tree is left, and wraps workspace.ErrAlive when a process may be. Closing again does nothing more.
	Close(context.Context) error
}
