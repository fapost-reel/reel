package sqlite

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	project "github.com/fapost-reel/reel/adapters/project/git"
	"github.com/fapost-reel/reel/adapters/store/files"
	jig "github.com/fapost-reel/reel/adapters/tasks/jig"
	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/executors/executorstest"
	"github.com/fapost-reel/reel/domain/journal"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/process"
	"github.com/fapost-reel/reel/domain/process/processtest"
)

// journey is the whole core on a real database and real files, with a runtime that runs no agent.
type journey struct {
	*fixture
	root    string
	runtime executorstest.Runtime
	asked   map[string]bool
}

// newJourney's runtime writes each stage's output, after asking one question at the analysis.
func newJourney(t *testing.T, position nodes.Switch) *journey {
	t.Helper()
	j := &journey{fixture: &fixture{T: t, ctx: context.Background(), dir: dataDir(t)}, root: t.TempDir(), asked: map[string]bool{}}
	j.open()
	p, err := j.engine.AddProject(j.ctx, j.root)
	j.must(err)
	j.project = p
	j.must(j.engine.SetTrust(j.ctx, p.ID, "", true))
	if position != nodes.Off {
		j.must(j.engine.SetAutopilot(j.ctx, p.ID, position))
	}
	j.runtime.Script = func(req executors.Request) executors.Result {
		zero := 0.0
		res := executors.Result{Status: executors.Completed, Model: "sonnet-5", RuntimeVersion: "test", TreeHash: "tree",
			Usage: []journal.Measurement{
				{Metric: "tokens.input", Value: &zero, Unit: "token", Source: "result", Availability: journal.Measured, MethodVersion: "1"},
				{Metric: "cost", Unit: "usd", Source: "result", Availability: journal.Unavailable, MethodVersion: "1"},
			}}
		if req.Stage == "analyze" && !j.asked[req.Tree] {
			j.asked[req.Tree] = true
			res.Kind, res.Artifact = artifacts.Questions, []byte(`{"questions":[{"id":"q1","text":"Which way?","options":["short","long"],"recommended":"short","reason":"less to break"}]}`)
			return res
		}
		kinds := map[string]artifacts.Kind{"analyze": artifacts.Specification, "implement": artifacts.Change, "verify": artifacts.Verification, "consolidate": artifacts.Knowledge, "ship": artifacts.PullRequest}
		res.Kind, res.Artifact = kinds[req.Stage], artifact(kinds[req.Stage], req.Stage)
		return res
	}
	return j
}

func (j *journey) open() {
	j.Helper()
	s, err := Open(j.ctx, j.dir)
	j.must(err)
	j.Cleanup(func() { _ = s.Close() })
	j.store = s
	j.engine = &nodes.Engine{
		Store: s, Content: files.New(j.dir), Tasks: jig.Tasks{Now: time.Now},
		Version: "reel-test", Source: processtest.New(), Now: time.Now,
	}
}

func (j *journey) create(id string) {
	j.Helper()
	j.must(j.engine.CreateTask(j.ctx, j.project.ID, nodes.NewTask{ID: id, Title: "A small change", Goal: "It changes.", Class: process.T1}))
}

func (j *journey) run(id string) (r nodes.Run) {
	j.Helper()
	j.read(func(tx nodes.Tx) (err error) { r, err = tx.Run(id); return err })
	return r
}

// work does what the daemon's loop will: one attempt for the node a run is at, for as long as the
// run is running.
func (j *journey) work(run string) {
	j.Helper()
	for range 10 {
		r := j.run(run)
		if r.Status != nodes.RunRunning {
			return
		}
		n := j.node(run)
		a, err := j.engine.Claim(j.ctx, n.ID)
		j.must(err)
		req := executors.Request{Executor: a.Requested, Stage: n.Stage, InstructionVersion: n.InstructionVersion, Tree: r.Tree}
		for _, id := range n.Inputs {
			var in artifacts.Envelope
			j.read(func(tx nodes.Tx) (err error) { in, err = tx.Artifact(id); return err })
			content, err := j.engine.Content.Get(j.ctx, in.Digest)
			j.must(err)
			req.Inputs = append(req.Inputs, executors.Input{Kind: in.Kind, Content: content})
		}
		// What a stage is given is recorded before it starts, or the work is never ready.
		told, err := j.engine.Knowledge(j.ctx, run, n.Stage, req.Inputs)
		j.must(err)
		if req.Knowledge = told.Text; len(told.Given) > 0 {
			j.must(j.engine.Gave(j.ctx, a.ID, told))
		}
		j.must(j.runtime.Validate(j.ctx, req))
		exec, err := j.runtime.Start(j.ctx, req)
		j.must(err)
		j.must(j.engine.Started(j.ctx, a.ID))
		for ev := range exec.Observe() {
			ev.At = time.Now()
			j.must(j.engine.Record(j.ctx, a.ID, ev))
		}
		res, err := exec.Result(j.ctx)
		j.must(err)
		j.must(j.engine.Finish(j.ctx, a.ID, res))
	}
	j.Fatal("the run does not end")
}

// records is everything a reader can see of a run.
type records struct {
	Run          nodes.Run
	Nodes        []nodes.Node
	Attempts     []nodes.Attempt
	Artifacts    []artifacts.Envelope
	Events       []journal.Event
	Observations []journal.Observation
	Decisions    []nodes.Decision
	Acceptance   nodes.Acceptance
}

func (j *journey) records(run string) (out records) {
	j.Helper()
	j.read(func(tx nodes.Tx) (err error) {
		if out.Run, err = tx.Run(run); err != nil {
			return err
		}
		if out.Nodes, err = tx.Nodes(run); err != nil {
			return err
		}
		for _, n := range out.Nodes {
			list, err := tx.Attempts(n.ID)
			if err != nil {
				return err
			}
			out.Attempts = append(out.Attempts, list...)
		}
		if out.Artifacts, err = tx.Artifacts(out.Run.Project, out.Run.Task); err != nil {
			return err
		}
		if out.Events, err = tx.Events(0, 0); err != nil {
			return err
		}
		if out.Observations, err = tx.Observations(run); err != nil {
			return err
		}
		if out.Decisions, err = tx.Decisions(run); err != nil {
			return err
		}
		out.Acceptance, err = tx.Acceptance(run)
		return err
	})
	return out
}

func (j *journey) completed(run string) records {
	j.Helper()
	got := j.records(run)
	if got.Run.Evaluation() != nodes.NotVerified || got.Run.Status != nodes.RunCompleted || got.Acceptance != nodes.Pending {
		j.Fatalf("run %s %s, acceptance %s", got.Run.Status, got.Run.Reason, got.Acceptance)
	}
	// The question's node, then one for each stage of the route.
	if n := len(got.Run.Route.Stages) + 1; len(got.Nodes) != n || len(got.Attempts) != n || len(got.Observations) != 2*n {
		j.Fatalf("%d nodes, %d attempts, %d observations", len(got.Nodes), len(got.Attempts), len(got.Observations))
	}
	for i, e := range got.Events {
		if i > 0 && e.Seq != got.Events[i-1].Seq+1 || e.Version != "reel-test" || e.Actor == "" || e.RecordedAt.IsZero() || e.OccurredAt.IsZero() {
			j.Fatalf("event %+v", e)
		}
	}
	return got
}

// AC-01, AC-02 and AC-08 for a manual run: it waits for a person, goes on after the answer, and
// reads the same after a restart.
func TestAManualTaskGoesThroughItsRoute(t *testing.T) {
	j := newJourney(t, nodes.Off)
	j.create("small-change")
	run, err := j.engine.StartManual(j.ctx, j.project.ID, "small-change", "abc")
	j.must(err)
	j.work(run.ID)
	if got := j.run(run.ID); got.Status != nodes.RunWaiting || got.Need != nodes.NeedAnswer {
		t.Fatalf("%s %s", got.Status, got.Need)
	}
	j.must(j.engine.Answer(j.ctx, run.ID, []artifacts.Answer{{ID: "q1", Choice: "long"}}))
	j.work(run.ID)
	before := j.completed(run.ID)
	if d := before.Decisions; len(d) != 1 || d[0].By != journal.Person || d[0].Choice != "long" {
		t.Errorf("decisions %+v", d)
	}

	j.must(j.store.Close())
	j.open()
	if after := j.records(run.ID); !reflect.DeepEqual(before, after) {
		t.Errorf("after a restart:\n%+v\nbefore:\n%+v", after, before)
	}
	for _, a := range before.Artifacts {
		if _, err := j.engine.Content.Get(j.ctx, a.Digest); err != nil {
			t.Errorf("%s: %v", a.Kind, err)
		}
	}
	// Events after a cursor.
	j.read(func(tx nodes.Tx) error {
		tail, err := tx.Events(before.Events[2].Seq, 2)
		if !reflect.DeepEqual(tail, before.Events[3:5]) {
			t.Errorf("after the cursor: %+v", tail)
		}
		return err
	})
}

// AC-07: without stops the same route ends with nobody there, and every decision is written.
func TestAutopilotWithoutStopsGoesThrough(t *testing.T) {
	j := newJourney(t, nodes.Free)
	j.create("small-change")
	run, err := j.auto("small-change", 1)
	j.must(err)
	j.work(run.ID)
	got := j.completed(run.ID)
	d := got.Decisions
	if len(d) != 1 || d[0].By != journal.Autopilot || d[0].Choice != "short" || d[0].Reason != "less to break" || len(d[0].Options) != 2 || d[0].Question != "Which way?" {
		t.Errorf("decisions %+v", d)
	}
}

// AC-08 with stops: the run waits, a person answers, a slot lets it go on.
func TestAutopilotWithStopsWaitsForAPerson(t *testing.T) {
	j := newJourney(t, nodes.Stops)
	j.create("small-change")
	run, err := j.auto("small-change", 1)
	j.must(err)
	j.work(run.ID)
	if got := j.run(run.ID); got.Status != nodes.RunWaiting {
		t.Fatalf("%s", got.Status)
	}
	j.must(j.engine.Answer(j.ctx, run.ID, []artifacts.Answer{{ID: "q1", Choice: "short"}}))
	_, ok, err := j.engine.Activate(j.ctx, j.project.ID)
	j.must(err)
	if !ok {
		t.Fatal("nothing was ready")
	}
	j.work(run.ID)
	j.completed(run.ID)
}

// An edit of task.md from outside is kept as a new version of the brief with a warning; the
// started run stays on its own.
func TestAnEditOfTheBriefFromOutside(t *testing.T) {
	j := newJourney(t, nodes.Off)
	j.create("small-change")
	run, err := j.engine.StartManual(j.ctx, j.project.ID, "small-change", "abc")
	j.must(err)
	path := filepath.Join(j.root, ".ai", "workspace", "tasks", "small-change", "task.md")
	j.must(os.WriteFile(path, []byte("# Changed by hand\n"), 0o644))
	_, brief, err := j.engine.SyncTask(j.ctx, j.project.ID, "small-change")
	j.must(err)
	got := j.records(run.ID)
	if len(got.Artifacts) == 2 && got.Artifacts[1].Producer.Actor != journal.ExternalEdit {
		t.Errorf("the new version is marked %s", got.Artifacts[1].Producer.Actor)
	}
	if brief == run.Brief || got.Run.Brief != run.Brief || len(got.Artifacts) != 2 {
		t.Errorf("brief %s, run's %s, %d artifacts", brief, got.Run.Brief, len(got.Artifacts))
	}
	warned := false
	for _, e := range got.Events {
		warned = warned || e.Type == "brief.changed_outside"
	}
	if b, err := os.ReadFile(path); !warned || err != nil || string(b) != "# Changed by hand\n" {
		t.Errorf("warned %v, task.md %q %v", warned, b, err)
	}
	// Reading it again adds nothing.
	_, again, err := j.engine.SyncTask(j.ctx, j.project.ID, "small-change")
	j.must(err)
	if again != brief {
		t.Error("an unchanged file made another version")
	}
}

// AC-09: the whole way on a real repository, database and files, with what a project overrides.
func TestARunFollowsTheProjectsProcess(t *testing.T) {
	j := newJourney(t, nodes.Free)
	git := func(args ...string) string {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", j.root, "-c", "user.name=t", "-c", "user.email=t@example.invalid", "-c", "commit.gpgsign=false"}, args...)...)
		cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=/dev/null"}
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	git("init", "-q", "-b", "main")
	for path, content := range map[string]string{
		".reel/process.yaml":                    "schema: 1\nstages:\n  implement:\n    executor: {runtime: claude-code, provider: subscription, model: opus}\n",
		".reel/instructions/verify.sections.md": "## Project checks\n\nRun make check.\n",
		".ai/knowledge/RULES.md":                "Never guess.\n",
		".ai/knowledge/GLOSSARY.md":             "# Glossary\n",
		".ai/knowledge/ARCHITECTURE.md":         "# Architecture\n",
		".gitignore":                            ".ai/workspace\n.ai/runtime\n",
	} {
		path = filepath.Join(j.root, path)
		j.must(os.MkdirAll(filepath.Dir(path), 0o755))
		j.must(os.WriteFile(path, []byte(content), 0o644))
	}
	git("add", "-A")
	git("commit", "-q", "-m", "c")
	j.engine.Source = project.Source{}
	j.create("small-change")
	run, err := j.engine.StartAutopilot(j.ctx, j.project.ID, "small-change", git("rev-parse", "HEAD"), "/work/trees/small-change")
	j.must(err)
	j.work(run.ID)
	got := j.completed(run.ID)
	for _, n := range got.Nodes {
		if n.Stage == process.Ship {
			continue
		}
		text, err := j.engine.Instruction(j.ctx, n.ID)
		j.must(err)
		if artifacts.Digest(text) != n.InstructionVersion || !strings.HasPrefix(string(text), "# Stage contract\n") {
			t.Errorf("%s: %s", n.Stage, n.InstructionVersion)
		}
		if n.Stage == "verify" && !strings.Contains(string(text), "Run make check.") {
			t.Errorf("%s", text)
		}
		if want := map[bool]string{true: "opus", false: "sonnet"}[n.Stage == "implement"]; n.Executor.Model != want {
			t.Errorf("%s: %s", n.Stage, n.Executor.Model)
		}
	}
	told, err := j.engine.Knowledge(j.ctx, run.ID, "implement", nil)
	j.must(err)
	if !strings.Contains(string(told.Text), "Never guess.") {
		t.Errorf("%q", told.Text)
	}
}

// A raised class replaces the run on the real database, where one task has one unfinished run.
func TestARaisedClassReplacesTheRun(t *testing.T) {
	j := newJourney(t, nodes.Free)
	j.engine.Source = &processtest.Source{Proc: processtest.Process(process.T1, process.T2)}
	j.runtime.Script = func(executors.Request) executors.Result {
		return executors.Result{Status: executors.Completed, Kind: artifacts.Specification, Artifact: []byte("---\nclass: T2\n---\n# Spec\n")}
	}
	j.create("small-change")
	run, err := j.auto("small-change", 1)
	j.must(err)
	a := j.claim(run.ID)
	res, _ := j.runtime.Start(j.ctx, executors.Request{})
	result, err := res.Result(j.ctx)
	j.must(err)
	j.must(j.engine.Finish(j.ctx, a.ID, result))
	j.read(func(tx nodes.Tx) error {
		runs, err := tx.Runs(nodes.RunFilter{Project: j.project.ID})
		if err == nil && (len(runs) != 2 || runs[0].Status != nodes.RunSuperseded || runs[1].Status != nodes.RunRunning || runs[1].Class != process.T2) {
			t.Errorf("runs %+v", runs)
		}
		return err
	})
	read, err := j.engine.Tasks.Read(j.root, "small-change")
	j.must(err)
	if read.Class != process.T2 {
		t.Errorf("state says %s", read.Class)
	}
}
