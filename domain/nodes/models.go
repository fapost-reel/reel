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

// Models is what a person chose for a project: a zero executor is no choice.
type Models struct {
	General, Conversations executors.Executor
	Stages                 map[string]executors.Executor
}

// keptExecutor and keptModels are the record of Models in the database. keptForm says why the
// schema stands beside the fields.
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
}

const modelsForm = 1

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
	m := Models{Stages: map[string]executors.Executor{}}
	if record == "" {
		return m, nil
	}
	var k keptModels
	if err := json.Unmarshal([]byte(record), &k); err != nil || k.Schema != modelsForm {
		return m, fmt.Errorf("%w: the models chosen for the project cannot be read: choose again on the page Flow", ErrRefused)
	}
	m.General, m.Conversations = k.General.executor(), k.Conversations.executor()
	for stage, e := range k.Stages {
		m.Stages[stage] = e.executor()
	}
	return m, nil
}

func (m Models) record() (string, error) {
	if m.General == (executors.Executor{}) && m.Conversations == (executors.Executor{}) && len(m.Stages) == 0 {
		return "", nil
	}
	k := keptModels{Schema: modelsForm, General: keptOf(m.General), Conversations: keptOf(m.Conversations), Stages: map[string]keptExecutor{}}
	for stage, e := range m.Stages {
		k.Stages[stage] = keptExecutor(e)
	}
	b, err := json.Marshal(k)
	return string(b), err
}

// Executor is who runs a stage of that name, given who the process names: the person's choice for
// the stage, else their general one, else the process's. Reel's own stage has no model to choose.
func (m Models) Executor(stage string, named executors.Executor) executors.Executor {
	if named.Runtime == executors.Reel {
		return named
	}
	return cmp.Or(m.Stages[stage], m.General, named)
}

// Conversation is who holds a conversation about no stage, given who the process names to classify.
func (m Models) Conversation(classify executors.Executor) executors.Executor {
	return cmp.Or(m.Conversations, m.Executor(process.Classify, classify))
}

// Over is the process with the choice laid over it. The versions of its routes stay: the choice is
// no part of a route, so this is for showing and for what is begun outside a run, and is never
// stored.
func (m Models) Over(p process.Process) process.Process {
	lay := func(r process.Route) process.Route {
		r.Stages = slices.Clone(r.Stages)
		for i, s := range r.Stages {
			r.Stages[i].Executor = m.Executor(s.Name, s.Executor)
		}
		if r.ReReview.Name != "" {
			r.ReReview.Executor = m.Executor(r.ReReview.Name, r.ReReview.Executor)
		}
		return r
	}
	all := func(routes process.Routes) process.Routes {
		out := maps.Clone(routes)
		for class, r := range out {
			out[class] = lay(r)
		}
		return out
	}
	p.Routes = all(p.Routes)
	p.Depths = maps.Clone(p.Depths)
	for depth, routes := range p.Depths {
		p.Depths[depth] = all(routes)
	}
	p.Unclassed, p.Release, p.ReleaseAgain = lay(p.Unclassed), lay(p.Release), lay(p.ReleaseAgain)
	return p
}

// SetModel chooses the executor of every stage of a project; the zero executor takes it back.
func (e *Engine) SetModel(ctx context.Context, project string, choice executors.Executor) error {
	return e.setModels(ctx, project, "general", choice, func(m *Models) { m.General = choice })
}

// SetStageModel chooses the executor of one stage. The stage need not be in the process: a choice
// for one that is gone does nothing.
func (e *Engine) SetStageModel(ctx context.Context, project, stage string, choice executors.Executor) error {
	switch {
	case stage == process.Ship:
		return fmt.Errorf("%w: the stage %s is Reel's own and has no model", ErrRefused, stage)
	case !process.StageName(stage):
		return fmt.Errorf("%w: %q cannot be the name of a stage", ErrRefused, stage)
	}
	return e.setModels(ctx, project, "stage "+stage, choice, func(m *Models) {
		if choice == (executors.Executor{}) {
			delete(m.Stages, stage)
		} else {
			m.Stages[stage] = choice
		}
	})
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
