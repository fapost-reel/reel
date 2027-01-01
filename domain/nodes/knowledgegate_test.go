package nodes_test

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/knowledge"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/process"
)

const (
	goDoc    = ".ai/knowledge/conventions/go.md"
	owedLine = goDoc + " (paths: a.go)"
)

// document is a convention bound to the files of a.go, which every change of the tests touches.
func document(more string) string {
	return "---\nid: go\ntype: convention\nstatus: active\nsummary: s\ndomains: []\npaths: [a.go]\n" + more + "---\nBODY\n"
}

// commit is a commit with the global documents and these, whose objects follow their text.
func commit(docs map[string]string) knowledge.Base {
	b := knowledge.Base{Docs: map[string][]byte{}, Tree: map[string]knowledge.File{}}
	for _, name := range []string{"GLOSSARY", "ARCHITECTURE", "RULES"} {
		docs[".ai/knowledge/"+name+".md"] = name + "\n"
	}
	for path, text := range docs {
		b.Docs[path] = []byte(text)
		b.Tree[path] = knowledge.File{Object: artifacts.Digest([]byte(text))[:40], Regular: true}
	}
	return b
}

// told is what Reel would give the next attempt of the newest run's node.
func (h *harness) told() nodes.Told {
	h.Helper()
	n := h.node(h.last().ID)
	var inputs []executors.Input
	for _, id := range n.Inputs {
		var a artifacts.Envelope
		h.must(h.store.Read(h.ctx, func(tx nodes.Tx) (err error) { a, err = tx.Artifact(id); return err }))
		content, err := h.engine.Content.Get(h.ctx, a.Digest)
		h.must(err)
		inputs = append(inputs, executors.Input{Kind: a.Kind, Content: content})
	}
	told, err := h.engine.Knowledge(h.ctx, h.last().ID, n.Stage, inputs)
	h.must(err)
	return told
}

// fed ends an attempt that was given what Reel would give it, but for the documents left out.
func (h *harness) fed(res executors.Result, without ...string) {
	h.Helper()
	told := h.told()
	told.Given = slices.DeleteFunc(told.Given, func(g knowledge.Given) bool { return slices.Contains(without, g.Path) })
	h.handed(res, told)
}

// handed ends an attempt that was given this.
func (h *harness) handed(res executors.Result, told nodes.Told) {
	h.Helper()
	a := h.claim(h.last().ID)
	h.must(h.engine.Gave(h.ctx, a.ID, told))
	h.must(h.engine.Finish(h.ctx, a.ID, res))
}

// toVerify leads a T1 run to its verification; no stage before it was given the bound document.
func (h *harness) toVerify(mode nodes.Switch, shape ...func(*process.Process)) nodes.Run {
	h.Helper()
	r := h.started(mode, process.T1, "", shape...)
	for h.stage() != "verify" {
		stage, _ := h.last().Route.Stage(h.stage())
		res := output(stage.Output)
		if stage.Output == artifacts.Change {
			res = changing(1, "")
		}
		h.fed(res, goDoc)
	}
	return r
}

// stops says that the run waits for a person with nothing ready.
func (h *harness) stops(repairs int, want ...string) {
	h.Helper()
	r := h.last()
	if r.Status != nodes.RunWaiting || r.Need != nodes.NeedVerification || !strings.HasPrefix(r.Reason, "not ready: ") ||
		h.decided("repair") != repairs || h.projectNow().Failures != 0 {
		h.Fatalf("%s %s %q, %d repairs, %d failures", r.Status, r.Need, r.Reason, h.decided("repair"), h.projectNow().Failures)
	}
	for _, w := range want {
		if !strings.Contains(r.Reason, w) {
			h.Errorf("%q does not say %q", r.Reason, w)
		}
	}
	h.state("active", map[string]int{"run.proven": 0})
}

// goesOn says that the gate let the run pass its verification with nothing to say.
func (h *harness) goesOn(warned int) {
	h.Helper()
	h.goTo("consolidate")
	if got := h.said("knowledge.not_given"); len(got) != warned || h.decided("repair") != 0 {
		h.Fatalf("%d repairs, %+v", h.decided("repair"), got)
	}
}

// returned says that the change is back with the stage that wrote it, which is told what to read.
func (h *harness) returned() {
	h.Helper()
	h.goTo("implement")
	got := h.ledgerGiven()
	for _, want := range []string{"## Knowledge to check against", owedLine, "leave the change as it is"} {
		if !strings.Contains(got, want) {
			h.Fatalf("no %q in\n%s", want, got)
		}
	}
	// The verification passed: given as an input, it would read as one that did not.
	if v := h.given(artifacts.Verification); len(v) != 0 {
		h.Errorf("the verification is given: %q", v)
	}
	if !slices.Contains(h.told().Given, knowledge.Given{Object: h.source.Knows.Tree[goDoc].Object, Path: goDoc, Reason: "paths: a.go"}) {
		h.Errorf("%+v", h.told().Given)
	}
}

// AC-01, AC-02: a document the change binds and no stage was given is read before the work is ready.
func TestTheChangeReadsWhatItBinds(t *testing.T) {
	t.Parallel()
	for _, mode := range []nodes.Switch{nodes.Off, nodes.Stops, nodes.Free} {
		h := newHarness(t, mode)
		h.source.Knows = commit(map[string]string{goDoc: document("")})
		h.toVerify(mode)
		h.fed(proved(), goDoc)
		h.returned()
		if got := h.reason("knowledge.not_given"); got != owedLine || h.decided("repair") != 1 || h.projectNow().Failures != 0 {
			t.Fatalf("%q, %d repairs", got, h.decided("repair"))
		}
		h.state("active", map[string]int{"run.proven": 0, "task.ready": 0, "run.not_ready": 0})
		h.fed(changing(1, ""))
		h.fed(proved())
		h.goTo("consolidate")
		h.state(map[nodes.Switch]string{nodes.Off: "active", nodes.Stops: "ready", nodes.Free: "ready"}[mode],
			map[string]int{"run.proven": 1, "knowledge.not_given": 1})
	}
}

// What counts is what a completed attempt was given, as it is now.
func TestWhatCountsAsGiven(t *testing.T) {
	t.Parallel()
	// A name with a line break is written quoted, and is the same document when read back.
	const broken = ".ai/knowledge/conventions/g\no.md"
	given := func(h *harness, path string) nodes.Told {
		return nodes.Told{Stage: "analyze", Given: []knowledge.Given{{Object: h.source.Knows.Tree[path].Object, Path: path, Reason: "r"}}}
	}
	for name, c := range map[string]struct {
		docs  map[string]string
		first func(h *harness)
		// after changes the commit once the first stage was given it.
		after map[string]string
		owed  string
	}{
		"at another stage": {
			first: func(h *harness) { h.handed(output(artifacts.Specification), given(h, goDoc)) }},
		"another content": {
			first: func(h *harness) { h.handed(output(artifacts.Specification), given(h, goDoc)) },
			after: map[string]string{goDoc: document("reviewed_at: 2026-12-24\n")},
			owed:  goDoc + " (paths: a.go; changed since it was given)"},
		"an attempt that failed": {
			first: func(h *harness) {
				h.handed(failure(executors.Network), given(h, goDoc))
				h.send(output(artifacts.Specification))
			},
			owed: owedLine},
		"a name with a line break": {
			docs:  map[string]string{broken: document("")},
			first: func(h *harness) { h.handed(output(artifacts.Specification), given(h, broken)) }},
		"another name with the same look": {
			docs: map[string]string{broken: document("")},
			first: func(h *harness) {
				told := given(h, broken)
				told.Given[0].Path = `".ai/knowledge/conventions/g\no.md"`
				h.handed(output(artifacts.Specification), told)
			},
			owed: `".ai/knowledge/conventions/g\no.md" (paths: a.go)`},
	} {
		t.Run(name, func(t *testing.T) {
			h := newHarness(t, nodes.Off)
			if c.docs == nil {
				c.docs = map[string]string{goDoc: document("")}
			}
			h.source.Knows = commit(c.docs)
			h.started(nodes.Off, process.T1, "")
			c.first(h)
			if c.after != nil {
				h.source.Knows = commit(c.after)
			}
			// The globals are given by each stage, so only the bound document can be owed.
			h.fed(changing(1, ""), goDoc, broken)
			h.fed(proved(), goDoc, broken)
			if c.owed == "" {
				h.goesOn(0)
			} else if got := h.reason("knowledge.not_given"); got != c.owed {
				t.Errorf("%q, want %q", got, c.owed)
			}
		})
	}
}

// AC-04, AC-05, AC-06: these owe nothing.
func TestWhatAsksForNoKnowledge(t *testing.T) {
	t.Parallel()
	bound := func() knowledge.Base { return commit(map[string]string{goDoc: document("")}) }
	t.Run("a proposed document", func(t *testing.T) {
		h := newHarness(t, nodes.Off)
		h.source.Knows = commit(map[string]string{goDoc: strings.Replace(document(""), "active", "proposed", 1)})
		h.toVerify(nodes.Off)
		h.fed(proved())
		h.goesOn(0)
	})
	// The stages read the base commit, so what the task itself writes or marks asks for nothing.
	t.Run("the change edits a bound document and adds one", func(t *testing.T) {
		h := newHarness(t, nodes.Off)
		h.source.Knows = bound()
		h.started(nodes.Off, process.T1, "")
		h.until("implement")
		h.fed(changing(1, "", goDoc, ".ai/knowledge/conventions/new.md"))
		h.fed(proved())
		h.goesOn(0)
	})
	t.Run("a project without knowledge", func(t *testing.T) {
		h := newHarness(t, nodes.Off)
		h.verified(nodes.Off)
		h.goesOn(0)
	})
	t.Run("a run begun before the gate", func(t *testing.T) {
		h := newHarness(t, nodes.Off)
		h.source.Knows = bound()
		h.toVerify(nodes.Off, func(p *process.Process) {
			route := p.Routes[process.T1]
			route.Stages = slices.Clone(route.Stages)
			for i := range route.Stages {
				route.Stages[i].Knowledge = false
			}
			p.Routes[process.T1] = route
		})
		h.fed(proved(), goDoc)
		h.goesOn(0)
	})
}

// AC-06: a T0 task is told and passes, whether the knowledge can be read or not.
func TestAT0IsOnlyToldWhatWasNotGiven(t *testing.T) {
	t.Parallel()
	for name, broken := range map[string]bool{"not given": false, "not readable": true} {
		t.Run(name, func(t *testing.T) {
			h := newHarness(t, nodes.Off)
			h.source.Knows = commit(map[string]string{goDoc: document("")})
			h.started(nodes.Off, process.T0, "")
			h.fed(changing(1, ""), goDoc)
			if broken {
				h.source.Knows = commit(map[string]string{goDoc: document("requires: [absent]\n")})
				h.send(proved())
			} else {
				h.fed(proved(), goDoc)
			}
			h.goesOn(1)
			want := owedLine
			if broken {
				want = "requires unknown or inactive document: absent"
			}
			if got := h.reason("knowledge.not_given"); !strings.Contains(got, "a T0 task passes") || !strings.Contains(got, want) {
				t.Errorf("%q", got)
			}
		})
	}
}

// What cannot be read cannot be given, so no repair is spent on it.
func TestUnreadableKnowledgeWaits(t *testing.T) {
	t.Parallel()
	h := newHarness(t, nodes.Stops)
	h.source.Knows = commit(map[string]string{goDoc: document("")})
	h.toVerify(nodes.Stops)
	h.source.Knows = commit(map[string]string{goDoc: document("requires: [absent]\n")})
	h.send(proved())
	h.stops(0, "context: "+goDoc+" requires unknown or inactive document: absent")
}

// unreadable is a harness's tasks whose files cannot be read.
type unreadable struct{ tasks }

func (unreadable) Read(string, string) (nodes.TaskFiles, error) {
	return nodes.TaskFiles{}, errors.New("open /Users/someone/state: denied")
}

// A fault of the reading keeps the result of the attempt, and the journal no path of the person's.
func TestAFaultOfTheReadingWaits(t *testing.T) {
	t.Parallel()
	h := newHarness(t, nodes.Stops)
	h.source.Knows = commit(map[string]string{goDoc: document("")})
	h.toVerify(nodes.Stops)
	h.engine.Tasks = unreadable{h.files}
	h.send(proved())
	h.stops(0, "what the change binds could not be read")
	if got := h.last().Reason + h.reason("knowledge.not_given"); strings.Contains(got, "/Users") {
		t.Error(got)
	}
}

// AC-03, AC-07: the same list is sent back once; then a person decides, after a restart too.
func TestTheSameListIsReturnedOnce(t *testing.T) {
	t.Parallel()
	// The gate stands by its own mark: a verification that is asked no evidence has it too.
	for name, shape := range map[string]func(*process.Process){"asked evidence": func(*process.Process) {}, "asked none": unmarked} {
		t.Run(name, func(t *testing.T) { sameListOnce(t, shape) })
	}
}

func sameListOnce(t *testing.T, shape func(*process.Process)) {
	h := newHarness(t, nodes.Stops)
	h.source.Knows = commit(map[string]string{goDoc: document("")})
	r := h.toVerify(nodes.Stops, shape)
	h.fed(proved(), goDoc)
	h.returned()
	// The agent that was sent back was not given it either.
	h.send(changing(1, ""))
	h.fed(proved(), goDoc)
	h.stops(1, owedLine, "the stage implement reads it")
	h.must(h.engine.Recover(h.ctx, func(nodes.Run, nodes.Attempt) nodes.Proof { return nodes.Proof{} }))
	h.stops(1, owedLine)
	h.must(h.engine.SetRunMode(h.ctx, r.ID, nodes.AutopilotFree))
	h.stops(1, owedLine)
	h.must(h.engine.Repeat(h.ctx, r.ID))
	if h.last().Status == nodes.RunReady {
		h.must(h.activate())
	}
	h.fed(proved(), goDoc)
	h.stops(1, owedLine)
	// A person who sends it back tells the agent the same as Reel did.
	h.must(h.engine.Rework(h.ctx, r.ID, ""))
	if h.last().Status == nodes.RunReady {
		h.must(h.activate())
	}
	h.returned()
	h.fed(changing(1, ""))
	h.fed(proved())
	h.goTo("consolidate")
	if got := h.said("run.not_ready"); len(got) != 2 {
		h.Errorf("%+v", got)
	}
}

// AC-03: the two repairs of a run are shared with the verification.
func TestNoRepairIsLeftForKnowledge(t *testing.T) {
	t.Parallel()
	h := newHarness(t, nodes.Off)
	h.source.Knows = commit(map[string]string{goDoc: document("")})
	h.toVerify(nodes.Off)
	for tree := 2; tree <= 3; tree++ {
		h.fed(checked("failed", "failed", "go: test: fail"), goDoc)
		h.send(changing(tree, ""))
	}
	h.send(proved())
	h.stops(2, owedLine)
}

func TestMissingRecordsAndKnowledgeWaitTogether(t *testing.T) {
	t.Parallel()
	h := newHarness(t, nodes.Stops)
	h.source.Knows = commit(map[string]string{goDoc: document("")})
	r := h.toVerify(nodes.Stops)
	h.must(h.store.Write(h.ctx, func(tx nodes.Tx) error {
		f := nodes.Finding{ID: "F9", Severity: "P1", Status: nodes.FindingOpen, Where: "a.go:1", Summary: "one"}
		f.Project, f.Task, f.Run = r.Project, r.Task, r.ID
		return tx.AppendFinding(f)
	}))
	h.fed(proved(), goDoc)
	h.stops(0, "F9", owedLine)
}

// A return for reading is no fix that failed: the tree need not change, and a check that is red
// again after it was green in between.
func TestAReturnForReadingIsNoSignOfACircle(t *testing.T) {
	t.Parallel()
	h := newHarness(t, nodes.Off)
	h.source.Knows = commit(map[string]string{goDoc: document("")})
	h.toVerify(nodes.Off)
	red := checked("failed", "failed", "go: test: fail")
	h.fed(red, goDoc)
	h.send(changing(2, ""))
	h.send(proved())
	h.goTo("implement")
	h.send(changing(2, ""))
	h.send(red)
	h.waitsOnChecks(nodes.Off, 2)
	if got := h.said("run.stuck"); len(got) != 0 {
		t.Errorf("%+v", got)
	}
}
