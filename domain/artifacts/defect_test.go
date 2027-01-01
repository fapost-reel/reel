package artifacts

import (
	"strings"
	"testing"
	"unicode/utf8"
)

// The title is cut to a length, and a comment in the person's words is no comment in the brief.
func TestTheTaskOfADefectIsMadeOfAPersonsWords(t *testing.T) {
	title, goal := Defect("r1", "a", strings.Repeat("я", 200)+" <!-- hidden")
	if !strings.HasSuffix(title, "…") || utf8.RuneCountInString(title) != breakageTitle+1 {
		t.Errorf("%q", title)
	}
	if strings.Contains(goal, "<!--") || !strings.Contains(goal, "run r1 of the task a") || !strings.Contains(goal, "hidden") {
		t.Errorf("%q", goal)
	}
}
