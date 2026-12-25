package claudecode

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/executors"
)

// besideState is added to an attempt's state directory for the one a later look at its tree uses:
// what the lost attempt left in its own is not touched by it, nor read.
const besideState = ".tree"

// TreeHash names the tree of a request as it stands, the way an attempt names it before it starts.
func (r *Runtime) TreeHash(ctx context.Context, req executors.Request) (hash string, err error) {
	err = r.looking(ctx, req, func(a *attempt) (err error) {
		hash, _, err = a.snapshot(ctx)
		return err
	})
	if err != nil {
		return "", err
	}
	return hash, nil
}

// TreeFiles lists what differs in the tree of a request from its base commit.
func (r *Runtime) TreeFiles(ctx context.Context, req executors.Request) (listing executors.Listing, err error) {
	err = r.looking(ctx, req, func(a *attempt) error {
		tree, git, err := a.snapshot(ctx)
		if err != nil {
			return err
		}
		raw, err := git("diff-tree", "-r", "-z", "--no-renames", "--no-abbrev", req.BaseCommit, tree)
		if err != nil {
			return fmt.Errorf("git cannot compare the trees: %w", err)
		}
		listing = executors.Listing{Tree: tree, Files: map[string]string{}}
		fields := strings.Split(string(raw), "\x00")
		for i := 0; i+1 < len(fields); i += 2 {
			entry := strings.Fields(strings.TrimPrefix(fields[i], ":"))
			if len(entry) != 5 {
				return errors.New("git listed the change in a form of its own")
			}
			listing.Files[fields[i+1]] = entry[1] + " " + entry[3]
		}
		return nil
	})
	if err != nil {
		return executors.Listing{}, err
	}
	return listing, nil
}

// Unfinished gives the patch from the base commit to a tree as it stands, for a conversation about a
// stage that is at work or was stopped. It is taken as a change is, so what git ignores is not in
// it, and nothing of the tree or its .git is written.
func (r *Runtime) Unfinished(ctx context.Context, req executors.Request) (patch []byte, err error) {
	err = r.looking(ctx, req, func(a *attempt) error {
		_, taken, refusal := a.patch(ctx)
		if refusal != nil {
			return errors.New(refusal.Failure.Message)
		}
		if kinds := artifacts.FindSecrets(taken); len(kinds) > 0 {
			return fmt.Errorf("the unfinished change holds a secret: %s", strings.Join(kinds, ", "))
		}
		patch = taken
		return nil
	})
	if err != nil {
		return nil, err
	}
	return patch, nil
}

// looking reads the tree of a request in a state directory of its own. Git runs what the tree tells
// it to, so it runs in the sandbox, under the mark the request names, and every process is stopped
// before what was read is believed.
func (r *Runtime) looking(ctx context.Context, req executors.Request, read func(*attempt) error) (err error) {
	switch {
	case r.Sandbox == nil || !filepath.IsAbs(r.Data):
		return misconfigured("the runtime has no sandbox or no data directory")
	case !plainID.MatchString(req.Attempt):
		return misconfigured("the attempt has no plain id")
	case !filepath.IsAbs(req.Tree) || !commitHash.MatchString(req.BaseCommit):
		return misconfigured("the request names no tree or no base commit")
	}
	program, home, err := r.locate()
	if err != nil {
		return err
	}
	if err := r.Sandbox.Check(ctx); err != nil {
		return misconfigured("the sandbox does not work here: %w", err)
	}
	data, err := r.stateDir()
	if err != nil {
		return err
	}
	tree, err := filepath.EvalSymlinks(req.Tree)
	if err != nil {
		return err
	}
	state := filepath.Join(data, req.Attempt+besideState)
	// One that a crash in the middle of an earlier look left.
	if err := removeState(state); err != nil {
		return err
	}
	if err := os.Mkdir(state, 0o700); err != nil {
		return err
	}
	root, err := os.OpenRoot(state)
	if err != nil {
		return errors.Join(err, removeState(state))
	}
	a := &attempt{
		runtime: r, request: req, program: program, home: home, root: root,
		limits: r.limits(req.Attempt, program, home, tree, state), events: make(chan executors.Event, 1),
	}
	defer func() {
		if stopErr := a.stop(); stopErr != nil {
			_ = a.root.Close()
			err = errors.Join(err, stopErr)
			return
		}
		a.clean()
	}()
	if err := a.root.Mkdir("tmp", 0o700); err != nil {
		return err
	}
	return read(a)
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
