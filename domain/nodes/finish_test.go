package nodes_test

import (
	"strings"
	"testing"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/process"
	"github.com/fapost-reel/reel/domain/process/processtest"
)

func TestJudge(t *testing.T) {
	stage := processtest.Route(process.T1).Stages[0]
	for name, c := range map[string]struct {
		result executors.Result
		status nodes.AttemptStatus
		kind   executors.ErrorKind
	}{
		"its output":           {output(artifacts.Specification), nodes.AttemptCompleted, ""},
		"questions":            {ask, nodes.AttemptCompleted, ""},
		"success, no artifact": {executors.Result{Status: executors.Completed}, nodes.AttemptFailed, executors.MissingArtifact},
		"another stage's":      {output(artifacts.Change), nodes.AttemptFailed, executors.Validation},
		"a broken form": {executors.Result{Status: executors.Completed, Kind: artifacts.Questions, Artifact: []byte("?")},
			nodes.AttemptFailed, executors.Validation},
		"failed":              {failure(executors.Timeout), nodes.AttemptFailed, executors.Timeout},
		"failed, no reason":   {executors.Result{Status: executors.Failed}, nodes.AttemptFailed, executors.Unknown},
		"cancelled":           {executors.Result{Status: executors.Stopped}, nodes.AttemptCancelled, executors.Cancelled},
		"unknown":             {executors.Result{Status: executors.Undetermined}, nodes.AttemptUnknown, executors.Unknown},
		"a status of its own": {executors.Result{Status: "ok", Kind: artifacts.Specification, Artifact: []byte("x")}, nodes.AttemptUnknown, executors.Unknown},
	} {
		status, f := nodes.Judge(stage, c.result, artifacts.Asked{})
		if status != c.status || f.Kind != c.kind {
			t.Errorf("%s: %s %q, want %s %q", name, status, f.Kind, c.status, c.kind)
		}
	}
}

func TestSuccessWithoutAnArtifactMovesNothingOn(t *testing.T) {
	h := newHarness(t, nodes.Off)
	r := h.manual("a")
	n := h.node(r.ID)
	h.end(r.ID, executors.Result{Status: executors.Completed})
	if got := h.node(r.ID); got.ID != n.ID || got.Status != nodes.NodeRunning || got.Output != "" {
		t.Errorf("node %+v, want the same node still to be done", got)
	}
}

// A question of a stage and a person's answer carry the run on; the node that asked stays.
func TestAQuestionAndAnAnswer(t *testing.T) {
	h := newHarness(t, nodes.Off)
	r := h.manual("a")
	h.end(r.ID, ask)
	asked := h.node(r.ID)
	if asked.Status != nodes.NodeCompleted || h.run(r.ID).Status != nodes.RunWaiting {
		t.Fatalf("node %s, run %s", asked.Status, h.run(r.ID).Status)
	}
	if err := h.engine.Answer(h.ctx, r.ID, []artifacts.Answer{{ID: "q9", Choice: "x"}}); !refused(err) {
		t.Errorf("an answer to another question: %v", err)
	}
	h.must(h.engine.Answer(h.ctx, r.ID, []artifacts.Answer{{ID: "q1", Choice: "a file"}}))
	n := h.node(r.ID)
	if n.ID == asked.ID || n.From != asked.ID || n.Stage != asked.Stage || h.run(r.ID).Status != nodes.RunRunning {
		t.Fatalf("node %+v, run %s", n, h.run(r.ID).Status)
	}
	h.follow(r.ID)
	if got := h.run(r.ID).Status; got != nodes.RunCompleted {
		t.Errorf("run %s", got)
	}
}

// A key in what a stage wrote fails the attempt before anything is stored, whoever ran it.
func TestJudgeRefusesSecret(t *testing.T) {
	// Put together here, so that no file holds a key.
	key := "sk-" + "ant-" + "api03-" + strings.Repeat("Ab1_", 10)
	stage := processtest.Route(process.T1).Stages[0]
	for name, res := range map[string]executors.Result{
		"in the output":   {Status: executors.Completed, Kind: artifacts.Specification, Artifact: []byte("# Spec\n" + key + "\n")},
		"in the question": {Status: executors.Completed, Kind: artifacts.Questions, Artifact: []byte(`{"questions":[{"id":"` + key + `"}]}`)},
	} {
		status, f := nodes.Judge(stage, res, artifacts.Asked{})
		if status != nodes.AttemptFailed || f.Kind != executors.Validation {
			t.Errorf("%s: %s %q, want failed validation", name, status, f.Kind)
		}
		if strings.Contains(f.Message, key) || !strings.Contains(f.Message, "Anthropic") {
			t.Errorf("%s: the message must name the kind and not the key", name)
		}
	}

	h := newHarness(t, nodes.Off)
	r := h.manual("a")
	h.end(r.ID, executors.Result{Status: executors.Completed, Kind: artifacts.Specification, Artifact: []byte(key)})
	if got := h.node(r.ID); got.Output != "" {
		t.Errorf("node %+v, want nothing published", got)
	}
	if _, err := h.engine.Content.Get(h.ctx, artifacts.Digest([]byte(key))); err == nil {
		t.Error("the content with the key was stored")
	}
}
