package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/fapost-reel/reel/adapters/builds/local"
	"github.com/fapost-reel/reel/adapters/delivery/daemon"
	"github.com/fapost-reel/reel/adapters/delivery/laravel/handlers/projects"
	"github.com/fapost-reel/reel/adapters/desktop/macos"
	"github.com/fapost-reel/reel/adapters/store/sqlite"
	"github.com/fapost-reel/reel/internal/buildinfo"
)

const usage = `Usage:
  reel serve [--port 4747] [--data DIR] [--assets DIR] [--no-open] [--next]
      run the daemon until interrupted and open its page in the browser; when a daemon runs
      already, only open its page. --no-open leaves the browser alone.
      --next runs the line "next" beside your stable Reel, for trying Reel itself: records of
      its own, the port 4749 unless --port says another, no messages.
  reel back [--data DIR] [--port 4747] [--assets DIR] [--no-open]
      go back to the build before, where the one that runs is broken and there is no page: asks
      a Reel that runs, and else runs Reel on that build.
  reel login [on [--data DIR] [--port 4747] | off | stop]
      start Reel when you log in to this Mac and after a crash; alone it says how that stands.
      stop ends the Reel that was started this way.
  reel mcp [--data DIR]
      the tools of the daemon for an agent, over standard input and output: started by an agent's
      client, not by hand.
  reel attach [FOLDER] [--data DIR]
      put Reel in Jig's place in the project of the folder, this one unless named: shows what
      goes, asks about each file you edited, and makes one commit on a new branch.
  reel detach [FOLDER] [--data DIR]
      the way back: Jig as it was before, in one commit on a new branch.
  reel version
      the release number, where "make stable" found this build to be one; else that of the last
      release with a "+" and the commit.
  reel help
`

const defaultPort = 4747

// folders opens the window that chooses a project's folder.
var folders projects.Folders = macos.Folders{}

// browser opens an address in the person's browser.
var browser = func(link string) error { return browserCommand(link).Run() }

// browserCommand hands the link over on standard input: it lets whoever has it in, and everybody
// on the machine can read the arguments of a program.
func browserCommand(link string) *exec.Cmd {
	c := exec.Command("osascript", "-")
	c.Stdin = strings.NewReader("open location " + strconv.Quote(link))
	return c
}

// wrongUsage is a command that cannot be read; it ends with 2, a command that failed with 1.
type wrongUsage struct{ why string }

func (e wrongUsage) Error() string { return e.why }

func run(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	err := dispatch(ctx, args, stdout, stderr)
	var wrong wrongUsage
	switch {
	case err == nil:
		return 0
	case errors.Is(err, flag.ErrHelp):
		fmt.Fprint(stdout, usage)
		return 0
	case errors.Is(err, errLogged):
		return 1
	case errors.As(err, &wrong):
		fmt.Fprintf(stderr, "reel: %s\n%s", wrong.why, usage)
		return 2
	}
	fmt.Fprintf(stderr, "reel: %v\n", err)
	return 1
}

func dispatch(ctx context.Context, args []string, stdout, stderr io.Writer) error {
	if len(args) == 0 {
		return wrongUsage{"no command"}
	}
	name, args := args[0], args[1:]
	flags := flag.NewFlagSet(name, flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	switch name {
	case "help", "-h", "--help":
		return flag.ErrHelp
	case "version":
		fmt.Fprintln(stdout, version())
		return nil
	case "mcp":
		data, socket := "", ""
		flags.StringVar(&data, "data", "", "")
		flags.StringVar(&socket, "socket", "", "")
		if err := flags.Parse(args); errors.Is(err, flag.ErrHelp) {
			return err
		} else if err != nil {
			return wrongUsage{err.Error()}
		} else if flags.NArg() != 0 {
			return wrongUsage{fmt.Sprintf("mcp takes no %q", flags.Arg(0))}
		}
		// The socket of a conversation on the page: its agent's sandbox closes the data directory,
		// which is neither computed nor read then.
		if socket != "" {
			return serveTools(ctx, daemon.ConnectToolSocket(socket), stdout)
		}
		data, err := dataDir(data)
		if err != nil {
			return err
		}
		return serveTools(ctx, daemon.ConnectTools(data), stdout)
	case "attach", "detach":
		data := ""
		flags.StringVar(&data, "data", "", "")
		// The folder may stand before the options too.
		var folders []string
		for len(args) > 0 {
			if err := flags.Parse(args); errors.Is(err, flag.ErrHelp) {
				return err
			} else if err != nil {
				return wrongUsage{err.Error()}
			}
			if args = flags.Args(); len(args) > 0 {
				folders, args = append(folders, args[0]), args[1:]
			}
		}
		m, err := parseMoving(name, data, folders, stdout)
		if err != nil {
			return err
		}
		return plainError(m.run(ctx))
	case "login":
		return loginCommand(ctx, args, stdout)
	case "serve", "back":
	default:
		return wrongUsage{fmt.Sprintf("unknown command %q", name)}
	}
	o, err := parseServe(flags, args)
	if err != nil {
		return err
	}
	if o.back = name == "back"; o.back {
		if o.line == daemon.Next || o.atLogin != "" {
			return wrongUsage{"back takes neither --next nor --at-login"}
		}
		if _, err := os.Stat((local.Folder{Data: o.data}).State()); err != nil {
			return fmt.Errorf("there is no build to go back to: %w", err)
		}
		return serveParent(ctx, o, stdout, stderr)
	}
	if o.atLogin != "" {
		return serveAtLogin(ctx, o, stderr)
	}
	// Where the program cannot be told, Reel serves all the same and keeps no copy of it.
	if o.program, err = running(); err != nil {
		o.program = ""
		fmt.Fprintf(stderr, "reel: no copy of this program is kept: %v\n", err)
	}
	if err := keepApart(o); err != nil {
		return err
	}
	// Under a follower exactly the given build runs, not the newest one, and a folder that another
	// holds is a failure, not a Reel to open.
	if follower, ok, err := local.FromFollower(); err != nil {
		return err
	} else if ok {
		if o.line != daemon.Next {
			return errors.New("only `reel serve --next` runs under `make follow`")
		}
		o.follower = follower
		return serve(ctx, o, stdout, stderr)
	}
	// Next has no parent and no builds of its own.
	if o.line == daemon.Next {
		if err := runNewest(o, args, stdout); err != nil {
			return err
		}
		return serveOnce(ctx, o, stdout, stderr)
	}
	// Started by a parent, this is one of its builds. On a directory with builds this is the parent.
	if parent, ok := local.FromParent(); ok {
		o.parent = parent
		return serve(ctx, o, stdout, stderr)
	}
	if _, err := os.Stat((local.Folder{Data: o.data}).State()); err == nil {
		return serveParent(ctx, o, stdout, stderr)
	} else if !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return serveOnce(ctx, o, stdout, stderr)
}

// parseServe reads the options of "reel serve" and fills in what the line leaves to it. It touches
// no folder.
func parseServe(flags *flag.FlagSet, args []string) (o options, err error) {
	var isNext bool
	flags.IntVar(&o.port, "port", defaultPort, "")
	flags.StringVar(&o.assets, "assets", "", "")
	flags.StringVar(&o.data, "data", "", "")
	flags.BoolVar(&o.noOpen, "no-open", false, "")
	flags.BoolVar(&isNext, "next", false, "")
	flags.StringVar(&o.atLogin, "at-login", "", "")
	// The data folder of the other line, where it is not the usual one. It is not in the usage: it is
	// there so that two Reels of temporary folders can be tried beside each other.
	flags.StringVar(&o.beside, "beside", "", "")
	err = flags.Parse(args)
	switch {
	case errors.Is(err, flag.ErrHelp):
		return o, err
	case err != nil:
		return o, wrongUsage{err.Error()}
	case flags.NArg() != 0:
		return o, wrongUsage{fmt.Sprintf("serve takes no %q", flags.Arg(0))}
	}
	o.line = daemon.Stable
	if isNext {
		o.line = daemon.Next
	}
	flags.Visit(func(f *flag.Flag) {
		o.besideGiven = o.besideGiven || f.Name == "beside"
		if f.Name == "port" {
			isNext = false
		}
	})
	if o.atLogin != "" {
		if o.line == daemon.Next {
			return o, wrongUsage{"serve takes no --at-login with --next: next is not started at login"}
		}
		// A one-time link must not reach a log.
		o.noOpen = true
	}
	// Still true where --port was not given.
	if isNext {
		o.port = nextPort
	}
	if o.port < 0 || o.port > 65535 {
		return o, wrongUsage{fmt.Sprintf("%d is not a port", o.port)}
	}
	own, other, err := usualDirs(o.line)
	if err != nil {
		return o, err
	}
	if o.data == "" {
		o.data = own
	}
	if o.beside == "" {
		o.beside = other
	}
	if o.data, err = filepath.Abs(o.data); err != nil {
		return o, err
	}
	o.beside, err = filepath.Abs(o.beside)
	return o, err
}

// dataDir is the data folder "reel mcp" asks: the one named, else stable's.
func dataDir(given string) (string, error) {
	if given == "" {
		return sqlite.DefaultDir()
	}
	return filepath.Abs(given)
}

// options are those of "reel serve".
type options struct {
	data, assets string
	port         int
	noOpen       bool
	// back says that this is "reel back".
	back bool
	// atLogin is not empty where launchd started this serve: it tells which turning on it goes by.
	atLogin string
	// line is which of the two Reels of this Mac this one is.
	line daemon.Line
	// beside is the data folder of the other line, and besideGiven says that it was named.
	beside      string
	besideGiven bool
	// program is the file of the running program, "" when none is to be kept.
	program string
	// parent is the process that started this build, nil when none did.
	parent *local.Parent
	// follower is the "make follow" that runs this next, nil when none does.
	follower *local.Follower
}

// version is what "reel version" says: the release's number where the folder of this program says
// that it is one, else what Version says.
func version() string {
	program, err := running()
	if err != nil {
		return buildinfo.Version()
	}
	number, ok := local.ReleaseBeside(program)
	if !ok {
		return buildinfo.Version()
	}
	if built, ok := ownBuild(); ok {
		return number + " (" + built.Commit + ")"
	}
	return number
}

// running is the file of the running program.
var running = os.Executable

// serveOnce runs the daemon, unless one runs on the data directory already: then it only opens that
// one's page. A daemon that holds the directory and does not answer yet is starting, or one that is
// stopping, and is waited for a little.
func serveOnce(ctx context.Context, o options, stdout, stderr io.Writer) error {
	err := openRunning(ctx, o, stdout)
	if !errors.Is(err, daemon.ErrNotRunning) {
		return err
	}
	if err = serve(ctx, o, stdout, stderr); !errors.Is(err, daemon.ErrRunning) {
		return err
	}
	for deadline := time.Now().Add(startsWithin); ; {
		if err = openRunning(ctx, o, stdout); !errors.Is(err, daemon.ErrNotRunning) {
			return err
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("a Reel holds %s and does not answer: it is still starting or stopping; run `reel serve` again", o.data)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(50 * time.Millisecond):
		}
	}
}

// openRunning opens the page of the daemon that runs on the data directory, or returns
// daemon.ErrNotRunning.
func openRunning(ctx context.Context, o options, stdout io.Writer) error {
	link, err := daemon.Connect(o.data).Open(ctx)
	if err != nil {
		return err
	}
	fmt.Fprintf(stdout, "Reel already runs on %s\n", o.data)
	if o.noOpen {
		return nil
	}
	return openPage(link, stdout)
}

// openPage hands a one-time link to the browser.
func openPage(link string, stdout io.Writer) error {
	if err := browser(link); err != nil {
		// To the person's own terminal and nowhere else: the link lets whoever has it in once.
		fmt.Fprintf(stdout, "Open this link yourself. It works once, for 30 seconds:\n%s\n", link)
		return fmt.Errorf("cannot start a browser: %w", err)
	}
	return nil
}

// startsWithin is how long a serve waits for a daemon that holds the directory and does not answer yet.
var startsWithin = 10 * time.Second
