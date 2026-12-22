// Command reel-demo is for development: it leads runs of a fake executor through the real engine,
// into a data directory of its own, so that a person can watch the page. It may run beside a
// daemon on the same directory.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"github.com/fapost-reel/reel/adapters/store/sqlite"
)

const usage = `Usage: reel-demo --data DIR [--delay 400ms]
`

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	context.AfterFunc(ctx, stop)
	os.Exit(run(ctx, os.Args[1:], os.Stdout, os.Stderr))
}

func run(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("reel-demo", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	data := flags.String("data", "", "")
	delay := flags.Duration("delay", 400*time.Millisecond, "")
	err := flags.Parse(args)
	switch {
	case errors.Is(err, flag.ErrHelp):
		fmt.Fprint(stdout, usage)
		return 0
	case err != nil:
	case *data == "":
		err = errors.New("--data names the directory to fill; there is no default")
	case flags.NArg() > 0:
		err = fmt.Errorf("unexpected %q", flags.Arg(0))
	}
	if err != nil {
		fmt.Fprintf(stderr, "reel-demo: %v\n%s", err, usage)
		return 2
	}
	if err := fill(ctx, *data, *delay, stdout); err != nil {
		fmt.Fprintf(stderr, "reel-demo: %v\n", err)
		return 1
	}
	return 0
}

// fill refuses the real data directory before it writes anything.
func fill(ctx context.Context, data string, delay time.Duration, stdout io.Writer) error {
	dir, err := filepath.Abs(data)
	if err != nil {
		return err
	}
	real, err := sqlite.DefaultDir()
	if err != nil {
		return fmt.Errorf("cannot tell where the real data directory is: %w", err)
	}
	if err := refuse(dir, real); err != nil {
		return err
	}
	return play(ctx, dir, delay, stdout)
}
