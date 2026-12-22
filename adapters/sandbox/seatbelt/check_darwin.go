package seatbelt

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/fapost-reel/reel/domain/workspace"
)

// escape leaves a process in a session of its own, which writes its pid and waits to be found.
const escape = `use POSIX; exit if fork; setsid; exit if fork; open F, ">", $ARGV[0]; print F "$$\n"; close F; sleep 60`

// Check proves on this machine that a write outside is refused and that a detached process is
// found and stopped.
func (s *Sandbox) Check(ctx context.Context) error {
	made, err := os.MkdirTemp("", "reel-check-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(made)
	dir, err := filepath.EvalSymlinks(made)
	if err != nil {
		return err
	}
	l := workspace.Limits{Attempt: "check-" + rand.Text(), Tree: filepath.Join(dir, "tree"), State: filepath.Join(dir, "state")}
	if err := errors.Join(os.Mkdir(l.Tree, 0o700), os.Mkdir(l.State, 0o700)); err != nil {
		return err
	}

	outside := filepath.Join(dir, "outside")
	// The write inside shows that the command ran at all.
	_, err = s.Run(ctx, l, workspace.Command{Path: "/bin/sh", Args: []string{"-c", `echo > inside && ! echo > "$1"`, "sh", outside}})
	if _, statErr := os.Lstat(outside); err != nil || !errors.Is(statErr, os.ErrNotExist) {
		return errors.Join(errors.New("seatbelt: a write outside the tree is not refused"), err)
	}

	file := filepath.Join(l.State, "pid")
	p, err := s.Start(ctx, l, workspace.Command{Path: "/usr/bin/perl", Args: []string{"-e", escape, file}})
	if err != nil {
		return err
	}
	if err := p.Wait(); err != nil {
		return err
	}
	pid, err := readPid(ctx, file)
	if err != nil {
		return errors.Join(err, s.Stop(ctx, l.Attempt))
	}
	// Whatever fails below, the process started here does not stay.
	defer func() {
		if !ended(pid) {
			syscall.Kill(pid, syscall.SIGKILL)
		}
	}()
	if own, err := s.marked(os.Getpid(), l.Attempt); own || err != nil {
		return errors.Join(errors.New("seatbelt: Reel's own process passes for a node's"), err)
	}
	if found, err := s.marked(pid, l.Attempt); !found || err != nil {
		return errors.Join(errors.New("seatbelt: a detached process of a node is not found"), err)
	}
	if err := s.Stop(ctx, l.Attempt); err != nil {
		return err
	}
	if !ended(pid) {
		return fmt.Errorf("seatbelt: process %d outlived Stop", pid)
	}
	return nil
}

func readPid(ctx context.Context, file string) (int, error) {
	for end := time.Now().Add(5 * time.Second); time.Now().Before(end) && ctx.Err() == nil; time.Sleep(5 * time.Millisecond) {
		if content, err := os.ReadFile(file); err == nil && strings.HasSuffix(string(content), "\n") {
			return strconv.Atoi(strings.TrimSpace(string(content)))
		}
	}
	return 0, errors.Join(errors.New("seatbelt: the detached process did not start"), ctx.Err())
}
