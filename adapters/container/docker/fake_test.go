package docker

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/fapost-reel/reel/domain/workspace"
)

// fakeScript stands for Docker's client. It answers from files beside it and refuses what the real
// one refuses, with its exit codes: 1 for a paused, stopped or unknown container and for no daemon,
// 127 for a folder that is not there. An exec runs on this machine, with the container's shared
// folder and /tmp put into folders of the test. No test starts the real client.
const fakeScript = `#!/bin/sh
F=$(dirname "$0")
{ for a; do printf '%s\n' "$a"; done; printf '=END\n'; } >> "$F/log"
[ "$1" = context ] && { cat "$F/host"; exit 0; }
[ "$1" = -H ] && shift 2
[ -f "$F/down" ] && { echo "Cannot connect to the Docker daemon at unix:///var/run/docker.sock. Is the docker daemon running?" >&2; exit 1; }
verb=$1; shift
case $verb in
ps)
  for filter; do :; done
  case $filter in
    id=*) [ -d "$F/containers/${filter#id=}" ] && echo "${filter#id=}" ;;
    *) ls "$F/containers" ;;
  esac
  exit 0 ;;
inspect)
  for id; do :; done
  [ -d "$F/containers/$id" ] || { echo "Error: No such object: $id" >&2; exit 1; }
  cat "$F/containers/$id/format"; exit 0 ;;
exec)
  user=; dir=
  while :; do
    case $1 in
      -i) shift ;;
      -u) user=$2; shift 2 ;;
      -w) dir=$2; shift 2 ;;
      -e) export "$2"; shift 2 ;;
      *) break ;;
    esac
  done
  id=$1; shift
  [ -d "$F/containers/$id" ] || { echo "Error response from daemon: No such container: $id" >&2; exit 1; }
  case $(cat "$F/containers/$id/state") in
    paused) echo "Error response from daemon: container $id is paused, unpause the container before exec" >&2; exit 1 ;;
    stopped) echo "Error response from daemon: container $id is not running" >&2; exit 1 ;;
  esac
  map() { case $1 in /shared/httpd*) printf '%s' "$(cat "$F/share")${1#/shared/httpd}" ;; *) printf '%s' "$1" ;; esac; }
  cd "$(map "$dir")" 2>/dev/null || { echo "OCI runtime exec failed: chdir to cwd set in config.json failed: no such file or directory" >&2; exit 127; }
  prog=$1; flag=$2; script=$3; shift 3
  case $script in
    *find_them*)
      [ -f "$F/sweep-fails" ] && exit 1
      if [ -f "$F/sweep-$user" ]; then cat "$F/sweep-$user"; else echo 0; fi
      exit 0 ;;
    *REEL_CHECK*) [ -f "$F/refuse-check" ] && { echo "Error response from daemon: container $id is paused" >&2; exit 1; } ;;
  esac
  script=$(printf '%s' "$script" | sed "s,/tmp/reel-,$F/tmp/reel-,g")
  for a; do set -- "$@" "$(map "$a")"; shift; done
  exec "$prog" "$flag" "$script" "$@" ;;
esac
exit 1
`

const boxID = "1111111111111111111111111111111111111111111111111111111111111111"

// fake is a Docker of one test: its client, the folder Devilbox shares and Reel's data.
type fake struct {
	t                *testing.T
	dir, share, data string
}

func real(t *testing.T) string {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return dir
}

// put writes a file, also a program to be run at once. No other test may fork meanwhile: its child would hold
// the file open for writing, and Linux refuses to run such a file.
func put(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	syscall.ForkLock.RLock()
	defer syscall.ForkLock.RUnlock()
	if err := os.WriteFile(path, []byte(content), 0o755); err != nil {
		t.Fatal(err)
	}
}

// newFake has one running PHP container that shares a folder with a blank in its name.
func newFake(t *testing.T) *fake {
	f := &fake{t: t, dir: real(t), share: filepath.Join(real(t), "my projects"), data: real(t)}
	put(t, filepath.Join(f.dir, "docker"), fakeScript)
	put(t, filepath.Join(f.dir, "host"), "unix:///var/run/docker.sock\n")
	put(t, filepath.Join(f.dir, "share"), f.share)
	for _, dir := range []string{f.share, filepath.Join(f.dir, "tmp"), filepath.Join(f.dir, "containers")} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	f.box(boxID, described{})
	return f
}

// described is what inspect says of a container; the zero value is a running Devilbox.
type described struct {
	name, state, source, target, started, env string
	mounts                                    []string
}

func (f *fake) box(id string, d described) {
	or := func(v, other string) string {
		if v == "" {
			return other
		}
		return v
	}
	state := or(d.state, "running")
	lines := []string{strings.Join([]string{id, "/" + or(d.name, "box-php-1"), fmt.Sprint(state != "stopped"), fmt.Sprint(state == "paused"),
		or(d.started, "2026-12-25T10:00:00.000000001Z"), "/Users/nobody/server"}, "\t")}
	lines = append(lines, "M\t"+or(d.source, "/host_mnt"+f.share)+"\t"+or(d.target, workspace.Shared)+"\ttrue")
	lines = append(lines, d.mounts...)
	if d.env != "-" {
		lines = append(lines, "U\t"+or(d.env, "devilbox"))
	}
	put(f.t, filepath.Join(f.dir, "containers", id, "format"), strings.Join(lines, "\n")+"\n")
	put(f.t, filepath.Join(f.dir, "containers", id, "state"), state+"\n")
}

func (f *fake) set(name, content string) { put(f.t, filepath.Join(f.dir, name), content) }

// launch starts the fake as the sandbox starts the real client, without a mark.
func launch(_ context.Context, _ string, c workspace.Command) (workspace.Process, error) {
	cmd := exec.Command(c.Path, c.Args...)
	cmd.Env, cmd.WaitDelay = c.Env, time.Second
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
		return nil, err
	}
	p := &client{cmd: cmd, done: make(chan struct{})}
	go func() { _ = cmd.Wait(); close(p.done) }()
	return p, nil
}

type client struct {
	cmd  *exec.Cmd
	done chan struct{}
}

func (c *client) Interrupt() error { return c.cmd.Process.Signal(os.Interrupt) }
func (c *client) Wait() error      { <-c.done; return nil }
func (c *client) Code() int        { <-c.done; return c.cmd.ProcessState.ExitCode() }

func (f *fake) docker() *Docker { return At(filepath.Join(f.dir, "docker"), f.data, launch) }

// calls are the command lines the client was given, one slice of words each.
func (f *fake) calls() (out [][]string) {
	content, err := os.ReadFile(filepath.Join(f.dir, "log"))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		f.t.Fatal(err)
	}
	var call []string
	for line := range strings.Lines(string(content)) {
		if line = strings.TrimSuffix(line, "\n"); line == "=END" {
			out, call = append(out, call), nil
			continue
		}
		call = append(call, line)
	}
	return out
}

// called says whether a call holds the words one after another.
func (f *fake) called(words ...string) bool {
	return slices.ContainsFunc(f.calls(), func(call []string) bool {
		for i := range call {
			if len(call)-i >= len(words) && slices.Equal(call[i:i+len(words)], words) {
				return true
			}
		}
		return false
	})
}

// tree makes a tree in the shared folder, placed beside a project or the project's own, with what
// a probe reads, and returns the container as Find gives it.
func (f *fake) tree(d *Docker, rel string) (string, workspace.Container) {
	f.t.Helper()
	folder := filepath.Join(f.share, filepath.FromSlash(rel))
	put(f.t, filepath.Join(folder, ".git", "index"), "index of "+rel)
	put(f.t, filepath.Join(folder, ".git", "reel-probe"), "word of "+rel)
	c, found, err := d.Find(context.Background(), folder)
	if err != nil || !found {
		f.t.Fatal(found, err)
	}
	return folder, c
}

const placedTree = "shop.worktrees/reel-runs/run-1/tree"

// started is a command of an attempt in the container, waited for.
func (f *fake) started(d *Docker, c workspace.ContainerCommand) workspace.Process {
	f.t.Helper()
	p, err := d.Start(context.Background(), c)
	if err != nil {
		f.t.Fatal(err)
	}
	if err := p.Wait(); err != nil {
		f.t.Fatal(err)
	}
	return p
}
