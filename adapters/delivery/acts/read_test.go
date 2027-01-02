package acts_test

import (
	"testing"

	"github.com/fapost-reel/reel/adapters/delivery/acts"
	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/nodes"
)

func (f *fixture) view(run string) acts.View {
	f.Helper()
	v, err := acts.Read(f.ctx, f.store, f.engine.Content, f.project, run)
	f.must(err)
	return v
}

// A run says why it stands: whose pause and since what stop, what it asks, and what was spent.
func TestARunSaysWhyItStands(t *testing.T) {
	f := newFixture(t)
	f.file(f.ctx, "a")
	run, err := f.acts.Start(f.ctx, f.project, "a", acts.Way{})
	f.must(err)
	attempt := f.claim(run.ID)
	v := f.view(run.ID)
	if v.Status != string(nodes.RunRunning) || v.Waiting != nil || v.Stoppable == nil || v.Stoppable.Attempt != attempt.ID || v.Pause != nil {
		t.Fatalf("running: %+v", v)
	}
	f.must(f.acts.Pause(f.ctx, f.project, run.ID, "the API is down"))
	if v := f.view(run.ID); v.Pause == nil || v.Pause.By != "person" || v.Pause.Why != "the API is down" || v.Pause.Honoured {
		t.Fatalf("asked: %+v", v.Pause)
	}
	f.must(f.engine.Finish(f.ctx, attempt.ID, executors.Result{Status: executors.Completed, Kind: artifacts.Questions,
		Artifact: []byte(`{"questions":[{"id":"q1","text":"Which store?","options":["sqlite","files"],"recommended":"sqlite","reason":"small"}]}`)}))
	v = f.view(run.ID)
	if v.Waiting == nil || v.Waiting.Need != string(nodes.NeedAnswer) || v.Waiting.Node == "" || v.Waiting.Stop == 0 {
		t.Fatalf("a question: %+v", v.Waiting)
	}
	if len(v.Questions) != 1 || v.Questions[0].Text != "Which store?" || len(v.Questions[0].Options) != 2 {
		t.Errorf("questions: %+v", v.Questions)
	}
	if at := f.named(run.ID); at.Node != v.Waiting.Node || at.Stop != v.Waiting.Stop {
		t.Errorf("an action is told another stop: %+v", at)
	}
	// Nothing was reported, which is no zero.
	if len(v.Sums) == 0 || v.Sums[0].Value != nil || v.Sums[0].Missing != 1 {
		t.Errorf("sums: %+v", v.Sums)
	}
	if len(v.Stages) == 0 || v.Stages[0].Name == "" || v.Stages[0].Status == "" {
		t.Errorf("stages: %+v", v.Stages)
	}
	if _, err := acts.Read(f.ctx, f.store, f.engine.Content, "another", run.ID); err == nil {
		t.Error("a run of another project was read")
	}
}
