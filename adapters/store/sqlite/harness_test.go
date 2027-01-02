package sqlite

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/fapost-reel/reel/adapters/store/files"
	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/jigformat"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/process"
	"github.com/fapost-reel/reel/domain/process/processtest"
)

// stubTasks answers for any task as a T1 whose brief is its id, of an issue where the id has its number.
type stubTasks struct{}

func (stubTasks) Check(string, nodes.NewTask) error     { return nil }
func (stubTasks) Create(string, nodes.NewTask) error    { return nil }
func (stubTasks) List(string) ([]nodes.TaskInfo, error) { return nil, nil }
func (stubTasks) Queue(string) (nodes.Queue, error)     { return nodes.Queue{}, nil }
func (stubTasks) Standing(string) (map[string]nodes.TaskStanding, error) {
	return nil, nil
}
func (stubTasks) Enqueue(string, string, int) error             { return nil }
func (stubTasks) CheckAll(string, []nodes.Queueing) error       { return nil }
func (stubTasks) EnqueueAll(string, []nodes.Queueing) error     { return nil }
func (stubTasks) Unstarted(string, string) error                { return nil }
func (stubTasks) SetNotesThrough(string, string, string) error  { return nil }
func (stubTasks) LinkSpec(string, string, string, string) error { return nil }
func (stubTasks) Abandon(string, string, string) error          { return nil }
func (stubTasks) MayAbandon(string, string) error               { return nil }
func (stubTasks) EditBrief(string, string, nodes.BriefEdit, string) ([]byte, []byte, error) {
	return nil, nil, nil
}
func (stubTasks) ReplaceBrief(string, string, []byte, string) error { return nil }
func (stubTasks) ChangeQueue(string, nodes.QueueChange) error       { return nil }
func (stubTasks) Prune(string, bool, *int64, []string) (nodes.Pruned, error) {
	return nodes.Pruned{}, nil
}
func (stubTasks) MayStart(string, string) error                                { return nil }
func (stubTasks) MayStartAside(string, string) error                           { return nil }
func (stubTasks) Close(string, string) error                                   { return nil }
func (stubTasks) Ready(string, string) error                                   { return nil }
func (stubTasks) Reopen(string, string) error                                  { return nil }
func (stubTasks) MayStartNew(string, nodes.NewTask) error                      { return nil }
func (stubTasks) MayFix(string, nodes.NewTask) error                           { return nil }
func (stubTasks) SetGate(string, string, nodes.GateRecord) error               { return nil }
func (stubTasks) SetClass(string, string, process.Class, string, string) error { return nil }
func (stubTasks) Read(_, id string) (nodes.TaskFiles, error) {
	issue := ""
	if strings.HasPrefix(id, "FP-") {
		issue = id
	}
	return nodes.TaskFiles{Brief: []byte("# " + id + "\n"), Class: process.T1, Issue: issue}, nil
}

type fixture struct {
	*testing.T
	ctx     context.Context
	dir     string
	store   *Store
	engine  *nodes.Engine
	project nodes.Project
}

// dataDir has a space in it, as the real one has.
func dataDir(t *testing.T) string {
	return filepath.Join(t.TempDir(), "Application Support", "Reel")
}

func engineOn(t *testing.T, dir string) (*Store, *nodes.Engine) {
	t.Helper()
	s, err := Open(context.Background(), dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return s, &nodes.Engine{
		Store: s, Content: files.New(dir), Tasks: stubTasks{},
		Version: "reel-test", Source: processtest.New(), Now: time.Now,
	}
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	f := &fixture{T: t, ctx: context.Background(), dir: dataDir(t)}
	f.store, f.engine = engineOn(t, f.dir)
	p, err := f.engine.AddProject(f.ctx, "/work/app")
	f.must(err)
	f.project = p
	f.must(f.engine.SetTrust(f.ctx, p.ID, "", true))
	f.must(f.engine.SetAutopilot(f.ctx, p.ID, nodes.Free))
	return f
}

func (f *fixture) must(err error) {
	f.Helper()
	if err != nil {
		f.Fatal(err)
	}
}

func (f *fixture) manual(task string) nodes.Run {
	f.Helper()
	r, err := f.engine.StartManual(f.ctx, f.project.ID, task, "abc")
	f.must(err)
	return r
}

func (f *fixture) limit(project string, n int) {
	f.Helper()
	f.must(f.engine.SetParallel(f.ctx, project, n))
}

// auto starts an autopilot run in the project with the given number of tasks at a time.
func (f *fixture) auto(task string, limit int) (nodes.Run, error) {
	f.limit(f.project.ID, limit)
	return f.engine.StartAutopilot(f.ctx, f.project.ID, task, "abc", "/work/trees/"+task)
}

func (f *fixture) read(fn func(nodes.Tx) error) {
	f.Helper()
	f.must(f.store.Read(f.ctx, fn))
}

func (f *fixture) node(run string) (n nodes.Node) {
	f.Helper()
	f.read(func(tx nodes.Tx) error {
		list, err := tx.Nodes(run)
		if err == nil {
			n = list[len(list)-1]
		}
		return err
	})
	return n
}

func (f *fixture) claim(run string) nodes.Attempt {
	f.Helper()
	a, err := f.engine.Claim(f.ctx, f.node(run).ID)
	f.must(err)
	return a
}

func output(kind artifacts.Kind) executors.Result {
	return executors.Result{Status: executors.Completed, Kind: kind, Artifact: artifact(kind, string(kind))}
}

// artifact is a content that passes the form check of its kind.
func artifact(kind artifacts.Kind, title string) []byte {
	text := "# " + title + "\n"
	if kind == artifacts.Verification {
		text = "---\nresult: passed\njudged: 1\n---\n" + text + "## Judged\n\n- proven | the brief | go test\n"
	}
	if kind == artifacts.Change || kind == artifacts.Knowledge {
		hash := strings.Repeat("0", 40)
		out, err := artifacts.EncodeChange(artifacts.ChangeContent{Summary: text, Base: hash, Tree: hash, Patch: text})
		if err != nil {
			panic(err)
		}
		return out
	}
	if kind == artifacts.PullRequest {
		out, err := artifacts.EncodePullRequest(artifacts.PullRequestContent{URL: "https://example.invalid/pull/1", Number: 1, Branch: "b", Commit: strings.Repeat("0", 40)})
		if err != nil {
			panic(err)
		}
		return out
	}
	return []byte(text)
}

func (stubTasks) WriteReview(string, string, []jigformat.LedgerFinding, *jigformat.Receipt) ([]string, error) {
	return nil, nil
}
func (stubTasks) LastFinding(string, string) (int, error)                  { return 0, nil }
func (stubTasks) Ledgers(string) (map[string][]jigformat.LedgerRow, error) { return nil, nil }

func (stubTasks) IssuePattern(string) (jigformat.IssuePattern, error) {
	return jigformat.IssuePattern{}, nil
}
