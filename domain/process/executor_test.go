package process_test

import (
	"testing"

	"github.com/fapost-reel/reel/domain/process"
)

// Whose an executor is comes from the file that named it, not from its words: a project may write
// Reel's own model. None of it is part of a route's version.
func TestTheProjectsExecutorsAreTold(t *testing.T) {
	sonnet := process.ExecutorFile{Runtime: "claude-code", Provider: "subscription", Model: "sonnet"}
	plain := build(t, nil, nil)
	for name := range plain.ProjectExecutors {
		t.Errorf("Reel's own stage %s is told as the project's", name)
	}
	one := build(t, &process.File{Schema: ptr(1), Stages: map[string]process.StageFile{"implement": {Executor: &sonnet}}}, nil)
	for stage, want := range map[string]bool{"implement": true, "verify": false, "classify": false, "ship": false} {
		if one.ProjectExecutors[stage] != want {
			t.Errorf("%s: the project's %v, want %v", stage, one.ProjectExecutors[stage], want)
		}
	}
	// The project's general executor holds for every stage that names none; ship names Reel's own.
	all := build(t, &process.File{Schema: ptr(1), Executor: &sonnet}, nil)
	for stage, want := range map[string]bool{"implement": true, "verify": true, "classify": true, "re-review": true, "ship": false} {
		if all.ProjectExecutors[stage] != want {
			t.Errorf("general, %s: the project's %v, want %v", stage, all.ProjectExecutors[stage], want)
		}
	}
	for name, p := range map[string]process.Process{"a stage": one, "general": all} {
		for class, route := range plain.Routes {
			if p.Routes[class].Version != route.Version {
				t.Errorf("%s: the version of %s is %s, was %s", name, class, p.Routes[class].Version, route.Version)
			}
		}
		if p.Unclassed.Version != plain.Unclassed.Version {
			t.Errorf("%s: the version of the unclassed route changed", name)
		}
	}
}
