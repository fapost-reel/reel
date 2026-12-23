package jig

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"time"

	"github.com/fapost-reel/reel/domain/jigformat"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/process"
)

// closeTries is how often a close is made again when somebody wrote in the meantime.
const closeTries = 3

// Close marks a task consolidated, with the knowledge decision, as Jig does for a change that was
// merged. It rewrites the state file once, under the claim of Jig's revision.
func (a Tasks) Close(root, id string) error {
	dir, err := filed(root, id)
	if err != nil {
		return err
	}
	path := filepath.Join(dir, stateFile)
	ttl, err := busyTTL(root)
	if err != nil {
		return err
	}
	for range closeTries {
		// The revision first: a write that lands after it is seen by the claim.
		revision, _, err := revisions(root)
		if err != nil {
			return err
		}
		before, err := os.ReadFile(path)
		if err != nil {
			return notFound(err)
		}
		state := jigformat.ParseFlat(before)
		if value(state, "status") == "consolidated" {
			return nil
		}
		if err := closable(dir, state); err != nil {
			return err
		}
		// Not a refusal: the session ends, and the close is tried again.
		if a.holder(root, id, ttl) != nil {
			return fmt.Errorf("a session of Jig works on %s", id)
		}
		for _, f := range [][2]string{{"knowledge_consolidated", "true"}, {"status", "consolidated"}, {"updated_at", a.Now().Format(time.DateOnly)}} {
			if err := state.Set(f[0], f[1]); err != nil {
				return err
			}
		}
		if written, err := a.land(root, path, revision, state.Bytes(), before); err != nil || written {
			return err
		}
	}
	return fmt.Errorf("%w: %s", nodes.ErrFileChanged, path)
}

// closable refuses what a person has to close: a task given up, one of a class whose records Jig
// asks for and Reel does not write, and one that has a ledger or a receipt of Jig's own.
func closable(dir string, state *jigformat.Flat) error {
	status, class := value(state, "status"), classOf(value(state, "class"))
	switch {
	case status == "abandoned" || status == "archived":
		return fmt.Errorf("%w: the task is %s", nodes.ErrRefused, status)
	case class == "":
		return fmt.Errorf("%w: the task has no class", nodes.ErrRefused)
	case class == process.T4 || class >= process.T2 && value(state, "route_evidence") == "required":
		return fmt.Errorf("%w: Jig closes a %s with the records of its route, which Reel does not write", nodes.ErrRefused, class)
	}
	for _, name := range []string{"findings", "receipt"} {
		switch _, err := os.Lstat(filepath.Join(dir, name)); {
		case err == nil:
			return fmt.Errorf("%w: the task has a %s file of Jig", nodes.ErrRefused, name)
		case !errors.Is(err, fs.ErrNotExist):
			return err
		}
	}
	return nil
}
