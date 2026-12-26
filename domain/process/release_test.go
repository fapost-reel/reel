package process_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/process"
)

// The route of a release is Reel's own over the project's stages: a project takes neither the
// question of the number, a reader nor the verification out of it.
func TestTheRouteOfAReleaseIsReels(t *testing.T) {
	names := func(r process.Route) (out []string) {
		for _, s := range r.Stages {
			out = append(out, s.Name)
		}
		return out
	}
	p := build(t, nil, nil)
	want := []string{"analyze", "implement", "review-behaviour", "review-standards", "verify", "consolidate", "ship"}
	if !slices.Equal(names(p.Release), want) || p.Release.Class != process.T2 || p.ReleaseWhy != "" || !p.Release.HasReReview() {
		t.Fatalf("%v %s %q", names(p.Release), p.Release.Class, p.ReleaseWhy)
	}
	if err := p.Release.Validate(); err != nil {
		t.Fatal(err)
	}
	for _, s := range p.Release.Stages {
		said := string(p.Instructions[s.InstructionVersion])
		if got := strings.Contains(said, "This run prepares a release"); got != (s.Name != process.Ship) {
			t.Errorf("%s: told of the release %v", s.Name, got)
		}
		if s.Name == "analyze" && !strings.Contains(said, "release_number") {
			t.Errorf("the analysis is not asked for the number")
		}
	}
	// Another route of T2 in the project's file changes nothing.
	p = build(t, &process.File{Schema: ptr(1), Routes: map[string][]string{"T2": {"analyze", "implement", "verify", "consolidate", "ship"}}}, nil)
	if !slices.Equal(names(p.Release), want) {
		t.Errorf("%v", names(p.Release))
	}
	// A stage made to write something else leaves no route, and says why.
	review := "verification"
	p = build(t, &process.File{Schema: ptr(1), Stages: map[string]process.StageFile{"review-behaviour": {Output: &review}},
		Routes: map[string][]string{"T2": {"analyze", "implement", "verify", "consolidate", "ship"}}}, nil)
	if len(p.Release.Stages) != 0 || !strings.Contains(p.ReleaseWhy, "review-behaviour") {
		t.Errorf("%v %q", names(p.Release), p.ReleaseWhy)
	}
}

// The sample the stages are shown is one the parser takes: the text and the parser cannot drift apart.
func TestTheSampleOfTheReportIsRead(t *testing.T) {
	p := build(t, nil, nil)
	i := slices.IndexFunc(p.Release.Stages, func(s process.Stage) bool { return s.Name == "implement" })
	_, sample, found := strings.Cut(string(p.Instructions[p.Release.Stages[i].InstructionVersion]), "headed `## Release`")
	_, sample, opened := strings.Cut(sample, "```json\n")
	sample, _, closed := strings.Cut(sample, "\n```")
	if !found || !opened || !closed {
		t.Fatal("no sample")
	}
	got, err := artifacts.ParseReleaseReport("## Release\n\n```json\n" + sample + "\n```\n")
	if err != nil || got.Number == "" || got.Section == "" || len(got.Changes) != 2 ||
		got.Changes[0].Commit == "" || got.Changes[0].Line == "" || got.Changes[1].LeftOut == "" {
		t.Errorf("%+v, %v", got, err)
	}
}
