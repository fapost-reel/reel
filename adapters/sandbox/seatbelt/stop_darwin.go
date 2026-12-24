package seatbelt

import (
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"syscall"
	"time"

	"github.com/fapost-reel/reel/domain/workspace"
)

// Alive reports whether a process of the attempt runs.
func (s *Sandbox) Alive(ctx context.Context, attempt string) (bool, error) {
	return s.sweep(ctx, attempt, false)
}

// Stop kills every process of the attempt and then drops its way out.
func (s *Sandbox) Stop(ctx context.Context, attempt string) error {
	// The commands started here are killed by their handles first: one that sandbox-exec has not
	// yet put under its profile carries no mark.
	s.mu.Lock()
	commands := s.commands[attempt]
	delete(s.commands, attempt)
	delete(s.unended, attempt)
	s.mu.Unlock()
	wait, cancel := context.WithTimeout(ctx, s.bound)
	defer cancel()
	var stuck []*process
	for _, p := range commands {
		p.cmd.Process.Kill()
		select {
		case <-p.done:
		case <-wait.Done():
			if !p.over() {
				stuck = append(stuck, p)
			}
		}
	}
	_, err := s.sweep(ctx, attempt, true)
	if len(stuck) > 0 {
		// Killed and not gone: kept, so that the next Stop does not answer that none is left.
		s.mu.Lock()
		s.commands[attempt] = append(s.commands[attempt], stuck...)
		s.mu.Unlock()
		err = errors.Join(err, ctx.Err(), fmt.Errorf("seatbelt: attempt %s: a killed command has not ended: %w", attempt, workspace.ErrAlive))
	}
	if err == nil {
		s.left(attempt)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err != nil && s.reaching[attempt] {
		s.unended[attempt] = new(int)
	}
	for _, p := range s.proxies[attempt] {
		p.Close()
	}
	delete(s.proxies, attempt)
	return err
}

// marked reports whether a process carries the attempt's mark: a name nobody allows is refused to
// it, and the mark is not. A process with no sandbox is allowed both, a stranger's neither.
//
// The order matters. A process on its way into a sandbox must not answer the first question without
// one and the second within one; a sandbox is never left, so the refusal is asked for first.
func (s *Sandbox) marked(pid int, attempt string) (bool, error) {
	other, err := s.mark(pid, nobody)
	if err != nil || other {
		return false, err
	}
	return s.mark(pid, markPrefix+attempt)
}

// sweep looks at the processes until two looks in a row show that none is the attempt's. With kill
// it kills what it finds; without, one find answers.
func (s *Sandbox) sweep(ctx context.Context, attempt string, kill bool) (bool, error) {
	if !plainID.MatchString(attempt) {
		return false, fmt.Errorf("seatbelt: %q is not an attempt id: %w", attempt, workspace.ErrAlive)
	}
	// A reader that takes Reel for a node's process would have it kill at random.
	if own, err := s.marked(os.Getpid(), attempt); own || err != nil {
		return false, errors.Join(fmt.Errorf("seatbelt: the mark cannot be read: %w", workspace.ErrAlive), err)
	}
	deadline := time.Now().Add(s.bound)
	for clean := 0; clean < 2; {
		found, err := s.look(attempt, kill, deadline)
		if err != nil {
			return false, errors.Join(workspace.ErrAlive, err)
		}
		if found && !kill {
			return true, nil
		}
		if clean++; found {
			clean = 0
		}
		if clean < 2 && (time.Now().After(deadline) || ctx.Err() != nil) {
			return false, errors.Join(fmt.Errorf("seatbelt: attempt %s: %w", attempt, workspace.ErrAlive), ctx.Err())
		}
	}
	return false, nil
}

// look lists the processes and asks each, the newest first, killing the attempt's as it meets them.
//
// A process that ended between the list and the question may have left a child that the list
// lacks. So it lists again, and asks those not yet cleared, until none ends unasked. A chain that
// forks and leaves is caught in these short lists, and a busy machine does not keep them long.
func (s *Sandbox) look(attempt string, kill bool, deadline time.Time) (found bool, err error) {
	cleared := map[int]bool{os.Getpid(): true} // answered while alive: not the attempt's
	gone := map[int]bool{}
	for more := true; more; {
		if more = false; time.Now().After(deadline) {
			return found, errors.New("seatbelt: processes end faster than they can be asked")
		}
		pids, err := processes()
		if err != nil {
			return false, err
		}
		slices.Sort(pids)
		for _, pid := range slices.Backward(pids) {
			if pid <= 1 || cleared[pid] {
				continue
			}
			own, err := s.marked(pid, attempt)
			switch {
			case err != nil && !ended(pid):
				return false, err
			case own:
				found = true
				if !kill {
					return true, nil
				}
				if err := s.kill(pid); err != nil && !errors.Is(err, syscall.ESRCH) {
					return false, fmt.Errorf("seatbelt: kill %d: %w", pid, err)
				}
			case ended(pid):
				more = more || !gone[pid]
				gone[pid] = true
			default:
				cleared[pid] = true
			}
		}
	}
	return found, nil
}
