package process_test

import (
	"regexp"
	"strings"
	"testing"

	"github.com/fapost-reel/reel/domain/artifacts"
)

func TestDefaultInstructionsSuitAOneStageAgent(t *testing.T) {
	got := everyStage(t)
	const prohibition = "Do not commit, push, switch branches or open a pull request: Reel does that."
	words := regexp.MustCompile(`(?i)\bjig\b|\bcommit\b|\bpush\b|pull request`)
	for stage, text := range got {
		if !strings.Contains(text, prohibition) {
			t.Errorf("%s: the contract does not forbid it", stage)
		}
		if found := words.FindString(strings.Replace(text, prohibition, "", 1)); found != "" {
			t.Errorf("%s speaks of %q", stage, found)
		}
		if !strings.Contains(text, "\n## Project notes\n") {
			t.Errorf("%s has no place for a project's notes", stage)
		}
	}
	// The forms go before a stage's text, so they are held to the same words.
	for name, form := range embedded(t) {
		if found := words.FindString(form); !strings.HasPrefix(name, "instructions/") && found != "" {
			t.Errorf("%s speaks of %q", name, found)
		}
	}
	for stage, form := range map[string]string{"analyze": "class: T2", "verify": "result: passed", "implement": "## Change report", "consolidate": "NO_DURABLE_KNOWLEDGE"} {
		if !strings.Contains(got[stage], form) {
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
