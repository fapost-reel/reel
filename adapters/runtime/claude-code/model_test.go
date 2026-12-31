package claudecode

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/executors"
)

// A model the person cannot use is a fault of the settings: no second attempt is worth its time, and
// the message says where to choose another. The stream is the CLI's own.
func TestAModelNobodyOffersIsAConfigurationError(t *testing.T) {
	t.Parallel()
	f := newRun(t, recording(t, "error-model"), artifacts.Specification)
	f.request.Executor.Model = "claude-nonsense-9"
	res := result(t, f.start(t))
	if res.Status != executors.Failed || res.Failure.Kind != executors.Configuration {
		t.Fatalf("%s %s %q", res.Status, res.Failure.Kind, res.Failure.Message)
	}
	for _, part := range []string{`"claude-nonsense-9"`, "page Flow"} {
		if !strings.Contains(res.Failure.Message, part) {
			t.Errorf("the message %q has no %s", res.Failure.Message, part)
		}
	}
	// What the CLI only echoes is no model that answered.
	if res.Model != "" {
		t.Errorf("the model that ran: %q", res.Model)
	}
}

// The model that ran is the one the answers name. The first line repeats what was asked for.
func TestTheModelThatRanIsTheOneThatAnswered(t *testing.T) {
	t.Parallel()
	const initLine = `{"type":"system","subtype":"init","model":"asked","claude_code_version":"1"}`
	const end = `{"type":"result","is_error":false,"result":"done"}`
	said := func(model string) string {
		return `{"type":"assistant","message":{"model":"` + model + `","content":[{"type":"text","text":"x"}]}}`
	}
	for name, c := range map[string]struct {
		stream []string
		want   string
	}{
		"an answer":           {[]string{initLine, said("served"), end}, "served"},
		"no answer":           {[]string{initLine, end}, ""},
		"the CLI's own words": {[]string{initLine, said("<synthetic>"), end}, ""},
		"then its own words":  {[]string{initLine, said("served"), said("<synthetic>"), end}, "served"},
		"a helper's answer": {[]string{initLine, said("served"),
			`{"type":"assistant","parent_tool_use_id":"t1","message":{"model":"helper","content":[]}}`, end}, "served"},
	} {
		f := newRun(t, lines(c.stream...), artifacts.Specification)
		f.sandbox.act = outputs(t, map[string]string{"specification.md": "# Spec\n"})
		if res := result(t, f.start(t)); res.Model != c.want {
			t.Errorf("%s: %q, want %q", name, res.Model, c.want)
		}
	}
}

// The CLI would swap a model the person cannot use for another without a word.
func TestTheCLIDoesNotSwapTheModel(t *testing.T) {
	t.Parallel()
	for _, env := range [][]string{personalEnv("/bin/claude", "/home/user"), nodeEnv("/bin/claude", "/home/user", "/state")} {
		if !slices.Contains(env, "CLAUDE_CODE_DISABLE_MODEL_ACCESS_FALLBACK=1") {
			t.Errorf("the environment %v", env)
		}
	}
}

// Reading a card fails the same way, and names the model.
func TestAnIssueIsNotReadOnAModelNobodyOffers(t *testing.T) {
	t.Parallel()
	f := newIssue(t, lines(
		`{"type":"system","subtype":"init","model":"claude-nonsense-9","tools":["mcp__tracker__get_issue"],"mcp_servers":[{"name":"tracker","status":"connected"}]}`,
		`{"type":"assistant","error":"model_not_found","message":{"model":"<synthetic>","content":[{"type":"text","text":"no"}]}}`,
		`{"type":"result","is_error":true,"api_error_status":404,"terminal_reason":"api_error","result":"no"}`,
	))
	f.ask.Executor.Model = "claude-nonsense-9"
	got := f.read(t, context.Background())
	if got.Failure.Kind != executors.Configuration || !strings.Contains(got.Failure.Message, `"claude-nonsense-9"`) || !strings.Contains(got.Failure.Message, "page Flow") {
		t.Errorf("%+v", got)
	}
}
