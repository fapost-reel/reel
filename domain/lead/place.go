package lead

// Where the checks of a project run is decided here, in one order: a person's "this Mac" asks
// nothing; then the signs of the commit; then the container Docker shows. It is asked before a run
// starts, so that nothing is spent on a task whose checks have nowhere to run, and at each attempt.

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/settings"
	"github.com/fapost-reel/reel/domain/verify"
	"github.com/fapost-reel/reel/domain/workspace"
)

const inSettings = "in the project's settings"

// besideAnother is why a Reel with ChecksClosed runs no check in a container.
const besideAnother = "this Reel stands beside the one that carries the work, and runs no checks in a container: the two would share its databases and projects"

// checkable says whether Reel runs any check of a project with these settings.
func checkable(team settings.Team) bool { return checking(team.Profiles) }

// checking says whether one of the profiles checks anything: generic does not.
func checking(profiles []string) bool {
	return slices.ContainsFunc(profiles, func(name string) bool { return name != "generic" })
}

// place is where the checks of a project run for a run from the commit. An error that wraps
// nodes.ErrRefused says why they cannot run there yet, with the place they are to run in; another one
// that nothing is known.
func (l *Leader) place(ctx context.Context, p nodes.Project, commit string) (executors.Place, error) {
	var here executors.Place
	if p.CheckPlace == nodes.PlaceMac {
		return here, nil
	}
	there := executors.Place{Kind: verify.InContainer}
	chosen := p.CheckPlace == nodes.PlaceContainer
	if chosen {
		there.Digest = p.PlaceDigest
	}
	refused := func(format string, args ...any) (executors.Place, error) {
		return there, fmt.Errorf("%w: "+format, append([]any{nodes.ErrRefused}, args...)...)
	}
	signs, err := l.Engine.Source.Signs(ctx, p.Path, commit)
	if err != nil {
		return here, fmt.Errorf("whether the project lives in a container is not known: %w", err)
	}
	if signs != "" {
		there.Digest = ""
		there.Why = "the project lives in a container that Reel cannot run checks in yet: " + signs +
			". Choose this Mac for its checks " + inSettings
		return refused("%s", there.Why)
	}
	var c workspace.Container
	var found bool
	folder := realPath(p.Path)
	if l.Containers != nil {
		c, found, err = l.Containers.Find(ctx, folder)
	}
	switch {
	case ctx.Err() != nil:
		return here, ctx.Err()
	case err != nil:
		// A project Devilbox is known to hold does not go to this Mac behind the person's back.
		shared, failed := l.sharedFolder(ctx)
		if failed != nil {
			return here, failed
		}
		if !chosen && !within(shared, folder) {
			return here, nil
		}
		why := "Docker does not answer: start Docker"
		if !errors.Is(err, workspace.ErrDockerSilent) {
			why = err.Error()
		}
		return refused("%s, or choose this Mac %s", why, inSettings)
	case !found && chosen:
		return refused("no container shares the project's folder any more: start Devilbox, or choose this Mac %s", inSettings)
	case !found:
		// Docker answers, and the Devilbox that held the project is gone.
		shared, failed := l.sharedFolder(ctx)
		if failed != nil {
			return here, failed
		}
		if within(shared, folder) {
			return refused("Devilbox shared the project's folder, and no container does now: start Devilbox, or choose this Mac %s", inSettings)
		}
		return here, nil
	}
	if err := l.Engine.SawShared(ctx, c.Shares()); err != nil {
		return here, err
	}
	switch {
	case l.ChecksClosed:
		// Said to the attempt too, which else goes by the digest of an earlier yes.
		there.Digest, there.Why = "", besideAnother+". Choose this Mac for its checks "+inSettings
		return refused("%s", there.Why)
	case !chosen:
		return refused("the project lives in the container %s (Devilbox), and where its checks run is not chosen: choose %s", c.Name, inSettings)
	case c.Digest() != p.PlaceDigest:
		return refused("the container %s has changed since you allowed it: look at it and allow it again %s", c.Name, inSettings)
	case c.Socket:
		return refused("the container %s holds Docker's socket, which gives its code all of this Mac: take that mount away, or choose this Mac %s", c.Name, inSettings)
	case !c.Running:
		start := "docker start " + c.Name
		if c.StackDir != "" {
			start = "docker compose up -d in " + homeless(c.StackDir)
		}
		return refused("the container %s is not running: start it with %s, or choose this Mac %s", c.Name, start, inSettings)
	}
	return there, nil
}

func (l *Leader) sharedFolder(ctx context.Context) (folder string, err error) {
	err = l.Engine.Store.Read(ctx, func(tx nodes.Tx) error {
		m, err := tx.Machine()
		folder = m.SharedFolder
		return err
	})
	return folder, err
}

// within says whether folder is the shared one or lies in it, as both really lie.
func within(shared, folder string) bool {
	if shared == "" {
		return false
	}
	rel, err := filepath.Rel(realPath(shared), folder)
	return err == nil && filepath.IsLocal(rel)
}

// realPath is a path as it lies, or as it is written where that cannot be asked.
func realPath(at string) string {
	if real, err := filepath.EvalSymlinks(at); err == nil {
		return real
	}
	return at
}

// homeless writes the person's home folder as "~".
func homeless(at string) string {
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		if rest, ok := strings.CutPrefix(at, home); ok && (rest == "" || rest[0] == filepath.Separator) {
			return "~" + rest
		}
	}
	return at
}

// runsBeside is where the trees of a project's runs lie while its checks run in a container.
func runsBeside(project string) string {
	return filepath.Join(realPath(project)+".worktrees", workspace.Runs)
}

// PlaceView is what the settings of a project show of where its checks run.
type PlaceView struct {
	Choice nodes.CheckPlace
	// Signs say why the project is taken to live in a container that Reel cannot run checks in.
	Signs string
	// Silent says that Docker did not answer, Problem why what was found cannot be told.
	Silent  bool
	Problem string
	// Closed says why no container may be allowed here, "" where one may.
	Closed string
	// Known says that Devilbox was seen to share the project's folder before: without a choice no
	// check of it runs on this Mac.
	Known bool
	// Container is the one that shares the project's folder, nil where none was found.
	Container *workspace.Container
	// Trees is the folder the trees of the runs go to while the checks run in the container.
	Trees     string
	AllowedAt time.Time
	// Changed says that the container is not the one that was allowed, New which of its mounts, by
	// their target, it did not have then.
	Changed bool
	New     map[string]bool
	// Tampered are the files a check changed that nobody has looked at.
	Tampered []string
}

// LookPlace asks what the settings of a project show. It starts no git in a project that git is held
// off.
func (l *Leader) LookPlace(ctx context.Context, project string) (PlaceView, error) {
	p, err := l.project(ctx, project)
	if err != nil {
		return PlaceView{}, err
	}
	view := PlaceView{Choice: p.CheckPlace, Tampered: p.TamperedFiles(), Trees: runsBeside(p.Path)}
	if l.ChecksClosed {
		view.Closed = besideAnother
	}
	if len(view.Tampered) == 0 {
		// A project with no commit has no signs yet.
		if head, err := l.Head(ctx, p.Path); err == nil {
			if view.Signs, err = l.Engine.Source.Signs(ctx, p.Path, head); err != nil {
				view.Problem = "Whether the project lives in a container of another kind is not known: " + err.Error()
			}
		}
	}
	shared, err := l.sharedFolder(ctx)
	if err != nil {
		return view, err
	}
	view.Known = within(shared, realPath(p.Path))
	if l.Containers == nil {
		return view, nil
	}
	c, found, err := l.Containers.Find(ctx, realPath(p.Path))
	switch {
	case errors.Is(err, workspace.ErrDockerSilent):
		view.Silent = true
	case err != nil:
		view.Problem = err.Error()
	case found:
		view.Container = &c
		if err := l.Engine.SawShared(ctx, c.Shares()); err != nil {
			return view, err
		}
	}
	consent, ok := p.Consent()
	if !ok || p.CheckPlace != nodes.PlaceContainer {
		return view, nil
	}
	view.AllowedAt = consent.At
	if view.Container != nil && c.Digest() != p.PlaceDigest {
		view.Changed, view.New = true, map[string]bool{}
		for _, m := range c.Mounts {
			view.New[m.Target] = !slices.Contains(consent.Mounts, m)
		}
	}
	return view, nil
}

// AllowPlace is a person's yes to the container whose digest they were shown. It is looked up again:
// one that is another by now is not allowed.
func (l *Leader) AllowPlace(ctx context.Context, project, digest string) error {
	p, err := l.project(ctx, project)
	if err != nil {
		return err
	}
	if l.ChecksClosed {
		return fmt.Errorf("%w: %s", nodes.ErrRefused, besideAnother)
	}
	if l.Containers == nil {
		return fmt.Errorf("%w: this Reel runs no checks in a container", nodes.ErrRefused)
	}
	c, found, err := l.Containers.Find(ctx, realPath(p.Path))
	switch {
	case errors.Is(err, workspace.ErrDockerSilent):
		return fmt.Errorf("%w: Docker does not answer: start Docker, then allow it", nodes.ErrRefused)
	case err != nil:
		return fmt.Errorf("%w: %w", nodes.ErrRefused, err)
	case !found:
		return fmt.Errorf("%w: no container shares the project's folder any more", nodes.ErrRefused)
	case c.Digest() != digest:
		return fmt.Errorf("%w: the container is not the one you were shown: look at it again", nodes.ErrRefused)
	case c.Socket:
		return fmt.Errorf("%w: the container holds Docker's socket, which gives its code all of this Mac", nodes.ErrRefused)
	case !c.Running:
		return fmt.Errorf("%w: the container is not running: start it, then allow it", nodes.ErrRefused)
	}
	if err := l.Engine.SawShared(ctx, c.Shares()); err != nil {
		return err
	}
	return l.Engine.AllowContainer(ctx, project, c)
}

func (l *Leader) project(ctx context.Context, id string) (p nodes.Project, err error) {
	err = l.Engine.Store.Read(ctx, func(tx nodes.Tx) error {
		p, err = tx.Project(id)
		return err
	})
	return p, err
}
