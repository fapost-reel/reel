package main

// The line "next" stands beside stable on one Mac, for trying Reel itself: a data folder and a port
// of its own, no messages, no project of stable's and no check of stable's that reaches it.

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/fapost-reel/reel/adapters/builds/local"
	"github.com/fapost-reel/reel/adapters/delivery/daemon"
	"github.com/fapost-reel/reel/adapters/store/sqlite"
	"github.com/fapost-reel/reel/domain/builds"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/secrets"
	"github.com/fapost-reel/reel/internal/buildinfo"
)

// nextPort is next's, where --port names none. 4748 is the demo's.
const nextPort = 4749

// replace puts another program in the place of this one, and ownBuild says which this one is; a
// test sets both.
var (
	replace  = syscall.Exec
	ownBuild = buildinfo.Current
)

// usualDirs are the data folders of a line and of the other one.
func usualDirs(line daemon.Line) (own, other string, err error) {
	stable, err := sqlite.DefaultDir()
	if err != nil {
		return "", "", err
	}
	if line == daemon.Next {
		return stable + " Next", stable, nil
	}
	return stable, stable + " Next", nil
}

// keepApart refuses a folder of the other line, by its name or by what it holds, and marks a folder
// as next's before next writes anything into it.
func keepApart(o options) error {
	stable, next, err := usualDirs(daemon.Stable)
	if err != nil {
		return err
	}
	usual := next
	if o.line == daemon.Next {
		usual = stable
	}
	for _, other := range []string{o.beside, usual} {
		if sameFolder(o.data, other) {
			return fmt.Errorf("%s and %s are the same folder: stable and next keep their records apart", o.data, other)
		}
	}
	marked, err := there(filepath.Join(o.data, daemon.NextMark))
	switch {
	case err != nil:
		return err
	case o.line == daemon.Stable && marked:
		return fmt.Errorf("%s holds the records of next: start it with `reel serve --next`", o.data)
	case o.line == daemon.Stable || marked:
		return nil
	}
	for _, name := range []string{sqlite.File, filepath.Base((local.Folder{Data: o.data}).State())} {
		if has, err := there(filepath.Join(o.data, name)); err != nil || has {
			return errors.Join(err, fmt.Errorf("%s holds records of stable, so next does not open it", o.data))
		}
	}
	if err := os.MkdirAll(o.data, 0o700); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(o.data, daemon.NextMark), nil, 0o600)
}

func there(path string) (bool, error) {
	_, err := os.Lstat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	return err == nil, err
}

// sameFolder reports whether two paths name one folder, through links too, whether it is there or not.
func sameFolder(a, b string) bool {
	first, errA := os.Stat(a)
	second, errB := os.Stat(b)
	if errA == nil && errB == nil {
		return os.SameFile(first, second)
	}
	// The disk of a Mac does not tell the case of a name apart.
	return strings.EqualFold(resolved(a), resolved(b))
}

// resolved follows the links of as much of a path as is there.
func resolved(path string) string {
	path = filepath.Clean(path)
	if real, err := filepath.EvalSymlinks(path); err == nil {
		return real
	}
	if dir := filepath.Dir(path); dir != path {
		return filepath.Join(resolved(dir), filepath.Base(path))
	}
	return path
}

// newestVar holds the build that was started in this program's place, so that it starts no further one.
const newestVar = "REEL_NEXT_BUILD"

// runNewest puts the newest build of stable's folder in the place of this program, with the same
// arguments. It returns without doing so where there is no build newer than this program.
func runNewest(o options, args []string, stdout io.Writer) error {
	if os.Getenv(newestVar) != "" {
		return os.Unsetenv(newestVar)
	}
	// The program kept as the last that worked is started where the newest build failed.
	if o.program != "" && sameFolder(o.program, lastGood(o.data)) {
		return nil
	}
	folder := local.Folder{Data: o.beside}
	list, err := folder.List()
	if err != nil || len(list) == 0 {
		return err
	}
	newest := slices.MaxFunc(list, func(a, b builds.Build) int { return a.At.Compare(b.At) })
	if own, ok := ownBuild(); ok && !newest.At.After(own.At) {
		return nil
	}
	program, err := folder.Program(newest.Commit)
	if err != nil {
		return err
	}
	fmt.Fprintf(stdout, "Next runs the newest build, %s\n", short(newest.Commit))
	err = replace(program, append([]string{program, "serve"}, args...), append(os.Environ(), newestVar+"="+newest.Commit))
	if err != nil {
		return fmt.Errorf("the newest build %s cannot be started: %w", short(newest.Commit), err)
	}
	return nil
}

// peerWithin is how long the other line is given to answer.
var peerWithin = 2 * time.Second

// askBeside asks the daemon of the other line what it is. ok is false where none answers: none runs,
// or one that does not know the question.
func askBeside(ctx context.Context, o options) (about daemon.About, ok bool) {
	other := daemon.Next
	if o.line == daemon.Next {
		other = daemon.Stable
	}
	ctx, cancel := context.WithTimeout(ctx, peerWithin)
	defer cancel()
	about, err := daemon.Connect(o.beside).About(ctx)
	return about, err == nil && about.Line == other
}

// portsBeside are next's ports for the checks of stable. known is false where a next runs and does not
// say them: then the checks stay closed, as with a port of stable's own that is not known.
func portsBeside(o options) (ports []int, known bool) {
	ctx, cancel := context.WithTimeout(context.Background(), peerWithin)
	defer cancel()
	next, err := daemon.Connect(o.beside).About(ctx)
	if errors.Is(err, daemon.ErrNotRunning) {
		return nil, true
	}
	return next.Ports, err == nil && len(next.Ports) > 0
}

// keptByTheOther says why the other line keeps the project in a folder from this one. Next takes
// nothing it cannot ask stable about; stable goes on without next, since work matters more than a trial.
func keptByTheOther(o options) func(context.Context, string) error {
	return func(ctx context.Context, path string) error {
		about, ok := askBeside(ctx, o)
		switch {
		case !ok && o.line == daemon.Next:
			return nodes.Elsewhere("Stable does not answer, so next cannot tell whether " + path +
				" is one of its projects. Start stable with `reel serve` and try again; a stable of an earlier build cannot answer.")
		case !ok || !holds(about.Projects, path):
			return nil
		case o.line == daemon.Next:
			return nodes.Elsewhere(path + " is a project of stable, so next does not take it.")
		}
		return nodes.Elsewhere(path + " is a project of Reel Next. Stop next, then add it here.")
	}
}

// holds reports whether one of the folders is that of path, under any of its names. It is what adding
// a project asks of the projects there are.
func holds(folders []string, path string) bool {
	info, err := os.Stat(path)
	return slices.ContainsFunc(folders, func(folder string) bool {
		other, failed := os.Stat(folder)
		return folder == path || err == nil && failed == nil && os.SameFile(info, other)
	})
}

// mute takes from next's machine every way to send a message, to set a board up or move a card over HTTP, and to write or read the
// tokens of the bot, of Slack and of trackers, which the two lines would share.
func mute(m *machine) {
	m.telegram, m.desktop, m.keeper, m.channel, m.tracker, m.boardSetup = nil, nil, nil, nil, nil, nil
	if m.secrets != nil {
		m.secrets = nodesOnly{m.secrets}
	}
}

// nodesOnly gives the token of the nodes and no other secret.
type nodesOnly struct{ secrets.Store }

var errShared = errors.New("next uses the token of the nodes alone, not those of the Telegram bot, of Slack or of a tracker")

func (s nodesOnly) SavedAt(ctx context.Context, name secrets.Name) (time.Time, error) {
	if name != secrets.ClaudeCode {
		return time.Time{}, errShared
	}
	return s.Store.SavedAt(ctx, name)
}

func (s nodesOnly) Read(ctx context.Context, name secrets.Name) ([]byte, error) {
	if name != secrets.ClaudeCode {
		return nil, errShared
	}
	return s.Store.Read(ctx, name)
}

const (
	noMessagesNext = "Next sends no messages, not to macOS, to Telegram or to a team. The tokens of the bot and of Slack stay stable’s, which the two would share: they are saved and removed there."
	closedNext     = "Next keeps this closed whatever is chosen, so that its checks cannot reach your stable Reel. It runs none in a container either."
)
