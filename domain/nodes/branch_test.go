package nodes_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/process"
	"github.com/fapost-reel/reel/domain/process/processtest"
	"github.com/fapost-reel/reel/domain/settings"
)

// last8 is what tells a second branch of a task from its first.
func last8(id string) string { return id[len(id)-8:] }

func TestARunIsGivenABranchWhenItStarts(t *testing.T) {
	h := newHarness(t, nodes.Off)
	first := h.manual("a")
	if first.Branch != "task/a" || h.run(first.ID).Branch != "task/a" {
		t.Errorf("first: %q", first.Branch)
	}
	h.must(h.engine.Cancel(h.ctx, first.ID, "again"))
	second, err := h.engine.StartManual(h.ctx, h.project, "a", "abc")
	h.must(err)
	if want := "task/a-" + last8(second.ID); second.Branch != want {
		t.Errorf("second: %q, not %q", second.Branch, want)
	}
	h.must(h.engine.Cancel(h.ctx, second.ID, "done"))

	// A branch a person has of that name, and a template of the team's own.
	h.source.Settings = settings.Team{BranchTemplate: "t/{id}/reel"}
	h.source.Branches = []string{"t/b/reel"}
	taken := h.manual("b")
	if want := "t/b-" + last8(taken.ID) + "/reel"; taken.Branch != want {
		t.Errorf("taken: %q, not %q", taken.Branch, want)
	}
}

func TestATeamFileThatGivesNoBranchRefusesTheStart(t *testing.T) {
	h := newHarness(t, nodes.Off)
	h.task("a")
	h.source.Settings = settings.Team{BranchTemplate: "next"}
	if _, err := h.engine.StartManual(h.ctx, h.project, "a", "abc"); !refused(err) || !errors.Is(err, settings.ErrInvalid) || !strings.Contains(err.Error(), "git.branch_template") {
		t.Errorf("%v", err)
	}
}

// The run that replaces one for a higher class goes on with its work, and nothing was sent under
// the name yet.
func TestARaisedClassKeepsTheBranch(t *testing.T) {
	h := newHarness(t, nodes.Stops)
	h.source.Proc = processtest.Process(process.T1, process.T2)
	r := h.auto("a")
	h.end(r.ID, raise)
	h.must(h.engine.ConfirmClass(h.ctx, r.ID, true))
	var next nodes.Run
	h.must(h.store.Read(h.ctx, func(tx nodes.Tx) error {
		runs, err := tx.Runs(nodes.RunFilter{Task: "a"})
		next = runs[len(runs)-1]
		return err
	}))
	if next.Previous != r.ID || next.Branch != "task/a" {
		t.Errorf("%+v", next)
	}
}
