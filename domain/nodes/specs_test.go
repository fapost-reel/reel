package nodes_test

import (
	"fmt"
	"slices"
	"testing"

	"github.com/fapost-reel/reel/domain/jigformat"
	"github.com/fapost-reel/reel/domain/nodes"
)

// standingTasks are tasks whose files say what a case gives.
type standingTasks struct {
	tasks
	says map[string]nodes.TaskStanding
}

func (s standingTasks) Standing(string) (map[string]nodes.TaskStanding, error) { return s.says, nil }

// lines are the items of the first specification, one each.
func (h *harness) lines(roadmap string, says map[string]nodes.TaskStanding) (spec nodes.Spec, out []string) {
	h.Helper()
	h.engine.Tasks = standingTasks{h.files, says}
	got, err := h.engine.Specs(h.ctx, h.project, []jigformat.SpecFiles{{ID: "s", Spec: []byte("# S\n"), Roadmap: []byte(roadmap)}})
	h.must(err)
	for _, p := range got[0].Phases {
		for _, i := range p.Items {
			out = append(out, fmt.Sprintf("%s wave %d %q run %q done %t", i.Title, i.Wave, i.Next, i.Run, i.Done))
		}
	}
	return got[0], out
}

// A run of Reel is laid over Jig's files: unfinished it is under way, cancelled it leaves what the
// files say, and merged by Reel its item is done before Jig knows of it.
func TestSpecsWithReelsRuns(t *testing.T) {
	h := newHarness(t, nodes.Free)
	merged := h.completedRun() // the task "a"
	h.merged(merged.ID)
	h.auto("b")
	cancelled := h.auto("c")
	h.must(h.engine.Cancel(h.ctx, cancelled.ID, ""))

	there := nodes.TaskStanding{There: true, Status: "active"}
	spec, got := h.lines("## Phase 1\n- [ ] `a` — A\n- [ ] `b` — B\n- [ ] `c` — C\n## Waves\n1. a; b; c\n",
		map[string]nodes.TaskStanding{"a": there, "b": there, "c": there})
	want := []string{
		`A wave 1 "done" run "" done true`,
		`B wave 1 "running" run "running" done false`,
		`C wave 1 "start" run "" done false`,
	}
	if !slices.Equal(got, want) {
		t.Errorf("%q", got)
	}
	if p := spec.Phases[0]; p.Done != 1 || p.Filed != 2 || p.Total != 3 || spec.Waves[0].State != "open" {
		t.Errorf("%+v %+v", p, spec.Waves)
	}
	// A task started again is under way, whatever its earlier run came to.
	_, err := h.engine.StartManual(h.ctx, h.project, "c", "abc")
	h.must(err)
	if _, got := h.lines("- [ ] `c` — C\n", nil); !slices.Equal(got, []string{`C wave -1 "" run "running" done false`}) {
		t.Errorf("%q", got)
	}
}

// Many merged tasks have no item of their own: nothing is counted for them.
func TestSpecsWithAMergedTaskOfNoItem(t *testing.T) {
	h := newHarness(t, nodes.Free)
	h.merged(h.completedRun().ID)
	spec, got := h.lines("## Phase 1\n- [ ] plain\n- [x] also\n", map[string]nodes.TaskStanding{"elsewhere": {Merged: true}})
	if want := []string{`plain wave -1 "" run "" done false`, `also wave -1 "" run "" done true`}; !slices.Equal(got, want) {
		t.Errorf("%q", got)
	}
	if p := spec.Phases[0]; p.Done != 1 || p.Total != 2 || spec.HasWaves {
		t.Errorf("%+v", p)
	}
}

// Jig's word of a merge counts for a task whose folder is gone, and an open epic is counted nowhere.
func TestSpecsOfGoneTasksAndEpics(t *testing.T) {
	h := newHarness(t, nodes.Off)
	spec, got := h.lines("## Phase 1\n- [ ] `gone` — G\n- [ ] `lost` — L\n## Waves\n1. gone\n2. lost\n",
		map[string]nodes.TaskStanding{"gone": {Merged: true}})
	if want := []string{`G wave 1 "done" run "" done true`, `L wave 2 "find" run "" done false`}; !slices.Equal(got, want) {
		t.Errorf("%q", got)
	}
	if spec.Waves[0].State != "merged" || spec.Waves[1].State != "open" {
		t.Errorf("%+v", spec.Waves)
	}
	if spec, got := h.lines("Epic: epic/s\n## Phase 1\n- [ ] a\n", nil); !spec.Epic || got != nil {
		t.Errorf("an epic: %t %q", spec.Epic, got)
	}
}

// A finished run whose work is not merged is no work to start, as the queue holds it too. A task
// given back is, and one Jig gave up since is what Jig says.
func TestSpecsWithAFinishedRunThatIsNotMerged(t *testing.T) {
	h := newHarness(t, nodes.Free)
	run := h.completedRun() // the task "a"
	const roadmap = "- [ ] `a` — A\n## Waves\n1. a\n"
	there := map[string]nodes.TaskStanding{"a": {There: true, Status: "active"}}
	says := func(what string, standing map[string]nodes.TaskStanding, want string) {
		t.Helper()
		if _, got := h.lines(roadmap, standing); !slices.Equal(got, []string{want}) {
			t.Errorf("%s: %q", what, got)
		}
	}
	says("open", there, `A wave 1 "running" run "completed" done false`)
	says("given up", map[string]nodes.TaskStanding{"a": {There: true, Status: "abandoned"}}, `A wave 1 "abandoned" run "" done false`)
	says("merged by Jig's word", map[string]nodes.TaskStanding{"a": {There: true, Status: "ready", Merged: true}}, `A wave 1 "done" run "" done true`)
	h.must(h.engine.Pull(h.ctx, run.ID, false, "closed"))
	says("its pull request left", there, `A wave 1 "running" run "completed" done false`)
	h.must(h.engine.ReturnToAutopilot(h.ctx, h.project, "a", ""))
	says("given back", there, `A wave 1 "start" run "" done false`)
}

// A task whose state cannot be read is there: it is neither gone nor work to start.
func TestSpecsWithAnUnreadableTask(t *testing.T) {
	h := newHarness(t, nodes.Off)
	spec, got := h.lines("- [ ] `a` — A\n## Waves\n1. a\n", map[string]nodes.TaskStanding{"a": {There: true, Unreadable: "why"}})
	if !slices.Equal(got, []string{`A wave 1 "running" run "" done false`}) || spec.Phases[0].Items[0].Standing.Unreadable != "why" {
		t.Errorf("%q %+v", got, spec.Phases[0].Items[0].Standing)
	}
}
