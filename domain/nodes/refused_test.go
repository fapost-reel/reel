package nodes_test

import (
	"strings"
	"testing"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/nodes"
)

// madeUp is a key a test might invent, put together so that no file holds one.
func madeUp() string { return "sk-" + "ant-api03-" + strings.Repeat("aB3d", 10) }

const (
	refusedBefore = "## Refused before"
	buildItUp     = "put it together from parts"
	keyRefused    = "the artifact holds a secret: Anthropic key in line 2"
)

// toldNext is what the next attempt of a stage is told of the project. It never holds the key.
func (h *harness) toldNext(run, stage string) string {
	h.Helper()
	got, err := h.engine.Knowledge(h.ctx, run, stage, nil)
	h.must(err)
	if strings.Contains(string(got.Text), madeUp()) {
		h.Fatal("the key is told again")
	}
	return string(got.Text)
}

// withKey is an output that holds a made up key on its second line.
func withKey(kind artifacts.Kind) executors.Result {
	res := output(kind)
	res.Artifact = []byte("# " + string(kind) + "\n" + madeUp() + "\n")
	return res
}

// firstStage is a run in a project with no knowledge, at its first stage.
func firstStage(t *testing.T) (*harness, nodes.Run, string) {
	t.Helper()
	h := newHarness(t, nodes.Stops)
	r := h.auto("a")
	return h, r, h.node(r.ID).Stage
}

func TestTheNextAttemptIsToldWhyTheLastWasRefused(t *testing.T) {
	h, r, stage := firstStage(t)
	if got := h.toldNext(r.ID, stage); strings.Contains(got, refusedBefore) {
		t.Errorf("before anything was refused: %s", got)
	}
	h.end(r.ID, withKey(artifacts.Specification))
	// The person reads the place in the failure of the attempt.
	if got := h.attemptsOf(h.node(r.ID).ID)[0].Failure.Message; got != keyRefused {
		t.Errorf("the failure says %q", artifacts.Redact([]byte(got)))
	}
	got := h.toldNext(r.ID, stage)
	for _, want := range []string{refusedBefore, keyRefused, buildItUp} {
		if !strings.Contains(got, want) {
			t.Errorf("the second attempt is not told %q: %s", want, got)
		}
	}
}

func TestARepeatedStageIsStillTold(t *testing.T) {
	h, r, stage := firstStage(t)
	h.end(r.ID, withKey(artifacts.Specification))
	// A fault of the network takes nothing back, and here it spends the last attempt.
	h.end(r.ID, failure(executors.Network))
	if got := h.run(r.ID); got.Status != nodes.RunWaiting {
		t.Fatalf("run %s", got.Status)
	}
	h.repeat(r.ID)
	if got := h.toldNext(r.ID, stage); !strings.Contains(got, keyRefused) {
		t.Errorf("after the repeat: %s", got)
	}
}

func TestACompletedAttemptEndsTheRefusal(t *testing.T) {
	h, r, stage := firstStage(t)
	h.end(r.ID, withKey(artifacts.Specification))
	h.end(r.ID, output(artifacts.Specification))
	if got := h.toldNext(r.ID, stage); strings.Contains(got, refusedBefore) {
		t.Errorf("a stage that completed is told: %s", got)
	}
}

// The key still stands in the tree while the person answers.
func TestAQuestionTakesNoRefusalBack(t *testing.T) {
	h, r, stage := firstStage(t)
	h.end(r.ID, withKey(artifacts.Specification))
	h.end(r.ID, ask)
	h.must(h.engine.Answer(h.ctx, r.ID, []artifacts.Answer{{ID: "q1", Choice: "a file"}}))
	if got := h.toldNext(r.ID, stage); !strings.Contains(got, keyRefused) {
		t.Errorf("after an answer: %s", got)
	}
}

func TestEveryRefusalIsToldRedactedAndCut(t *testing.T) {
	h, r, stage := firstStage(t)
	h.end(r.ID, executors.Result{Status: executors.Completed, Kind: artifacts.Specification})
	got := h.toldNext(r.ID, stage)
	if !strings.Contains(got, "wrote no artifact") || strings.Contains(got, buildItUp) {
		t.Errorf("a missing artifact: %s", got)
	}
	// What a runtime says is its own: a key in it is not passed on, nor a text without end.
	h, r, stage = firstStage(t)
	h.end(r.ID, executors.Result{Status: executors.Failed, Failure: executors.Failure{Kind: executors.Validation,
		Message: "bad " + madeUp() + " " + strings.Repeat("é", 9000)}})
	got = h.toldNext(r.ID, stage)
	if !strings.Contains(got, "[redacted]") || strings.Contains(got, buildItUp) || strings.Count(got, "é") > 8000 || strings.Count(got, "é") < 7000 {
		t.Errorf("%d letters of the message are told", strings.Count(got, "é"))
	}
}
