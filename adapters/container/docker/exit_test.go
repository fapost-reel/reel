package docker

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	"github.com/fapost-reel/reel/domain/workspace"
)

// A code counts only when the command's own was written down in the container and the container is
// the one it was: a stopped, paused or replaced container never reads as a failed test.
func TestOnlyTheCommandsOwnCodeCounts(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		script string
		set    func(f *fake)
		code   int
	}{
		"passed":            {script: "exit 0", code: 0},
		"failed":            {script: "exit 3", code: 3},
		"no tool":           {script: "no-such-program-here", code: 127},
		"stopped under it":  {script: `echo stopped > "$0"/state; exit 137`, code: -1},
		"paused under it":   {script: `echo paused > "$0"/state; exit 1`, code: -1},
		"started again":     {script: `sed s/10:00:00/11:00:00/ "$0"/format > "$0"/new && mv "$0"/new "$0"/format; exit 1`, code: -1},
		"gone under it":     {script: `rm -rf "$0"; exit 1`, code: -1},
		"refused by docker": {script: "exit 0", set: func(f *fake) { f.set("refuse-check", "") }, code: -1},
	} {
		f := newFake(t)
		d := f.docker()
		folder, box := f.tree(d, "shop")
		if c.set != nil {
			c.set(f)
		}
		p := f.started(d, workspace.ContainerCommand{Attempt: "attempt-1", In: box, Folder: folder,
			Args: []string{"sh", "-c", c.script, filepath.Join(f.dir, "containers", boxID)}})
		if p.Code() != c.code {
			t.Errorf("%s: code %d, want %d", name, p.Code(), c.code)
		}
	}
}

// Nothing starts before the earlier command of the attempt was stopped, nor in a container that no
// longer runs.
func TestAStartAsksTheContainerFirst(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newFake(t)
	d := f.docker()
	folder, box := f.tree(d, "shop")
	c := workspace.ContainerCommand{Attempt: "attempt-1", In: box, Folder: folder, Args: []string{"true"}}
	f.started(d, c)
	if _, err := d.Start(ctx, c); !errors.Is(err, workspace.ErrAlive) {
		t.Errorf("started beside an earlier one: %v", err)
	}
	if err := d.Stop(ctx, "attempt-1"); err != nil {
		t.Fatal(err)
	}
	f.started(d, c)
	if err := d.Stop(ctx, "attempt-1"); err != nil {
		t.Fatal(err)
	}
	for _, state := range []string{"stopped", "paused"} {
		f.box(boxID, described{state: state})
		if _, err := d.Start(ctx, c); err == nil {
			t.Errorf("started in a %s container", state)
		}
	}
}
