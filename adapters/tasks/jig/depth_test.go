package jig

import (
	"errors"
	"strings"
	"testing"

	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/process"
)

// The depth of a task is Jig's route_depth, written only when the task has one of its own.
func TestTheDepthOfATask(t *testing.T) {
	for _, depth := range []process.Depth{"", process.Lean, process.Hotfix, process.Full} {
		root, made := t.TempDir(), task
		made.Class, made.Depth = process.T2, depth
		if err := tasks.Create(root, made); err != nil {
			t.Fatal(err)
		}
		files, err := tasks.Read(root, made.ID)
		if err != nil || files.Depth != depth {
			t.Errorf("%q: read %q, %v", depth, files.Depth, err)
		}
		if has := strings.Contains(stateOfTask(t, root, made.ID), "route_depth"); has != (depth != "") {
			t.Errorf("%q: written %v", depth, has)
		}
	}
	for _, c := range []struct {
		class process.Class
		depth process.Depth
	}{{process.T3, process.Hotfix}, {process.T4, process.Hotfix}, {process.T1, "deep"}} {
		made := task
		made.Class, made.Depth = c.class, c.depth
		if err := tasks.Check(t.TempDir(), made); !errors.Is(err, nodes.ErrInvalidTask) {
			t.Errorf("%+v: %v", c, err)
		}
	}
}
