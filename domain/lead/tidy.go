package lead

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/process"
	"github.com/fapost-reel/reel/domain/workspace"
)

// tidy cleans up after a run that has ended: the tree of an autopilot run that completed, or the
// main checkout after a manual one.
func (l *Leader) tidy(ctx context.Context, id string) {
	l.tidying.Lock()
	defer l.tidying.Unlock()
	var run nodes.Run
	err := l.Engine.Store.Read(ctx, func(tx nodes.Tx) (err error) {
		run, err = tx.Run(id)
		return err
	})
	switch {
	case err != nil:
		l.log().Error("an ended run cannot be read", "run", id, "error", err)
	case run.InCheckout():
		l.checkout(ctx, run.Project)
	// A run that another replaced may have left its tree behind, see unused.
	case run.Status == nodes.RunCompleted || run.Status == nodes.RunSuperseded:
		l.removeTrees(ctx, false)
	}
}

// sweep does at a start what an earlier daemon may not have done.
func (l *Leader) sweep(ctx context.Context) {
	l.tidying.Lock()
	defer l.tidying.Unlock()
	l.removeTrees(ctx, true)
	var projects []nodes.Project
	err := l.Engine.Store.Read(ctx, func(tx nodes.Tx) (err error) {
		projects, err = tx.Projects()
		return err
	})
	if err != nil {
		l.log().Error("the projects cannot be read", "error", err)
		return
	}
	for _, p := range projects {
		l.checkout(ctx, p.ID)
	}
}

// removeTrees removes the trees whose run completed. A run that failed or was cancelled leaves its
// tree to be looked at. With orphans, at a start and before anything new is led, a tree of no run
// goes too. The tree of a dialog or of a script is never taken here: it goes only after its processes are
// proved gone.
func (l *Leader) removeTrees(ctx context.Context, orphans bool) {
	trees, err := l.Trees.List(ctx)
	if err != nil {
		l.log().Error("the trees cannot be listed", "error", err)
		return
	}
	var runs []nodes.Run
	err = l.Engine.Store.Read(ctx, func(tx nodes.Tx) (err error) {
		runs, err = tx.Runs(nodes.RunFilter{})
		return err
	})
	if err != nil {
		l.log().Error("the runs cannot be read", "error", err)
		return
	}
	for _, tree := range trees {
		if !strings.HasPrefix(tree.Run, executors.ConversationPrefix) && !strings.HasPrefix(tree.Run, workspace.ScriptPrefix) && l.unused(tree, runs, orphans) {
			if err := l.Trees.Remove(ctx, tree); err != nil {
				l.log().Error("a tree could not be removed", "tree", tree.Path, "error", err)
			}
		}
	}
}

// sweepDialogs removes what an earlier daemon left of its dialogs, those it has a tree of and those
// it has only a state directory of: first every process is stopped, then the state goes, then the
// tree. A failure keeps the rest of that one for the next start.
func (l *Leader) sweepDialogs(ctx context.Context) {
	l.tidying.Lock()
	defer l.tidying.Unlock()
	trees, err := l.Trees.List(ctx)
	if err != nil {
		l.log().Error("the trees cannot be listed", "error", err)
	}
	// By name; one with no tree has an empty one.
	left := map[string]workspace.Tree{}
	for _, tree := range trees {
		if strings.HasPrefix(tree.Run, executors.ConversationPrefix) {
			left[tree.Run] = tree
		}
	}
	var talkers []executors.Talker
	for _, runtime := range l.Runtimes {
		talker, ok := runtime.(executors.Talker)
		if !ok {
			continue
		}
		talkers = append(talkers, talker)
		names, err := talker.Left(ctx)
		if err != nil {
			l.log().Error("what dialogs left cannot be listed", "error", err)
		}
		for _, name := range names {
			if _, listed := left[name]; !listed {
				left[name] = workspace.Tree{}
			}
		}
	}
	open := l.leftOpen()
	for name, tree := range left {
		err := l.Sandbox.Stop(ctx, name)
		for _, talker := range talkers {
			// Only a conversation that was to keep what was said is asked for it, before it is discarded.
			if m, keep := open[name]; keep && err == nil {
				memory, failed := talker.Remember(ctx, name)
				if why := l.store(ctx, m.project, m, memory, failed); why != "" {
					l.log().Warn("what was said in a lost conversation is not kept", "dialog", name, "reason", why)
				}
			}
			if err == nil {
				err = talker.Discard(ctx, name)
			}
		}
		if err == nil && tree.Path != "" {
			err = l.Trees.Remove(ctx, tree)
		}
		if err != nil {
			l.log().Error("what a dialog left could not be removed", "dialog", name, "error", err)
		} else if m, keep := open[name]; keep {
			l.forgetOpen(m.project, name)
		}
	}
}

// unused reports whether nothing needs a tree. Runs come oldest first, and a run that was replaced
// for another class shares its tree with the one that replaced it.
func (l *Leader) unused(tree workspace.Tree, runs []nodes.Run, orphans bool) bool {
	var last nodes.RunStatus
	for _, r := range runs {
		if !samePath(r.Tree, tree.Path) {
			continue
		}
		if !r.Status.Finished() {
			return false
		}
		last = r.Status
		// A run that writes the notes again, or continues on a newer commit, has a tree of its own, and
		// nothing of this one is used.
		if r.Status == nodes.RunSuperseded && movedOn(r, runs) {
			last = nodes.RunCompleted
		}
	}
	return last == nodes.RunCompleted || last == "" && orphans
}

// movedOn reports whether the run that replaced r works in another tree.
func movedOn(r nodes.Run, runs []nodes.Run) bool {
	return slices.ContainsFunc(runs, func(x nodes.Run) bool { return x.Previous == r.ID && !samePath(x.Tree, r.Tree) })
}

// samePath compares two names of a directory, by their real paths too: a tree is removed on the
// strength of it.
func samePath(a, b string) bool {
	real := func(p string) string {
		if r, err := filepath.EvalSymlinks(p); err == nil {
			return r
		}
		return filepath.Clean(p)
	}
	return real(a) == real(b)
}

// checkout settles the main checkout of a project after its newest manual run, unless that run
// goes on or is settled. An older one has nothing to say about the files any more.
func (l *Leader) checkout(ctx context.Context, project string) {
	var run nodes.Run
	var root string
	var settled, continued bool
	err := l.Engine.Store.Read(ctx, func(tx nodes.Tx) error {
		p, err := tx.Project(project)
		if err != nil {
			return err
		}
		root = p.Path
		runs, err := tx.Runs(nodes.RunFilter{Project: project})
		if err != nil {
			return err
		}
		for _, r := range runs {
			if r.InCheckout() {
				run = r
			}
		}
		if run.ID == "" {
			return nil
		}
		said, err := tx.RunEvents(nodes.EventFilter{Run: run.ID, Types: []string{nodes.CheckoutRestored, nodes.CheckoutLeft}, Limit: 1})
		if settled = len(said) > 0; err != nil {
			return err
		}
		continued, err = nodes.ContinuedOnFresh(tx, run.ID)
		return err
	})
	if err != nil {
		l.log().Error("the last manual run cannot be read", "project", project, "error", err)
		return
	}
	// A run replaced for another class goes on over the same files. One continued on a newer commit
	// took them to a tree of its own.
	if run.ID == "" || settled || !run.Status.Finished() || run.Status == nodes.RunSuperseded && !continued {
		return
	}
	restored, reason, err := l.settle(ctx, run, root)
	// A daemon that stops says nothing: the next start looks again.
	if err == nil && ctx.Err() == nil {
		err = l.Engine.Checkout(ctx, run.ID, restored, reason)
	}
	if err != nil {
		l.log().Error("the checkout was not settled", "run", run.ID, "error", err)
	}
}

// settle takes back what a run that sent its work, or that was continued elsewhere, wrote into the
// checkout, and says how the checkout is left.
func (l *Leader) settle(ctx context.Context, run nodes.Run, root string) (restored bool, reason string, err error) {
	paths, err := l.Trees.Changes(ctx, root)
	if err != nil {
		return false, "", err
	}
	if len(paths) == 0 {
		return true, "the checkout has no changes", nil
	}
	left := func(why string) (bool, string, error) { return false, why + ": " + named(paths), nil }
	var patch []byte
	var sent artifacts.PullRequestContent
	var shipped bool
	switch run.Status {
	case nodes.RunCompleted:
		if patch, sent, shipped, err = l.sent(ctx, run); err == nil && !shipped {
			return left("the run sent nothing, so what it changed stays")
		}
	// Only one continued on a newer commit is settled.
	case nodes.RunSuperseded:
		patch, err = l.carried(ctx, run)
	default:
		return left("the run is " + string(run.Status) + ", so what it changed stays")
	}
	if err != nil {
		return false, "", err
	}
	// On another commit the patch may be part of the history by now, and taking it out would undo it.
	head, err := l.Head(ctx, root)
	if err != nil {
		return false, "", err
	}
	if head != run.BaseCommit {
		return left("the checkout is at another commit than the run started from, so nothing was touched")
	}
	unsent := sent.LeftOut
	// Where the work is now, which how far the run went decides.
	var where string
	switch {
	case !shipped:
		where = "the run that continues it has them in a tree of its own"
	case sent.Local:
		where = "they are in the local branch " + sent.Branch
	case sent.Number == 0:
		where = "they are in the branch " + sent.Branch + " on " + l.Outbox.Words(ctx, root).Service
	default:
		where = "they are in the " + l.Outbox.Words(ctx, root).Request
	}
	switch err := l.Trees.Restore(ctx, root, patch, unsent); {
	case errors.Is(err, workspace.ErrBusy):
		return left("a file the run wrote was changed since, so nothing was touched")
	case err != nil && ctx.Err() != nil:
		return false, "", err
	case err != nil:
		return left(fmt.Sprintf("the changes could not be taken back (%v)", err))
	}
	if len(unsent) > 0 {
		return false, "Reel took its changes back, " + where + "; these new files were not sent and stay: " + named(unsent), nil
	}
	return true, "Reel took its changes back, " + where, nil
}

// carried is the patch of the last change of a run, which the run that continues it took along.
func (l *Leader) carried(ctx context.Context, run nodes.Run) ([]byte, error) {
	var change artifacts.Envelope
	err := l.Engine.Store.Read(ctx, func(tx nodes.Tx) error {
		list, err := tx.Nodes(run.ID)
		for _, n := range list {
			if n.Output == "" {
				continue
			}
			a, err := tx.Artifact(n.Output)
			if err != nil {
				return err
			}
			if a.Kind == artifacts.Change {
				change = a
			}
		}
		return err
	})
	if err != nil {
		return nil, err
	}
	content, err := l.Engine.Content.Get(ctx, change.Digest)
	if err != nil {
		return nil, err
	}
	parsed, err := artifacts.ParseChange(content)
	return []byte(parsed.Patch), err
}

// sent is the patch of what a run sent: that of consolidation, which holds the change too, or of
// the change when the route has none, and what ship says of where it went. A run whose route has
// no ship sent nothing.
func (l *Leader) sent(ctx context.Context, run nodes.Run) (patch []byte, sent artifacts.PullRequestContent, shipped bool, err error) {
	if _, at := run.Route.Stage(process.Ship); at < 0 {
		return nil, sent, false, nil
	}
	var change, knowledge, pull artifacts.Envelope
	err = l.Engine.Store.Read(ctx, func(tx nodes.Tx) error {
		list, err := tx.Nodes(run.ID)
		if err != nil {
			return err
		}
		// Those of this run alone: the task's earlier runs have artifacts of their own.
		for _, n := range list {
			if n.Output == "" {
				continue
			}
			a, err := tx.Artifact(n.Output)
			if err != nil {
				return err
			}
			switch a.Kind {
			case artifacts.Change:
				change = a
			case artifacts.Knowledge:
				knowledge = a
			case artifacts.PullRequest:
				pull = a
			}
		}
		return nil
	})
	if err != nil || pull.ID == "" {
		return nil, sent, false, err
	}
	content, err := l.Engine.Content.Get(ctx, pull.Digest)
	if err != nil {
		return nil, sent, false, err
	}
	if sent, err = artifacts.ParsePullRequest(content); err != nil {
		return nil, sent, false, err
	}
	from := knowledge
	if from.ID == "" {
		from = change
	}
	if content, err = l.Engine.Content.Get(ctx, from.Digest); err != nil {
		return nil, sent, false, err
	}
	parsed, err := artifacts.ParseChange(content)
	return []byte(parsed.Patch), sent, true, err
}

// named lists paths for a reason, and counts those past a hundred.
func named(paths []string) string {
	paths = slices.Clone(paths)
	slices.Sort(paths)
	if more := len(paths) - 100; more > 0 {
		return fmt.Sprintf("%s and %d more", strings.Join(paths[:100], ", "), more)
	}
	return strings.Join(paths, ", ")
}
