package seatbelt

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"

	"github.com/fapost-reel/reel/domain/workspace"
)

// dockerPaths are where Docker's client is installed. It is never taken from PATH: a program there
// could be anything a project or a node left.
func dockerPaths() []string {
	return []string{"/usr/local/bin/docker", "/opt/homebrew/bin/docker", "/Applications/Docker.app/Contents/Resources/bin/docker"}
}

// StartDocker starts Docker's client outside the limits, with the mark of the attempt, so that Stop
// finds it, after a restart of Reel too. It starts no other program: what it starts has the
// person's rights. c.Path is one of the fixed paths, and no program of a home folder.
func (s *Sandbox) StartDocker(ctx context.Context, attempt string, c workspace.Command) (workspace.Process, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if !plainID.MatchString(attempt) {
		return nil, fmt.Errorf("seatbelt: %q is not an attempt id", attempt)
	}
	allowed := s.docker
	if allowed == nil {
		allowed = dockerPaths()
	}
	if !slices.Contains(allowed, c.Path) {
		return nil, errors.New("seatbelt: only Docker's client is started this way")
	}
	// Homebrew's and Docker Desktop's paths are links: the program they name is judged.
	program, err := filepath.EvalSymlinks(c.Path)
	if err != nil {
		return nil, fmt.Errorf("seatbelt: %w", err)
	}
	if filepath.Base(program) != "docker" || strings.HasPrefix(program, "/Users/") {
		return nil, errors.New("seatbelt: Docker's client is in a home folder or is another program")
	}
	if c.Terminal || len(c.Extra) > 0 {
		return nil, errors.New("seatbelt: Docker's client gets no terminal and no further files")
	}
	cmd := exec.Command("/usr/bin/sandbox-exec", append([]string{"-D", "MARK=" + markPrefix + attempt, "-p", scripted, program}, c.Args...)...)
	cmd.Dir, cmd.Env = "/", append([]string{}, c.Env...) // never nil, which would hand over Reel's own
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	// Only a file that is there: a nil *os.File in the interface is not a nil interface.
	if c.Stdin != nil {
		cmd.Stdin = c.Stdin
	}
	if c.Stdout != nil {
		cmd.Stdout = c.Stdout
	}
	if c.Stderr != nil {
		cmd.Stderr = c.Stderr
	}
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("seatbelt: %w", err)
	}
	p := &process{cmd: cmd, done: make(chan struct{})}
	go func() { p.err = cmd.Wait(); close(p.done) }()
	s.mu.Lock()
	s.commands[attempt] = append(slices.DeleteFunc(s.commands[attempt], (*process).over), p)
	s.mu.Unlock()
	return p, nil
}
