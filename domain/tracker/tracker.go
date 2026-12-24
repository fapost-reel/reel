// Package tracker reads an issue of the team's tracker into the form of a new task. Which tracker it
// is stands in a file of the project; the package knows none.
package tracker

import (
	"context"
	"errors"

	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/journal"
)

// File is the project's file that says how its tracker is read, relative to the repository.
const File = ".reel/tracker.md"

// Config is what File says. Everything but the Instruction is what a person allows.
type Config struct {
	// Command starts the MCP server, which speaks over its standard input and output.
	Command []string
	// Tools are the server's tools the step may call, as Claude Code names them.
	Tools []string
	// Hosts are the names the server reaches on port 443.
	Hosts []string
	// Reads are the places in the home directory the server may read, such as its login. "~/" begins the
	// person's own.
	Reads []string
	// Instruction says how an issue of this tracker is read.
	Instruction string
}

// Outcome is how a reading ended.
type Outcome string

const (
	Found Outcome = "found"
	// What the agent says of the tracker's answer.
	NotFound    Outcome = "not_found"
	NoAccess    Outcome = "no_access"
	LoginNeeded Outcome = "login_needed"
	NoAnswer    Outcome = "no_answer"
	// What the program sees itself.
	TooLong   Outcome = "too_long"
	NoServer  Outcome = "no_server" // the server did not start or did not answer the first call
	NoTool    Outcome = "no_tool"   // the server has no tool of a name in File
	Malformed Outcome = "malformed"
	TimedOut  Outcome = "timed_out"
	Stopped   Outcome = "stopped"
	// Refused: the step could not be started or the provider failed it; Reading.Failure says why.
	Refused Outcome = "refused"
)

// ErrBusy reports that an issue is being read already.
var ErrBusy = errors.New("an issue is being read already")

// Request asks for one issue.
type Request struct {
	Config Config
	// Number is the issue, read by the project's pattern: never a text somebody else wrote.
	Number string
	// Link is what the person gave when it was a link, for its host alone.
	Link     string
	Executor executors.Executor
	// Closed are places no Reads may be, hold or lie in: Reel's projects.
	Closed []string
}

// Reading is the end of one reading. It holds no text of the server or of the CLI but the issue's.
type Reading struct {
	Outcome Outcome
	// Issue is set for Found.
	Issue Issue
	// Tool is the missing one of NoTool.
	Tool string
	// Failure is why, for Refused.
	Failure executors.Failure
	// Denied says that the agent asked for tools File does not name, and was refused.
	Denied bool
	Usage  []journal.Measurement
}

// Visibility says whether a comment is hidden from some who see the issue.
type Visibility string

const (
	Restricted Visibility = "yes"
	Public     Visibility = "no"
	Unknown    Visibility = "unknown"
)

type Comment struct {
	Author     string     `json:"author"`
	At         string     `json:"at"`
	Text       string     `json:"text"`
	Restricted Visibility `json:"restricted"`
}

// Issue is an issue in the one shape of every tracker.
type Issue struct {
	Number      string    `json:"number"`
	Title       string    `json:"title"`
	Link        string    `json:"link"`
	Text        string    `json:"text"`
	Comments    []Comment `json:"comments"`
	ChangedAt   string    `json:"changed_at"`
	Attachments int       `json:"attachments"`
	// Reworded names the parts to compare with the issue, each with why: not word for word in what the
	// tracker gave, cut short, or from a call that does not name the issue.
	Reworded []string `json:"-"`
	// Doubts says of a part, named "title", "description" or "comment 1", why it may not be compared
	// with a later reading. It is stricter than Reworded.
	Doubts map[string]string `json:"-"`
	// Answers is a digest of all the tracker answered, "" when not every answer is known: the agent has
	// no part in it.
	Answers string `json:"-"`
	leaves  []string
}

// Reader reads an issue. It starts nothing a person has not allowed: the caller asks that first.
//
// It may refuse with ErrBusy while another reading goes. It ends with ctx, leaves no process of the
// reading, and gives an Issue only once that is proven.
type Reader interface {
	ReadIssue(context.Context, Request) (Reading, error)
}
