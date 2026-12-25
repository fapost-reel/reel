package jig

import (
	"maps"
	"testing"

	"github.com/fapost-reel/reel/domain/nodes"
)

// Ported from Jig's spec-counts-cmd and spec-plan-cmd-merged cases: a task has merged when it is
// closed, when the newest housekeeping run saw its work merged, or when a purge line says so and
// the id is not in use again.
func TestStandingSaysWhatMerged(t *testing.T) {
	root := t.TempDir()
	folder(t, root, "closed", "", "status: consolidated\n")
	folder(t, root, "seen", "", "status: ready\nbranch: task/seen\nbase_commit: abc\n")
	folder(t, root, "older", "", "status: active\n")
	folder(t, root, "reused", "", "status: active\n")
	put(t, root, "runtime/housekeeping.log", ""+
		"--- run 2026-11-18T14:00:00Z forge=github\n"+
		"t task=older status=active remote=merged via=forge action=preserve\n"+
		"t task=gone status=consolidated remote=merged via=forge action=purge dest=x\n"+
		"t task=reused status=consolidated remote=merged via=forge action=purge dest=x\n"+
		"t task=dropped status=active remote=open via=forge action=purge dest=x\n"+
		"--- run 2026-11-19T09:00:00Z forge=github\n"+
		"t task=seen status=ready via=ancestry action=preserve remote=merged\n")
	got, err := tasks.Standing(root)
	if err != nil {
		t.Fatal(err)
	}
	merged := map[string]bool{}
	for id, s := range got {
		if s.Merged {
			merged[id] = s.There
		}
	}
	if want := map[string]bool{"closed": true, "seen": true, "gone": false}; !maps.Equal(merged, want) {
		t.Errorf("merged, and whether a folder is there: %v, want %v", merged, want)
	}
	if want := (nodes.TaskStanding{There: true, Status: "ready", Started: true, Merged: true}); got["seen"] != want {
		t.Errorf("%+v", got["seen"])
	}
}

// A log written before runs were marked is one run, read whole.
func TestStandingReadsAnUnmarkedLog(t *testing.T) {
	root := t.TempDir()
	folder(t, root, "a", "", "status: active\n")
	put(t, root, "runtime/housekeeping.log", "t task=a status=active remote=merged via=ancestry action=preserve\n")
	got, err := tasks.Standing(root)
	if err != nil || !got["a"].Merged {
		t.Errorf("%+v %v", got, err)
	}
}

func TestStandingOfAPausedAndAStoppedTask(t *testing.T) {
	root := t.TempDir()
	folder(t, root, "a", "", "status: active\npaused: true\nautopilot: stopped\n")
	folder(t, root, "b", "", "status: active\nautopilot: stopped\nautopilot_answered: yes\n")
	got, err := tasks.Standing(root)
	want := nodes.TaskStanding{There: true, Status: "active", Paused: true, Autopilot: "stopped"}
	if err != nil || got["a"] != want || !got["b"].Answered {
		t.Errorf("%+v %v", got, err)
	}
}
