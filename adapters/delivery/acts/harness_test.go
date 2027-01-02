package acts_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/fapost-reel/reel/adapters/delivery/acts"
	"github.com/fapost-reel/reel/adapters/store/files"
	"github.com/fapost-reel/reel/adapters/store/sqlite"
	jig "github.com/fapost-reel/reel/adapters/tasks/jig"
	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/journal"
	"github.com/fapost-reel/reel/domain/lead"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/process"
	"github.com/fapost-reel/reel/domain/process/processtest"
	"github.com/fapost-reel/reel/domain/reach"
)

// fixable is the process of these tests with a route for a small fix.
func fixable() *processtest.Source {
	source := processtest.New()
	source.Proc.Routes[process.T0] = processtest.Route(process.T0)
	return source
}

// machine starts manual runs as the leader does, from a commit that stands.
type machine struct {
	engine *nodes.Engine
	start  func(ctx context.Context, project, task string) (nodes.Run, error)
}

func (m *machine) StartManual(ctx context.Context, project, task string) (nodes.Run, error) {
	if m.start != nil {
		return m.start(ctx, project, task)
	}
	return m.engine.StartManual(ctx, project, task, "abc")
}

// StartFix does as the leader does, but for the network and the tree.
func (m *machine) StartFix(ctx context.Context, project string, task nodes.NewTask, existing bool, hold func() func()) (nodes.Run, error) {
	defer hold()()
	if !existing {
		if err := m.engine.CreateFix(ctx, project, task); err != nil {
			return nodes.Run{}, err
		}
	}
	chosen, err := m.engine.PrepareFix(ctx, project, task.ID, "abc")
	if err != nil {
		return nodes.Run{}, err
	}
	return m.engine.StartFix(ctx, project, task.ID, chosen, filepath.Join(os.TempDir(), "reel-fix", task.ID), nodes.Begun{Level: reach.Merge})
}

func (m *machine) StartNew(context.Context, string, nodes.NewTask) (nodes.Run, error) {
	return nodes.Run{}, nil
}

func (m *machine) StartAside(context.Context, string, lead.Aside) (nodes.Run, error) {
	return nodes.Run{}, nil
}

func (m *machine) ContinueOnFresh(context.Context, string, func() func()) (nodes.Run, error) {
	return nodes.Run{}, nodes.ErrRefused
}

func (m *machine) Stands(context.Context, string) error { return nil }

type fixture struct {
	*testing.T
	ctx, agent context.Context
	root       string
	store      *sqlite.Store
	engine     *nodes.Engine
	machine    *machine
	acts       *acts.Acts
	project    string
}

// newFixture is the real records and Jig's real files of a project.
func newFixture(t *testing.T) *fixture {
	t.Helper()
	ctx := context.Background()
	data, root := filepath.Join(t.TempDir(), "data"), t.TempDir()
	if err := os.MkdirAll(data, 0o700); err != nil {
		t.Fatal(err)
	}
	store, err := sqlite.Open(ctx, data)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	engine := &nodes.Engine{Version: "reel-test", Store: store, Content: files.New(data),
		Tasks: jig.Tasks{Now: time.Now}, Source: fixable(), Now: time.Now}
	p, err := engine.AddProject(ctx, root)
	if err != nil {
		t.Fatal(err)
	}
	if err := engine.SetTrust(ctx, p.ID, "", true); err != nil {
		t.Fatal(err)
	}
	m := &machine{engine: engine}
	return &fixture{T: t, ctx: ctx, agent: nodes.As(ctx, journal.Who{Actor: journal.Agent, Conversation: "c-1", Client: "claude-code"}),
		root: root, store: store, engine: engine, machine: m, acts: acts.New(engine, m, ""), project: p.ID}
}

func (f *fixture) must(err error) {
	f.Helper()
	if err != nil {
		f.Fatal(err)
	}
}

func (f *fixture) file(ctx context.Context, ids ...string) {
	f.Helper()
	var batch []nodes.Filed
	for _, id := range ids {
		batch = append(batch, nodes.Filed{Task: nodes.NewTask{ID: id, Title: "Task " + id, Goal: "Do " + id + ".", Class: process.T1}, Priority: 2})
	}
	f.must(f.acts.File(ctx, f.project, batch))
}

func (f *fixture) events() (list []journal.Event) {
	f.Helper()
	f.must(f.store.Read(f.ctx, func(tx nodes.Tx) (err error) { list, err = tx.Events(0, 0); return err }))
	return list
}

func (f *fixture) runs(task string) (list []nodes.Run) {
	f.Helper()
	f.must(f.store.Read(f.ctx, func(tx nodes.Tx) (err error) {
		list, err = tx.Runs(nodes.RunFilter{Project: f.project, Task: task})
		return err
	}))
	return list
}

func (f *fixture) named(run string) (at acts.Named) {
	f.Helper()
	f.must(f.store.Read(f.ctx, func(tx nodes.Tx) error {
		r, err := tx.Run(run)
		if err != nil {
			return err
		}
		at, err = acts.StopOf(tx, r)
		return err
	}))
	return at
}

// finished is the result of the first stage of the route.
func finished() executors.Result {
	return executors.Result{Status: executors.Completed, Kind: artifacts.Specification, Artifact: []byte("# specification\n")}
}

// claim takes the next attempt of the run's last node and starts it.
func (f *fixture) claim(run string) nodes.Attempt {
	f.Helper()
	var node string
	f.must(f.store.Read(f.ctx, func(tx nodes.Tx) error {
		list, err := tx.Nodes(run)
		if err == nil {
			node = list[len(list)-1].ID
		}
		return err
	}))
	a, err := f.engine.Claim(f.ctx, node)
	f.must(err)
	f.must(f.engine.Started(f.ctx, a.ID))
	return a
}
