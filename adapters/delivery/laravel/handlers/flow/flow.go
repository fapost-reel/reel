// Package flow is the page "Flow" of a project: which model each stage runs on for this person.
package flow

import (
	"context"
	"errors"
	"maps"
	"slices"
	"time"

	"go.laravel.com/inertia"
	"go.laravel.com/web"

	"github.com/fapost-reel/reel/adapters/delivery/laravel/handlers/frame"
	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/process"
)

type Handler struct {
	Store  nodes.Store
	Engine *nodes.Engine
	Now    func() time.Time
	// Head is the commit the main checkout at root stands on; nil where Reel reads none, and NoHead
	// says why.
	Head   func(ctx context.Context, root string) (string, error)
	NoHead string
}

type executor struct {
	Runtime  string `json:"runtime"`
	Provider string `json:"provider"`
	Model    string `json:"model"`
}

type model struct {
	Name string `json:"name"`
	Note string `json:"note"`
}

type provider struct {
	Title    string  `json:"title"`
	Runtime  string  `json:"runtime"`
	Provider string  `json:"provider"`
	Models   []model `json:"models"`
}

type stage struct {
	Name string `json:"name"`
	// Kind is "stage", or "gate", "ship" or "external", which have no model to choose.
	Kind     string   `json:"kind"`
	Executor executor `json:"executor"`
	// Owner is whose the model is: "Reel", "Project", "General", "Every" or "Class", the last three
	// the person's, and "" where there is none.
	Owner string `json:"owner"`
	// Chosen says that the stage has a choice for every class, which can be taken back.
	Chosen bool `json:"chosen"`
	// Every and EveryOwner are the model and its owner without a choice for this class alone, and Here
	// is that choice.
	Every      executor  `json:"every"`
	EveryOwner string    `json:"everyOwner"`
	Here       *executor `json:"here"`
	// Classes are the kinds of route that have a choice of their own for this stage.
	Classes []string `json:"classes"`
}

// unshown is a choice for a stage that is not in the route shown: the person's depth leaves it out, or
// the process has dropped it. A task with a depth of its own, or a run of an older commit, may take it.
type unshown struct {
	Name     string   `json:"name"`
	Executor executor `json:"executor"`
}

type route struct {
	// Class is the kind of the route, a class or "release", "" for that of a task with no class.
	Class   string    `json:"class"`
	Stages  []stage   `json:"stages"`
	Unshown []unshown `json:"unshown"`
}

type flow struct {
	Providers     []provider `json:"providers"`
	General       *executor  `json:"general"`
	Conversations *executor  `json:"conversations"`
	// Classify is who classifies now, and holds the conversations while no model is chosen for them.
	Classify executor `json:"classify"`
	Routes   []route  `json:"routes"`
	Depth    string   `json:"depth"`
	Memory   string   `json:"memory"`
	// Problem is why the process cannot be read, Broken why the choice cannot.
	Problem string `json:"problem"`
	Broken  string `json:"broken"`
}

// Show is the page. The process is read from the commit the checkout stands on, as the page of a
// new task reads it.
func (h *Handler) Show(r *web.Request) *web.Response {
	var f frame.Frame
	var p nodes.Project
	var all []nodes.Project
	if err := h.Store.Read(r, func(tx nodes.Tx) (err error) {
		if f, err = frame.Load(tx, r.PathValue("project"), h.Now()); err != nil {
			return err
		}
		if p, err = tx.Project(f.Project.ID); err != nil {
			return err
		}
		all, err = tx.Projects()
		return err
	}); err != nil {
		return frame.Fail(err)
	}
	chosen, err := nodes.ModelsOf(p.Models)
	out := flow{Providers: providers(all), Routes: []route{}, Depth: string(p.Depth), Memory: string(p.Conversations),
		General: given(chosen.General), Conversations: given(chosen.Conversations)}
	if err != nil {
		out.Broken = frame.Said(err)
	}
	props := f.Props()
	// Lazy, so that a live refresh of the frame asks git nothing.
	props["flow"] = inertia.Lazy(func(ctx context.Context) (flow, error) {
		h.read(ctx, p, chosen, &out)
		return out, nil
	})
	return inertia.Render("Flow", props)
}

// read adds what the process says: the route of each class at the person's depth, and that of a
// release where the process gives one or a choice is kept for it.
func (h *Handler) read(ctx context.Context, p nodes.Project, chosen nodes.Models, out *flow) {
	proc, err := h.process(ctx, p)
	if err != nil {
		out.Problem = "The process of the project cannot be read: " + frame.Said(err)
		return
	}
	if len(proc.Unclassed.Stages) > 0 {
		out.Classify = executor(chosen.Executor("", process.Classify, proc.Unclassed.Stages[0].Executor))
	}
	// A choice holds for a kind whose route has the stage at some depth; only such a one is named.
	full := map[nodes.RouteKind]process.Route{}
	for _, class := range []process.Class{process.T0, process.T1, process.T2, process.T3, process.T4} {
		full[nodes.ClassKind(class)], _ = proc.Route(class, process.Full)
	}
	released := proc.ReleaseWhy == "" && len(proc.Release.Stages) > 0
	if released {
		full[nodes.ReleaseKind] = proc.Release
	}
	v := view{chosen: chosen, project: proc.ProjectExecutors, full: full}
	for _, class := range []process.Class{"", process.T0, process.T1, process.T2, process.T3, process.T4} {
		taken, ok := proc.Route(class, process.DepthFor("", p.Depth, class))
		if ok {
			out.Routes = append(out.Routes, v.route(nodes.ClassKind(class), taken))
		}
	}
	switch {
	case released:
		out.Routes = append(out.Routes, v.route(nodes.ReleaseKind, proc.Release))
	case len(chosen.Classes[nodes.ReleaseKind]) > 0:
		out.Routes = append(out.Routes, v.route(nodes.ReleaseKind, process.Route{}))
	}
}

func (h *Handler) process(ctx context.Context, p nodes.Project) (process.Process, error) {
	if h.Head == nil {
		return process.Process{}, errors.New(h.NoHead)
	}
	commit, err := h.Head(ctx, p.Path)
	if err != nil {
		return process.Process{}, err
	}
	// The source's own, so that whose each executor is can still be told.
	return h.Engine.Source.Process(ctx, p.Path, commit)
}

// view is what the routes of the page are told from.
type view struct {
	chosen  nodes.Models
	project map[string]bool
	full    map[nodes.RouteKind]process.Route
}

func (v view) route(kind nodes.RouteKind, taken process.Route) route {
	out := route{Class: string(kind), Stages: v.stages(kind, taken), Unshown: []unshown{}}
	for _, name := range slices.Sorted(maps.Keys(v.chosen.Classes[kind])) {
		if !slices.ContainsFunc(out.Stages, func(shown stage) bool { return shown.Name == name }) {
			out.Unshown = append(out.Unshown, unshown{Name: name, Executor: executor(v.chosen.Classes[kind][name])})
		}
	}
	return out
}

// withReReader is the stages of a route with its reader of a repair after the last reader.
func withReReader(r process.Route) []process.Stage {
	if reader, at := r.Stage(process.ReReview); at >= 0 {
		return slices.Insert(slices.Clone(r.Stages), at+1, reader)
	}
	return r.Stages
}

// owner is whose the model of a stage is in a kind of route, "" for every kind.
func (v view) owner(kind nodes.RouteKind, name string) string {
	if _, ok := v.chosen.Classes[kind][name]; ok {
		return "Class"
	}
	if _, ok := v.chosen.Stages[name]; ok {
		return "Every"
	}
	switch {
	case v.chosen.General != executors.Executor{}:
		return "General"
	case v.project[name]:
		return "Project"
	}
	return "Reel"
}

func (v view) stages(kind nodes.RouteKind, taken process.Route) []stage {
	out, gate := []stage{}, taken.Gated()
	for _, s := range withReReader(taken) {
		// The gate is no stage of the route; it is shown where a run stops at it.
		if gate && s.Output == artifacts.Change {
			out, gate = append(out, stage{Name: "gate", Kind: "gate", Classes: []string{}}), false
		}
		if s.Executor.Runtime == executors.Reel {
			out = append(out, stage{Name: s.Name, Kind: "ship", Executor: executor(s.Executor), Classes: []string{}})
			continue
		}
		one := stage{
			Name: s.Name, Kind: "stage", Executor: executor(v.chosen.Executor(kind, s.Name, s.Executor)), Owner: v.owner(kind, s.Name),
			Every: executor(v.chosen.Executor("", s.Name, s.Executor)), EveryOwner: v.owner("", s.Name),
			Classes: []string{},
		}
		_, one.Chosen = v.chosen.Stages[s.Name]
		if e, ok := v.chosen.Classes[kind][s.Name]; ok {
			one.Here = given(e)
		}
		for _, other := range nodes.RouteKinds {
			if _, ok := v.chosen.Classes[other][s.Name]; ok && slices.ContainsFunc(withReReader(v.full[other]), func(in process.Stage) bool { return in.Name == s.Name }) {
				one.Classes = append(one.Classes, string(other))
			}
		}
		out = append(out, one)
	}
	for _, s := range taken.External {
		out = append(out, stage{Name: s.Name, Kind: "external", Classes: []string{}})
	}
	return out
}

func given(e executors.Executor) *executor {
	if e == (executors.Executor{}) {
		return nil
	}
	out := executor(e)
	return &out
}

// providers are the catalog's, each with the names a person typed for any project of this Mac
// after its own. No list of them is kept.
func providers(all []nodes.Project) []provider {
	var typed []executors.Executor
	for _, p := range all {
		// What cannot be read names no model.
		m, _ := nodes.ModelsOf(p.Models)
		typed = append(typed, m.General, m.Conversations)
		for _, e := range m.Stages {
			typed = append(typed, e)
		}
		for _, stages := range m.Classes {
			typed = slices.AppendSeq(typed, maps.Values(stages))
		}
	}
	slices.SortFunc(typed, func(a, b executors.Executor) int { return slices.Compare([]string{a.Model}, []string{b.Model}) })
	var out []provider
	for _, c := range executors.Catalog() {
		one := provider{Title: c.Title, Runtime: c.Runtime, Provider: c.Name, Models: []model{}}
		for _, m := range c.Models {
			one.Models = append(one.Models, model(m))
		}
		for _, e := range typed {
			if e.Runtime == c.Runtime && e.Provider == c.Name && !slices.ContainsFunc(one.Models, func(m model) bool { return m.Name == e.Model }) {
				one.Models = append(one.Models, model{Name: e.Model})
			}
		}
		out = append(out, one)
	}
	return out
}

// Model saves one choice; an empty model takes it back.
func (h *Handler) Model(r *web.Request) *web.Response {
	form, err := r.Bind[struct {
		For      string `json:"for"`
		Class    string `json:"class"`
		Stage    string `json:"stage"`
		Runtime  string `json:"runtime"`
		Provider string `json:"provider"`
		Model    string `json:"model"`
	}]()
	if err != nil {
		return web.Fail(err)
	}
	var choice executors.Executor
	if form.Model != "" {
		choice = executors.Executor{Runtime: form.Runtime, Provider: form.Provider, Model: form.Model}
	}
	project := r.PathValue("project")
	switch form.For {
	case "general":
		err = h.Engine.SetModel(r, project, choice)
	case "stage":
		err = h.Engine.SetStageModel(r, project, form.Stage, choice)
	case "class":
		err = h.Engine.SetClassModel(r, project, nodes.RouteKind(form.Class), form.Stage, choice)
	case "conversations":
		err = h.Engine.SetConversationModel(r, project, choice)
	default:
		return web.Invalid("model", "There is no such choice.")
	}
	return answer(err)
}

// Reset takes back all of a person's choice of models.
func (h *Handler) Reset(r *web.Request) *web.Response {
	return answer(h.Engine.ResetModels(r, r.PathValue("project")))
}

func answer(err error) *web.Response {
	switch {
	case errors.Is(err, nodes.ErrRefused):
		return web.Invalid("model", frame.Said(err))
	case err != nil:
		return frame.Fail(err)
	}
	return web.Back()
}
