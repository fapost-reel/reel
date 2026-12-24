package ship

import (
	"context"
	"os"
	"time"

	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/reach"
)

// gate runs the project's scripts once everything is prepared and before anything is written or
// sent, and says how the attempt ends when they did not let it go. A branch that holds the commit
// already passed them when it was sent: a new refusal would ask for another commit, which the branch
// would never take.
func (s *shipping) gate(before, whole context.Context, dir string, out sending) (executors.Result, bool) {
	held, err := s.held(before, out)
	if err != nil {
		return s.stopped(whole, err), true
	}
	if held == out.shown.Commit {
		s.emit("hooks", "the branch "+out.shown.Branch+" holds the commit already, so the project's scripts have passed for it")
		return executors.Result{}, false
	}
	if s.runtime.Gates == nil {
		return s.stopped(whole, refuse(executors.Configuration, "nothing here runs the project's scripts, so nothing was sent")), true
	}
	defer keepFresh(dir)()
	res := s.runtime.Gates.Gate(s.asked, s.request, s.emit)
	if res.Status == executors.Completed && res.Kind == "" {
		return executors.Result{}, false
	}
	res.TreeHash = s.tree
	return res, true
}

// held is the commit the branch of the run holds where it is to go, "" when there is none.
func (s *shipping) held(ctx context.Context, out sending) (string, error) {
	if out.level == reach.Commit {
		commit, _, err := source(s.program, s.request.Run.Repository).held(ctx, "refs/heads/"+out.shown.Branch)
		if err != nil {
			return "", refuse(executors.Configuration, "%w", err)
		}
		return commit, nil
	}
	address, settings := s.runtime.Forge.Remote(out.repository, out.account)
	return remote{program: s.program, dir: out.bare.dir, address: address, settings: settings}.head(ctx, out.shown.Branch)
}

// keepFresh touches the directory of an attempt while its scripts run, which may be longer than
// what a crash left is kept: scratch of another attempt must not take it. It returns how to stop.
func keepFresh(dir string) (stop func()) {
	done := make(chan struct{})
	ticker := time.NewTicker(limit)
	go func() {
		defer ticker.Stop()
		for {
			select {
			case now := <-ticker.C:
				_ = os.Chtimes(dir, now, now)
			case <-done:
				return
			}
		}
	}()
	return func() { close(done) }
}

// Discard removes what the scripts of a lost attempt left outside its tree.
func (r *Runtime) Discard(ctx context.Context, attempt string) error {
	if r.Gates == nil {
		return nil
	}
	return r.Gates.Discard(ctx, attempt)
}
