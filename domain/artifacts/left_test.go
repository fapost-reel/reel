package artifacts

import (
	"slices"
	"testing"
)

// The names of what was left go into the sent work: nothing a check or the agent wrote is one.
func TestOnlyALineOfReelNamesWhatWasLeft(t *testing.T) {
	got := LeftToCI([]byte("## Checks run by Reel\n\n" +
		"go: tests (go test): left to CI (packages a/b: not judged here)\n" +
		"risk test: a_test.go: skip (not proved: the sandbox refused it, left to CI)\n" +
		"\nOutput of go: tests (go test):\n\n    x: y: left to CI (z)\n" +
		"\n## The agent's report\n\nx: y: left to CI (z)\n"))
	if want := []string{"go: tests (go test), packages a/b", "risk test: a_test.go"}; !slices.Equal(got, want) {
		t.Errorf("%q, want %q", got, want)
	}
}
