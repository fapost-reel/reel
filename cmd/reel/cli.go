package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/fapost-reel/reel/adapters/delivery/daemon"
	"github.com/fapost-reel/reel/adapters/store/sqlite"
	"github.com/fapost-reel/reel/internal/buildinfo"
)

const usage = `Usage:
  reel serve [--port 4747] [--data DIR] [--assets DIR]   run the daemon until interrupted
  reel open [--data DIR]                                 open the interface in the browser
  reel project add PATH [--data DIR]                     add a git repository as a project
  reel version
  reel help
`

const defaultPort = 4747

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
	var data, assets string
	var port int
	switch name {
	case "help", "-h", "--help":
		return flag.ErrHelp
	case "version":
		fmt.Fprintln(stdout, buildinfo.Version())
		return nil
	case "serve":
		flags.IntVar(&port, "port", defaultPort, "")
		flags.StringVar(&assets, "assets", "", "")
	case "open", "project":
	default:
		return wrongUsage{fmt.Sprintf("unknown command %q", name)}
	}
	flags.StringVar(&data, "data", "", "")
	words, err := parse(flags, args)
	if errors.Is(err, flag.ErrHelp) {
		return err
	}
	if err != nil {
		return wrongUsage{err.Error()}
	}
	switch {
	case name == "project" && (len(words) != 2 || words[0] != "add"):
		return wrongUsage{"expected: project add PATH"}
	case name != "project" && len(words) != 0:
		return wrongUsage{fmt.Sprintf("%s takes no %q", name, words[0])}
	case port < 0 || port > 65535:
		return wrongUsage{fmt.Sprintf("%d is not a port", port)}
	}
	if data, err = dataDir(data); err != nil {
		return err
	}
	switch name {
	case "serve":
		return serve(ctx, data, port, assets, stdout, stderr)
	case "open":
		return open(ctx, data, stdout)
	}
	return addProject(ctx, data, words[1], stdout)
}

// parse reads the flags wherever they stand: the flag package stops at the first other word, and a
// --data after a path would be lost without a sound.
func parse(flags *flag.FlagSet, args []string) (words []string, err error) {
	for {
		if err := flags.Parse(args); err != nil {
			return nil, err
		}
		if args = flags.Args(); len(args) == 0 {
			return words, nil
		}
		words, args = append(words, args[0]), args[1:]
	}
}

func dataDir(given string) (string, error) {
	if given == "" {
		return sqlite.DefaultDir()
	}
	return filepath.Abs(given)
}

func open(ctx context.Context, data string, stdout io.Writer) error {
	link, err := daemon.Connect(data).Open(ctx)
	if err != nil {
		return err
	}
	if err := browser(link); err != nil {
		// To the person's own terminal and nowhere else: the link lets whoever has it in once.
		fmt.Fprintf(stdout, "Open this link yourself. It works once, for 30 seconds:\n%s\n", link)
		return fmt.Errorf("cannot start a browser: %w", err)
	}
	return nil
}

func addProject(ctx context.Context, data, path string, stdout io.Writer) error {
	// The daemon has a working directory of its own, so it is told the whole path.
	path, err := filepath.Abs(path)
	if err != nil {
		return err
	}
	var out project
	if err := daemon.Connect(data).Post(ctx, projectsPath, project{Path: path}, &out); err != nil {
		return err
	}
	fmt.Fprintf(stdout, "Added %s\n", out.Path)
	return nil
}
