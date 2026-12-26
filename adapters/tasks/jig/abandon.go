package jig

import (
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/fapost-reel/reel/domain/jigformat"
	"github.com/fapost-reel/reel/domain/nodes"
)

// Abandon gives up a task, as "jig task abandon <id> --reason" does: the same lines of its state,
// under the claim of Jig's revision. It does not do what Jig does beside them for a task of a
// specification, its roadmap, and refuses that one. The task's folder stays.
func (a Tasks) Abandon(root, id, reason string) error {
	day := a.Now().Format(time.DateOnly)
	ttl, err := busyTTL(root)
	if err != nil {
		return err
	}
	refuse := func(dir string, state *jigformat.Flat) error {
		brief, err := os.ReadFile(filepath.Join(dir, briefFile))
		if err != nil {
			return notFound(err)
		}
		spec, conflict := jigformat.SpecLink(brief)
		switch status := value(state, "status"); {
		case status != "active" && status != "ready":
			return fmt.Errorf("%w: the status of %s is %q in Jig", nodes.ErrRefused, id, status)
		case value(state, "branch") != "" && value(state, "base_commit") != "":
			return fmt.Errorf("%w: %s was started in Jig on the branch %s: finish it there", nodes.ErrRefused, id, value(state, "branch"))
		case a.holder(root, id, ttl) != nil:
			return fmt.Errorf("%w: a session of Jig works on %s: wait until it has finished, then try again", nodes.ErrRefused, id)
		case spec != "" || conflict:
			return fmt.Errorf("%w: %s is linked to a specification, whose roadmap changes with it: run `jig task abandon %s --reason <why>`", nodes.ErrRefused, id, id)
		}
		state.Delete("moved_to")
		return nil
	}
	return a.restate(root, id, "abandoned", refuse, [2]string{"abandoned_at", day}, [2]string{"abandoned_reason", reason})
}
