package docker

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/fapost-reel/reel/domain/workspace"
)

// A whole round asks Docker nothing but the four verbs, on the socket it found, by the full id, and
// no program that reads files of the project.
func TestOnlyFourCommandsOfDockerAreBuilt(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newFake(t)
	d := f.docker()
	folder, box := f.tree(d, placedTree)
	if err := d.Sees(ctx, box, folder, true); err != nil {
		t.Fatal(err)
	}
	f.started(d, workspace.ContainerCommand{Attempt: "attempt-1", In: box, Folder: folder, Placed: true, Args: []string{"true"}})
	if _, err := d.Alive(ctx, "attempt-1"); err != nil {
		t.Fatal(err)
	}
	if err := d.Stop(ctx, "attempt-1"); err != nil {
		t.Fatal(err)
	}
	for _, call := range f.calls() {
		if call[0] == "context" {
			if call[1] != "inspect" {
				t.Errorf("%q", call)
			}
			continue
		}
		if call[0] != "-H" || call[1] != "unix:///var/run/docker.sock" || !slices.Contains([]string{"ps", "inspect", "exec"}, call[2]) {
			t.Errorf("%q", call)
		}
		if slices.ContainsFunc(call[:min(4, len(call))], func(w string) bool { return strings.Contains(w, "compose") }) {
			t.Errorf("%q", call)
		}
	}
	defer func() {
		if recover() == nil {
			t.Error("another command was built")
		}
	}()
	command("unix:///x", "run", "--rm")
}

// The command reaches the container as the words it is: its user, the folder with a blank, its own
// variables and the mark, and no variable of this machine.
func TestACommandGoesAsItsWords(t *testing.T) {
	t.Parallel()
	f := newFake(t)
	d := f.docker()
	folder, box := f.tree(d, "my shop.worktrees/reel-runs/run-1/tree")
	p := f.started(d, workspace.ContainerCommand{Attempt: "attempt-1", In: box, Folder: folder, Placed: true,
		Args: []string{"sh", "-c", `test "$1" = "a b" && test -d "$CACHE" && test -d "$HOME" && test "$GOFLAGS" = -count=1`, "sh", "a b"},
		Env:  []string{"GOFLAGS=-count=1"}, Dirs: []string{"CACHE"}})
	if p.Code() != 0 {
		t.Errorf("code %d", p.Code())
	}
	for _, words := range [][]string{{"-u", "devilbox"}, {"-w", "/shared/httpd/my shop.worktrees/reel-runs/run-1/tree"}, {"-e", "GOFLAGS=-count=1"}, {boxID, "sh", "-c"}, {"sh", "a b"}} {
		if !f.called(words...) {
			t.Errorf("no %q in %q", words, f.calls())
		}
	}
}

func TestACommandThatCannotBeTrustedIsNotStarted(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newFake(t)
	d := f.docker()
	folder, box := f.tree(d, "shop")
	good := workspace.ContainerCommand{Attempt: "attempt-1", In: box, Folder: folder, Args: []string{"true"}}
	socket := box
	socket.Socket = true
	changed := box
	changed.User = "root"
	for name, change := range map[string]func(c *workspace.ContainerCommand){
		"the socket":                func(c *workspace.ContainerCommand) { c.In = socket },
		"another user than found":   func(c *workspace.ContainerCommand) { c.In = changed },
		"the project called placed": func(c *workspace.ContainerCommand) { c.Placed = true },
		"no command":                func(c *workspace.ContainerCommand) { c.Args = nil },
		"a variable of the mark":    func(c *workspace.ContainerCommand) { c.Env = []string{"REEL_CHECK=x"} },
		"a folder of no plain name": func(c *workspace.ContainerCommand) { c.Dirs = []string{"a b"} },
		"an attempt of no plain id": func(c *workspace.ContainerCommand) { c.Attempt = "../x" },
	} {
		c := good
		change(&c)
		if _, err := d.Start(ctx, c); err == nil {
			t.Errorf("%s: started", name)
		}
	}
	if f.called(boxID, "sh") {
		t.Errorf("something ran: %q", f.calls())
	}
}
