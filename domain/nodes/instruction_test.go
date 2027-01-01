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
	"github.com/fapost-reel/reel/domain/journal"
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
	h.must(h.engine.SetTrust(h.ctx, other.ID, "", true))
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

// commitKnows is a commit with the three global documents, a document for each path of the tree
// and one for a domain.
func commitKnows() knowledge.Base {
	b := knowledge.Base{Docs: map[string][]byte{}, Tree: map[string]knowledge.File{}}
	add := func(path, content string) {
		b.Tree[path] = knowledge.File{Object: strings.Repeat("a", 40), Regular: true}
		if content != "" {
			b.Docs[path] = []byte(content)
		}
	}
	for _, name := range []string{"GLOSSARY", "ARCHITECTURE", "RULES"} {
		add(".ai/knowledge/"+name+".md", "Never guess: "+name+".\n")
	}
	for name, front := range map[string]string{
		"brief": "paths: [src/brief.go]", "spec": "paths: [src/spec.go]", "changed": "paths: [src/changed.go]",
		"pay": "load: domain\ndomains: [pay]",
	} {
		add(".ai/knowledge/"+name+".md", "---\nid: "+name+"\nstatus: active\n"+front+"\n---\nBODY-"+name+"\n")
	}
	add("src/brief.go", "")
	add("src/spec.go", "")
	add("src/changed.go", "")
	return b
}

func TestAStageIsToldWhatItsCommitKnows(t *testing.T) {
	h := newHarness(t, nodes.Off)
	h.source.Knows = commitKnows()
	run := h.manual("a")
	change, err := artifacts.EncodeChange(artifacts.ChangeContent{Summary: "s", Base: strings.Repeat("0", 40),
		Tree: strings.Repeat("0", 40), Patch: "diff --git a/src/changed.go b/src/changed.go\n"})
	h.must(err)
	brief := executors.Input{Kind: artifacts.Brief, Content: []byte("# a\n\nMend `src/brief.go`.\n")}
	spec := executors.Input{Kind: artifacts.Specification, Content: []byte("Change src/spec.go.\n")}
	changed := executors.Input{Kind: artifacts.Change, Content: change}
	for _, c := range []struct {
		name, stage string
		inputs      []executors.Input
		files       []string
	}{
		{"before a change there is, the files the texts name", "analyze", []executors.Input{brief}, []string{"src/brief.go"}},
		{"the stage that writes the change", "implement", []executors.Input{brief, spec}, []string{"src/brief.go", "src/spec.go"}},
		{"a change to mend, which the texts may go beyond", "implement", []executors.Input{brief, spec, changed},
			[]string{"src/brief.go", "src/changed.go", "src/spec.go"}},
		{"a change there is", "verify", []executors.Input{brief, spec, changed}, []string{"src/changed.go"}},
		{"nothing to go by", "analyze", nil, nil},
	} {
		told, err := h.engine.Knowledge(h.ctx, run.ID, c.stage, c.inputs)
		h.must(err)
		var chosen []string
		for _, g := range told.Given {
			if name, ok := strings.CutPrefix(g.Reason, "paths: "); ok {
				chosen = append(chosen, name)
			}
		}
		slices.Sort(chosen)
		if !slices.Equal(told.Files, c.files) || !slices.Equal(chosen, c.files) || told.Stage != c.stage || told.Domains != nil {
			t.Errorf("%s: files %q, chose %q", c.name, told.Files, chosen)
		}
		if !strings.Contains(string(told.Text), "Never guess: RULES.") {
			t.Errorf("%s: %s", c.name, told.Text)
		}
	}
	// The domains are the task's, as its state says now.
	files := h.files["a"]
	files.Domains = []string{"pay"}
	h.files["a"] = files
	told, err := h.engine.Knowledge(h.ctx, run.ID, "analyze", nil)
	h.must(err)
	if !slices.Equal(told.Domains, []string{"pay"}) || !strings.Contains(string(told.Text), "BODY-pay") {
		t.Errorf("%q: %s", told.Domains, told.Text)
	}
	// And a task whose folder is gone has none.
	delete(h.files, "a")
	if told, err := h.engine.Knowledge(h.ctx, run.ID, "analyze", nil); err != nil || strings.Contains(string(told.Text), "BODY-pay") {
		t.Errorf("%s, %v", told.Text, err)
	}
}

func TestAProjectWithoutKnowledgeIsToldNothing(t *testing.T) {
	h := newHarness(t, nodes.Off)
	run := h.manual("a")
	told, err := h.engine.Knowledge(h.ctx, run.ID, "implement", nil)
	if err != nil || len(told.Text) != 0 || len(told.Given) != 0 {
		t.Errorf("%q, %v", told.Text, err)
	}
	h.source.Knows = knowledge.Base{Docs: map[string][]byte{".ai/knowledge/RULES.md": []byte("Never guess.\n")}}
	_, err = h.engine.Knowledge(h.ctx, run.ID, "implement", nil)
	if !errors.Is(err, knowledge.ErrInvalid) || !strings.Contains(err.Error(), "missing or unreadable mandatory global") {
		t.Errorf("%v", err)
	}
}

// Documents know Jig's names of the stages: each of Reel's readers gets those of the one Jig has.
func TestTheStagesAreToldWhatJigsNamesBind(t *testing.T) {
	h := newHarness(t, nodes.Off)
	h.source.Knows = commitKnows()
	h.source.Knows.Docs[".ai/knowledge/conventions/reviews.md"] = []byte("---\nid: reviews\ntype: convention\nstatus: active\nsummary: s\ndomains: []\npaths: []\nstages: [review]\nload: stage\n---\nBODY-review\n")
	h.source.Knows.Docs[".ai/knowledge/conventions/plans.md"] = []byte("---\nid: plans\ntype: convention\nstatus: active\nsummary: s\ndomains: []\npaths: []\nstages: [plan]\nload: stage\n---\nBODY-plan\n")
	run := h.manual("a")
	for stage, want := range map[string]string{
		"review-behaviour": "BODY-review", "review-standards": "BODY-review", "re-review": "BODY-review",
		"plan-check": "BODY-plan", "plan": "BODY-plan",
	} {
		told, err := h.engine.Knowledge(h.ctx, run.ID, stage, nil)
		h.must(err)
		if !strings.Contains(string(told.Text), want) || told.Stage != stage {
			t.Errorf("%s: %s", stage, told.Text)
		}
	}
	// A plan names the files of the work too.
	told, err := h.engine.Knowledge(h.ctx, run.ID, "implement", []executors.Input{{Kind: artifacts.Plan, Content: []byte("Change src/spec.go.\n")}})
	h.must(err)
	if !slices.Equal(told.Files, []string{"src/spec.go"}) {
		t.Errorf("files %q", told.Files)
	}
}

// On a gated route the check is of a design, and the reader of a repair comes after the
// architecture review.
func TestAGatedRouteIsToldOfDesignAndArchitecture(t *testing.T) {
	h := newHarness(t, nodes.Off)
	h.source.Knows = commitKnows()
	for name, stage := range map[string]string{"designs": "design", "architecture": "architecture-review", "plans": "plan", "reviews": "review"} {
		h.source.Knows.Docs[".ai/knowledge/conventions/"+name+".md"] = []byte("---\nid: " + name + "\ntype: convention\nstatus: active\nsummary: s\ndomains: []\npaths: []\nstages: [" + stage + "]\nload: stage\n---\nBODY-" + stage + ".\n")
	}
	h.source.Proc = processtest.Gated()
	h.must(h.engine.CreateTask(h.ctx, h.project, nodes.NewTask{ID: "a", Title: "a", Class: process.T3}))
	run, err := h.engine.StartManual(h.ctx, h.project, "a", "abc")
	h.must(err)
	for stage, want := range map[string]string{"plan-check": "BODY-design.", "re-review": "BODY-architecture-review.", "design": "BODY-design."} {
		told, err := h.engine.Knowledge(h.ctx, run.ID, stage, nil)
		h.must(err)
		if !strings.Contains(string(told.Text), want) {
			t.Errorf("%s: %s", stage, told.Text)
		}
	}
	told, err := h.engine.Knowledge(h.ctx, run.ID, "implement", []executors.Input{{Kind: artifacts.Design, Content: []byte("Change src/spec.go.\n")}})
	h.must(err)
	if !slices.Equal(told.Files, []string{"src/spec.go"}) {
		t.Errorf("files %q", told.Files)
	}
}

// A file is named by an agent's patch, so its name may try to read as a line of the record.
func TestANameWithControlCharactersMakesNoLineOfTheRecord(t *testing.T) {
	h := newHarness(t, nodes.Off)
	run := h.manual("a")
	a := h.claim(run.ID)
	h.must(h.engine.Gave(h.ctx, a.ID, nodes.Told{
		Stage: "verify", Files: []string{"a.go", "x\n0000\t.ai/knowledge/RULES.md\tglobal"}, Domains: []string{"pay"},
		Given: []knowledge.Given{{Object: "0000", Path: ".ai/knowledge/y\tz.md", Reason: "paths: a\nb"}},
	}))
	var got []journal.Event
	h.must(h.store.Read(h.ctx, func(tx nodes.Tx) (err error) {
		got, err = tx.RunEvents(nodes.EventFilter{Run: run.ID, Types: []string{"knowledge.given"}})
		return err
	}))
	want := `stage: verify; files: a.go, "x\n0000\t.ai/knowledge/RULES.md\tglobal"; domains: pay` + "\n" +
		"0000\t" + `".ai/knowledge/y\tz.md"` + "\t" + `"paths: a\nb"`
	if len(got) != 1 || got[0].Reason != want {
		t.Errorf("%+v", got)
	}
}

// The reader of a repair is in no route's list, and its text is kept with the others.
func TestTheTextOfTheReReviewIsKept(t *testing.T) {
	h := newHarness(t, nodes.Off)
	h.source.Proc = processtest.Classes()
	run := h.manual("a")
	if !run.Route.HasReReview() {
		t.Fatal("the route has no re-review")
	}
	if _, err := h.engine.Content.Get(h.ctx, run.Route.ReReview.InstructionVersion); err != nil {
		t.Error(err)
	}
}
