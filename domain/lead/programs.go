package lead

// A project may name the version of a program it needs. Whether a stage would find it is asked before a
// run starts, after where the checks run: what the change cannot mend is told before it costs anything.

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/settings"
	"github.com/fapost-reel/reel/domain/verify"
	"github.com/fapost-reel/reel/domain/workspace"
)

// howToMend says how a program comes to where a stage finds it. A version of the home folder that is
// allowed goes before any that is installed. No run is held for a Python, so none is mended here.
func howToMend(program string, tools []workspace.HomeTool) string {
	const place = inSettings + `, under "Tools in your home folder"`
	manager, of, name := "nvm", "nvm's", "node"
	if program == "php" {
		manager, of, name = "herd", "Herd's", "php"
	}
	if slices.ContainsFunc(tools, func(t workspace.HomeTool) bool { return t.Manager == manager }) {
		return "choose a newer version of " + of + " " + place + ", or take that choice back and use one of Homebrew's"
	}
	install := "install a newer one with `brew install " + name + "`, or `brew upgrade " + name + "` where Homebrew has one, or "
	// Herd's Composer stays closed, so a Mac with no other one has none for the manifest's check.
	if program == "php" {
		return install + "allow one of Herd's " + place + ", with Composer from `brew install composer`; nothing else there is read"
	}
	return install + "allow one of nvm's " + place + "; nothing else there is read"
}

// surroundings asks what of this Mac would stop a run from the commit, before anything is made for it: the
// tools of the home folder, where its checks run and the versions of the programs they need. contained says that
// the checks run in a container, programs is for nodes.Begun. What a person has to mend wraps nodes.ErrRefused.
func (l *Leader) surroundings(ctx context.Context, p nodes.Project, commit string, team settings.Team) (contained bool, programs string, err error) {
	tools, err := l.homeTools(p)
	if err != nil {
		return false, "", err
	}
	var where executors.Place
	if checkable(team) {
		if where, err = l.place(ctx, p, commit); err != nil {
			return false, "", err
		}
	}
	contained = where.Kind == verify.InContainer
	programs, err = l.programs(ctx, p, commit, team, tools, contained)
	return contained, programs, err
}

// programs is what a run from the commit is to say of the programs of other versions than the project
// asks for, "" for nothing. An error, which wraps nodes.ErrRefused, says why no run can pass its checks.
// What cannot be learnt holds no run. The sandbox is asked only where the project names a version, once
// for each program.
func (l *Leader) programs(ctx context.Context, p nodes.Project, commit string, team settings.Team, tools []workspace.HomeTool, contained bool) (string, error) {
	if l.Programs == nil {
		return "", nil
	}
	asked, err := l.Engine.Source.Programs(ctx, p.Path, commit, team.Profiles)
	if err != nil {
		l.log().Warn("what versions of programs a project asks for cannot be read", "project", p.Path, "error", err)
		return "", nil
	}
	var told, stops []string
	for _, of := range verify.ByProgram(asked) {
		program := of[0].Program
		said, found, err := l.Programs.ProgramVersion(ctx, program, tools)
		if err != nil {
			l.log().Warn("the version of a program is not known", "project", p.Path, "program", program, "error", err)
			continue
		}
		line, held := verify.Unmet(of, said, found, team.FullRun == "ci")
		if line != "" {
			told = append(told, line)
		}
		if held {
			stops = append(stops, line+": "+howToMend(program, tools))
		}
	}
	// In a container the checks have programs of its own; the agents alone use this Mac's.
	if len(stops) > 0 && !contained {
		return "", fmt.Errorf("%w: %s", nodes.ErrRefused, strings.Join(stops, "; "))
	}
	return strings.Join(told, "; "), nil
}
