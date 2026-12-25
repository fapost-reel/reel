package lead

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"strings"
	"sync"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/process"
	"github.com/fapost-reel/reel/domain/workspace"
)

// Talk starts a conversation about a new task of the project: an agent in a copy of the project at
// the checkout's commit, on the executor that judges a task's class. No task, run or node is made.
// ctx bounds the start; the conversation lasts until it is closed.
func (l *Leader) Talk(ctx context.Context, project, opening string) (executors.Conversation, error) {
	if !l.swept.Load() {
		return nil, errors.New("Reel is still starting. Try again in a moment.")
	}
	// It becomes a file that the agent reads and sends on.
	if kinds := artifacts.FindSecrets([]byte(opening)); len(kinds) > 0 {
		return nil, fmt.Errorf("The form holds what looks like a secret (%s). Take it out, then try again.", strings.Join(kinds, ", "))
	}
	var p nodes.Project
	err := l.Engine.Store.Read(ctx, func(tx nodes.Tx) (err error) {
		p, err = tx.Project(project)
		return err
	})
	if err != nil {
		return nil, err
	}
	commit, err := l.Head(ctx, p.Path)
	if err != nil {
		return nil, err
	}
	proc, err := l.Engine.Process(ctx, project, commit)
	if err != nil {
		return nil, err
	}
	if len(proc.Unclassed.Stages) == 0 {
		return nil, errors.New("the process has no classify stage to take the agent from")
	}
	executor := proc.Unclassed.Stages[0].Executor
	talker, ok := l.Runtimes[executor.Runtime].(executors.Talker)
	if !ok {
		return nil, fmt.Errorf("the runtime %s of the classify stage cannot hold a conversation: choose another for that stage in .reel/process.yaml", executor.Runtime)
	}
	// In the way of a stop from before its copy is made until it is closed.
	leave := l.Engine.Enter(nodes.Work{Kind: nodes.WorkDialog, Project: project})
	talking := false
	defer func() {
		if !talking {
			leave()
		}
	}()
	name := executors.ConversationPrefix + rand.Text()
	tree, err := l.Trees.Create(ctx, name, p.Path, p.Path, commit, nil)
	if err != nil {
		return nil, err
	}
	started, err := talker.Talk(ctx, executors.Talk{
		Attempt: name, Executor: executor, Tree: tree.Path,
		Instruction: process.Dialog(), Opening: []byte(opening), Check: l.checkDraft(project),
	})
	if err != nil {
		// The tree stays where a process may still work in it: the next start deals with it.
		if !errors.Is(err, workspace.ErrAlive) {
			l.removeDialogTree(context.WithoutCancel(ctx), tree)
		}
		return nil, err
	}
	if err := l.Engine.DialogStarted(context.WithoutCancel(ctx), project); err != nil {
		l.log().Error("a dialog could not be journalled", "project", project, "error", err)
	}
	talking = true
	return &dialog{Conversation: started, leader: l, project: project, tree: tree, leave: leave}, nil
}

func (l *Leader) removeDialogTree(ctx context.Context, tree workspace.Tree) {
	if err := l.Trees.Remove(ctx, tree); err != nil {
		l.log().Error("a tree could not be removed", "tree", tree.Path, "error", err)
	}
}

// checkDraft says why the agent's brief cannot fill the form, counting only what the agent can
// mend: an id that is taken or odd is the person's to change there.
func (l *Leader) checkDraft(project string) func(context.Context, []byte) error {
	return func(ctx context.Context, content []byte) error {
		d, err := nodes.ParseDraft(content)
		if err != nil {
			return err
		}
		if kinds := artifacts.FindSecrets([]byte(d.ID + "\n" + d.Title + "\n" + d.Goal)); len(kinds) > 0 {
			return fmt.Errorf("the brief holds what looks like a secret (%s): take it out", strings.Join(kinds, ", "))
		}
		return errors.Join(mendable(l.Engine.CheckTask(ctx, project, nodes.NewTask{ID: d.ID, Title: d.Title, Goal: d.Goal}))...)
	}
}

// mendable are those of joined reasons that say the title or the goal will not do.
func mendable(err error) (out []error) {
	if joined, ok := err.(interface{ Unwrap() []error }); ok {
		for _, one := range joined.Unwrap() {
			out = append(out, mendable(one)...)
		}
		return out
	}
	if errors.Is(err, nodes.ErrInvalidTask) && !errors.Is(err, nodes.ErrInvalidID) {
		out = append(out, err)
	}
	return out
}

// dialog is a runtime's conversation with the tree it has.
type dialog struct {
	executors.Conversation
	leader  *Leader
	project string
	tree    workspace.Tree
	mu      sync.Mutex
	closed  bool
	// leave counts the conversation out of the way of a stop.
	leave func()
	// journalled says that the journal has its end.
	journalled bool
}

// Close ends the conversation, and only after its processes are proved gone removes the tree. The
// cleaning does not end with ctx: a person who closed the page waits for none of it.
func (d *dialog) Close(ctx context.Context) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.closed {
		return nil
	}
	// Also when a process could not be stopped: the next start of the daemon is what cleans up.
	defer d.leave()
	ctx = context.WithoutCancel(ctx)
	how := d.how()
	err := d.Conversation.Close(ctx)
	if err != nil {
		// The next start of the daemon cleans up.
		how = "not cleaned up"
	}
	if !d.journalled {
		d.journalled = true
		if err := d.leader.Engine.DialogEnded(ctx, d.project, how); err != nil {
			d.leader.log().Error("a dialog could not be journalled", "project", d.project, "error", err)
		}
	}
	if err != nil {
		return err
	}
	d.closed = true
	d.leader.removeDialogTree(ctx, d.tree)
	return nil
}

// how the conversation stands as it is closed, with nothing of what was said.
func (d *dialog) how() string {
	select {
	case <-d.Done():
	default:
		return "closed"
	}
	switch result, err := d.Result(); {
	case err != nil:
		return "brief not taken"
	case result == nil:
		return "ended without a brief"
	}
	return "brief written"
}
