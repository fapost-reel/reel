package nodes_test

import (
	"errors"
	"slices"
	"testing"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/journal"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/process"
)

func claude(model string) executors.Executor {
	return executors.Executor{Runtime: "claude-code", Provider: "subscription", Model: model}
}

var opus, haiku, fable, template = claude("opus"), claude("haiku"), claude("fable"), claude("sonnet")

func (h *harness) models() nodes.Models {
	h.Helper()
	m, err := nodes.ModelsOf(h.projectNow().Models)
	h.must(err)
	return m
}

// general chooses the model of every stage.
func (h *harness) general(e executors.Executor) {
	h.Helper()
	h.must(h.engine.SetModel(h.ctx, h.project, e))
}

func (h *harness) ofStage(stage string, e executors.Executor) {
	h.Helper()
	h.must(h.engine.SetStageModel(h.ctx, h.project, stage, e))
}

// takes checks the executor of the next attempt and of its node.
func (h *harness) takes(run string, want executors.Executor) nodes.Attempt {
	h.Helper()
	a := h.claim(run)
	if a.Requested != want {
		h.Errorf("the attempt asks for %+v, want %+v", a.Requested, want)
	}
	if got := h.node(run).Executor; got != want {
		h.Errorf("the node holds %+v, want %+v", got, want)
	}
	return a
}

// The choice stands in no route: a run keeps the process's own, and its version.
func TestAChoiceStaysOutOfTheRoute(t *testing.T) {
	h := newHarness(t, nodes.Off)
	h.general(opus)
	r := h.manual("a")
	route := h.source.Proc.Routes[process.T1]
	if r.Route.Version != route.Version {
		t.Errorf("the run's version is %s, want %s", r.Route.Version, route.Version)
	}
	for _, s := range r.Route.Stages {
		if s.Executor != template {
			t.Errorf("%s of the run's route: %+v", s.Name, s.Executor)
		}
	}
	// A node that did not begin holds the template; its first attempt takes the choice.
	if got := h.node(r.ID).Executor; got != template {
		t.Errorf("a waiting node holds %+v", got)
	}
	h.takes(r.ID, opus)

	p, err := h.engine.Process(h.ctx, h.project, "abc")
	h.must(err)
	shown := p.Routes[process.T1]
	if shown.Version != route.Version || shown.Stages[0].Executor != opus {
		t.Errorf("the process with the choice: %s %+v", shown.Version, shown.Stages[0].Executor)
	}
	if h.source.Proc.Routes[process.T1].Stages[0].Executor != template {
		t.Error("the choice was written into the template")
	}
}

// A running node finishes on its model, and so does its own second attempt. The next stage takes
// what is chosen when it begins.
func TestAStageTakesTheChoiceWhenItBegins(t *testing.T) {
	h := newHarness(t, nodes.Off)
	r := h.manual("a")
	h.general(opus)
	a := h.takes(r.ID, opus)
	h.general(haiku)
	h.must(h.engine.Finish(h.ctx, a.ID, failure(executors.Validation)))
	b := h.takes(r.ID, opus)
	if b.Number != 2 {
		t.Fatalf("attempt %d", b.Number)
	}
	h.must(h.engine.Finish(h.ctx, b.ID, output(artifacts.Specification)))
	h.takes(r.ID, haiku)
}

// A node that waited before its first attempt, as under a pause, begins with the newest choice.
func TestAPausedNodeTakesTheNewChoice(t *testing.T) {
	h := newHarness(t, nodes.Off)
	r := h.manual("a")
	h.general(haiku)
	h.must(h.engine.Pause(h.ctx, r.ID, ""))
	if got := h.run(r.ID); got.Need != nodes.NeedPaused || h.node(r.ID).Status != nodes.NodePending {
		t.Fatalf("paused: %s %s, the node %s", got.Status, got.Need, h.node(r.ID).Status)
	}
	h.general(opus)
	h.must(h.engine.Resume(h.ctx, r.ID, ""))
	h.takes(r.ID, opus)
}

// A wrong name is one configuration error: no second attempt is spent, and Repeat grows a new node
// that takes the model chosen since, though the old node had attempts left.
func TestRepeatTakesTheNewChoice(t *testing.T) {
	h := newHarness(t, nodes.Off)
	r := h.manual("a")
	h.ofStage("analyze", claude("claude-nonsense-9"))
	a := h.takes(r.ID, claude("claude-nonsense-9"))
	h.must(h.engine.Finish(h.ctx, a.ID, failure(executors.Configuration)))
	if got := h.run(r.ID); got.Status != nodes.RunWaiting || got.Need != nodes.NeedAccess {
		t.Fatalf("after a configuration error the run is %s %s", got.Status, got.Need)
	}
	h.ofStage("analyze", opus)
	old := h.node(r.ID)
	h.must(h.engine.Repeat(h.ctx, r.ID))
	if n := h.node(r.ID); n.ID == old.ID || n.From != old.ID {
		t.Fatalf("Repeat kept the node: %+v", n)
	}
	h.takes(r.ID, opus)
}

// The order: the stage's choice, the general one, what the process names. A reset of a stage and of
// everything give the template back.
func TestTheOrderOfTheChoices(t *testing.T) {
	h := newHarness(t, nodes.Off)
	h.general(haiku)
	h.ofStage("implement", opus)
	h.must(h.engine.SetConversationModel(h.ctx, h.project, fable))
	m := h.models()
	for stage, want := range map[string]executors.Executor{"implement": opus, "analyze": haiku} {
		if got := m.Executor(stage, template); got != want {
			t.Errorf("%s: %+v, want %+v", stage, got, want)
		}
	}
	reel := executors.Executor{Runtime: executors.Reel}
	if got := m.Executor(process.Ship, reel); got != reel {
		t.Errorf("ship got a model: %+v", got)
	}
	if got := m.Conversation(template); got != fable {
		t.Errorf("a conversation: %+v", got)
	}
	h.ofStage("implement", executors.Executor{})
	if got := h.models().Executor("implement", template); got != haiku {
		t.Errorf("after the stage's reset: %+v", got)
	}
	h.ofStage("classify", opus)
	h.must(h.engine.SetConversationModel(h.ctx, h.project, executors.Executor{}))
	if got := h.models().Conversation(template); got != opus {
		t.Errorf("a conversation with none of its own follows classify: %+v", got)
	}
	h.must(h.engine.ResetModels(h.ctx, h.project))
	if got := h.projectNow().Models; got != "" {
		t.Errorf("after the reset the record is %q", got)
	}
	r := h.manual("a")
	h.takes(r.ID, template)
}

func TestAnAgentChoosesNoModel(t *testing.T) {
	h := newHarness(t, nodes.Off)
	h.general(opus)
	agent := nodes.As(h.ctx, journal.Who{Actor: journal.Agent, Conversation: "c-1", Client: "claude-code"})
	for what, err := range map[string]error{
		"general":       h.engine.SetModel(agent, h.project, haiku),
		"a stage":       h.engine.SetStageModel(agent, h.project, "implement", haiku),
		"conversations": h.engine.SetConversationModel(agent, h.project, haiku),
		"a reset":       h.engine.ResetModels(agent, h.project),
	} {
		if !errors.Is(err, nodes.ErrRefused) {
			t.Errorf("%s: %v", what, err)
		}
	}
	if m := h.models(); m.General != opus || len(m.Stages) != 0 {
		t.Errorf("now %+v", m)
	}
}

func TestWhatCannotBeChosenIsRefused(t *testing.T) {
	h := newHarness(t, nodes.Off)
	for what, err := range map[string]error{
		"ship":             h.engine.SetStageModel(h.ctx, h.project, process.Ship, opus),
		"no stage's name":  h.engine.SetStageModel(h.ctx, h.project, "Not A Stage", opus),
		"another provider": h.engine.SetModel(h.ctx, h.project, executors.Executor{Runtime: "claude-code", Provider: "openrouter", Model: "opus"}),
		"another runtime":  h.engine.SetModel(h.ctx, h.project, executors.Executor{Runtime: "codex", Provider: "subscription", Model: "opus"}),
		"Reel's own":       h.engine.SetConversationModel(h.ctx, h.project, executors.Executor{Runtime: executors.Reel}),
		"a flag":           h.engine.SetModel(h.ctx, h.project, claude("--dangerous")),
		"two words":        h.engine.SetModel(h.ctx, h.project, claude("opus 4")),
		"no model":         h.engine.SetModel(h.ctx, h.project, executors.Executor{Runtime: "claude-code", Provider: "subscription"}),
	} {
		if !errors.Is(err, nodes.ErrRefused) {
			t.Errorf("%s: %v", what, err)
		}
	}
	if got := h.projectNow().Models; got != "" {
		t.Errorf("chosen %q", got)
	}
}

// Every change and reset is in the journal once, and what changes nothing is not.
func TestTheChoicesAreInTheJournal(t *testing.T) {
	h := newHarness(t, nodes.Off)
	h.general(opus)
	h.general(opus)
	h.ofStage("implement", haiku)
	h.must(h.engine.SetConversationModel(h.ctx, h.project, fable))
	h.ofStage("implement", executors.Executor{})
	h.must(h.engine.ResetModels(h.ctx, h.project))
	h.must(h.engine.ResetModels(h.ctx, h.project))
	var said []string
	h.must(h.store.Read(h.ctx, func(tx nodes.Tx) error {
		events, err := tx.Events(0, 0)
		for _, ev := range events {
			if ev.Type == "project.models" {
				said = append(said, string(ev.Actor)+" "+ev.Reason)
			}
		}
		return err
	}))
	want := []string{"person general claude-code/subscription/opus", "person stage implement claude-code/subscription/haiku",
		"person conversations claude-code/subscription/fable", "person stage implement template", "person all template"}
	if !slices.Equal(said, want) {
		t.Errorf("the journal says %q", said)
	}
}
