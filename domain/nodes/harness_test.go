package nodes_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/jigformat"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/nodes/nodestest"
	"github.com/fapost-reel/reel/domain/process"
	"github.com/fapost-reel/reel/domain/process/processtest"
)

type contents map[string][]byte

func (c contents) Put(_ context.Context, b []byte) (string, error) {
	d := artifacts.Digest(b)
	c[d] = b
	return d, nil
}

func (c contents) Get(_ context.Context, d string) ([]byte, error) {
	if b, ok := c[d]; ok {
		return b, nil
	}
	return nil, nodes.ErrNotFound
}

type tasks map[string]nodes.TaskFiles

func (t tasks) SetGate(string, string, nodes.GateRecord) error { return nil }
func (t tasks) List(string) ([]nodes.TaskInfo, error)          { return nil, nil }
func (t tasks) Queue(string) (nodes.Queue, error)              { return nodes.Queue{}, nil }
func (t tasks) Standing(string) (map[string]nodes.TaskStanding, error) {
	return nil, nil
}
func (t tasks) Enqueue(string, string, int) error            { return nil }
func (t tasks) CheckAll(string, []nodes.Queueing) error      { return nil }
func (t tasks) EnqueueAll(string, []nodes.Queueing) error    { return nil }
func (t tasks) Unstarted(string, string) error               { return nil }
func (t tasks) SetNotesThrough(string, string, string) error { return nil }
func (t tasks) Abandon(string, string, string) error         { return nil }
func (t tasks) MayAbandon(string, string) error              { return nil }
func (t tasks) EditBrief(string, string, nodes.BriefEdit, string) ([]byte, []byte, error) {
	return nil, nil, nil
}
func (t tasks) ReplaceBrief(string, string, []byte, string) error { return nil }

// LinkSpec puts the line under the title, as the adapter does, over the brief that was read alone.
func (t tasks) LinkSpec(_, id, spec, expected string) error {
	f, ok := t[id]
	if !ok {
		return nodes.ErrNotFound
	}
	if artifacts.Digest(f.Brief) != expected {
		return nodes.ErrFileChanged
	}
	title, rest, _ := strings.Cut(string(f.Brief), "\n")
	f.Brief = []byte(title + "\n\nSpec: " + spec + "\n" + rest)
	t[id] = f
	return nil
}
func (t tasks) MayStart(string, string) error      { return nil }
func (t tasks) MayStartAside(string, string) error { return nil }
func (t tasks) MayFix(string, nodes.NewTask) error { return nil }
func (t tasks) MayStartNew(string, nodes.NewTask) error {
	return nil
}
func (t tasks) ChangeQueue(string, nodes.QueueChange) error {
	return nil
}
func (t tasks) Prune(string, bool, *int64, []string) (nodes.Pruned, error) {
	return nodes.Pruned{}, nil
}

func (t tasks) Check(_ string, n nodes.NewTask) error {
	if _, ok := t[n.ID]; ok {
		return nodes.ErrTaskExists
	}
	if n.Class != "" && !n.Class.Valid() {
		return nodes.ErrInvalidTask
	}
	return nil
}

func (t tasks) Create(_ string, n nodes.NewTask) error {
	t[n.ID] = nodes.TaskFiles{Brief: []byte("# " + n.Title + "\n"), Class: n.Class, Status: "active", Depth: n.Depth}
	return nil
}

func (t tasks) Read(_, id string) (nodes.TaskFiles, error) {
	if f, ok := t[id]; ok {
		f.StateDigest = nodestest.Digest(f)
		return f, nil
	}
	return nodes.TaskFiles{}, nodes.ErrNotFound
}

func (t tasks) Close(_, id string) error {
	f, err := nodestest.Close(t[id])
	if err == nil {
		t[id] = f
	}
	return err
}

func (t tasks) Ready(_, id string) error {
	f, err := nodestest.Ready(t[id])
	if err == nil {
		t[id] = f
	}
	return err
}

func (t tasks) Reopen(_, id string) error {
	f, err := nodestest.Reopen(t[id])
	if err == nil {
		t[id] = f
	}
	return err
}

func (t tasks) SetClass(_, id string, class process.Class, reason, expected string) error {
	f, err := nodestest.Lower(t[id], class, reason, expected)
	if err == nil {
		t[id] = f
	}
	return err
}

type harness struct {
	*testing.T
	ctx     context.Context
	engine  *nodes.Engine
	store   *nodestest.Memory
	files   tasks
	source  *processtest.Source
	project string
	// older starts the runs of classed as they were before there were any repairs.
	older bool
}

const limit = 2

func newHarness(t *testing.T, position nodes.Switch) *harness {
	store, files, source := &nodestest.Memory{}, tasks{}, processtest.New()
	h := &harness{T: t, ctx: context.Background(), store: store, files: files, source: source, engine: &nodes.Engine{
		Store: store, Content: contents{}, Tasks: files,
		Version: "reel-test",
		Source:  source,
		Now:     func() time.Time { return time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC) },
	}}
	p, err := h.engine.AddProject(h.ctx, "/work/app")
	h.must(err)
	h.project = p.ID
	h.must(h.engine.SetTrust(h.ctx, p.ID, "", true))
	h.must(h.engine.SetParallel(h.ctx, p.ID, limit))
	if position != nodes.Off {
		h.must(h.engine.SetAutopilot(h.ctx, p.ID, position))
	}
	return h
}

func (h *harness) must(err error) {
	h.Helper()
	if err != nil {
		h.Fatal(err)
	}
}

func (h *harness) task(id string) {
	h.Helper()
	h.must(h.engine.CreateTask(h.ctx, h.project, nodes.NewTask{ID: id, Title: id, Class: process.T1}))
}

// auto starts an autopilot run of a new task, manual a manual one.
func (h *harness) auto(id string) nodes.Run {
	h.Helper()
	h.task(id)
	r, err := h.engine.StartAutopilot(h.ctx, h.project, id, "abc", "/work/trees/"+id)
	h.must(err)
	return r
}

func (h *harness) manual(id string) nodes.Run {
	h.Helper()
	h.task(id)
	r, err := h.engine.StartManual(h.ctx, h.project, id, "abc")
	h.must(err)
	return r
}

func (h *harness) run(id string) (r nodes.Run) {
	h.Helper()
	h.must(h.store.Read(h.ctx, func(tx nodes.Tx) (err error) { r, err = tx.Run(id); return err }))
	return r
}

func (h *harness) nodesOf(run string) (list []nodes.Node) {
	h.Helper()
	h.must(h.store.Read(h.ctx, func(tx nodes.Tx) (err error) { list, err = tx.Nodes(run); return err }))
	return list
}

func (h *harness) node(run string) nodes.Node {
	h.Helper()
	list := h.nodesOf(run)
	return list[len(list)-1]
}

func (h *harness) projectNow() (p nodes.Project) {
	h.Helper()
	h.must(h.store.Read(h.ctx, func(tx nodes.Tx) (err error) { p, err = tx.Project(h.project); return err }))
	return p
}

// claim takes the next attempt of the run's node and starts it.
func (h *harness) claim(run string) nodes.Attempt {
	h.Helper()
	a, err := h.engine.Claim(h.ctx, h.node(run).ID)
	h.must(err)
	h.must(h.engine.Started(h.ctx, a.ID))
	return a
}

// end claims an attempt and ends it with a result.
func (h *harness) end(run string, res executors.Result) {
	h.Helper()
	h.must(h.engine.Finish(h.ctx, h.claim(run).ID, res))
}

func output(kind artifacts.Kind) executors.Result {
	return executors.Result{Status: executors.Completed, Kind: kind, Artifact: content(kind), Checked: kind == artifacts.Verification}
}

// content is text in the form its kind asks for.
func content(kind artifacts.Kind) []byte {
	text := fmt.Sprintf("# %s\n", kind)
	if kind == artifacts.PlanCheck {
		text = "---\nfindings: 0\n---\n" + text
	}
	if kind == artifacts.Classification {
		text = "---\nclass: T1\nclass_reason: one component\n---\n" + text
	}
	if kind == artifacts.Design {
		text += "\n## Gate questions\n\nNone.\n"
	}
	// The criteria that the tests of an open verification speak of.
	if kind == artifacts.Specification {
		text += "\n## Acceptance criteria\n\n- AC-01: the list\n- AC-02: the sum\n- AC-03: the look\n- the page in a browser\n"
	}
	if kind == artifacts.Verification {
		text = "---\nresult: passed\njudged: 1\n---\n\n## Checks run by Reel\n\ngo: tests (go test): pass (go version go9)\n\n## The agent's report\n\n" + text + "## Judged\n\n- proven | the brief | go test\n"
	}
	if kind == artifacts.Review {
		text = "---\nresult: passed\nfindings: 0\n---\n" + text + "## Findings\nNone\n"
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

func failure(kind executors.ErrorKind) executors.Result {
	return executors.Result{Status: executors.Failed, Failure: executors.Failure{Kind: kind}}
}

var ask = executors.Result{Status: executors.Completed, Kind: artifacts.Questions, Artifact: []byte(
	`{"questions":[{"id":"q1","text":"Which store?","options":["sqlite","postgres"],"recommended":"sqlite","reason":"one machine"}]}`)}

// follow ends one attempt of each stage with its output until the run stops running.
func (h *harness) follow(run string) {
	h.Helper()
	for range 10 {
		r := h.run(run)
		if r.Status != nodes.RunRunning {
			return
		}
		stage, _ := r.Route.Stage(h.node(run).Stage)
		h.end(run, output(stage.Output))
	}
	h.Fatal("the run does not end")
}

func refused(err error) bool { return errors.Is(err, nodes.ErrRefused) }

func (t tasks) WriteReview(string, string, []jigformat.LedgerFinding, *jigformat.Receipt) ([]string, error) {
	return nil, nil
}
func (t tasks) LastFinding(string, string) (int, error)                  { return 0, nil }
func (t tasks) Ledgers(string) (map[string][]jigformat.LedgerRow, error) { return nil, nil }

func (t tasks) IssuePattern(string) (jigformat.IssuePattern, error) {
	return jigformat.IssuePattern{}, nil
}
