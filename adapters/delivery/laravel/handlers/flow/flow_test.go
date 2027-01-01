package flow_test

import (
	"context"
	"encoding/json"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/fapost-reel/reel/adapters/delivery/laravel/handlers/runs"
	"github.com/fapost-reel/reel/adapters/delivery/laravel/reeltest"
	"github.com/fapost-reel/reel/adapters/delivery/tools"
	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/process"
	"github.com/fapost-reel/reel/domain/process/processtest"
)

// head is all the page asks of the machine.
type head struct{ runs.Machine }

func (head) Head(context.Context, string) (string, error) { return "abc", nil }

type executor struct {
	Runtime  string `json:"runtime"`
	Provider string `json:"provider"`
	Model    string `json:"model"`
}

type shownStage struct {
	Name, Kind, Owner string
	Executor          executor
	Chosen            bool
	// Every is what "In every class" gives, Here the choice for this class or a release alone, and
	// Classes the kinds that have one for this stage.
	Every      executor
	EveryOwner string
	Here       *executor
	Classes    []string
}

type page struct {
	Providers []struct {
		Title, Runtime, Provider string
		Models                   []struct{ Name, Note string }
	}
	General, Conversations *executor
	Classify               executor
	Routes                 []struct {
		Class   string
		Stages  []shownStage
		Unshown []struct {
			Name     string
			Executor executor
		}
	}
	Depth, Memory, Problem, Broken string
}

type world struct {
	*reeltest.Env
	at string
}

func newWorld(t *testing.T) world {
	e := reeltest.New(t)
	source := &processtest.Source{Proc: processtest.Classes()}
	source.Proc.Routes[process.T1] = processtest.Shipping(process.T1)
	source.Proc.ProjectExecutors = map[string]bool{"verify": true}
	e.Engine.Source = source
	d := e.Deps()
	d.Machine = head{}
	e.Serve(d)
	return world{e, "/projects/" + e.Project.ID + "/flow"}
}

func (w world) page() (p page) {
	w.Helper()
	w.Get(w.at).Prop(w, "flow", &p)
	return p
}

// choose saves one choice and returns why it was refused.
func (w world) choose(what, stage, provider, model string) string {
	w.Helper()
	body, err := json.Marshal(map[string]string{"for": what, "stage": stage, "runtime": "claude-code", "provider": provider, "model": model})
	w.Must(err)
	var errs map[string]string
	w.Post(w.at, w.at+"/model", string(body)).Prop(w, "errors", &errs)
	return errs["model"]
}

func (w world) stage(class, name string) (kind, owner, model string, chosen bool) {
	w.Helper()
	for _, r := range w.page().Routes {
		for _, s := range r.Stages {
			if r.Class == class && s.Name == name {
				return s.Kind, s.Owner, s.Executor.Model, s.Chosen
			}
		}
	}
	w.Fatalf("no stage %s of %q", name, class)
	return
}

// AC-03, AC-04, AC-06: every stage says its model and whose it is, a choice makes it the person's,
// and a reset gives it back.
func TestThePageNamesEveryModelAndItsOwner(t *testing.T) {
	w := newWorld(t)
	p := w.page()
	var classes []string
	for _, r := range p.Routes {
		classes = append(classes, r.Class)
	}
	if !slices.Equal(classes, []string{"", "T0", "T1", "T2", "T3"}) {
		t.Errorf("routes of %q: %s", classes, p.Problem)
	}
	check := func(class, name, kind, owner, model string, chosen bool) {
		t.Helper()
		k, o, m, c := w.stage(class, name)
		if k != kind || o != owner || m != model || c != chosen {
			t.Errorf("%s %s: %s %s %s %v, want %s %s %s %v", class, name, k, o, m, c, kind, owner, model, chosen)
		}
	}
	check("", "classify", "stage", "Reel", "sonnet", false)
	check("T1", "implement", "stage", "Reel", "sonnet", false)
	check("T1", "verify", "stage", "Project", "sonnet", false)
	check("T1", "ship", "ship", "", "", false)
	if said := w.choose("stage", "implement", "subscription", "opus"); said != "" {
		t.Fatal(said)
	}
	check("T1", "implement", "stage", "Every", "opus", true)
	check("T2", "implement", "stage", "Every", "opus", true)
	if said := w.choose("general", "", "subscription", "haiku"); said != "" {
		t.Fatal(said)
	}
	check("T1", "implement", "stage", "Every", "opus", true)
	check("T1", "verify", "stage", "General", "haiku", false)
	check("T1", "ship", "ship", "", "", false)
	if got := w.page().General; got == nil || got.Model != "haiku" {
		t.Errorf("the general choice %+v", got)
	}
	w.choose("stage", "implement", "subscription", "")
	check("T1", "implement", "stage", "General", "haiku", false)
	w.choose("conversations", "", "subscription", "fable")
	if got := w.page(); got.Conversations == nil || got.Conversations.Model != "fable" || got.Classify.Model != "haiku" {
		t.Errorf("%+v %+v", got.Conversations, got.Classify)
	}
	w.Post(w.at, w.at+"/reset", "{}")
	check("T1", "verify", "stage", "Project", "sonnet", false)
	if got := w.page(); got.General != nil || got.Conversations != nil {
		t.Errorf("after the reset %+v %+v", got.General, got.Conversations)
	}
	// A choice writes nothing into the project.
	var p2 nodes.Project
	w.Must(w.Store.Read(w.Ctx, func(tx nodes.Tx) (err error) { p2, err = tx.Project(w.Project.ID); return err }))
	if left, err := os.ReadDir(p2.Path); err != nil || len(left) != 0 {
		t.Errorf("the folder holds %v, %v", left, err)
	}
}

func TestShipAndAnUnknownProviderTakeNoChoice(t *testing.T) {
	w := newWorld(t)
	for what, said := range map[string]string{
		"ship":             w.choose("stage", "ship", "subscription", "opus"),
		"another provider": w.choose("general", "", "openrouter", "opus"),
		"two words":        w.choose("general", "", "subscription", "opus 4"),
		"an unknown word":  w.choose("everything", "", "subscription", "opus"),
	} {
		if said == "" {
			t.Errorf("%s was taken", what)
		}
	}
	if got := w.page().General; got != nil {
		t.Errorf("chosen %+v", got)
	}
}

func chosen(model string) executors.Executor {
	return executors.Executor{Runtime: "claude-code", Provider: "subscription", Model: model}
}

// The models come with their provider. A name a person typed stays while any project of this Mac
// uses it.
func TestTheModelsOfAProvider(t *testing.T) {
	w := newWorld(t)
	names := func() (all []string) {
		p := w.page()
		if len(p.Providers) != 1 || p.Providers[0].Title != "Claude" || p.Providers[0].Provider != "subscription" {
			t.Fatalf("%+v", p.Providers)
		}
		for _, m := range p.Providers[0].Models {
			all = append(all, m.Name)
			if (m.Name == "fable") != (m.Note != "") {
				t.Errorf("the note of %s: %q", m.Name, m.Note)
			}
		}
		return all
	}
	listed := []string{"opus", "sonnet", "haiku", "fable"}
	if got := names(); !slices.Equal(got, listed) {
		t.Errorf("%q", got)
	}
	other := w.AddProject("other")
	choice := "claude-opus-4-1"
	w.Must(w.Engine.SetModel(w.Ctx, other.ID, chosen(choice)))
	if got := names(); !slices.Equal(got, append(slices.Clone(listed), choice)) {
		t.Errorf("with a typed name: %q", got)
	}
	w.Must(w.Engine.ResetModels(w.Ctx, other.ID))
	if got := names(); !slices.Equal(got, listed) {
		t.Errorf("once nobody uses it: %q", got)
	}
	w.Must(w.Engine.SetClassModel(w.Ctx, other.ID, "T4", "implement", chosen(choice)))
	if got := names(); !slices.Equal(got, append(slices.Clone(listed), choice)) {
		t.Errorf("with a name typed for one class: %q", got)
	}
}

// chooseIn saves one choice for one kind of route and returns why it was refused.
func (w world) chooseIn(class, stage, model string) string {
	w.Helper()
	body, err := json.Marshal(map[string]string{"for": "class", "class": class, "stage": stage, "runtime": "claude-code", "provider": "subscription", "model": model})
	w.Must(err)
	var errs map[string]string
	w.Post(w.at, w.at+"/model", string(body)).Prop(w, "errors", &errs)
	return errs["model"]
}

func (w world) shown(class, name string) shownStage {
	w.Helper()
	for _, r := range w.page().Routes {
		for _, s := range r.Stages {
			if r.Class == class && s.Name == name {
				return s
			}
		}
	}
	w.Fatalf("no stage %s of %q", name, class)
	return shownStage{}
}

// releasing gives the project's process a route of a release.
func (w world) releasing() {
	source := w.Engine.Source.(*processtest.Source)
	source.Proc.Release = processtest.Shipping(process.T2)
}

// The page says whose each model is, in one class, in every class and in a release, and what a
// reset of one choice gives back.
func TestThePageNamesTheModelOfEachClassAndOfARelease(t *testing.T) {
	w := newWorld(t)
	w.releasing()
	var classes []string
	for _, r := range w.page().Routes {
		classes = append(classes, r.Class)
	}
	if !slices.Equal(classes, []string{"", "T0", "T1", "T2", "T3", "release"}) {
		t.Fatalf("routes of %q", classes)
	}
	w.choose("stage", "implement", "subscription", "opus")
	for _, said := range []string{w.chooseIn("T1", "implement", "haiku"), w.chooseIn("release", "implement", "fable")} {
		if said != "" {
			t.Fatal(said)
		}
	}
	type want struct {
		owner, model string
		here         string
	}
	check := func(class string, c want) {
		t.Helper()
		s := w.shown(class, "implement")
		here := ""
		if s.Here != nil {
			here = s.Here.Model
		}
		if s.Owner != c.owner || s.Executor.Model != c.model || here != c.here {
			t.Errorf("%s: %s %s, here %q; want %+v", class, s.Owner, s.Executor.Model, here, c)
		}
		if s.Every.Model != "opus" || s.EveryOwner != "Every" || !s.Chosen || !slices.Equal(s.Classes, []string{"T1", "release"}) {
			t.Errorf("%s in every class: %s %s %v %v", class, s.EveryOwner, s.Every.Model, s.Chosen, s.Classes)
		}
	}
	check("T1", want{"Class", "haiku", "haiku"})
	check("T2", want{"Every", "opus", ""})
	check("release", want{"Class", "fable", "fable"})
	w.chooseIn("T1", "implement", "")
	if s := w.shown("T1", "implement"); s.Owner != "Every" || s.Executor.Model != "opus" || s.Here != nil {
		t.Errorf("after the reset of the class: %+v", s)
	}
	for what, said := range map[string]string{
		"ship":             w.chooseIn("T1", "ship", "opus"),
		"no class":         w.chooseIn("", "implement", "opus"),
		"an unknown class": w.chooseIn("T9", "implement", "opus"),
	} {
		if said == "" {
			t.Errorf("%s was taken", what)
		}
	}
	w.Post(w.at, w.at+"/reset", "{}")
	if s := w.shown("release", "implement"); s.Here != nil || len(s.Classes) != 0 || s.Owner != "Reel" {
		t.Errorf("after the reset of all: %+v", s)
	}
}

// A choice for a stage that the person's depth leaves out still holds for a task that takes the
// full route, so the page shows it beside the route, and takes it back.
func TestAChoiceOffYourDepthStaysInSight(t *testing.T) {
	w := newWorld(t)
	if said := w.chooseIn("T2", "plan", "opus"); said != "" {
		t.Fatal(said)
	}
	unshown := func() (all []string) {
		for _, r := range w.page().Routes {
			for _, s := range r.Unshown {
				all = append(all, r.Class+" "+s.Name+" "+s.Executor.Model)
			}
		}
		return all
	}
	if got := unshown(); len(got) != 0 {
		t.Errorf("on the full depth: %q", got)
	}
	w.Must(w.Engine.SetDepth(w.Ctx, w.Project.ID, process.Lean))
	if got := unshown(); !slices.Equal(got, []string{"T2 plan opus"}) {
		t.Errorf("on lean: %q", got)
	}
	w.chooseIn("T2", "plan", "")
	if got := unshown(); len(got) != 0 {
		t.Errorf("after the reset: %q", got)
	}
}

// A run of an older commit may still take a choice for a stage that the process has dropped since.
func TestAChoiceForADroppedStageStaysInSight(t *testing.T) {
	w := newWorld(t)
	for _, kind := range []string{"T2", "release"} {
		if said := w.chooseIn(kind, "polish", "opus"); said != "" {
			t.Fatal(said)
		}
		// The world's process gives no release, so the choice alone brings that tab.
		var got []string
		for _, r := range w.page().Routes {
			for _, s := range r.Unshown {
				got = append(got, r.Class+" "+s.Name)
			}
		}
		if !slices.Equal(got, []string{kind + " polish"}) {
			t.Errorf("chosen in %s: %q", kind, got)
		}
		w.chooseIn(kind, "polish", "")
	}
}

// AC-07: an agent has no tool that chooses a model.
func TestNoToolOfAnAgentChoosesAModel(t *testing.T) {
	for _, tool := range tools.All() {
		if said := strings.ToLower(tool.Name + " " + string(tool.InputSchema)); strings.Contains(said, "model") || strings.Contains(said, "executor") {
			t.Errorf("the tool %s: %s", tool.Name, said)
		}
	}
}
