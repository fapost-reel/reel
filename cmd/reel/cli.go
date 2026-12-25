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
  reel serve [--port 4747] [--data DIR] [--assets DIR] [--no-open]
      run the daemon until interrupted and open its page in the browser; when a daemon runs
      already, only open its page. --no-open leaves the browser alone.
  reel version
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
		fmt.Fprintln(stdout, buildinfo.Version())
		return nil
	case "serve":
	default:
		return wrongUsage{fmt.Sprintf("unknown command %q", name)}
	}
	o := options{}
	flags.IntVar(&o.port, "port", defaultPort, "")
	flags.StringVar(&o.assets, "assets", "", "")
	flags.StringVar(&o.data, "data", "", "")
	flags.BoolVar(&o.noOpen, "no-open", false, "")
	err := flags.Parse(args)
	switch {
	case errors.Is(err, flag.ErrHelp):
		return err
	case err != nil:
		return wrongUsage{err.Error()}
	case flags.NArg() != 0:
		return wrongUsage{fmt.Sprintf("serve takes no %q", flags.Arg(0))}
	case o.port < 0 || o.port > 65535:
		return wrongUsage{fmt.Sprintf("%d is not a port", o.port)}
	}
	if o.data, err = dataDir(o.data); err != nil {
		return err
	}
	// Where the program cannot be told, Reel serves all the same and keeps no copy of it.
	if o.program, err = running(); err != nil {
		o.program = ""
		fmt.Fprintf(stderr, "reel: no copy of this program is kept: %v\n", err)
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

// options are those of "reel serve".
type options struct {
	data, assets string
	port         int
	noOpen       bool
	// program is the file of the running program, "" when none is to be kept.
	program string
	// parent is the process that started this build, nil when none did.
	parent *local.Parent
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

func dataDir(given string) (string, error) {
	if given == "" {
		return sqlite.DefaultDir()
	}
	return filepath.Abs(given)
}

// startsWithin is how long a serve waits for a daemon that holds the directory and does not answer yet.
var startsWithin = 10 * time.Second
