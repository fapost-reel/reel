package docker

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/fapost-reel/reel/domain/workspace"
)

const (
	// mark is the variable that every process of a command inherits.
	mark = "REEL_CHECK"
	// wrapper runs a command in the container and writes down its code there: the code of docker exec
	// alone does not tell a failed test from a paused container. Its arguments are the variables that
	// get an empty folder, "--" and the command.
	wrapper = `d=/tmp/reel-$` + mark + `
old=$(umask); umask 077
mkdir "$d" "$d/home" || exit 125
export HOME="$d/home"
while [ "$1" != -- ]; do mkdir "$d/$1" || exit 125; export "$1=$d/$1"; shift; done
shift
umask "$old"
"$@"
code=$?
printf '%s\n' "$code" > "$d/code"
exit "$code"`
	readCode = `cat "/tmp/reel-$1/code"`
	clearUp  = `rm -rf "/tmp/reel-$1"`
)

// record is an attempt with a command under way in a container, written before the command is
// started, so that Reel finds what is left after a crash.
type record struct {
	Host      string `json:"host"`
	Container string `json:"container"`
	User      string `json:"user"`
	Started   string `json:"started"`
	Token     string `json:"token"`
	// Folder is the run's folder in the container, "" where nothing is ended by its folder.
	Folder string `json:"folder,omitempty"`
}

func (d *Docker) recordPath(attempt string) string {
	return filepath.Join(d.data, "containers", attempt+".json")
}

// load reads the record of an attempt, false when nothing was started for it.
func (d *Docker) load(attempt string) (record, bool, error) {
	var r record
	if !plainAttempt.MatchString(attempt) {
		return r, false, nil
	}
	content, err := os.ReadFile(d.recordPath(attempt))
	if errors.Is(err, fs.ErrNotExist) {
		return r, false, nil
	}
	if err == nil {
		err = json.Unmarshal(content, &r)
	}
	return r, err == nil, pathless(err)
}

// keep writes a record to the disk, whole or not at all.
func (d *Docker) keep(attempt string, r record) error {
	content, err := json.Marshal(r)
	if err != nil {
		return err
	}
	dir := filepath.Dir(d.recordPath(attempt))
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	file, err := os.CreateTemp(dir, "new-*")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	_, err = file.Write(content)
	if err := errors.Join(err, file.Sync(), file.Close()); err != nil {
		return err
	}
	if err := os.Rename(file.Name(), d.recordPath(attempt)); err != nil {
		return err
	}
	folder, err := os.Open(dir)
	if err != nil {
		return err
	}
	defer folder.Close()
	return folder.Sync()
}

func (d *Docker) forget(attempt string) error {
	d.mu.Lock()
	delete(d.started, attempt)
	d.mu.Unlock()
	if err := os.Remove(d.recordPath(attempt)); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return pathless(err)
	}
	return nil
}

// Start runs a command in the container as its user, in the folder of the tree. Stop of the attempt
// has to end it, a command that ended well too, before the next one starts.
func (d *Docker) Start(ctx context.Context, c workspace.ContainerCommand) (workspace.Process, error) {
	if err := check(c); err != nil {
		return nil, err
	}
	if _, there, err := d.load(c.Attempt); there || err != nil {
		return nil, fmt.Errorf("docker: an earlier command of the attempt was not stopped: %w", errors.Join(workspace.ErrAlive, err))
	}
	host, err := d.host(ctx)
	if err != nil {
		return nil, err
	}
	// Asked right before the start: a restart is told by the time written down here.
	now, err := d.inspect(ctx, host, c.In.ID)
	switch {
	case err != nil:
		return nil, err
	case !now.Running:
		return nil, fmt.Errorf("docker: the container %s is not running", now.Name)
	case now.Socket || now.Digest() != c.In.Digest():
		return nil, fmt.Errorf("docker: the container %s is not the one that was found", now.Name)
	}
	r := record{Host: host, Container: c.In.ID, User: c.In.User, Started: stamp(now), Token: c.Attempt + "-" + rand.Text()}
	if c.Placed {
		r.Folder = path.Dir(c.In.Dir)
	}
	if err := d.keep(c.Attempt, r); err != nil {
		return nil, fmt.Errorf("docker: the attempt cannot be written down: %w", pathless(err))
	}
	args := []string{}
	if c.Stdin != nil {
		args = append(args, "-i")
	}
	args = append(args, "-u", r.User, "-w", c.In.Dir, "-e", mark+"="+r.Token)
	for _, v := range c.Env {
		args = append(args, "-e", v)
	}
	args = append(append(args, r.Container, "sh", "-c", wrapper, "reel"), c.Dirs...)
	args = append(append(args, "--"), c.Args...)
	client, err := d.launch(ctx, c.Attempt, workspace.Command{
		Path: d.client(), Args: command(host, "exec", args...), Env: environment(),
		Stdin: c.Stdin, Stdout: c.Stdout, Stderr: c.Stderr,
	})
	if err != nil {
		return nil, errors.Join(fmt.Errorf("docker: the command cannot be started: %w", err), d.forget(c.Attempt))
	}
	p := &process{client: client, over: make(chan struct{}), done: make(chan struct{}), code: -1}
	d.mu.Lock()
	d.started[c.Attempt] = append(d.started[c.Attempt], p)
	d.mu.Unlock()
	// The record is read with a context of its own: it is bounded, and the start's may have ended.
	go p.follow(func() int { return d.ended(context.WithoutCancel(ctx), r) })
	return p, nil
}

func check(c workspace.ContainerCommand) error {
	switch {
	case !plainAttempt.MatchString(c.Attempt):
		return fmt.Errorf("docker: %q is not an attempt id", c.Attempt)
	case !containerID.MatchString(c.In.ID) || !plainUser.MatchString(c.In.User) || !path.IsAbs(c.In.Dir):
		return errors.New("docker: no container was found for the command")
	case c.In.Socket:
		return errors.New("docker: a container that holds Docker's socket runs no check")
	case c.Placed && !workspace.Placed(c.In.Dir):
		return fmt.Errorf("docker: %s is no tree beside a project", c.In.Dir)
	case len(c.Args) == 0:
		return errors.New("docker: there is no command")
	case slices.ContainsFunc(c.Dirs, func(name string) bool { return !plainName.MatchString(name) }):
		return errors.New("docker: a folder has no name of a variable")
	case slices.ContainsFunc(c.Env, func(v string) bool {
		name, _, ok := strings.Cut(v, "=")
		return !ok || !plainName.MatchString(name) || name == mark
	}):
		return errors.New("docker: a variable of the command has no plain name")
	}
	return nil
}

func stamp(c workspace.Container) string {
	return c.Started.UTC().Format("2006-01-02T15:04:05.999999999Z")
}

// in runs a script of Reel's in the container as user, away from any project's folder, so that a
// sweep never counts it.
func (d *Docker) in(ctx context.Context, host, user, id, script string, args ...string) ([]byte, error) {
	all := append([]string{"-u", user, "-w", "/", id, "sh", "-c", script, "sh"}, args...)
	return d.call(ctx, command(host, "exec", all...))
}

// ended is the code a finished command wrote down, -1 when it wrote none or the container stopped or
// started again since.
func (d *Docker) ended(ctx context.Context, r record) int {
	out, err := d.in(ctx, r.Host, r.User, r.Container, readCode, r.Token)
	if err != nil {
		return -1
	}
	code, err := strconv.Atoi(strings.TrimSpace(string(out)))
	if err != nil || code < 0 || code > 255 {
		return -1
	}
	now, err := d.inspect(ctx, r.Host, r.Container)
	if err != nil || !now.Running || stamp(now) != r.Started {
		return -1
	}
	// What stays is removed by Stop.
	_, _ = d.in(ctx, r.Host, r.User, r.Container, clearUp, r.Token)
	return code
}

// process is a command in a container, followed through the client that started it.
type process struct {
	client workspace.Process
	// over is closed when the client has ended, done once the command's code is known too.
	over, done chan struct{}
	err        error
	code       int
}

func (p *process) follow(code func() int) {
	p.err = p.client.Wait()
	close(p.over)
	p.code = code()
	close(p.done)
}

// Interrupt asks the client to end. The command in the container runs on until Stop.
func (p *process) Interrupt() error { return p.client.Interrupt() }

func (p *process) Wait() error {
	<-p.done
	return p.err
}

// Code is -1 until Wait has returned.
func (p *process) Code() int {
	select {
	case <-p.done:
		return p.code
	default:
		return -1
	}
}
