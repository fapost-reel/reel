package lead

import (
	"context"
	"fmt"
	"maps"
	"path"
	"slices"
	"sync"
	"time"

	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/forge"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/reach"
)

// fetchWait is how long a look at a pause waits for the copy of the default branch.
const fetchWait = 15 * time.Second

// MainState is how sure what is said of the default branch is.
type MainState string

const (
	MainKnown MainState = "known"
	// MainSilent and MainUnasked: the forge did not answer, or could not be asked. What is said, if
	// anything, is of the copy as it was.
	MainSilent   MainState = "silent"
	MainUnasked  MainState = "unasked"
	MainLevel    MainState = "level"
	MainNoOrigin MainState = "no_origin"
	MainFetching MainState = "fetching"
	MainUnknown  MainState = "unknown"
)

// Main is what the default branch holds that a run does not.
type Main struct {
	State MainState
	// Compared says that a copy of the branch was compared, and Commits that are not in the run were
	// counted. At is when that copy was fetched, zero where nobody wrote it down.
	Compared bool
	Commits  int
	At       time.Time
}

// Listed are names, when they are known.
type Listed struct {
	Known bool
	Names []string
}

// Changes is what changed around a paused run.
type Changes struct {
	// Stop is the number of the event by which the run began to wait.
	Stop int64
	Main Main
	// Untouched says that the run has changed no file, so nothing of its own is held against main.
	Untouched bool
	// Same are the files changed both by the run and on main, Documents those the run was given that
	// main holds otherwise now.
	Same, Documents Listed
	// Files is how the run's files stand beside how the pause found them, Changed those that differ,
	// none named where there were too many to keep.
	Files   Files
	Changed []string
}

// Changes looks at what changed around a run that is paused. It writes nothing of the run and stops
// nothing of it, and what cannot be learned is unknown.
func (l *Leader) Changes(ctx context.Context, run string) (Changes, error) {
	if !l.swept.Load() {
		return Changes{}, fmt.Errorf("%w: Reel is still starting: ask again in a moment", nodes.ErrRefused)
	}
	at, err := l.pausedAt(ctx, run)
	if err != nil {
		return Changes{}, err
	}
	// The note of the pause comes first: a look that went ahead of it would say that nothing was kept.
	l.mu.Lock()
	noting := l.noting[run] == at.stop
	l.mu.Unlock()
	if noting || at.stop > l.followed.Load() {
		l.keepFiles(ctx, run)
	}
	out, err := l.inTree(ctx, lookChanges, run, l.pausedAt, l.lookAtPause)
	if err != nil {
		return Changes{}, err
	}
	seen, _ := out.(Changes)
	return seen, nil
}

func (l *Leader) pausedAt(ctx context.Context, id string) (at standing, err error) {
	err = l.Engine.Store.Read(ctx, func(tx nodes.Tx) (err error) {
		if at.run, err = tx.Run(id); err != nil {
			return err
		}
		if at.stop, err = nodes.PauseAt(tx, at.run); err == nil && at.stop == 0 {
			err = fmt.Errorf("%w: the run is not paused", nodes.ErrRefused)
		}
		return err
	})
	return at, err
}

// note has the files of a run taken down where the event by which it began to wait is that of a pause.
func (l *Leader) note(ctx context.Context, run string, stop int64) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.noting[run] = stop
	l.wg.Go(func() {
		l.keepFiles(ctx, run)
		l.mu.Lock()
		defer l.mu.Unlock()
		if l.noting[run] == stop {
			delete(l.noting, run)
		}
	})
}

// keepFiles writes down what the files of a paused run are, once for a pause, so that a later look can
// say what changed during it. What cannot be read is not written.
func (l *Leader) keepFiles(ctx context.Context, run string) {
	// A run that waits for something else, or has moved on, has nothing to take down.
	_, _ = l.inTree(ctx, lookNote, run, l.pausedAt, func(ctx context.Context, at standing) any {
		kept := false
		err := l.Engine.Store.Read(ctx, func(tx nodes.Tx) (err error) {
			_, kept, err = nodes.FilesAt(tx, run, at.stop)
			return err
		})
		if err != nil || kept {
			return nil
		}
		listing, ok := l.listFiles(ctx, at.run)
		if !ok {
			return nil
		}
		err = l.Engine.KeepFiles(ctx, run, nodes.PausedFiles{Stop: at.stop, Tree: listing.Tree, Files: listing.Files})
		if err != nil && ctx.Err() == nil {
			l.log().Warn("the files of a paused run could not be noted", "run", run, "error", err)
		}
		return nil
	})
}

// listFiles lists the tree of a run by whichever runtime keeps trees: the run may have no attempt yet,
// and its last may be of a stage that has none. Nothing is read beside a process that may write there.
func (l *Leader) listFiles(ctx context.Context, run nodes.Run) (executors.Listing, bool) {
	if l.lookProcess(ctx, run.ID) != ProcessEnded {
		return executors.Listing{}, false
	}
	for _, name := range slices.Sorted(maps.Keys(l.Runtimes)) {
		lister, ok := l.Runtimes[name].(executors.Lister)
		if !ok {
			continue
		}
		// Under the run's own name: what runs is stopped by that mark, which no attempt has.
		listing, err := lister.TreeFiles(ctx, executors.Request{Attempt: run.ID, Tree: run.Tree, BaseCommit: run.BaseCommit})
		if err != nil && ctx.Err() == nil {
			l.log().Warn("the files of a paused run cannot be listed", "run", run.ID, "error", err)
		}
		return listing, err == nil && ctx.Err() == nil
	}
	return executors.Listing{}, false
}

// lookAtPause answers each question on its own: an error makes what it was asked of unknown and
// nothing else.
func (l *Leader) lookAtPause(ctx context.Context, at standing) any {
	out := Changes{Stop: at.stop, Main: Main{State: MainUnknown}, Files: FilesUnknown}
	var project nodes.Project
	var noted nodes.PausedFiles
	var kept bool
	documents := map[string]string{}
	err := l.Engine.Store.Read(ctx, func(tx nodes.Tx) (err error) {
		if project, err = tx.Project(at.run.Project); err != nil {
			return err
		}
		if noted, kept, err = nodes.FilesAt(tx, at.run.ID, at.stop); err != nil {
			return err
		}
		given, err := nodes.GivenDocuments(tx, at.run)
		for _, g := range given {
			// A linked file may be named by a longer way than the commit has it.
			documents[path.Clean(g.Path)] = g.Object
		}
		return err
	})
	if err != nil {
		l.log().Error("what a paused run has cannot be read", "run", at.run.ID, "error", err)
		return out
	}
	if !kept {
		out.Files = FilesUnkept
	}
	out.Documents.Known = len(documents) == 0
	out.Untouched = kept && !noted.Unnamed && len(noted.Files) == 0

	// The files are read beside the wait for the fetch, which costs them nothing.
	var reading sync.WaitGroup
	if kept {
		reading.Go(func() { out.Files, out.Changed = l.filesSince(ctx, at.run, noted) })
	}
	l.lookAtMain(ctx, &out, at.run, project, documents, noted, kept)
	reading.Wait()
	return out
}

// lookAtMain fills in what the default branch holds that the run does not.
func (l *Leader) lookAtMain(ctx context.Context, out *Changes, run nodes.Run, project nodes.Project,
	documents map[string]string, noted nodes.PausedFiles, kept bool) {
	// At the level Commit nothing leaves the machine, so nothing is fetched and no copy is read.
	if level, _ := reach.Effective(run.Reach, project.Reach); level == reach.Commit {
		out.Main.State = MainLevel
		return
	}
	if l.Bases == nil {
		return
	}
	fetch := l.fetchMain(project)
	state, under := MainKnown, false
	select {
	case <-fetch.done:
		if fetch.err != nil {
			state = MainUnasked
			if kind := executors.FailureOf(fetch.err).Kind; kind == executors.Network || kind == executors.Timeout {
				state = MainSilent
			}
		}
	case <-time.After(fetchWait):
		state, under = MainSilent, true
	case <-ctx.Done():
		return
	}
	since, err := l.Bases.Since(ctx, project.Path, run.BaseCommit, documents)
	switch {
	// What was cut off says nothing.
	case ctx.Err() != nil:
	case err != nil:
		l.log().Warn("a paused run cannot be held against the default branch", "run", run.ID, "error", err)
	case since.NoRepository:
		out.Main.State = MainNoOrigin
	case !since.Copy && under:
		out.Main.State = MainFetching
	case !since.Copy:
		if state != MainKnown {
			out.Main.State = state
		}
	default:
		out.against(state, since, noted, kept)
	}
}

// against fills in what the copy of the default branch says, however old it is.
func (out *Changes) against(state MainState, since forge.Since, noted nodes.PausedFiles, kept bool) {
	if len(since.Documents) > 0 || !out.Documents.Known {
		out.Documents = Listed{Known: true, Names: since.Documents}
	}
	// Without a history in common nothing is counted.
	if !since.Related {
		if state != MainKnown {
			out.Main.State = state
		}
		return
	}
	out.Main = Main{State: state, Compared: true, Commits: since.Commits, At: since.At}
	if !kept || noted.Unnamed {
		return
	}
	out.Same.Known = true
	for _, name := range since.Files {
		if _, mine := noted.Files[name]; mine {
			out.Same.Names = append(out.Same.Names, name)
		}
	}
}

// filesSince is how the files of a run stand beside how its pause found them.
func (l *Leader) filesSince(ctx context.Context, run nodes.Run, noted nodes.PausedFiles) (Files, []string) {
	listing, ok := l.listFiles(ctx, run)
	if !ok {
		return FilesUnknown, nil
	}
	if listing.Tree == noted.Tree {
		return FilesSame, nil
	}
	if noted.Unnamed {
		return FilesDifferent, nil
	}
	var changed []string
	for name, now := range listing.Files {
		if noted.Files[name] != now {
			changed = append(changed, name)
		}
	}
	// One that is as the base has it again is listed no more.
	for name := range noted.Files {
		if _, listed := listing.Files[name]; !listed {
			changed = append(changed, name)
		}
	}
	slices.Sort(changed)
	return FilesDifferent, changed
}

// fetching is one fetch of a project's default branch that looks asked for. err is read after done.
type fetching struct {
	done chan struct{}
	err  error
}

// fetchMain fetches the default branch of a project, or joins the fetch under way. It goes on by
// itself, by its own limit, whoever stops waiting for it, and ends with the daemon.
func (l *Leader) fetchMain(p nodes.Project) *fetching {
	l.mu.Lock()
	defer l.mu.Unlock()
	if f := l.fetches[p.ID]; f != nil {
		return f
	}
	f := &fetching{done: make(chan struct{})}
	if l.looksClosed {
		f.err = fmt.Errorf("%w: Reel is stopping", nodes.ErrRefused)
		close(f.done)
		return f
	}
	l.fetches[p.ID] = f
	life := l.life
	l.wg.Go(func() {
		_, f.err = l.Bases.Fresh(life, p.Path, p.Account)
		l.mu.Lock()
		delete(l.fetches, p.ID)
		l.mu.Unlock()
		close(f.done)
	})
	return f
}
