package lead_test

import (
	"fmt"
	"testing"
	"testing/synctest"

	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/process"
)

func claude(model string) executors.Executor {
	return executors.Executor{Runtime: "claude-code", Provider: "subscription", Model: model}
}

func (d *dialogs) choose(err error) {
	d.t.Helper()
	d.must(err)
}

// What the runtime is told and what the attempt records are the same choice, the one of the moment
// the stage begins: here the model is changed while the stage before still works.
func TestTheNextStageRunsOnWhatIsChosenNow(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t)
		w.must(w.engine(w.store).SetStageModel(w.ctx, w.project, "analyze", claude("opus")))
		w.agent.ended = func(req executors.Request) {
			if req.Stage == "analyze" {
				w.must(w.engine(w.store).SetModel(w.ctx, w.project, claude("haiku")))
			}
		}
		r := w.manual("a")
		defer w.daemon(w.store)()
		settle()
		want := map[string]executors.Executor{"analyze": claude("opus"), "implement": claude("haiku"), "verify": claude("haiku"), "consolidate": claude("haiku")}
		seen := map[string]bool{}
		for _, req := range w.agent.requests() {
			if e, ok := want[req.Stage]; ok {
				seen[req.Stage] = true
				if req.Executor != e {
					t.Errorf("%s was started on %+v, want %+v", req.Stage, req.Executor, e)
				}
			}
		}
		if len(seen) != len(want) {
			t.Errorf("started %v: %s", w.agent.stages(), w.state(r.ID))
		}
		for _, a := range w.attempts(r.ID) {
			for _, n := range w.nodesOf(r.ID) {
				if n.ID == a.Node && n.Executor != a.Requested {
					t.Errorf("%s holds %+v and its attempt asked for %+v", n.Stage, n.Executor, a.Requested)
				}
			}
		}
	})
}

// A record that cannot be read starts no stage on another model than the person chose.
func TestAnUnreadableChoiceStartsNothing(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t)
		w.must(w.store.Write(w.ctx, func(tx nodes.Tx) error {
			p, err := tx.Project(w.project)
			if err != nil {
				return err
			}
			p.Models = "{broken"
			return tx.UpdateProject(p)
		}))
		r := w.manual("a")
		defer w.daemon(w.store)()
		settle()
		if got := w.agent.stages(); len(got) != 0 {
			t.Errorf("started %q", got)
		}
		list := w.attempts(r.ID)
		if len(list) != 1 || list[0].Failure.Kind != executors.Configuration || w.run(r.ID).Need != nodes.NeedAccess {
			t.Errorf("%+v, %s", list, w.state(r.ID))
		}
	})
}

func TestAConversationRunsOnItsModel(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		d, l, _ := newConversations(t)
		defer run(d.world, l)()
		settle()
		template := d.source.Proc.Unclassed.Stages[0].Executor
		engine := d.engine(d.store)
		for i, step := range []struct {
			choose func()
			want   executors.Executor
		}{
			{func() {}, template},
			{func() { d.choose(engine.SetModel(d.ctx, d.project, claude("haiku"))) }, claude("haiku")},
			{func() { d.choose(engine.SetStageModel(d.ctx, d.project, process.Classify, claude("opus"))) }, claude("opus")},
			{func() { d.choose(engine.SetConversationModel(d.ctx, d.project, claude("fable"))) }, claude("fable")},
		} {
			step.choose()
			c, _ := d.converse(l, "")
			if got := d.heard().Executor; got != step.want {
				t.Errorf("%d, about the project: %+v, want %+v", i, got, step.want)
			}
			d.must(c.Close(d.ctx))
			settle()
			task, err := d.talk(l)
			d.must(err)
			if got := d.heard().Executor; got != step.want {
				t.Errorf("%d, about a new task: %+v, want %+v", i, got, step.want)
			}
			d.must(task.Close(d.ctx))
			settle()
		}
	})
}

// A folder being connected is read on the choice of the project that it is, else on the template.
func TestAFolderIsReadOnTheProjectsChoice(t *testing.T) {
	for _, known := range []bool{false, true} {
		t.Run(fmt.Sprint(known), func(t *testing.T) {
			settled(t, func(r *readings) {
				want := r.source.Proc.Unclassed.Stages[0].Executor
				if known {
					p, err := r.l.Engine.AddProject(r.ctx, r.path)
					r.must(err)
					r.must(r.l.Engine.SetConversationModel(r.ctx, p.ID, claude("fable")))
					want = claude("fable")
				}
				c := r.started()
				if got := r.heard().Executor; got != want {
					t.Errorf("read on %+v, want %+v", got, want)
				}
				r.must(c.Close(r.ctx))
			})
		})
	}
}

// A conversation about a step is held on the step's model. Where no answer ever came on it, as
// with a wrong name, on the one chosen now.
func TestAConversationAboutAStepLeavesAWrongName(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		d, l := newTalks(t)
		engine := d.engine(d.store)
		d.choose(engine.SetStageModel(d.ctx, d.project, "analyze", claude("opus")))
		d.choose(engine.SetStageModel(d.ctx, d.project, "implement", claude("claude-nonsense-9")))
		d.agent.do = func(req executors.Request) turn {
			switch req.Stage {
			case "analyze":
				return turn{result: &executors.Result{Status: executors.Completed, Model: "claude-opus-5-6", Kind: req.Output, Artifact: content(req.Output), Usage: usage}}
			case "implement":
				return turn{result: &executors.Result{Status: executors.Failed, Failure: executors.Failure{Kind: executors.Configuration, Message: "no such model"}, Usage: usage}}
			}
			return turn{}
		}
		r := d.manual("a")
		defer run(d.world, l)()
		settle()
		d.choose(engine.SetStageModel(d.ctx, d.project, "analyze", claude("haiku")))
		d.choose(engine.SetStageModel(d.ctx, d.project, "implement", claude("haiku")))
		for _, c := range []struct {
			stage string
			want  executors.Executor
		}{{"implement", claude("haiku")}, {"analyze", claude("opus")}} {
			talk, _ := d.discuss(l, r.ID, c.stage)
			if got := d.heard().Executor; got != c.want {
				t.Errorf("about %s: %+v, want %+v", c.stage, got, c.want)
			}
			d.must(talk.Close(d.ctx))
			settle()
		}
	})
}

// A stage still at work keeps its model: no answer of it has been stored yet.
func TestAConversationAboutARunningStepKeepsItsModel(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		d, l := newTalks(t)
		engine := d.engine(d.store)
		d.choose(engine.SetStageModel(d.ctx, d.project, "analyze", claude("opus")))
		d.agent.do = func(executors.Request) turn { return turn{hold: true} }
		r := d.manual("a")
		defer run(d.world, l)()
		settle()
		d.choose(engine.SetStageModel(d.ctx, d.project, "analyze", claude("haiku")))
		talk, _ := d.discuss(l, r.ID, "analyze")
		if got := d.heard().Executor; got != claude("opus") {
			t.Errorf("about a running step: %+v", got)
		}
		d.must(talk.Close(d.ctx))
		d.must(engine.Cancel(d.ctx, r.ID, "enough"))
		settle()
	})
}

// A conversation about a step no model ever answered on runs on what was chosen for the class of
// its run, not for another one.
func TestAConversationAboutAStepTakesItsClassesModel(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		d, l := newTalks(t)
		engine := d.engine(d.store)
		d.choose(engine.SetStageModel(d.ctx, d.project, "implement", claude("claude-nonsense-9")))
		d.choose(engine.SetStageModel(d.ctx, d.project, "analyze", claude("opus")))
		d.agent.do = func(req executors.Request) turn {
			switch req.Stage {
			case "analyze":
				return turn{result: &executors.Result{Status: executors.Completed, Model: "claude-opus-5-6", Kind: req.Output, Artifact: content(req.Output), Usage: usage}}
			case "implement":
				return turn{result: &executors.Result{Status: executors.Failed, Failure: executors.Failure{Kind: executors.Configuration, Message: "no such model"}, Usage: usage}}
			}
			return turn{}
		}
		r := d.manual("a")
		defer run(d.world, l)()
		settle()
		d.choose(engine.SetStageModel(d.ctx, d.project, "implement", claude("haiku")))
		d.choose(engine.SetClassModel(d.ctx, d.project, "T1", "implement", claude("fable")))
		d.choose(engine.SetClassModel(d.ctx, d.project, "T4", "implement", claude("sonnet")))
		talk, _ := d.discuss(l, r.ID, "implement")
		if got := d.heard().Executor; got != claude("fable") {
			t.Errorf("about implement of a T1: %+v", got)
		}
		d.must(talk.Close(d.ctx))
		settle()
	})
}
