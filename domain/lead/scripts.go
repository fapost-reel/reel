package lead

import (
	"context"
	"errors"
	"fmt"

	"github.com/fapost-reel/reel/domain/hooks"
	"github.com/fapost-reel/reel/domain/nodes"
)

// ProjectScripts is what a project's default branch declares of its scripts.
type ProjectScripts struct {
	// Commit is where it was read.
	Commit string
	// Found says that there is a list; Problem why it cannot be taken, with what to put right.
	Found   bool
	Problem string
	Set     hooks.Set
}

// plan is what would run of it at a moment.
func (p ProjectScripts) plan(moment string) nodes.ScriptPlan {
	out := nodes.ScriptPlan{Moment: moment, Commit: p.Commit, Digest: p.Set.Digest, Problem: p.Problem}
	for _, h := range p.Set.Hooks {
		if h.Moment != moment {
			continue
		}
		out.Scripts = append(out.Scripts, nodes.ScriptEntry{Run: h.Run, Timeout: h.Timeout, Ask: h.Ask})
	}
	return out
}

// read reads the scripts from the default branch as the forge has it in this very call.
func (l *Leader) read(ctx context.Context, p nodes.Project) (ProjectScripts, error) {
	tip, err := l.Bases.Fresh(ctx, p.Path, p.Account)
	if err != nil {
		return ProjectScripts{}, err
	}
	set, found, err := l.HookFiles.Hooks(ctx, p.Path, tip)
	if errors.Is(err, hooks.ErrInvalid) {
		return ProjectScripts{Commit: tip, Found: true, Problem: err.Error()}, nil
	}
	if err != nil {
		return ProjectScripts{}, err
	}
	return ProjectScripts{Commit: tip, Found: found, Set: set}, nil
}

func refusedScripts(why string) error { return fmt.Errorf("%w: %s", nodes.ErrRefused, why) }

const noScripts = "this Reel runs no script of a project"

// ReadScripts reads the scripts from the default branch as the forge has it now.
func (l *Leader) ReadScripts(ctx context.Context, project string) (ProjectScripts, error) {
	if l.HookFiles == nil || l.Bases == nil {
		return ProjectScripts{}, refusedScripts(noScripts)
	}
	var p nodes.Project
	if err := l.Engine.Store.Read(ctx, func(tx nodes.Tx) (err error) {
		p, err = tx.Project(project)
		return err
	}); err != nil {
		return ProjectScripts{}, err
	}
	return l.read(ctx, p)
}

// AllowScripts is a person's yes to the list and files the digest names, which the default branch has to
// hold still: a page that was left open shows another text.
func (l *Leader) AllowScripts(ctx context.Context, project, digest string) error {
	now, err := l.ReadScripts(ctx, project)
	if err != nil {
		return err
	}
	if !now.Found || now.Problem != "" || now.Set.Digest != digest {
		return refusedScripts("the scripts have changed since they were shown, so nothing was allowed; read them again")
	}
	return l.Engine.AllowScripts(ctx, project, digest)
}

// AskScript is a person's Run or Run again of a script of a run, with the text of the default
// branch as it is now. It is refused while a process of an earlier start runs or nobody can tell.
func (l *Leader) AskScript(ctx context.Context, project, run, path string, seq int64) error {
	if !l.runsAfter() {
		return refusedScripts(noScripts)
	}
	// The path may stand under each moment: the number of the state says which.
	var s nodes.Script
	for _, moment := range nodes.ScriptMoments {
		r, err := l.recordsOf(ctx, run, moment)
		if err != nil {
			return err
		}
		if r.run.Project != project {
			return nodes.ErrNotFound
		}
		if one, ok := r.scripts.Of(path); ok && one.Seq == seq {
			s = one
		}
	}
	if s.Path == "" {
		return refusedScripts("the script has moved on since this was shown, so nothing was done")
	}
	for _, id := range s.Tried {
		if alive, err := l.Scripts.Alive(ctx, id); alive || err != nil {
			return refusedScripts("a process of an earlier start may still run, so it is not started again")
		}
	}
	read, err := l.ReadScripts(ctx, project)
	switch {
	case err != nil:
		return err
	case read.Problem != "":
		return refusedScripts(read.Problem)
	}
	return l.Engine.AskScript(ctx, run, path, seq, read.plan(s.Moment))
}
