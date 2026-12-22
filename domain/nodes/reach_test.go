package nodes_test

import (
	"testing"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/journal"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/reach"
)

func (h *harness) level() (p nodes.Project) {
	h.Helper()
	h.must(h.store.Read(h.ctx, func(tx nodes.Tx) (err error) { p, err = tx.Project(h.project); return err }))
	return p
}

// The level is the person's, pinned to a run when it starts.
func TestTheLevelOfAProject(t *testing.T) {
	h := newHarness(t, nodes.Off)
	if got := h.level().Reach; got != reach.Default {
		t.Fatalf("a new project has %q", got)
	}
	first := h.manual("a")
	if first.Reach != reach.Default {
		t.Errorf("the run has %q", first.Reach)
	}
	h.must(h.engine.SetReach(h.ctx, h.project, reach.Commit))
	h.must(h.engine.SetReach(h.ctx, h.project, reach.Commit))
	for _, bad := range []reach.Level{"", "other"} {
		if err := h.engine.SetReach(h.ctx, h.project, bad); !refused(err) {
			t.Errorf("%q was taken: %v", bad, err)
		}
	}
	var said []journal.Event
	h.must(h.store.Read(h.ctx, func(tx nodes.Tx) error {
		all, err := tx.Events(0, 0)
		for _, e := range all {
			if e.Type == "project.reach" {
				said = append(said, e)
			}
		}
		return err
	}))
	if h.level().Reach != reach.Commit || len(said) != 1 || said[0].Actor != journal.Person || said[0].Reason != "commit" {
		t.Errorf("%q, %+v", h.level().Reach, said)
	}
	if got := h.run(first.ID).Reach; got != reach.Default {
		t.Errorf("a started run has %q now", got)
	}
}

// The run that replaces another for a higher class goes no further than the one it replaces.
func TestARunAgainKeepsItsLevel(t *testing.T) {
	h := newHarness(t, nodes.Free)
	route := h.source.Proc.Routes["T1"]
	route.Class, route.Version = "T2", "t2/test"
	h.source.Proc.Routes["T2"] = route
	h.must(h.engine.SetReach(h.ctx, h.project, reach.Commit))
	old := h.auto("a")
	h.must(h.engine.SetReach(h.ctx, h.project, reach.Merge))
	h.end(old.ID, executors.Result{Status: executors.Completed, Kind: artifacts.Specification, Artifact: []byte("---\nclass: T2\n---\n# Spec\n")})
	runs := h.runsOf("a")
	if len(runs) != 2 || runs[1].Reach != reach.Commit {
		t.Errorf("%+v", runs)
	}
}
