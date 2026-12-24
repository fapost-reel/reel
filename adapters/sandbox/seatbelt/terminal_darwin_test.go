package seatbelt

import (
	"bufio"
	"context"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/creack/pty"

	"github.com/fapost-reel/reel/domain/workspace"
)

// terminal is a pseudo-terminal of the test's own: what the command says, line by line.
func terminal(t *testing.T) (master, slave *os.File, lines <-chan string) {
	t.Helper()
	master, slave, err := pty.Open()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = slave.Close(), master.Close() })
	if err := pty.Setsize(master, &pty.Winsize{Cols: 100, Rows: 30}); err != nil {
		t.Fatal(err)
	}
	said := make(chan string, 64)
	go func() {
		defer close(said)
		for in := bufio.NewScanner(master); in.Scan(); {
			said <- strings.TrimSpace(in.Text())
		}
	}()
	return master, slave, said
}

func heard(t *testing.T, lines <-chan string) string {
	t.Helper()
	select {
	case line, ok := <-lines:
		if !ok {
			t.Fatal("the terminal ended")
		}
		return line
	case <-time.After(10 * time.Second):
		t.Fatal("the command said nothing")
		return ""
	}
}

// session says whether the terminal on standard input is the command's own, then its size, then its
// size again when the terminal tells it of a change, and then what else it may open.
const session = `/usr/bin/perl -MPOSIX -e 'print POSIX::tcgetpgrp(0) > 0 ? "own" : "foreign", "\n"'
/bin/stty size
trap 'changed=1' WINCH
echo ready
for i in 1 2 3 4 5 6 7 8 9 0 1 2 3 4 5 6 7 8 9 0; do [ -n "$changed" ] && break; sleep 0.1; done
[ -n "$changed" ] && /bin/stty size || echo unchanged
( : < /dev/tty ) 2>/dev/null && echo "tty opened" || echo "tty closed"
( : < "$1" ) 2>/dev/null && echo "other opened" || echo "other closed"
`

func TestACommandWithATerminal(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	other, _ := pseudoterminal(t)
	master, slave, lines := terminal(t)
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	p, err := f.box.Start(ctx, f.limits(), workspace.Command{
		Path: "/bin/sh", Args: []string{"-c", session, "sh", other}, Env: env(f.state),
		Stdin: slave, Stdout: slave, Stderr: slave, Terminal: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	_ = slave.Close()
	for _, want := range []string{"own", "30 100", "ready"} {
		if got := heard(t, lines); got != want {
			t.Fatalf("the command said %q, want %q", got, want)
		}
	}
	if err := pty.Setsize(master, &pty.Winsize{Cols: 120, Rows: 40}); err != nil {
		t.Fatal(err)
	}
	// Its own terminal is the one it was handed: /dev/tty and every other stay closed.
	for _, want := range []string{"40 120", "tty closed", "other closed"} {
		if got := heard(t, lines); got != want {
			t.Errorf("the command said %q, want %q", got, want)
		}
	}
	_ = p.Wait()
}

// The control of the refusals above: with no sandbox the same command opens both.
func TestATerminalWithoutTheSandbox(t *testing.T) {
	t.Parallel()
	other, _ := pseudoterminal(t)
	_, slave, lines := terminal(t)
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, "/bin/sh", "-c", `( : < /dev/tty ) && echo "tty opened"; ( : < "$1" ) && echo "other opened"`, "sh", other)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = slave, slave, slave
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true, Setctty: true}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	_ = slave.Close()
	for _, want := range []string{"tty opened", "other opened"} {
		if got := heard(t, lines); got != want {
			t.Errorf("control: %q, want %q", got, want)
		}
	}
	_ = cmd.Wait()
}

func TestATerminalNeedsAnInput(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	p, err := f.box.Start(context.Background(), f.limits(), workspace.Command{Path: "/usr/bin/true", Env: env(f.state), Terminal: true})
	if err == nil {
		_ = p.Wait()
		t.Error("a controlling terminal was asked for with no input")
	}
}
