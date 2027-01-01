package nodes_test

import (
	"cmp"
	"errors"
	"slices"
	"testing"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/journal"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/process"
	"github.com/fapost-reel/reel/domain/process/processtest"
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
		if got := m.Executor("", stage, template); got != want {
			t.Errorf("%s: %+v, want %+v", stage, got, want)
		}
	}
	reel := executors.Executor{Runtime: executors.Reel}
	if got := m.Executor("", process.Ship, reel); got != reel {
		t.Errorf("ship got a model: %+v", got)
	}
	if got := m.Conversation(template); got != fable {
		t.Errorf("a conversation: %+v", got)
	}
	h.ofStage("implement", executors.Executor{})
	if got := h.models().Executor("", "implement", template); got != haiku {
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

// ofKind chooses the model of one stage in one kind of route.
func (h *harness) ofKind(kind nodes.RouteKind, stage string, e executors.Executor) {
	h.Helper()
	h.must(h.engine.SetClassModel(h.ctx, h.project, kind, stage, e))
}

// A choice for one class holds in that class alone: implement of a T1 and of a T4 each begin on
// their own.
func TestEachClassTakesItsOwnModel(t *testing.T) {
	choose := func(h *harness) {
		h.ofStage("implement", fable)
		h.ofKind("T1", "implement", haiku)
		h.ofKind("T4", "implement", opus)
	}
	local := newHarness(t, nodes.Off)
	choose(local)
	r := local.manual("a")
	local.end(r.ID, output(artifacts.Specification))
	local.takes(r.ID, haiku)

	critical := newHarness(t, nodes.Off)
	choose(critical)
	r, _ = critical.atThree(nodes.Off)
	critical.approve()
	critical.goTo("implement")
	critical.takes(critical.last().ID, opus)
}

// The routes of a release carry T2, and take what was chosen for a release, not for T2.
func TestAReleaseTakesItsOwnModel(t *testing.T) {
	h := newHarness(t, nodes.Off)
	h.ofKind("T2", "analyze", haiku)
	h.ofKind(nodes.ReleaseKind, "analyze", opus)
	r := h.releasing()
	if got := h.run(r.ID); got.Class != process.T2 || got.Kind() != nodes.ReleaseKind {
		t.Fatalf("a release of class %s is of kind %s", got.Class, got.Kind())
	}
	h.takes(r.ID, opus)

	// A choice for a release alone leaves a T2 on the template, and one for T2 alone the release.
	for _, c := range []struct {
		kind    nodes.RouteKind
		release bool
	}{{nodes.ReleaseKind, false}, {"T2", true}} {
		h := newHarness(t, nodes.Off)
		h.ofKind(c.kind, "analyze", opus)
		var run nodes.Run
		if c.release {
			run = h.releasing()
		} else {
			h.source.Proc = processtest.Classes()
			run = h.classed(nodes.Off, process.T2, process.Full)
		}
		h.takes(run.ID, template)
	}
}

// The first found holds: the class and the stage, the stage, the general one, the process. A reset
// gives the next of them back.
func TestAChoiceForAClassComesFirst(t *testing.T) {
	h := newHarness(t, nodes.Off)
	h.general(haiku)
	h.ofStage("implement", opus)
	h.ofKind("T4", "implement", fable)
	takes := func(kind nodes.RouteKind, stage string, want executors.Executor) {
		t.Helper()
		if got := h.models().Executor(kind, stage, template); got != want {
			t.Errorf("%q %s: %+v, want %+v", kind, stage, got, want)
		}
	}
	takes("T4", "implement", fable)
	takes("T1", "implement", opus)
	takes("", "implement", opus)
	takes("T4", "analyze", haiku)
	reel := executors.Executor{Runtime: executors.Reel}
	if got := h.models().Executor("T4", process.Ship, reel); got != reel {
		t.Errorf("ship got a model: %+v", got)
	}
	h.ofKind("T4", "implement", executors.Executor{})
	takes("T4", "implement", opus)
	h.ofStage("implement", executors.Executor{})
	takes("T4", "implement", haiku)
	h.general(executors.Executor{})
	takes("T4", "implement", template)
	h.ofKind("T4", "implement", fable)
	takes("T4", "implement", fable)
	h.must(h.engine.ResetModels(h.ctx, h.project))
	takes("T4", "implement", template)
}

// A record without a choice for a class is of form 1, byte for byte what it always was.
func TestARecordOfTheFirstFormStaysAsItWas(t *testing.T) {
	h := newHarness(t, nodes.Off)
	h.general(opus)
	h.ofStage("implement", haiku)
	want := `{"schema":1,"general":{"runtime":"claude-code","provider":"subscription","model":"opus"},` +
		`"stages":{"implement":{"runtime":"claude-code","provider":"subscription","model":"haiku"}}}`
	if got := h.projectNow().Models; got != want {
		t.Errorf("the record is %s", got)
	}
	m, err := nodes.ModelsOf(want)
	h.must(err)
	if m.General != opus || m.Stages["implement"] != haiku {
		t.Errorf("read %+v", m)
	}
}

// A choice for a class takes the record to form 2, which an older build refuses; taking the last
// one back gives the record it was. A kind nobody knows makes it unreadable.
func TestARecordHoldingAClassIsOfTheSecondForm(t *testing.T) {
	h := newHarness(t, nodes.Off)
	h.general(opus)
	before := h.projectNow().Models
	h.ofKind("T4", "implement", haiku)
	want := `{"schema":2,"general":{"runtime":"claude-code","provider":"subscription","model":"opus"},` +
		`"classes":{"T4":{"implement":{"runtime":"claude-code","provider":"subscription","model":"haiku"}}}}`
	if got := h.projectNow().Models; got != want {
		t.Errorf("the record is %s", got)
	}
	if m := h.models(); m.Classes["T4"]["implement"] != haiku {
		t.Errorf("read %+v", m)
	}
	h.ofKind("T4", "implement", executors.Executor{})
	if got := h.projectNow().Models; got != before {
		t.Errorf("after the last reset %s, want %s", got, before)
	}

	// A lone choice for a class is kept too.
	h.general(executors.Executor{})
	h.ofKind(nodes.ReleaseKind, "verify", haiku)
	if m := h.models(); m.Classes[nodes.ReleaseKind]["verify"] != haiku {
		t.Errorf("a lone choice: %q", h.projectNow().Models)
	}

	unknown := `{"schema":2,"general":{"runtime":"claude-code","provider":"subscription","model":"opus"},` +
		`"classes":{"T5":{"implement":{"runtime":"claude-code","provider":"subscription","model":"haiku"}}}}`
	m, err := nodes.ModelsOf(unknown)
	if !errors.Is(err, nodes.ErrRefused) || m.General != (executors.Executor{}) || len(m.Classes) != 0 {
		t.Errorf("an unknown kind reads as %+v, %v", m, err)
	}
}

// Over lays on each route what was chosen for its kind, at every depth; the routes of a release
// take the release's, though they carry T2.
func TestTheProcessShownTakesEachKindsChoice(t *testing.T) {
	h := newHarness(t, nodes.Off)
	proc := processtest.Critical()
	proc.Release, proc.ReleaseAgain = processtest.Shipping(process.T2), processtest.Shipping(process.T2)
	proc.ReleaseAgain.Stages = proc.ReleaseAgain.Stages[1:]
	h.source.Proc = proc
	kinds := map[nodes.RouteKind]executors.Executor{"T1": haiku, "T2": opus, "T4": fable, nodes.ReleaseKind: claude("opus-4")}
	for kind, e := range kinds {
		h.ofKind(kind, "implement", e)
		h.ofKind(kind, process.ReReview, e)
	}
	shown, err := h.engine.Process(h.ctx, h.project, "abc")
	h.must(err)
	check := func(what string, route process.Route, kind nodes.RouteKind) {
		t.Helper()
		if len(route.Stages) == 0 {
			t.Fatalf("no route %s", what)
		}
		want := cmp.Or(kinds[kind], template)
		if s, at := route.Stage("implement"); at >= 0 && s.Executor != want {
			t.Errorf("%s implement: %+v, want %+v", what, s.Executor, want)
		}
		if route.HasReReview() && route.ReReview.Executor != want {
			t.Errorf("%s re-review: %+v, want %+v", what, route.ReReview.Executor, want)
		}
	}
	for class, route := range shown.Routes {
		check(string(class), route, nodes.ClassKind(class))
	}
	for depth, routes := range shown.Depths {
		for class, route := range routes {
			check(string(class)+" "+string(depth), route, nodes.ClassKind(class))
		}
	}
	check("release", shown.Release, nodes.ReleaseKind)
	check("release again", shown.ReleaseAgain, nodes.ReleaseKind)
}

// The choice for a class is no part of a route either.
func TestAChoiceForAClassStaysOutOfTheRoute(t *testing.T) {
	h := newHarness(t, nodes.Off)
	h.ofKind("T1", "analyze", opus)
	r := h.manual("a")
	route := h.source.Proc.Routes[process.T1]
	if r.Route.Version != route.Version || r.Route.Stages[0].Executor != template {
		t.Errorf("the run's route: %s %+v", r.Route.Version, r.Route.Stages[0].Executor)
	}
	p, err := h.engine.Process(h.ctx, h.project, "abc")
	h.must(err)
	if got := p.Routes[process.T1].Version; got != route.Version {
		t.Errorf("the version shown is %s, want %s", got, route.Version)
	}
}

// An agent chooses no model for a class, and what cannot be chosen is refused; a change is in the
// journal.
func TestAChoiceForAClassIsAPersons(t *testing.T) {
	h := newHarness(t, nodes.Off)
	agent := nodes.As(h.ctx, journal.Who{Actor: journal.Agent, Conversation: "c-1", Client: "claude-code"})
	for what, err := range map[string]error{
		"an agent":         h.engine.SetClassModel(agent, h.project, "T4", "implement", haiku),
		"ship":             h.engine.SetClassModel(h.ctx, h.project, "T4", process.Ship, haiku),
		"no stage's name":  h.engine.SetClassModel(h.ctx, h.project, "T4", "Not A Stage", haiku),
		"an unknown class": h.engine.SetClassModel(h.ctx, h.project, "T5", "implement", haiku),
		"no kind":          h.engine.SetClassModel(h.ctx, h.project, "", "implement", haiku),
		"another provider": h.engine.SetClassModel(h.ctx, h.project, "T4", "implement", executors.Executor{Runtime: "claude-code", Provider: "openrouter", Model: "opus"}),
	} {
		if !errors.Is(err, nodes.ErrRefused) {
			t.Errorf("%s: %v", what, err)
		}
	}
	if got := h.projectNow().Models; got != "" {
		t.Errorf("chosen %q", got)
	}
	h.ofKind("T4", "implement", opus)
	h.ofKind("T4", "implement", opus)
	h.ofKind("T4", "implement", executors.Executor{})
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
	want := []string{"person stage T4/implement claude-code/subscription/opus", "person stage T4/implement template"}
	if !slices.Equal(said, want) {
		t.Errorf("the journal says %q", said)
	}
}
