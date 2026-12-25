// Package docker runs a project's checks in the container the project lives in, through Docker's
// own client. It builds every command itself and reads no file of the project: compose, ddev, lando,
// devcontainer and sail would.
package docker

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/fapost-reel/reel/domain/workspace"
)

const (
	// callLimit bounds every call of Docker but the command of a check itself.
	callLimit = 10 * time.Second
	// answerLimit bounds what is read of an answer: the largest is a project's git index.
	answerLimit = 256 << 20
)

// Launcher starts Docker's client with the mark of an attempt, so that it is found and stopped.
type Launcher func(ctx context.Context, attempt string, c workspace.Command) (workspace.Process, error)

// Docker implements workspace.Containers.
type Docker struct {
	// Program is Docker's client, "" where none is installed. Only New and tests set it.
	Program string
	// data is where the attempts under way are written down.
	data   string
	launch Launcher

	mu      sync.Mutex
	started map[string][]*process
}

var _ workspace.Containers = (*Docker)(nil)

// New finds Docker's client at the fixed places it is installed, never on PATH.
func New(data string, launch Launcher) *Docker {
	d := At("", data, launch)
	for _, path := range []string{"/usr/local/bin/docker", "/opt/homebrew/bin/docker", "/Applications/Docker.app/Contents/Resources/bin/docker"} {
		if _, err := os.Stat(path); err == nil {
			d.Program = path
			break
		}
	}
	return d
}

// At is a Docker with a client of the caller's choosing, for tests.
func At(program, data string, launch Launcher) *Docker {
	return &Docker{Program: program, data: data, launch: launch, started: map[string][]*process{}}
}

// environment is all that Docker's client gets: its context lies in the person's home folder, and no
// DOCKER_HOST of a shell sends it elsewhere.
func environment() []string {
	home, _ := os.UserHomeDir()
	return []string{"HOME=" + home, "PATH=/usr/bin:/bin"}
}

// command puts together a command line of Docker's client: one of four verbs and no other, on the
// Docker at host but for the question which one that is.
func command(host string, verb string, args ...string) []string {
	switch verb {
	case "context":
		return []string{"context", "inspect", "--format", "{{.Endpoints.docker.Host}}"}
	case "ps", "inspect", "exec":
		return append([]string{"-H", host, verb}, args...)
	}
	panic("docker: no command " + verb)
}

// call runs a short command of Docker and returns what it printed. Its error holds nothing of what
// Docker said: that may hold a container's environment or a path of this Mac.
func (d *Docker) call(ctx context.Context, args []string) ([]byte, error) {
	if d.Program == "" {
		return nil, fmt.Errorf("docker: no client is installed: %w", workspace.ErrDockerSilent)
	}
	ctx, done := context.WithTimeout(ctx, callLimit)
	defer done()
	cmd := exec.CommandContext(ctx, d.Program, args...)
	cmd.Dir, cmd.Env, cmd.WaitDelay = "/", environment(), time.Second
	out := &bounded{}
	cmd.Stdout = out
	if err := cmd.Run(); err != nil {
		return nil, errors.Join(ctx.Err(), fmt.Errorf("docker: %w: %w", workspace.ErrDockerSilent, err))
	}
	if out.over {
		return nil, fmt.Errorf("docker: the answer is over the limit: %w", workspace.ErrDockerSilent)
	}
	return out.Bytes(), nil
}

// bounded keeps an answer up to its limit.
type bounded struct {
	bytes.Buffer
	over bool
}

func (b *bounded) Write(p []byte) (int, error) {
	if b.Len()+len(p) > answerLimit {
		b.over = true
		return len(p), nil
	}
	return b.Buffer.Write(p)
}

// host is the socket of the current context. A Docker of another machine would see other folders
// under the same names.
func (d *Docker) host(ctx context.Context) (string, error) {
	out, err := d.call(ctx, command("", "context"))
	if err != nil {
		return "", err
	}
	host := strings.TrimSpace(string(out))
	if !strings.HasPrefix(host, "unix://") {
		return "", errors.New("docker: Docker's current context is not on this Mac; switch to one that is, with docker context use")
	}
	return host, nil
}

var (
	plainAttempt = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,99}$`)
	plainName    = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)
	plainUser    = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9._-]*$`)
	containerID  = regexp.MustCompile(`^[0-9a-f]{12,64}$`)
)
