package nodes_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/knowledge"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/process"
	"github.com/fapost-reel/reel/domain/process/processtest"
)

func (h *harness) instruction(run string) string {
	h.Helper()
	text, err := h.engine.Instruction(h.ctx, h.node(run).ID)
	h.must(err)
	return string(text)
}

func (h *harness) reason(kind string) string {
	h.Helper()
	for _, e := range h.events() {
		if e.Type == kind {
			return e.Reason
		}
	}
	return ""
}

var raise = executors.Result{Status: executors.Completed, Kind: artifacts.Specification, Artifact: []byte("---\nclass: T2\n---\n# Spec\n")}

func TestANodeKeepsTheInstructionItRan(t *testing.T) {
	h := newHarness(t, nodes.Off)
	run := h.manual("a")
	want := processtest.Instruction("analyze")
	n := h.node(run.ID)
	if n.InstructionVersion != artifacts.Digest(want) || h.instruction(run.ID) != string(want) {
		t.Fatalf("%s", n.InstructionVersion)
	}
	h.end(run.ID, output(artifacts.Specification))
	if got := h.instruction(run.ID); got != string(processtest.Instruction("implement")) {
		t.Errorf("%q", got)
	}
	// Every text of the route is kept when the run starts.
	for _, s := range run.Route.Stages {
		if _, err := h.engine.Content.Get(h.ctx, s.InstructionVersion); err != nil {
			t.Errorf("%s: %v", s.Name, err)
		}
	}
}

func TestEachProjectHasItsOwnProcess(t *testing.T) {
	h := newHarness(t, nodes.Off)
	own := processtest.Process(process.T1)
	text := []byte("# Their analysis\n")
	route := own.Routes[process.T1]
	route.Version = "T1/own"
	route.Stages[0].InstructionVersion, route.Stages[0].MaxAttempts = artifacts.Digest(text), 5
	own.Routes[process.T1] = route
	own.Instructions[artifacts.Digest(text)] = text
	h.source.Roots = map[string]process.Process{"/work/other": own}

	mine := h.manual("a")
	other, err := h.engine.AddProject(h.ctx, "/work/other")
	h.must(err)
	h.project = other.ID
	theirs := h.manual("b")
	if h.node(mine.ID).MaxAttempts != 2 || h.node(theirs.ID).MaxAttempts != 5 || h.instruction(theirs.ID) != string(text) ||
		h.instruction(mine.ID) != string(processtest.Instruction("analyze")) {
		t.Errorf("%+v\n%+v", h.node(mine.ID), h.node(theirs.ID))
	}
	p, err := h.engine.Process(h.ctx, other.ID, "abc")
	h.must(err)
	if got := p.Routes[process.T1].Version; got != "T1/own" {
		t.Errorf("the process of the project: %s", got)
	}
}

func TestAChangeOfTheProcessDoesNotReachAStartedRun(t *testing.T) {
	h := newHarness(t, nodes.Off)
	run := h.manual("a")
	later := processtest.Process(process.T1)
	route := later.Routes[process.T1]
	for i := range route.Stages {
		text := []byte("# later " + route.Stages[i].Name + "\n")
		route.Stages[i].InstructionVersion, route.Stages[i].MaxAttempts = artifacts.Digest(text), 7
		later.Instructions[artifacts.Digest(text)] = text
	}
	later.Routes[process.T1] = route
	h.source.Proc = later
	h.end(run.ID, output(artifacts.Specification))
	if h.node(run.ID).MaxAttempts != 2 || h.instruction(run.ID) != string(processtest.Instruction("implement")) {
		t.Errorf("%+v", h.node(run.ID))
	}
}

func TestAnInstructionThatIsNotKeptIsNotFound(t *testing.T) {
	h := newHarness(t, nodes.Off)
	route := h.source.Proc.Routes[process.T1]
	route.Stages = slices.Clone(route.Stages)
	run := h.manual("a")
	// A node of a run made before there were instructions.
	n := h.node(run.ID)
	n.InstructionVersion = "none"
	h.must(h.store.Write(h.ctx, func(tx nodes.Tx) error { n.ID = "old"; return tx.InsertNode(n) }))
	if _, err := h.engine.Instruction(h.ctx, "old"); !errors.Is(err, nodes.ErrNotFound) || !strings.Contains(err.Error(), "none") {
		t.Errorf("%v", err)
	}
}

func TestAnInvalidProcessStartsNoRun(t *testing.T) {
	h := newHarness(t, nodes.Off)
	h.task("a")
	h.source.Err = fmt.Errorf("%w: .reel/process.yaml: schema", process.ErrInvalid)
	_, err := h.engine.StartManual(h.ctx, h.project, "a", "abc")
	if !refused(err) || !errors.Is(err, process.ErrInvalid) || !strings.Contains(err.Error(), "process.yaml") {
		t.Errorf("%v", err)
	}
	// Another failure of the source is not a refusal.
	h.source.Err = nodes.ErrNotFound
	if _, err := h.engine.StartManual(h.ctx, h.project, "a", "abc"); refused(err) || !errors.Is(err, nodes.ErrNotFound) {
		t.Errorf("%v", err)
	}
	// Nor does a text that is not the one its version names.
	h.source.Err = nil
	h.source.Proc.Instructions[h.source.Proc.Routes[process.T1].Stages[1].InstructionVersion] = []byte("other\n")
	if _, err := h.engine.StartManual(h.ctx, h.project, "a", "abc"); !errors.Is(err, process.ErrInvalid) || !refused(err) {
		t.Errorf("%v", err)
	}
	h.must(h.store.Read(h.ctx, func(tx nodes.Tx) error {
		runs, err := tx.Runs(nodes.RunFilter{})
		if len(runs) != 0 {
			t.Errorf("runs %+v", runs)
		}
		return err
	}))
}

func TestAnUnreadableHigherRouteWaitsForAPerson(t *testing.T) {
	broken := fmt.Errorf("%w: .reel/process.yaml: line 3", process.ErrInvalid)
	waits := func(h *harness, run string) {
		h.Helper()
		if r := h.run(run); r.Status != nodes.RunWaiting || r.Need != nodes.NeedClass {
			h.Fatalf("%s %s", r.Status, r.Need)
		}
		if n := h.node(run); n.Status != nodes.NodeCompleted || n.Output == "" {
			h.Errorf("the result is lost: %+v", n)
		}
		if got := h.reason("run.route_unreadable"); !strings.Contains(got, "line 3") {
			h.Errorf("the journal says %q", got)
		}
	}
	t.Run("as an attempt ends", func(t *testing.T) {
		h := newHarness(t, nodes.Free)
		run := h.auto("a")
		h.source.Err = broken
		h.end(run.ID, raise)
		waits(h, run.ID)
		if err := h.engine.ConfirmClass(h.ctx, run.ID, true); !refused(err) || !errors.Is(err, process.ErrInvalid) {
			t.Errorf("%v", err)
		}
		// Declining needs no route.
		h.must(h.engine.ConfirmClass(h.ctx, run.ID, false))
		if got := h.node(run.ID).Stage; got != "implement" {
			t.Errorf("stage %s", got)
		}
	})
	t.Run("as the mode changes", func(t *testing.T) {
		h := newHarness(t, nodes.Stops)
		h.source.Proc = processtest.Process(process.T1, process.T2)
		run := h.auto("a")
		h.end(run.ID, raise)
		h.source.Err = broken
		h.must(h.engine.SetRunMode(h.ctx, run.ID, nodes.AutopilotFree))
		waits(h, run.ID)
		if h.run(run.ID).Mode != nodes.AutopilotFree {
			t.Error("the mode is lost")
		}
	})
}

func TestAMissingHigherRouteIsSaidInTheJournal(t *testing.T) {
	for _, position := range []nodes.Switch{nodes.Free, nodes.Stops} {
		h := newHarness(t, position)
		run := h.auto("a")
		h.end(run.ID, raise)
		if r := h.run(run.ID); r.Status != nodes.RunWaiting || r.Need != nodes.NeedClass {
			t.Errorf("%s: %s %s", position, r.Status, r.Need)
		}
		if got := h.reason("run.route_missing"); !strings.Contains(got, "T2") {
			t.Errorf("%s: the journal says %q", position, got)
		}
	}
	// A route that is there is not said to be missing, and other needs have no route to miss.
	h := newHarness(t, nodes.Stops)
	h.source.Proc = processtest.Process(process.T1, process.T2)
	run := h.auto("a")
	h.end(run.ID, ask)
	h.must(h.engine.Answer(h.ctx, run.ID, []artifacts.Answer{{ID: "q1", Choice: "sqlite"}}))
	if _, _, err := h.engine.Activate(h.ctx, h.project); err != nil {
		t.Fatal(err)
	}
	h.end(run.ID, raise)
	if got := h.reason("run.route_missing"); got != "" {
		t.Errorf("the journal says %q", got)
	}
}

// elsewhere keeps a text under another name than its own.
type elsewhere struct {
	nodes.Content
	text string
}

func (c elsewhere) Put(ctx context.Context, b []byte) (string, error) {
	if string(b) == c.text {
		return artifacts.Digest([]byte("another")), nil
	}
	return c.Content.Put(ctx, b)
}

func TestATextKeptUnderAnotherNameStartsNoRun(t *testing.T) {
	h := newHarness(t, nodes.Off)
	h.task("a")
	h.engine.Content = elsewhere{h.engine.Content, string(processtest.Instruction("verify"))}
	if _, err := h.engine.StartManual(h.ctx, h.project, "a", "abc"); !refused(err) || !strings.Contains(err.Error(), "verify") {
		t.Errorf("%v", err)
	}
	h.must(h.store.Read(h.ctx, func(tx nodes.Tx) error {
		runs, err := tx.Runs(nodes.RunFilter{})
		if len(runs) != 0 {
			t.Errorf("runs %+v", runs)
		}
		return err
	}))
}

// git runs behind the Source, and a write transaction locks the database of every project.
type watched struct {
	nodes.Store
	inside *int
}

func (w watched) Write(ctx context.Context, fn func(nodes.Tx) error) error {
	*w.inside++
	defer func() { *w.inside-- }()
	return w.Store.Write(ctx, fn)
}

func (w watched) Read(ctx context.Context, fn func(nodes.Tx) error) error {
	*w.inside++
	defer func() { *w.inside-- }()
	return w.Store.Read(ctx, fn)
}

func TestTheSourceIsNeverReadInsideATransaction(t *testing.T) {
	inside, loads := 0, []string{}
	start := func(position nodes.Switch) (*harness, nodes.Run) {
		h := newHarness(t, position)
		h.source.Proc = processtest.Process(process.T1, process.T2)
		h.engine.Store = watched{h.store, &inside}
		h.source.Loaded = func(_, commit string) {
			loads = append(loads, commit)
			if inside != 0 {
				t.Error("the source was read inside a transaction")
			}
		}
		return h, h.auto("a")
	}
	successor := func(h *harness, run nodes.Run) {
		h.Helper()
		if h.run(run.ID).Status != nodes.RunSuperseded {
			h.Errorf("%+v", h.run(run.ID))
		}
	}
	h, run := start(nodes.Free)
	h.end(run.ID, raise)
	successor(h, run)
	h, run = start(nodes.Stops)
	h.end(run.ID, raise)
	h.must(h.engine.ConfirmClass(h.ctx, run.ID, true))
	successor(h, run)
	h, run = start(nodes.Stops)
	h.end(run.ID, raise)
	h.must(h.engine.SetRunMode(h.ctx, run.ID, nodes.AutopilotFree))
	successor(h, run)
	// To start each run, as each analysis ends, and for each decision a person then takes: always
	// from the run's own commit.
	if !slices.Equal(loads, slices.Repeat([]string{"abc"}, 8)) {
		t.Errorf("loads %v", loads)
	}
}

func TestAStageIsToldWhatItsCommitKnows(t *testing.T) {
	h := newHarness(t, nodes.Off)
	h.source.Files = knowledge.Files{".ai/knowledge/RULES.md": []byte("Never guess.\n")}
	run := h.manual("a")
	got, err := h.engine.Knowledge(h.ctx, run.ID)
	h.must(err)
	if !strings.Contains(string(got), "Never guess.") {
		t.Errorf("%q", got)
	}
}
