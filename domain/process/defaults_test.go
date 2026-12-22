package process_test

import (
	"regexp"
	"strings"
	"testing"

	"github.com/fapost-reel/reel/domain/artifacts"
)

func TestDefaultInstructionsSuitAOneStageAgent(t *testing.T) {
	p := build(t, nil, nil)
	const prohibition = "Do not commit, push, switch branches or open a pull request: Reel does that."
	for _, stage := range []string{"analyze", "implement", "verify", "consolidate"} {
		got := text(t, p, stage)
		if !strings.Contains(got, prohibition) {
			t.Errorf("%s: the contract does not forbid it", stage)
		}
		rest := strings.Replace(got, prohibition, "", 1)
		if found := regexp.MustCompile(`(?i)\bjig\b|\bcommit\b|\bpush\b|pull request`).FindString(rest); found != "" {
			t.Errorf("%s speaks of %q", stage, found)
		}
		if !strings.Contains(got, "\n## Project notes\n") {
			t.Errorf("%s has no place for a project's notes", stage)
		}
	}
	for stage, form := range map[string]string{"analyze": "class: T2", "verify": "result: passed", "implement": "## Change report", "consolidate": "NO_DURABLE_KNOWLEDGE"} {
		if !strings.Contains(text(t, p, stage), form) {
			t.Errorf("%s does not name the form %q", stage, form)
		}
	}
}

func TestTheQuestionExampleOfTheContractIsValid(t *testing.T) {
	got := text(t, build(t, nil, nil), "analyze")
	_, example, ok := strings.Cut(got, "```json\n")
	example, _, closed := strings.Cut(example, "\n```")
	if !ok || !closed {
		t.Fatal("no example")
	}
	if err := artifacts.Check(artifacts.Questions, []byte(example)); err != nil {
		t.Error(err)
	}
}
