package nodes_test

import (
	"testing"

	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/nodes/nodestest"
	"github.com/fapost-reel/reel/domain/process"
	"github.com/fapost-reel/reel/domain/process/processtest"
)

func TestTheDepthOfARun(t *testing.T) {
	for _, c := range []struct {
		task, person process.Depth
		class        process.Class
		want         process.Depth
	}{
		{"", process.Full, process.T2, ""},
		{"", process.Lean, process.T2, process.Lean},
		{process.Full, process.Lean, process.T2, ""},
		{process.Lean, process.Full, process.T2, process.Lean},
		{process.Hotfix, process.Lean, process.T2, process.Hotfix},
	} {
		h := newHarness(t, nodes.Off)
		h.must(h.engine.SetDepth(h.ctx, h.project, c.person))
		r := h.classed(nodes.Off, c.class, c.task)
		if r.Route.Depth != c.want {
			t.Errorf("%+v: %q", c, r.Route.Depth)
		}
	}
}

// A run keeps the route it started with, and hotfix is no setting of a person.
func TestASettingOfDepthReachesOnlyNewRuns(t *testing.T) {
	h := newHarness(t, nodes.Off)
	for _, depth := range []process.Depth{process.Hotfix, "", "deep"} {
		if err := h.engine.SetDepth(h.ctx, h.project, depth); !refused(err) {
			t.Errorf("%q: %v", depth, err)
		}
	}
	if got := h.projectNow().Depth; got != process.Full {
		t.Fatalf("a new project is %q", got)
	}
	r := h.classed(nodes.Off, process.T2, "")
	h.must(h.engine.SetDepth(h.ctx, h.project, process.Lean))
	h.done("")
	h.expect("T2 plan")
	if got := h.run(r.ID).Route.Depth; got != "" {
		t.Errorf("a started run is %q", got)
	}
}

func TestAHotfixIsFiledFirst(t *testing.T) {
	h := newHarness(t, nodes.Off)
	files := &nodestest.Tasks{}
	h.engine.Tasks, h.source.Proc = files, processtest.Classes()
	h.must(h.engine.FileTask(h.ctx, h.project, nodes.NewTask{ID: "a", Title: "a", Class: process.T2, Depth: process.Hotfix}, 3))
	q, err := h.engine.Queue(h.ctx, h.project)
	h.must(err)
	if len(q.Items) != 1 || q.Items[0].Priority != "0" {
		t.Errorf("%+v", q.Items)
	}
}

func TestATaskWithoutAClassStartsWithJudgingIt(t *testing.T) {
	h := newHarness(t, nodes.Off)
	h.task("a")
	f := h.files["a"]
	f.Class = ""
	h.files["a"] = f
	// A process with no stage that judges a class has no route for it.
	judges := h.source.Proc.Unclassed
	h.source.Proc.Unclassed = process.Route{}
	if _, err := h.engine.StartManual(h.ctx, h.project, "a", "abc"); !refused(err) {
		t.Errorf("%v", err)
	}
	h.source.Proc.Unclassed = judges
	r, err := h.engine.StartManual(h.ctx, h.project, "a", "abc")
	h.must(err)
	if r.Class != "" || h.node(r.ID).Stage != process.Classify {
		t.Errorf("%q at %s", r.Class, h.node(r.ID).Stage)
	}
}
