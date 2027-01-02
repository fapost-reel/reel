// Package workspace says where a node works and what it may touch: the tree of a run, and the
// sandbox every process of a node runs in (adr-20261221-macos-only-with-a-launchd-daemon).
package workspace

import (
	"context"
	"errors"
	"os"

	"github.com/fapost-reel/reel/domain/settings"
)

var (
	// ErrBusy reports a main checkout with changes that belong to nobody's run.
	ErrBusy = errors.New("the checkout has uncommitted changes")
	// ErrMoved reports a patch that does not give the same change on the commit of a new tree.
	ErrMoved = errors.New("the change does not fit the newer commit")
	// ErrAlive reports that a process of an attempt still runs, or that nobody can tell.
	ErrAlive = errors.New("a process of the attempt may still run")
)

// Changed is ErrBusy of a checkout that stands at the commit, with the files that are changed in it.
type Changed struct {
	Files []string
	// Hint is what the person may not know of these files, "" for nothing.
	Hint string
	Err  error
}

func (c *Changed) Error() string { return c.Err.Error() }
func (c *Changed) Unwrap() error { return c.Err }

// Limits is what the processes of one attempt may touch. Paths are absolute and real.
type Limits struct {
	// Attempt marks every process, so that they are found after a restart of Reel too.
	Attempt string
	// Tree and State are the only places to write; Tree's .git is never written.
	Tree, State string
	// Read are the places under the closed ones (home directories, temporary files, volumes) that
	// may be read besides Tree and State.
	Read []string
	// Tools are read as Read is, but for files and folders in them whose names say that they hold a
	// login: the folders, or the one file, of a HomeFolder. One that holds Tree or State is refused.
	Tools []string
	// Hidden are paths in Tree, relative to it, that are neither read nor written; Frozen are only
	// not written.
	Hidden, Frozen []string
	// Sealed are names of files that no process creates, writes, removes or renames to, wherever it may
	// write otherwise; they are still read. One that ends in a dot has any one extension. By name: a
	// folder that holds such a file could be built elsewhere and moved or linked into place. Where
	// packages are installed (node_modules, vendor) such a file may be removed, no more.
	Sealed []string
	// Hosts are the names reached on port 443, through the sandbox's own proxy, by every process of
	// the attempt. With none here and none in Own there is no network.
	Hosts []string
	// Own are names on port 443 that only the command itself reaches, not a process it starts; a
	// name in both lists is Own's.
	Own []string
	// Loopback lets a command listen on this machine's ports and reach whatever listens there, but for
	// Closed, which are Reel's own and are never empty then, and the sandbox's proxies. It gives no way
	// off the machine by itself. A server that listens on every address answers at this Mac's address
	// in the network too.
	Loopback bool
	Closed   []int
	// Sockets are the unix sockets the command may connect to, and no other: absolute real paths.
	Sockets []string
}

// Offline is the limits without a network, for whoever runs anything that is not the agent.
func (l Limits) Offline() Limits {
	l.Hosts, l.Own = nil, nil
	return l
}

// Command is what to run. Its files are handed to the process as they are, so waiting for it never
// waits for a descendant that keeps them open.
type Command struct {
	Path string
	Args []string
	// Env is the whole environment, to which the sandbox adds only the address of its proxy.
	Env                   []string
	Stdin, Stdout, Stderr *os.File
	// Terminal says that Stdin is a terminal: make it the command's controlling terminal, so that
	// a change of its size reaches the command. Reel opens the terminal; the command opens none.
	Terminal bool
	// Extra are further files the command gets, as descriptors from 3 on. No other command gets
	// them.
	Extra []*os.File
	// Refused is told when a name of Own was not opened, with a sentence for a person that names no
	// process or path. It may be nil. It is called from other goroutines, has to return at once, and
	// may still be called after Stop.
	Refused func(host, why string)
}

// Process is a started command.
type Process interface {
	// Interrupt asks the command itself to end, as Ctrl-C does.
	Interrupt() error
	// Wait returns when the command itself has ended. Descendants may still run until Stop.
	Wait() error
	// Code is the exit code once Wait has returned, -1 when a signal ended the command or nothing
	// says. It is believed only for a project's check commands: how an agent exited proves nothing.
	Code() int
}

// Sandbox runs the processes of nodes.
//
// It may refuse more than it was asked to. It lets a process write only in the tree and the state
// directory and never in the tree's .git, reach only the named hosts, a host of Own only for the command
// it started and not for a process of that command, and finds every process of an
// attempt by its id, one that left its session or outlived Reel included. It hands a command only the
// files the command names. It never runs a command without the limits in force, never gives a process
// the keychain, the task port of a process of anybody else (no debugger) or a file it was not given,
// and never stops a process of anybody else.
type Sandbox interface {
	// Check proves on this machine that a write outside is refused and that a detached process is
	// found. A sandbox that cannot show it runs nothing.
	Check(context.Context) error
	// Start runs a command in the tree. ctx bounds the start and not the process.
	Start(context.Context, Limits, Command) (Process, error)
	// Run runs a short command to its end and returns its output. A failed one is an error.
	Run(context.Context, Limits, Command) ([]byte, error)
	// Alive reports whether a process of the attempt runs.
	Alive(ctx context.Context, attempt string) (bool, error)
	// Stop kills every process of the attempt. It returns nil only when none is left.
	Stop(ctx context.Context, attempt string) error
}

// Programs says what a stage of a run, and a check beside it, finds of the programs of this Mac: the
// person's own shell may find others.
type Programs interface {
	// ProgramVersion is the first line a program says of itself when asked for its version. found is
	// false when the sandbox finds no such program; one that is there and does not answer is an error,
	// and so is whatever keeps the question from being asked.
	ProgramVersion(ctx context.Context, program string, tools []HomeTool) (said string, found bool, err error)
}

// Tree is where a run works.
type Tree struct{ Run, Path string }

// Left is something the profiles ask for that a tree was not given. What is said to a person, without
// a path of this machine; Err is the detail for the log.
type Left struct {
	What string
	Err  error
}

// Trees gives each autopilot run a tree of its own and checks the main checkout for a manual one.
//
// It may refuse a repository or a disk it cannot clone from. A tree holds the named commit with its
// history and the carried paths: no other branch, stash or loose object, no personal file, no
// remote, no git file shared with the person's repository. It removes only a directory it made, and
// changes the main checkout only in Restore.
type Trees interface {
	// Create makes the tree of a run from the repository repo, which holds the commit. carry are
	// ignored paths, relative to the root, such as node_modules, to be cloned along. They are always
	// taken from the project's folder, whatever repo is: a copy that holds the commit has none of
	// them. One that is missing there is left out, and one that git does not ignore in the tree is
	// refused, or it would count as the run's change.
	Create(ctx context.Context, run, repo, project, commit string, carry []string) (Tree, error)
	// Fill adds to a tree of Create what the profiles name, from the project's folder. It only fills
	// empty places, takes no .env, but for one in a folder of packages it was told to take, and nothing
	// git would take for the run's change, and leaves the project's folder as it is. What it does not take it says in Left. The
	// error is for a cancelled context, a tree that is not Reel's, and one that may hold what it must
	// not: a person's own settings, or a folder git would see that cannot be taken back.
	Fill(ctx context.Context, tree Tree, project string, d settings.Derived) ([]Left, error)
	// Place moves a tree of Create, filled, to <beside>/<run>/tree, where a container that shares the
	// project's folder sees it; beside is a folder named reel-runs beside the project. No part of the
	// path may be a link. Before the move a random word is written to .git/reel-probe of the tree. On
	// an error Remove of the tree as it was takes away what was made.
	Place(ctx context.Context, tree Tree, beside string) (Tree, error)
	// Put puts a patch into a tree of Create that was neither placed nor worked in, and returns the
	// hash of the tree as it then stands. was is the commit the patch was made from, which the tree's
	// history holds. The patch is refused with ErrMoved where the tree's commit holds a path it touches
	// otherwise than was does, in content or mode, and then the files are named; where it does not
	// apply; where the difference from the tree's commit is not the patch byte for byte; and where it
	// holds a person's own settings of Jig. It never writes to the main checkout.
	Put(ctx context.Context, tree Tree, was string, patch []byte) (hash string, err error)
	// Main checks that the main checkout stands clean at the commit, or returns ErrBusy. Where files
	// are in the way the error is Changed: it gives them all, names some in its text and counts the rest.
	Main(ctx context.Context, run, repo, commit string) (Tree, error)
	List(context.Context) ([]Tree, error)
	// Restore takes a patch back out of the main checkout's files, with git in the sandbox and .git
	// left alone. keep are new files of the patch that stay as they lie. When another file of the
	// patch is not as the patch left it, or the patch has no such new file, nothing is changed:
	// ErrBusy.
	Restore(ctx context.Context, repo string, patch []byte, keep []string) error
	// Changes are the paths of the main checkout that differ from its commit, new ones included.
	Changes(ctx context.Context, repo string) ([]string, error)
	// Remove deletes a tree of Create. Nothing of the run may still work in it.
	Remove(context.Context, Tree) error
}
