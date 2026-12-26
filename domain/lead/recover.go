package lead

import (
	"context"

	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/nodes"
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
		if !sandboxed {
			return nodes.Proof{}
		}
		if err := l.Sandbox.Stop(ctx, a.ID); err != nil {
			l.log().Error("a process of a lost attempt may still run", "attempt", a.ID, "error", err)
			return nodes.Proof{}
		}
		gone = append(gone, a)
		// The scripts of Reel's own stage are processes of the sandbox and are stopped as any, but that
		// none is left proves nothing of what it sent.
		if a.Requested.Runtime == executors.Reel {
			return nodes.Proof{}
		}
		return nodes.Proof{ProcessStopped: true, CleanTree: l.clean(ctx, run, a)}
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

// clean reports whether the tree of a lost attempt is as the attempt found it. It is asked only
// when a repeat could depend on it. Whatever cannot be known is not clean.
func (l *Leader) clean(ctx context.Context, run nodes.Run, a nodes.Attempt) bool {
	if run.Mode != nodes.AutopilotFree {
		return false
	}
	var node nodes.Node
	err := l.Engine.Store.Read(ctx, func(tx nodes.Tx) (err error) {
		node, err = tx.Node(a.Node)
		return err
	})
	if stage, _ := run.Route.Stage(node.Stage); err != nil || stage.ActsOutside {
		return false
	}
	same, known := l.asFound(ctx, run, node, a)
	return same && known
}

// asFound compares the tree of a run with what the lost attempt recorded of it before it began. Not
// known where it recorded nothing, or the tree cannot be named now. No process of a lost attempt of
// the tree may still run.
func (l *Leader) asFound(ctx context.Context, run nodes.Run, node nodes.Node, a nodes.Attempt) (same, known bool) {
	salvager, ok := l.Runtimes[a.Requested.Runtime].(executors.Salvager)
	if !ok {
		return false, false
	}
	var saw string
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
		return false, false
	}
	now, err := salvager.TreeHash(ctx, executors.Request{
		Attempt: a.ID, Executor: node.Executor, Stage: node.Stage, Tree: run.Tree, BaseCommit: run.BaseCommit,
	})
	if err != nil {
		l.log().Error("the tree of a lost attempt cannot be named", "attempt", a.ID, "error", err)
		return false, false
	}
	return now == saw, true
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
