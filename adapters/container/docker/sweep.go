package docker

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/fapost-reel/reel/domain/workspace"
)

// sweepScript ends the processes of an attempt in a container, as Jig's sweep does: TERM, two
// seconds, KILL, and a bounded wait. A process is the attempt's when its environment holds the mark
// exactly, or, where a folder is given, when it works in that folder. It prints how many are left:
// 0 is the only answer that says none. Its arguments are the token, the folder and "end" or "list".
const sweepScript = `token=$1 folder=$2 mode=$3
me=$$
mine() {
  [ "$1" != "$me" ] || return 1
  if [ -n "$token" ]; then
    tr '\0' '\n' 2>/dev/null < "/proc/$1/environ" | grep -Fx -- "` + mark + `=$token" >/dev/null && return 0
  fi
  [ -n "$folder" ] || return 1
  cwd=$(readlink "/proc/$1/cwd" 2>/dev/null) || return 1
  case $cwd in
    "$folder"|"$folder/"*|"$folder (deleted)") return 0 ;;
  esac
  return 1
}
alive() {
  [ -d "/proc/$1" ] || return 1
  st=$(sed -n 's/^State:[[:space:]]*//p' "/proc/$1/status" 2>/dev/null)
  case $st in
    ""|Z*|X*) return 1 ;;
  esac
  return 0
}
find_them() {
  pids=
  for d in /proc/[0-9]*; do
    p=${d#/proc/}
    mine "$p" && alive "$p" && pids="$pids $p"
  done
}
wait_for() {
  i=0
  while [ "$i" -lt "$1" ]; do
    left=
    for p in $pids; do alive "$p" && left="$left $p"; done
    [ -n "$left" ] || return 0
    sleep "$step"
    i=$((i + 1))
  done
}
find_them
if [ "$mode" = end ] && [ -n "$pids" ]; then
  step=0.2; n=10; n_kill=5
  sleep 0.2 2>/dev/null || { step=1; n=2; n_kill=1; }
  for p in $pids; do kill -TERM "$p" 2>/dev/null; done
  wait_for "$n"
  find_them
  for p in $pids; do kill -KILL "$p" 2>/dev/null; done
  wait_for "$n_kill"
  find_them
fi
set -- $pids
echo "$#"`

// clientGrace is how long a client that Reel started is given to end before the search begins.
const clientGrace = 2 * time.Second

// Stop ends every process of the attempt in its container: what carries the mark, and for a tree
// that Reel placed what works in the run's folder, as the container's user and then as root.
func (d *Docker) Stop(ctx context.Context, attempt string) error {
	if _, there, err := d.load(attempt); !there && err == nil {
		return nil
	}
	d.endClients(ctx, attempt)
	_, err := d.sweep(ctx, attempt, "end")
	return err
}

// Alive reports whether a process of the attempt runs in its container.
func (d *Docker) Alive(ctx context.Context, attempt string) (bool, error) {
	if _, there, err := d.load(attempt); !there && err == nil {
		return false, nil
	}
	left, err := d.sweep(ctx, attempt, "list")
	return left > 0 || err != nil, err
}

// endClients ends the clients started here, so that none starts its command behind the search.
func (d *Docker) endClients(ctx context.Context, attempt string) {
	d.mu.Lock()
	clients := d.started[attempt]
	d.mu.Unlock()
	wait, done := context.WithTimeout(ctx, clientGrace)
	defer done()
	for _, p := range clients {
		_ = p.client.Interrupt()
		select {
		case <-p.over:
		case <-wait.Done():
		}
	}
}

// sweep counts the processes of the attempt, after ending them in the mode "end", which forgets the
// attempt once none is left. A container that is gone, not running or started since holds none. Any
// doubt is workspace.ErrAlive.
func (d *Docker) sweep(ctx context.Context, attempt, mode string) (left int, err error) {
	unknown := func(err error) (int, error) {
		return 0, fmt.Errorf("docker: what the attempt left in its container is not known; start Docker and unpause the container: %w: %w", workspace.ErrAlive, err)
	}
	r, _, err := d.load(attempt)
	if err != nil {
		return unknown(err)
	}
	none := func() (int, error) {
		if mode != "end" {
			return 0, nil
		}
		if err := d.forget(attempt); err != nil {
			return unknown(err)
		}
		return 0, nil
	}
	// An empty list is Docker's yes to "there is no such container"; a failure says nothing.
	out, err := d.call(ctx, command(r.Host, "ps", "-aq", "--no-trunc", "--filter", "id="+r.Container))
	if err != nil {
		return unknown(err)
	}
	if strings.TrimSpace(string(out)) == "" {
		return none()
	}
	now, paused, err := d.state(ctx, r.Host, r.Container)
	if err != nil {
		return unknown(err)
	}
	if !now.Running && !paused {
		return none()
	}
	passes := [][]string{{r.User, r.Token, r.Folder, mode}}
	// Root reads neither the environment nor the folder of another user's process, and sees what
	// runs as root by the folder alone.
	if r.Folder != "" {
		passes = append(passes, []string{"0", "", r.Folder, mode})
	}
	for _, pass := range passes {
		n, err := d.count(ctx, r, pass[0], pass[1:]...)
		if err != nil {
			// Started again since the command: nothing of it can be left.
			if now.Running && stamp(now) != r.Started {
				return none()
			}
			return unknown(err)
		}
		left += n
	}
	switch {
	case mode != "end":
		return left, nil
	case left > 0:
		return left, fmt.Errorf("docker: %d processes of the attempt would not end in the container %s: %w", left, now.Name, workspace.ErrAlive)
	}
	_, _ = d.in(ctx, r.Host, r.User, r.Container, clearUp, r.Token)
	return none()
}

// count runs the sweep as one user. What it printed is not quoted: only a number is an answer.
func (d *Docker) count(ctx context.Context, r record, user string, args ...string) (int, error) {
	out, err := d.in(ctx, r.Host, user, r.Container, sweepScript, args...)
	if err != nil {
		return 0, err
	}
	n, err := strconv.ParseUint(strings.TrimSuffix(string(out), "\n"), 10, 31)
	if err != nil {
		return 0, errors.New("the search did not answer with a number")
	}
	return int(n), nil
}
