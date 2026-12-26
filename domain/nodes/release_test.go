package nodes_test

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/process"
	"github.com/fapost-reel/reel/domain/process/processtest"
)

// releasing starts a run that prepares a release whose last number is 0.9.0.
func (h *harness) releasing() nodes.Run {
	h.Helper()
	h.source.Proc.Release = processtest.Shipping(process.T2)
	for _, s := range h.source.Proc.Release.Stages {
		h.source.Proc.Instructions[s.InstructionVersion] = processtest.Instruction(s.Name)
	}
	h.must(h.engine.CreateTask(h.ctx, h.project, nodes.NewTask{ID: "release-notes-1", Title: "Release", Class: process.T2, Depth: process.Hotfix}))
	chosen, err := h.engine.PrepareRelease(h.ctx, h.project, "release-notes-1", "abc")
	h.must(err)
	content, err := artifacts.EncodeRelease(artifacts.ReleaseContent{Last: artifacts.ReleaseLast{Number: "0.9.0"}})
	h.must(err)
	r, err := h.engine.StartRelease(h.ctx, h.project, "release-notes-1", chosen, "/work/trees/release", nodes.Begun{Level: h.projectNow().Reach}, content)
	h.must(err)
	return r
}

func asks() executors.Result {
	return executors.Result{Status: executors.Completed, Kind: artifacts.Questions, Artifact: []byte(
		`{"questions":[{"id":"release_number","text":"Which number?","options":["0.10.0","1.0.0"],"recommended":"0.10.0","reason":"a new command"}]}`)}
}

func number(choice string) []artifacts.Answer {
	return []artifacts.Answer{{ID: "release_number", Choice: choice}}
}

// toldOfRelease reports whether the run's node is given the release.
func (h *harness) toldOfRelease(run string) bool {
	h.Helper()
	all := h.artifacts("release-notes-1")
	return slices.ContainsFunc(h.node(run).Inputs, func(id string) bool {
		return slices.ContainsFunc(all, func(a artifacts.Envelope) bool { return a.ID == id && a.Kind == artifacts.Release })
	})
}

func TestEveryStageOfAReleaseIsToldWhatItReleases(t *testing.T) {
	h := newHarness(t, nodes.Off)
	r := h.releasing()
	if got := h.run(r.ID); !got.Release || got.Fix || got.Mode != nodes.Manual || got.Route.Depth != "" || len(got.Route.Stages) != 5 {
		t.Fatalf("%+v", got)
	}
	if !h.toldOfRelease(r.ID) {
		t.Error("the first stage is not given the release")
	}
	h.end(r.ID, asks())
	h.must(h.engine.Answer(h.ctx, r.ID, number("0.10.0")))
	if !h.toldOfRelease(r.ID) {
		t.Error("the repeated stage is not given the release")
	}
	h.end(r.ID, output(artifacts.Specification))
	if !h.toldOfRelease(r.ID) {
		t.Error("the next stage is not given the release")
	}
}

// No mode takes the recommended number: a person answers.
func TestTheNumberOfAReleaseIsAPersons(t *testing.T) {
	h := newHarness(t, nodes.Free)
	r := h.releasing()
	h.end(r.ID, asks())
	got := h.run(r.ID)
	if got.Status != nodes.RunWaiting || got.Need != nodes.NeedAnswer {
		t.Fatalf("%s %s", got.Status, got.Need)
	}
}

// An analysis that says what to do without that answer is refused, in every attempt.
func TestAnAnalysisWithoutTheNumberIsRefused(t *testing.T) {
	h := newHarness(t, nodes.Off)
	r := h.releasing()
	before := h.node(r.ID).ID
	h.end(r.ID, output(artifacts.Specification))
	if n := h.node(r.ID); n.ID != before || n.Stage != "analyze" || n.Output != "" {
		t.Fatalf("%+v", n)
	}
	var a nodes.Attempt
	h.must(h.store.Read(h.ctx, func(tx nodes.Tx) error {
		list, err := tx.Attempts(before)
		a = list[0]
		return err
	}))
	if a.Status != nodes.AttemptFailed {
		t.Errorf("%+v", a)
	}
}

// The number has to be later than the last one.
func TestANumberThatIsNotLaterIsRefused(t *testing.T) {
	h := newHarness(t, nodes.Off)
	r := h.releasing()
	h.end(r.ID, asks())
	for _, choice := range []string{"0.9.0", "0.8.0", "soon", "v1.0.0"} {
		if err := h.engine.Answer(h.ctx, r.ID, number(choice)); !refused(err) || !strings.Contains(err.Error(), "0.9.0") {
			t.Errorf("%s: %v", choice, err)
		}
	}
	h.must(h.engine.Answer(h.ctx, r.ID, number("0.10.0")))
}

// Another class is no other route for a release.
func TestAClassCountsForNothingInARelease(t *testing.T) {
	h := newHarness(t, nodes.Off)
	r := h.releasing()
	h.end(r.ID, asks())
	h.must(h.engine.Answer(h.ctx, r.ID, number("1.0.0")))
	res := output(artifacts.Specification)
	res.Artifact = []byte("---\nclass: T3\nclass_reason: it is large\n---\n# Specification\n")
	h.end(r.ID, res)
	got := h.run(r.ID)
	if got.Status != nodes.RunRunning || h.node(r.ID).Stage != "implement" {
		t.Errorf("%s %s %s", got.Status, got.Need, h.node(r.ID).Stage)
	}
	for name, err := range map[string]error{
		"confirm": h.engine.ConfirmClass(context.Background(), r.ID, true),
		"choose":  h.engine.ChooseClass(context.Background(), r.ID, process.T3),
	} {
		if !refused(err) {
			t.Errorf("%s: %v", name, err)
		}
	}
}
