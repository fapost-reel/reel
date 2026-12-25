package workspace

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path"
	"slices"
	"strings"
	"time"
)

var (
	// ErrDockerSilent reports a Docker that is there and does not answer, or answers what cannot be
	// read: what it holds is not known.
	ErrDockerSilent = errors.New("Docker does not answer")
	// ErrOtherCode reports a container that does not see the tree that is to be checked.
	ErrOtherCode = errors.New("the container sees other code")
)

const (
	// Shared is where Devilbox mounts its data folder, the one that holds the projects.
	Shared = "/shared/httpd"
	// Runs is the folder beside a project that holds the trees of its runs.
	Runs = "reel-runs"
	// Probe is the file of a placed tree that holds a word of its own, by which a container shows
	// that it sees that very tree.
	Probe = ".git/reel-probe"
)

// Placed says whether dir is a tree that Reel put beside a project: <project>.worktrees/reel-runs/<run>/tree.
func Placed(dir string) bool {
	run := path.Dir(dir)
	return path.Base(dir) == "tree" && path.Base(path.Dir(run)) == Runs && strings.HasSuffix(path.Dir(path.Dir(run)), ".worktrees")
}

// Mount is a folder of the Mac as a container has it.
type Mount struct {
	Source, Target string
	Write          bool
}

// Container is a container that a project's checks can run in, as it was found.
type Container struct {
	ID, Name, User string
	// Dir is the folder that was asked about, as the container names it.
	Dir string
	// StackDir is the folder of the compose files that made the container, "" when they are not told.
	StackDir string
	Mounts   []Mount
	Running  bool
	// Started is when it last started.
	Started time.Time
	// Socket says that the container holds Docker's socket: whatever runs there has Docker.
	Socket bool
	// Sets are the names of the variables that lead a Laravel to its database and that the container itself
	// gives to whatever runs in it. Their values are not read.
	Sets []string
}

// Digest is what a person allows: the container's name, its user and its mounts. A restart changes
// none of them, and neither does a new container with the same ones.
func (c Container) Digest() string {
	mounts := make([]string, 0, len(c.Mounts))
	for _, m := range c.Mounts {
		mounts = append(mounts, fmt.Sprintf("%q %q %t", m.Source, m.Target, m.Write))
	}
	slices.Sort(mounts)
	sum := sha256.Sum256([]byte(fmt.Sprintf("%q %q\n%s", c.Name, c.User, strings.Join(mounts, "\n"))))
	return hex.EncodeToString(sum[:])
}

// Shares is the folder of the Mac that holds the projects, "" for none.
func (c Container) Shares() string {
	for _, m := range c.Mounts {
		if m.Target == Shared {
			return m.Source
		}
	}
	return ""
}

// ContainerCommand is one command of a check that runs in a container.
type ContainerCommand struct {
	// Attempt marks every process of the command, as it does in a sandbox.
	Attempt string
	// In is the container as Find gave it for Folder.
	In Container
	// Folder is the tree on the Mac. Placed says that Reel put it beside the project, so that only
	// this run works in it.
	Folder string
	Placed bool
	// Args is the program and its arguments. Env is added to the container's environment.
	Args, Env []string
	// Dirs are the names of variables that each get an empty folder of the command's own, beside HOME.
	Dirs []string
	// Stdin may be nil. Stdout and Stderr are the command's.
	Stdin, Stdout, Stderr *os.File
}

// Containers runs a project's checks in the container the project lives in.
//
// It MAY refuse, and read from Docker the containers, their folders, labels, state, MY_USER and
// the names of the variables that lead a Laravel to its database.
//
// It MUST run only commands that it built, by a container's full id; write down an attempt before
// its first command; find its processes by the attempt's mark, and by the folder only for a tree
// that Reel placed; report a stop only when a search answered that none is left, or the container is
// gone, stopped or started later; and tell a check that failed from a Docker that did not answer.
//
// It MUST NOT start, stop or change a container; run compose or a program that reads files of the
// project; hand a container a secret of Reel's; serve an agent, git or a script; work with a
// container that holds Docker's socket; or end a process of anybody else.
type Containers interface {
	// Find gives the container that shares folder, a real path of the Mac. There is none where no
	// Docker is installed. A Docker that does not answer is ErrDockerSilent.
	Find(ctx context.Context, folder string) (Container, bool, error)
	// Start runs a command in the folder of c.In. The exit code of the process is -1 unless the
	// command's own was written down in the container and the container did not start again.
	Start(ctx context.Context, c ContainerCommand) (Process, error)
	// Sees proves that the container has the very tree at folder; ErrOtherCode when it has another.
	Sees(ctx context.Context, c Container, folder string, placed bool) error
	// Alive reports whether a process of the attempt runs. Where nothing was started for it in a
	// container, the answer costs no question to Docker.
	Alive(ctx context.Context, attempt string) (bool, error)
	// Stop ends every process of the attempt. It returns nil only when none is left, and an error
	// that wraps ErrAlive when one is or nobody can tell.
	Stop(ctx context.Context, attempt string) error
}
