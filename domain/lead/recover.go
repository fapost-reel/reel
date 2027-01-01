package lead

import (
	"cmp"
	"context"
	"errors"
	"slices"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/workspace"
)

// recover deals with what an earlier daemon left, before anything is claimed: every attempt still
// active was lost, and so may the cleaning after a run have been.
func (l *Leader) recover(ctx context.Context) error {
	// A sandbox that cannot show what it finds proves nothing about what is gone.
	sandboxed := true
	if err := l.Sandbox.Check(ctx); err != nil {
		l.log().Error("the sandbox does not work, so no lost process is proved stopped", "error", err)
		sandboxed = false
	}
	var gone []nodes.Attempt
	err := l.Engine.Recover(ctx, func(run nodes.Run, a nodes.Attempt) nodes.Proof {
		// Asked first: a change an earlier start kept means that its files may be half put back.
		kept := l.keptBefore(ctx, run, a)
		var unproven nodes.Proof
		if kept {
			unproven.Why = mixedFiles + "."
		}
		if !sandboxed {
			return unproven
		}
		if err := l.Sandbox.Stop(ctx, a.ID); err != nil {
			l.log().Error("a process of a lost attempt may still run", "attempt", a.ID, "error", err)
			return unproven
		}
		gone = append(gone, a)
		// The scripts of Reel's own stage are processes of the sandbox and are stopped as any, but that
		// none is left proves nothing of what it sent.
		if a.Requested.Runtime == executors.Reel {
			return nodes.Proof{}
		}
		clean, why := l.restart(ctx, run, a, kept)
		return nodes.Proof{ProcessStopped: true, CleanTree: clean, Why: why}
	})
	if err != nil {
		return err
	}
	// Before the sandbox is needed for anything: a conversation is over with the daemon that held it,
	// whether or not its processes can be looked for.
	l.breakTalks(ctx)
	for _, a := range gone {
		if salvager, ok := l.Runtimes[a.Requested.Runtime].(interface {
			Discard(context.Context, string) error
		}); ok {
			if err := salvager.Discard(ctx, a.ID); err != nil {
				l.log().Error("what a lost attempt left could not be removed", "attempt", a.ID, "error", err)
			}
		}
	}
	// Before the trees are swept: what a check of a lost attempt changed is compared while its tree
	// is there.
	l.CompareGuards(ctx)
	l.sweep(ctx)
	if l.Sockets != nil {
		if err := l.Sockets.Sweep(); err != nil {
			l.log().Error("what conversations left of their sockets cannot be removed", "error", err)
		}
	}
	if sandboxed {
		l.sweepDialogs(ctx)
		l.recoverScripts(ctx)
	}
	l.forget(ctx)
	return ctx.Err()
}

// breakTalks records as broken off every conversation that an earlier daemon left without an end.
func (l *Leader) breakTalks(ctx context.Context) {
	var open []nodes.OpenTalk
	if err := l.Engine.Store.Read(ctx, func(tx nodes.Tx) (err error) {
		open, err = nodes.OpenTalks(tx)
		return err
	}); err != nil {
		l.log().Error("the conversations left open cannot be read", "error", err)
		return
	}
	for _, o := range open {
		if err := l.Engine.TalkEnded(ctx, o.Run.ID, o.Talk.Name, nodes.TalkBroke, nil); err != nil {
			l.log().Error("the end of a conversation could not be written", "run", o.Run.ID, "error", err)
		}
	}
}

// mixedFiles is said of a tree whose change was kept by a start that did not finish with it.
const mixedFiles = "The files may be a mixture of where the stage began and its unfinished change, which is kept whole"

// keptBefore says whether an earlier start kept the change of a lost attempt.
func (l *Leader) keptBefore(ctx context.Context, run nodes.Run, a nodes.Attempt) (found bool) {
	if err := l.Engine.Store.Read(ctx, func(tx nodes.Tx) (err error) {
		_, _, found, err = nodes.KeptChange(tx, run.ID, a.ID)
		return err
	}); err != nil {
		l.log().Error("what was kept of a lost attempt cannot be read", "attempt", a.ID, "error", err)
	}
	return found
}

// restart says whether the tree of a lost attempt is as the attempt found it, after putting it there
// where a repeat is due: what differs is kept in the records first, and only once, since a tree that
// is half put back is not the change any more. why is for the person where it could not be done. The
// process of the attempt is proved gone.
func (l *Leader) restart(ctx context.Context, run nodes.Run, a nodes.Attempt, kept bool) (clean bool, why string) {
	var mixed string
	if kept {
		mixed = mixedFiles + "."
	}
	does, err := l.Engine.WouldDo(ctx, a.ID)
	if err != nil {
		l.log().Error("what comes of a lost attempt cannot be told", "attempt", a.ID, "error", err)
	}
	// Where the run waits anyway, the files are not looked at. One with no attempt left is closed without
	// stops, which is right only where nothing is lost with it: the files are compared.
	if does == nodes.Wait || does != nodes.Retry && kept {
		return false, mixed
	}
	var node nodes.Node
	if err := l.Engine.Store.Read(ctx, func(tx nodes.Tx) (err error) {
		node, err = tx.Node(a.Node)
		return err
	}); err != nil {
		return false, mixed
	}
	saw, now, known := l.treeName(ctx, run, node, a)
	switch {
	case !known:
		return false, mixed
	case now == saw:
		return true, ""
	case does != nodes.Retry:
		return false, mixed
	}
	own, err := l.ownTree(ctx, run)
	switch {
	case err != nil:
		l.log().Error("the trees cannot be listed", "error", err)
		return false, cmp.Or(mixed, "Reel could not check whether it made the tree of this run, so the files are left as they are.")
	case !own:
		return false, cmp.Or(mixed, "The files differ from what the stage found, in a tree Reel did not make, so they are left as they are.")
	}
	salvager := l.Runtimes[a.Requested.Runtime].(executors.Salvager)
	req := treeRequest(run, node, a)
	if !kept {
		err := l.keepUnfinished(ctx, salvager, req, now)
		// A person stopped or cancelled meanwhile: the files stay, and the engine says the rest.
		if errors.Is(err, nodes.ErrRefused) {
			return false, ""
		}
		if err != nil {
			l.log().Error("the unfinished change of a lost attempt cannot be kept", "attempt", a.ID, "error", cleared(err))
			return false, "The unfinished change could not be kept, so the files are left as they are and the stage was not repeated: " + told(err)
		}
	}
	failed := "The unfinished change is kept, but the files could not be put back to where the stage began"
	if kept {
		failed = mixedFiles + ": they could not be put back"
	}
	if err := salvager.PutBack(ctx, req, saw); err != nil {
		l.log().Error("the tree of a lost attempt cannot be put back", "attempt", a.ID, "error", cleared(err))
		// A failure leaves the files as they were, unless that failed too.
		if _, left, known := l.treeName(ctx, run, node, a); !known || left != now {
			failed = mixedFiles + ": they could not be put back"
		}
		return false, failed + ": " + told(err)
	}
	if same, known := l.asFound(ctx, run, node, a); !same || !known {
		return false, failed + "."
	}
	return true, ""
}

// keepUnfinished writes the unfinished change of a lost attempt into the records, where tree names
// the files as they are.
func (l *Leader) keepUnfinished(ctx context.Context, salvager executors.Salvager, req executors.Request, tree string) error {
	patch, err := salvager.Unfinished(ctx, req)
	if err != nil {
		return err
	}
	digest := ""
	if len(patch) > 0 {
		if digest, err = l.Engine.Content.Put(ctx, patch); err != nil {
			return err
		}
	}
	return l.Engine.KeepChange(ctx, req.Attempt, digest, tree)
}

// told is an error as a person reads it on the page: its first line, with no known secret.
func told(err error) string { return short(cleared(err)) }

// cleared is an error with no known secret: one of git may quote what it read.
func cleared(err error) error { return errors.New(string(artifacts.Redact([]byte(err.Error())))) }

// ownTree says whether Reel made the tree of a run. Files are written nowhere else.
func (l *Leader) ownTree(ctx context.Context, run nodes.Run) (bool, error) {
	trees, err := l.Trees.List(ctx)
	return slices.ContainsFunc(trees, func(t workspace.Tree) bool { return samePath(t.Path, run.Tree) }), err
}

func treeRequest(run nodes.Run, node nodes.Node, a nodes.Attempt) executors.Request {
	return executors.Request{Attempt: a.ID, Executor: node.Executor, Stage: node.Stage, Tree: run.Tree, BaseCommit: run.BaseCommit}
}

// asFound compares the tree of a run with what the lost attempt recorded of it before it began. Not
// known where it recorded nothing, or the tree cannot be named now. No process of a lost attempt of
// the tree may still run.
func (l *Leader) asFound(ctx context.Context, run nodes.Run, node nodes.Node, a nodes.Attempt) (same, known bool) {
	saw, now, known := l.treeName(ctx, run, node, a)
	return known && now == saw, known
}

// treeName is the name the lost attempt gave its tree before it began, and the name of the tree now.
func (l *Leader) treeName(ctx context.Context, run nodes.Run, node nodes.Node, a nodes.Attempt) (saw, now string, known bool) {
	salvager, ok := l.Runtimes[a.Requested.Runtime].(executors.Salvager)
	if !ok {
		return "", "", false
	}
	err := l.Engine.Store.Read(ctx, func(tx nodes.Tx) error {
		events, err := tx.RunEvents(nodes.EventFilter{Run: run.ID, Types: []string{"executor.tree"}})
		for _, e := range events {
			if e.Attempt == a.ID {
				saw = e.Reason
			}
		}
		return err
	})
	if err != nil || saw == "" {
		return "", "", false
	}
	now, err = salvager.TreeHash(ctx, treeRequest(run, node, a))
	if err != nil {
		l.log().Error("the tree of a lost attempt cannot be named", "attempt", a.ID, "error", cleared(err))
		return "", "", false
	}
	return saw, now, true
}

// CompareGuards has each runtime that runs checks in containers compare what it wrote down before them.
// A record stays until what it shows is kept and no process of its attempt is left.
func (l *Leader) CompareGuards(ctx context.Context) {
	for _, runtime := range l.Runtimes {
		if guarding, ok := runtime.(interface{ CompareGuards(context.Context) error }); ok {
			if err := guarding.CompareGuards(ctx); err != nil && ctx.Err() == nil {
				l.log().Error("what a check in a container may have changed cannot be compared", "error", err)
			}
		}
	}
}
