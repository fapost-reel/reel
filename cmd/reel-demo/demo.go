package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/fapost-reel/reel/adapters/delivery/daemon"
	"github.com/fapost-reel/reel/adapters/project/git"
	"github.com/fapost-reel/reel/adapters/store/files"
	"github.com/fapost-reel/reel/adapters/store/sqlite"
	jig "github.com/fapost-reel/reel/adapters/tasks/jig"
	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/executors/executorstest"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/process"
	"github.com/fapost-reel/reel/internal/buildinfo"
)

// demo leads runs through the engine, one step at a time.
type demo struct {
	ctx    context.Context
	engine *nodes.Engine
	store  nodes.Store
	dir    string
	delay  time.Duration
	out    io.Writer
	// pulls is how many pull requests were made up: each has a number of its own, as on a forge.
	pulls int
}

// repository is a project of the demo and the commit its runs start from.
type repository struct {
	nodes.Project
	commit string
}

// play fills the data directory at dir.
func play(ctx context.Context, dir string, delay time.Duration, out io.Writer) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	store, err := sqlite.Open(ctx, dir)
	if err != nil {
		return err
	}
	defer store.Close()
	var projects []nodes.Project
	if err := store.Read(ctx, func(tx nodes.Tx) (err error) {
		projects, err = tx.Projects()
		return err
	}); err != nil {
		return err
	}
	if len(projects) > 0 {
		return fmt.Errorf("%s has projects already; give the demo an empty directory", dir)
	}
	if err := mark(ctx, dir); err != nil {
		return err
	}
	d := &demo{ctx: ctx, store: store, dir: dir, delay: delay, out: out, engine: &nodes.Engine{
		Version: buildinfo.Version(), Store: store, Content: files.New(dir),
		Tasks: jig.Tasks{Now: time.Now}, Source: git.Source{}, Now: time.Now,
	}}
	fmt.Fprintf(out, "Watch with `reel serve --data %s`.\n", dir)
	shop, err := d.repository("shop")
	if err != nil {
		return err
	}
	notes, err := d.repository("notes")
	if err != nil {
		return err
	}
	// Its own route of T4 has no design, so a task judged T4 cannot start there. That of T1 goes on
	// outside Reel.
	bookshelf, err := d.repository("bookshelf", file{".ai/config.yaml", "task.issue_pattern: '[A-Z]+-[0-9]+'\n"}, file{".reel/process.yaml", `schema: 1
routes:
  T1: [analyze, implement, verify, consolidate, ship, team-review, qa]
  T4: [analyze, implement, verify, consolidate, ship]
stages:
  team-review: {signal: approved}
  qa: {signal: person}
`})
	if err != nil {
		return err
	}
	garden, err := d.repository("garden")
	if err != nil {
		return err
	}
	for _, scene := range []func() error{
		func() error { return d.cutTwice(garden) },
		func() error { return d.leftOpen(garden) },
		func() error { return d.brokeLater(garden) },
		func() error { return d.notStarted(garden) },
		func() error { return d.askedAndAnswered(shop) },
		func() error { return d.leftRunning(shop) },
		func() error { return d.leftAsking(shop) },
		func() error { return d.failedTwice(shop) },
		func() error { return d.decidedByItself(shop) },
		func() error { return d.lost(shop) },
		func() error { return d.waitingToSend(shop) },
		func() error { return d.failedReview(shop) },
		func() error { return d.notProven(shop) },
		func() error { return d.atGate(shop) },
		func() error { return d.atGateAgain(shop) },
		func() error { return d.atGateCritical(shop) },
		// What can come of a conversation about a step.
		func() error { return d.agreedAtGate() },
		func() error { return d.agreedWhileRunning() },
		func() error { return d.brokenOff(shop) },
		func() error { return d.suspended(notes) },
		func() error { return d.redElsewhere(bookshelf) },
		func() error { return d.continuedOnFresh(bookshelf) },
		func() error { return d.classAsked(bookshelf) },
		func() error { return d.classJudged(bookshelf) },
		func() error { return d.classWithoutRoute(bookshelf) },
		func() error { return d.waitingOutside(bookshelf) },
		func() error { return d.reviewUnread(bookshelf) },
		func() error { return d.cards(bookshelf) },
		func() error { return d.messages(shop, bookshelf) },
		func() error { return d.askedToReview(bookshelf) },
		d.unanswered,
	} {
		if err := scene(); err != nil {
			return err
		}
	}
	fmt.Fprintln(out, "Done.")
	return nil
}

// mark says that the directory holds a demo, so that no daemon carries its runs out. One that runs
// there already and started without the mark would lead them with real agents.
func mark(ctx context.Context, dir string) error {
	path := filepath.Join(dir, daemon.DemoMark)
	if _, err := os.Stat(path); err == nil {
		return nil
	}
	if _, err := daemon.Connect(dir).Open(ctx); err == nil {
		return fmt.Errorf("a Reel runs on %s and would carry the demo's runs out: stop it, run the demo, then `reel serve` again", dir)
	}
	return os.WriteFile(path, nil, 0o600)
}

// pause lets a person see one step before the next.
func (d *demo) pause() error {
	select {
	case <-d.ctx.Done():
		return d.ctx.Err()
	case <-time.After(d.delay):
		return nil
	}
}

// file is one a repository of the demo starts with.
type file struct{ path, content string }

// repository makes a git repository under the data directory and adds it as a project the person
// trusts.
func (d *demo) repository(name string, more ...file) (repository, error) {
	r, err := d.added(name, more...)
	if err != nil {
		return r, err
	}
	return r, d.engine.SetTrust(d.ctx, r.ID, "", true)
}

// unanswered adds the projects nothing begins in: one that waits for the answer and one with a no.
func (d *demo) unanswered() error {
	for _, name := range []string{"newcomer", "stranger"} {
		r, err := d.added(name)
		if err == nil {
			err = d.task(r, "greet", "Greet the reader", process.T1)
		}
		if err == nil && name == "stranger" {
			err = d.engine.SetTrust(d.ctx, r.ID, "", false)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// added makes the repository and the project, about which nobody has answered yet.
func (d *demo) added(name string, more ...file) (repository, error) {
	root := filepath.Join(d.dir, "projects", name)
	if err := os.MkdirAll(root, 0o700); err != nil {
		return repository{}, err
	}
	readme := filepath.Join(root, "README.md")
	if err := os.WriteFile(readme, []byte("# "+name+"\n\nA project of reel-demo.\n"), 0o600); err != nil {
		return repository{}, err
	}
	// A task is refused where git would take its files into a commit.
	if err := os.WriteFile(filepath.Join(root, ".gitignore"), []byte(".ai/workspace\n.ai/runtime\n"), 0o600); err != nil {
		return repository{}, err
	}
	added := []string{"add", "README.md", ".gitignore"}
	for _, f := range more {
		path := filepath.Join(root, f.path)
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			return repository{}, err
		}
		if err := os.WriteFile(path, []byte(f.content), 0o600); err != nil {
			return repository{}, err
		}
		added = append(added, f.path)
	}
	var commit string
	for _, args := range [][]string{
		{"init", "-q", "-b", "main"}, added, {"commit", "-q", "-m", "start"}, {"rev-parse", "HEAD"},
	} {
		cmd := exec.CommandContext(d.ctx, "git", append([]string{"-C", root}, args...)...)
		// Nothing of the person's: no name, no signing, no hooks.
		cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=/dev/null",
			"GIT_AUTHOR_NAME=reel-demo", "GIT_AUTHOR_EMAIL=demo@example.invalid",
			"GIT_COMMITTER_NAME=reel-demo", "GIT_COMMITTER_EMAIL=demo@example.invalid"}
		out, err := cmd.Output()
		if err != nil {
			var exit *exec.ExitError
			if errors.As(err, &exit) {
				return repository{}, fmt.Errorf("git %s: %w: %s", args[0], err, exit.Stderr)
			}
			return repository{}, fmt.Errorf("git %s: %w", args[0], err)
		}
		commit = strings.TrimSpace(string(out))
	}
	p, err := d.engine.AddProject(d.ctx, root)
	return repository{p, commit}, err
}

func (d *demo) task(r repository, id, title string, class process.Class) error {
	fmt.Fprintf(d.out, "%s: %s\n", filepath.Base(r.Path), title)
	if err := d.pause(); err != nil {
		return err
	}
	return d.engine.CreateTask(d.ctx, r.ID, nodes.NewTask{ID: id, Title: title, Goal: title + ".", Class: class})
}

// unjudged is a task as the form files it: with no class, which the run's first stage judges.
func (d *demo) unjudged(r repository, id, title, goal string) error {
	fmt.Fprintf(d.out, "%s: %s\n", filepath.Base(r.Path), title)
	if err := d.pause(); err != nil {
		return err
	}
	return d.engine.CreateTask(d.ctx, r.ID, nodes.NewTask{ID: id, Title: title, Goal: goal})
}

// successor is the run that replaced a run.
func (d *demo) successor(run nodes.Run) (id string, err error) {
	err = d.store.Read(d.ctx, func(tx nodes.Tx) (err error) {
		id, err = nodes.Successor(tx, run)
		return err
	})
	if err == nil && id == "" {
		err = fmt.Errorf("the run of %s was not replaced", run.Task)
	}
	return id, err
}

// auto starts an autopilot run with the switch in the given position.
func (d *demo) auto(r repository, mode nodes.Switch, id, title string) (nodes.Run, error) {
	return d.autoClass(r, mode, id, title, process.T1)
}

func (d *demo) autoClass(r repository, mode nodes.Switch, id, title string, class process.Class) (nodes.Run, error) {
	if err := d.task(r, id, title, class); err != nil {
		return nodes.Run{}, err
	}
	return d.start(r, mode, id)
}

// start starts an autopilot run of a task that is filed.
func (d *demo) start(r repository, mode nodes.Switch, id string) (nodes.Run, error) {
	if err := d.engine.SetAutopilot(d.ctx, r.ID, mode); err != nil {
		return nodes.Run{}, err
	}
	// The demo leaves several runs of a project running or waiting.
	if err := d.engine.SetParallel(d.ctx, r.ID, 10); err != nil {
		return nodes.Run{}, err
	}
	return d.engine.StartAutopilot(d.ctx, r.ID, id, r.commit, filepath.Join(d.dir, "trees", id))
}

// node is the one a run is at.
func (d *demo) node(run string) (n nodes.Node, err error) {
	err = d.store.Read(d.ctx, func(tx nodes.Tx) error {
		list, err := tx.Nodes(run)
		if err == nil && len(list) == 0 {
			err = nodes.ErrNotFound
		}
		if err == nil {
			n = list[len(list)-1]
		}
		return err
	})
	return n, err
}

// attempt starts an attempt at the node a run is at and lets the fake runtime work at it. A nil
// result leaves it running.
func (d *demo) attempt(run string, result *executors.Result, says ...string) error {
	n, err := d.node(run)
	if err != nil {
		return err
	}
	if err := d.pause(); err != nil {
		return err
	}
	a, err := d.engine.Claim(d.ctx, n.ID)
	if err != nil {
		return err
	}
	runtime := executorstest.Runtime{Script: func(executors.Request) executors.Result {
		if result == nil {
			return executors.Result{}
		}
		return *result
	}}
	execution, err := runtime.Start(d.ctx, executors.Request{Executor: n.Executor, Stage: n.Stage})
	if err != nil {
		return err
	}
	if err := d.engine.Started(d.ctx, a.ID); err != nil {
		return err
	}
	record := func(e executors.Event) error {
		if err := d.pause(); err != nil {
			return err
		}
		return d.engine.Record(d.ctx, a.ID, e)
	}
	for e := range execution.Observe() {
		if err := record(e); err != nil {
			return err
		}
	}
	for _, text := range says {
		if err := record(executors.Event{Type: "text", Message: text}); err != nil {
			return err
		}
	}
	if result == nil {
		return nil
	}
	if err := d.pause(); err != nil {
		return err
	}
	ended, err := execution.Result(d.ctx)
	if err != nil {
		return err
	}
	return d.engine.Finish(d.ctx, a.ID, ended)
}
