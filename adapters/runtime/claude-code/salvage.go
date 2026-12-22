package claudecode

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/fapost-reel/reel/domain/executors"
)

// besideState is added to an attempt's state directory for the one a later look at its tree uses:
// what the lost attempt left in its own is not touched by it, nor read.
const besideState = ".tree"

// TreeHash names the tree of a request as it stands, the way an attempt names it before it starts.
// Git runs what the tree tells it to, so it runs in the sandbox, under the attempt's own mark, and
// every process is stopped before the answer is believed.
func (r *Runtime) TreeHash(ctx context.Context, req executors.Request) (hash string, err error) {
	switch {
	case r.Sandbox == nil || !filepath.IsAbs(r.Data):
		return "", misconfigured("the runtime has no sandbox or no data directory")
	case !plainID.MatchString(req.Attempt):
		return "", misconfigured("the attempt has no plain id")
	case !filepath.IsAbs(req.Tree) || !commitHash.MatchString(req.BaseCommit):
		return "", misconfigured("the request names no tree or no base commit")
	}
	program, home, err := r.locate()
	if err != nil {
		return "", err
	}
	if err := r.Sandbox.Check(ctx); err != nil {
		return "", misconfigured("the sandbox does not work here: %w", err)
	}
	data, err := r.stateDir()
	if err != nil {
		return "", err
	}
	tree, err := filepath.EvalSymlinks(req.Tree)
	if err != nil {
		return "", err
	}
	state := filepath.Join(data, req.Attempt+besideState)
	// One that a crash in the middle of an earlier look left.
	if err := removeState(state); err != nil {
		return "", err
	}
	if err := os.Mkdir(state, 0o700); err != nil {
		return "", err
	}
	root, err := os.OpenRoot(state)
	if err != nil {
		return "", errors.Join(err, removeState(state))
	}
	a := &attempt{
		runtime: r, request: req, program: program, home: home, root: root,
		limits: r.limits(req.Attempt, program, home, tree, state), events: make(chan executors.Event, 1),
	}
	defer func() {
		if stopErr := a.stop(); stopErr != nil {
			_ = a.root.Close()
			hash, err = "", errors.Join(err, stopErr)
			return
		}
		a.clean()
	}()
	if err := a.root.Mkdir("tmp", 0o700); err != nil {
		return "", err
	}
	hash, _, err = a.snapshot(ctx)
	return hash, err
}

// Discard removes what a lost attempt left outside its tree; its stream stays. Nothing of the
// attempt may still run.
func (r *Runtime) Discard(_ context.Context, attempt string) error {
	if !plainID.MatchString(attempt) {
		return fmt.Errorf("claudecode: %q is not the id of an attempt", attempt)
	}
	data, err := filepath.EvalSymlinks(r.Data)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	state := filepath.Join(data, "state", attempt)
	return errors.Join(removeState(state), removeState(state+besideState))
}

// stateDir is where the state directories lie, by its real path, which is all the sandbox knows.
func (r *Runtime) stateDir() (string, error) {
	dir := filepath.Join(r.Data, "state")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	return filepath.EvalSymlinks(dir)
}
