package artifacts_test

import (
	"slices"
	"testing"

	"github.com/fapost-reel/reel/domain/artifacts"
)

// A line that reads otherwise than before is marked; a change that is new, or gone, is none.
func TestChangedLines(t *testing.T) {
	report := func(changes ...artifacts.ReleaseReportChange) artifacts.ReleaseReport {
		return artifacts.ReleaseReport{Changes: changes}
	}
	line := func(c, line, left string) artifacts.ReleaseReportChange {
		return artifacts.ReleaseReportChange{Commit: c, Line: line, LeftOut: left}
	}
	got := artifacts.ChangedLines(
		report(line("a", "one", ""), line("b", "two", ""), line("c", "", "unseen"), line("d", "four", ""), line("gone", "x", "")),
		report(line("a", "one", ""), line("b", "two, and more", ""), line("c", "three", ""), line("d", "", "unseen"), line("new", "y", "")))
	if !slices.Equal(got, []string{"b", "c", "d"}) {
		t.Errorf("%v", got)
	}
}
