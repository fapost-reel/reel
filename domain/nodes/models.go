package nodes

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"slices"

	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/journal"
	"github.com/fapost-reel/reel/domain/process"
)

// chosenModels is the journal's kind of a change of a person's choice.
const chosenModels = "project.models"

// RouteKind is the kind of route a choice of a model may be for: a class, or a release. It is a
// type of its own and never read off a route, since the routes of a release carry T2. Work with no
// class yet has none.
type RouteKind string

// ReleaseKind is the kind of both routes of a release.
const ReleaseKind RouteKind = "release"

// RouteKinds are all the kinds there are.
var RouteKinds = []RouteKind{
	ClassKind(process.T0), ClassKind(process.T1), ClassKind(process.T2), ClassKind(process.T3), ClassKind(process.T4), ReleaseKind,
}

// ClassKind is the kind of the routes of a class.
func ClassKind(class process.Class) RouteKind { return RouteKind(class) }

// Kind is the kind of the run's route.
func (r Run) Kind() RouteKind {
	if r.Release {
		return ReleaseKind
	}
	return ClassKind(r.Class)
}

// Models is what a person chose for a project: a zero executor is no choice.
type Models struct {
	General, Conversations executors.Executor
	// Stages holds in every kind of route, Classes in one kind, over Stages.
	Stages  map[string]executors.Executor
	Classes map[RouteKind]map[string]executors.Executor
}

// keptExecutor and keptModels are the record of Models in the database. keptForm says why the
// schema stands beside the fields. The record is of the second form only while it holds a choice
// for one kind of route, so that a build which knows the first alone refuses it rather than skip it.
type keptExecutor struct {
	Runtime  string `json:"runtime"`
	Provider string `json:"provider"`
	Model    string `json:"model"`
}

type keptModels struct {
	Schema        int                     `json:"schema"`
	General       *keptExecutor           `json:"general,omitempty"`
	Conversations *keptExecutor           `json:"conversations,omitempty"`
	Stages        map[string]keptExecutor `json:"stages,omitempty"`
	// Classes is by the kind of a route, then by the stage.
	Classes map[RouteKind]map[string]keptExecutor `json:"classes,omitempty"`
}

const (
	modelsForm      = 1
	modelsOfClasses = 2
)

func keptOf(e executors.Executor) *keptExecutor {
	if e == (executors.Executor{}) {
		return nil
	}
	k := keptExecutor(e)
	return &k
}

func (k *keptExecutor) executor() executors.Executor {
	if k == nil {
		return executors.Executor{}
	}
	return executors.Executor(*k)
}

// ModelsOf reads the record of a project's choice, "" for none.
func ModelsOf(record string) (Models, error) {
	m := Models{Stages: map[string]executors.Executor{}, Classes: map[RouteKind]map[string]executors.Executor{}}
	if record == "" {
		return m, nil
	}
	var k keptModels
	err := json.Unmarshal([]byte(record), &k)
	unknown := func(kind RouteKind) bool { return !slices.Contains(RouteKinds, kind) }
	if err != nil || (k.Schema != modelsForm && k.Schema != modelsOfClasses) || slices.ContainsFunc(slices.Collect(maps.Keys(k.Classes)), unknown) {
		return m, fmt.Errorf("%w: the models chosen for the project cannot be read: choose again on the page Flow", ErrRefused)
	}
	m.General, m.Conversations = k.General.executor(), k.Conversations.executor()
	for stage, e := range k.Stages {
		m.Stages[stage] = e.executor()
	}
	for kind, stages := range k.Classes {
		for stage, e := range stages {
			m.set(kind, stage, e.executor())
		}
	}
	return m, nil
}

// set keeps the choice for a stage in one kind of route; the zero executor takes it back, and a
// kind with no choice left is not kept.
func (m Models) set(kind RouteKind, stage string, choice executors.Executor) {
	if choice != (executors.Executor{}) {
		if m.Classes[kind] == nil {
			m.Classes[kind] = map[string]executors.Executor{}
		}
		m.Classes[kind][stage] = choice
		return
	}
	delete(m.Classes[kind], stage)
	if len(m.Classes[kind]) == 0 {
		delete(m.Classes, kind)
	}
}

func (m Models) record() (string, error) {
	if m.General == (executors.Executor{}) && m.Conversations == (executors.Executor{}) && len(m.Stages) == 0 && len(m.Classes) == 0 {
		return "", nil
	}
	k := keptModels{Schema: modelsForm, General: keptOf(m.General), Conversations: keptOf(m.Conversations), Stages: map[string]keptExecutor{}}
	for stage, e := range m.Stages {
		k.Stages[stage] = keptExecutor(e)
	}
	for kind, stages := range m.Classes {
		if k.Classes == nil {
			k.Schema, k.Classes = modelsOfClasses, map[RouteKind]map[string]keptExecutor{}
		}
		k.Classes[kind] = map[string]keptExecutor{}
		for stage, e := range stages {
			k.Classes[kind][stage] = keptExecutor(e)
		}
	}
	b, err := json.Marshal(k)
	return string(b), err
}

// Executor is who runs a stage of that name in a route of that kind, given who the process names:
// the person's choice for the stage in this kind, else for the stage in every kind, else their
// general one, else the process's. Reel's own stage has no model to choose.
func (m Models) Executor(kind RouteKind, stage string, named executors.Executor) executors.Executor {
	if named.Runtime == executors.Reel {
		return named
	}
	return cmp.Or(m.Classes[kind][stage], m.Stages[stage], m.General, named)
}

// Conversation is who holds a conversation about no stage, given who the process names to classify.
func (m Models) Conversation(classify executors.Executor) executors.Executor {
	return cmp.Or(m.Conversations, m.Executor("", process.Classify, classify))
}

// Over is the process with the choice laid over it. The versions of its routes stay: the choice is
// no part of a route, so this is for showing and for what is begun outside a run, and is never
// stored.
func (m Models) Over(p process.Process) process.Process {
	// The kind of a route is told by its place in the process, never by its class: the routes of a
	// release carry T2, and that of a task with no class has none.
	lay := func(kind RouteKind, r process.Route) process.Route {
		r.Stages = slices.Clone(r.Stages)
		for i, s := range r.Stages {
			r.Stages[i].Executor = m.Executor(kind, s.Name, s.Executor)
		}
		if r.ReReview.Name != "" {
			r.ReReview.Executor = m.Executor(kind, r.ReReview.Name, r.ReReview.Executor)
		}
		return r
	}
	all := func(routes process.Routes) process.Routes {
		out := maps.Clone(routes)
		for class, r := range out {
			out[class] = lay(ClassKind(class), r)
		}
		return out
	}
	p.Routes = all(p.Routes)
	p.Depths = maps.Clone(p.Depths)
	for depth, routes := range p.Depths {
		p.Depths[depth] = all(routes)
	}
	p.Unclassed, p.Release, p.ReleaseAgain = lay("", p.Unclassed), lay(ReleaseKind, p.Release), lay(ReleaseKind, p.ReleaseAgain)
	return p
}

// SetModel chooses the executor of every stage of a project; the zero executor takes it back.
func (e *Engine) SetModel(ctx context.Context, project string, choice executors.Executor) error {
	return e.setModels(ctx, project, "general", choice, func(m *Models) { m.General = choice })
}

// SetStageModel chooses the executor of one stage. The stage need not be in the process: a choice
// for one that is gone does nothing.
func (e *Engine) SetStageModel(ctx context.Context, project, stage string, choice executors.Executor) error {
	if err := chosenStage(stage); err != nil {
		return err
	}
	return e.setModels(ctx, project, "stage "+stage, choice, func(m *Models) {
		if choice == (executors.Executor{}) {
			delete(m.Stages, stage)
		} else {
			m.Stages[stage] = choice
		}
	})
}

// SetClassModel chooses the executor of one stage in one kind of route, over what SetStageModel
// chose for it.
func (e *Engine) SetClassModel(ctx context.Context, project string, kind RouteKind, stage string, choice executors.Executor) error {
	if !slices.Contains(RouteKinds, kind) {
		return fmt.Errorf("%w: there is no kind of route %q", ErrRefused, kind)
	}
	if err := chosenStage(stage); err != nil {
		return err
	}
	return e.setModels(ctx, project, "stage "+string(kind)+"/"+stage, choice, func(m *Models) { m.set(kind, stage, choice) })
}

// chosenStage refuses a stage that takes no model.
func chosenStage(stage string) error {
	switch {
	case stage == process.Ship:
		return fmt.Errorf("%w: the stage %s is Reel's own and has no model", ErrRefused, stage)
	case !process.StageName(stage):
		return fmt.Errorf("%w: %q cannot be the name of a stage", ErrRefused, stage)
	}
	return nil
}

// SetConversationModel chooses the executor of the conversations about no stage.
func (e *Engine) SetConversationModel(ctx context.Context, project string, choice executors.Executor) error {
	return e.setModels(ctx, project, "conversations", choice, func(m *Models) { m.Conversations = choice })
}

// ResetModels takes back all a person chose.
func (e *Engine) ResetModels(ctx context.Context, project string) error {
	return e.setModels(ctx, project, "all", executors.Executor{}, func(m *Models) { *m = Models{} })
}

// setModels changes a project's choice with its event. Only a person does: an agent is refused,
// whatever way it came. A record that cannot be read holds nothing worth keeping.
func (e *Engine) setModels(ctx context.Context, project, what string, choice executors.Executor, edit func(*Models)) error {
	if byAgent(ctx) {
		return fmt.Errorf("%w: only a person chooses a model", ErrRefused)
	}
	said := what + " template"
	if choice != (executors.Executor{}) {
		if !executors.Known(choice.Runtime, choice.Provider) {
			return fmt.Errorf("%w: Reel has no provider %q of the runtime %q", ErrRefused, choice.Provider, choice.Runtime)
		}
		if !executors.PlainModel(choice.Model) {
			return fmt.Errorf("%w: %q cannot be the name of a model", ErrRefused, choice.Model)
		}
		said = what + " " + choice.Runtime + "/" + choice.Provider + "/" + choice.Model
	}
	return e.write(ctx, journal.Person, func(c *change) error {
		p, err := c.Project(project)
		if err != nil {
			return err
		}
		m, err := ModelsOf(p.Models)
		if err != nil {
			m, _ = ModelsOf("")
		}
		edit(&m)
		record, err := m.record()
		if err != nil || p.Models == record {
			return err
		}
		p.Models = record
		if err := c.UpdateProject(p); err != nil {
			return err
		}
		return c.event(journal.Scope{Project: p.ID}, chosenModels, said)
	})
}
