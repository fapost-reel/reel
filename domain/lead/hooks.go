package lead

import (
	"context"

	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/process"
)

// hooks tells the request the project's scripts of the stage's gate and what a person set aside of
// them, as the team's file at the run's base commit has them. A stage without a gate is told nothing.
func (l *Leader) hooks(ctx context.Context, run nodes.Run, stage process.Stage, req *executors.Request) error {
	gate := stage.Gate()
	if gate == "" {
		return nil
	}
	team, err := l.Engine.Team(ctx, run.Project, run.BaseCommit)
	if err != nil || !team.HasHooks() {
		return err
	}
	var waived []nodes.Waiver
	if err := l.Engine.Store.Read(ctx, func(tx nodes.Tx) (err error) {
		waived, err = nodes.Waivers(tx, run)
		return err
	}); err != nil {
		return err
	}
	// The sent work names every refusal that was set aside, at whatever gate.
	if gate == "ship" {
		for _, w := range waived {
			req.Run.Waived = append(req.Run.Waived, "hooks."+w.Gate+" "+w.Path+": "+w.Reason)
		}
	}
	paths := team.Scripts(gate)
	// A verification is told every script even with none of its own: it names a change of one.
	if len(paths) == 0 && gate != "ready" {
		return nil
	}
	hooks := &executors.Hooks{Gate: gate, Paths: paths, All: team.AllScripts(), Waived: map[string]string{}}
	hooks.Limit, hooks.Shown, hooks.Note = team.HookTimeout()
	for _, w := range waived {
		if w.Gate == gate {
			hooks.Waived[w.Path] = w.Reason
		}
	}
	if hooks.Documents, err = l.Engine.Documents(ctx, run.ID); err != nil {
		return err
	}
	req.Hooks = hooks
	return nil
}

// scripted are the checks of a verification whose project has scripts and no profile that checks
// anything, nil for one without scripts.
func (l *Leader) scripted(ctx context.Context, run nodes.Run) (*executors.Checks, error) {
	team, err := l.Engine.Team(ctx, run.Project, run.BaseCommit)
	if err != nil || !team.HasHooks() {
		return nil, err
	}
	return &executors.Checks{Profiles: []string{"generic"}, FullRun: "local"}, nil
}
