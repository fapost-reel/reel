package executors

import (
	"context"
	"io"
	"time"

	"github.com/fapost-reel/reel/domain/workspace"
)

// ConversationLimit is the longest a conversation may last. What a runtime needs for one, such as a
// token, has to live that long.
const ConversationLimit = 4 * time.Hour

// PasteLimit is the largest image a person pastes into a conversation.
const PasteLimit = 10 << 20

// SecretSaid is why Memory gives no session that holds a known secret.
type SecretSaid struct{ Why string }

func (e SecretSaid) Error() string { return e.Why }

// ReelTools are Reel's tools for one conversation: the socket that serves them and the program of
// this Reel, which the agent's client runs as their server.
type ReelTools struct{ Socket, Program string }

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
	// Remember gives the session a lost conversation left behind, as Conversation.Memory would have,
	// after its processes are stopped; nil when it left none. It is asked before Discard, and only
	// where the conversation was to keep what was said.
	Remember(ctx context.Context, attempt string) ([]byte, error)
	// Unfinished gives the patch from the base commit of the request to its tree as it stands, for a
	// conversation about a stage that is still at work or was stopped; nil when nothing changed. Of the
	// request it needs Attempt, a name under which nothing else runs, Tree and BaseCommit. Files that git
	// ignores are not in it, and a patch with a known secret is not given.
	Unfinished(context.Context, Request) ([]byte, error)
}

// File is one a conversation is given to read: data, not instructions. Its name has no folder.
type File struct {
	Name    string
	Content []byte
}

// Talk is everything a runtime is told about a conversation.
type Talk struct {
	// Short asks for the view that hides what the agent writes between its answers.
	Short bool
	// Attempt is the name the conversation's processes and files are kept under.
	Attempt  string
	Executor Executor
	// Tree is where the agent works.
	Tree string
	// Project is the folder of the project the conversation is about and Branch the branch checked out
	// there as it began: for the person to see beside the terminal, not what the agent works in and no
	// instruction to it. "" is not shown.
	Project, Branch string
	// Instruction is what the agent is told. It arrives with the first message of the conversation, so
	// that one that goes on from an earlier session is told anew.
	Instruction []byte
	// Files are what the agent is given to read before the person says anything.
	Files []File
	// Patch is applied to the tree before the agent starts, nil for none. One that does not apply, or
	// that holds a known secret, starts no conversation.
	Patch []byte
	// Result names the file the agent leaves its result in, without a folder; "" for a conversation
	// that ends in none.
	Result string
	// Check says why a result cannot be taken, in words for the person and the agent; nil takes it.
	Check func(context.Context, []byte) error
	// Memory is a session to go on with, as Conversation.Memory or Talker.Remember gave it; nil starts
	// anew. One that cannot be gone on with starts anew too, and the notices say so.
	Memory []byte
	// Keep hands the session back at the end. Without it nothing that was said is kept on the disk,
	// and Memory is not used.
	Keep bool
	// Tools are as those of a Request. They hold until the conversation ends.
	Tools []workspace.HomeTool
	// ReadOnly leaves out the agent's tools that write files.
	ReadOnly bool
	// Reel gives the agent Reel's tools, nil for none.
	Reel *ReelTools
}

// Conversation is one started agent: what it writes to its terminal is read from it, and what the
// person types is written to it.
type Conversation interface {
	io.Reader
	io.Writer
	Resize(cols, rows int) error
	// Notices are reasons the person should see: why a result the agent left was not taken, or why an
	// earlier session was not gone on with.
	Notices() <-chan string
	// Done is closed when the agent has ended, by itself or because its result was taken.
	Done() <-chan struct{}
	// Result is valid after Done: nil when no result was left.
	Result() ([]byte, error)
	// Cost waits for the end of the conversation and gives what it cost as the runtime estimates it,
	// known false where it cannot say.
	Cost() (usd float64, known bool)
	// Spent gives what the conversation has cost so far, as the runtime estimates it, without waiting
	// for its end; known is false where it cannot say.
	Spent() (usd float64, known bool)
	// Waits reports whether the agent has ended its turn and waits for the person, false where the
	// runtime cannot say.
	Waits() bool
	// Topic is the beginning of what the person first said, with no known secret in it: "" before they
	// said anything, after the end, and where the runtime cannot say.
	Topic() string
	// Memory waits for the end of the conversation and gives its session for a later one, nil when
	// Keep was false or nothing was said. Its bytes mean something to the runtime alone. A session that
	// holds a known secret is not given: the error says so.
	Memory() ([]byte, error)
	// Paste lays an image the person pasted where the agent reads it and gives its absolute path,
	// which is typed into the terminal. It refuses what is no png, jpeg, gif or webp, what is larger
	// than PasteLimit and a conversation that is over, and writes nothing then.
	Paste(image []byte) (string, error)
	// Close ends the conversation. It returns nil only when no process and no file of it outside its
	// tree is left, and wraps workspace.ErrAlive when a process may be. Closing again does nothing more.
	Close(context.Context) error
}
