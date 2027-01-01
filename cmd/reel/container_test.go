package main

import (
	"context"
	"errors"
	"log/slog"
	"path/filepath"
	"slices"
	"testing"
	"time"

	claudecode "github.com/fapost-reel/reel/adapters/runtime/claude-code"
	"github.com/fapost-reel/reel/adapters/store/files"
	"github.com/fapost-reel/reel/adapters/store/sqlite"
	jig "github.com/fapost-reel/reel/adapters/tasks/jig"
	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/process/processtest"
	"github.com/fapost-reel/reel/domain/workspace"
)

// half is one side of the composite: what it answers, written down in the order it was asked.
type half struct {
	name  string
	asked *[]string
	alive bool
	err   error
}

func (h half) Alive(context.Context, string) (bool, error) {
	*h.asked = append(*h.asked, h.name+" alive")
	return h.alive, h.err
}

func (h half) Stop(context.Context, string) error {
	*h.asked = append(*h.asked, h.name+" stop")
	return h.err
}

type boxHalf struct {
	workspace.Containers
	half
}

func (b boxHalf) Alive(ctx context.Context, id string) (bool, error) { return b.half.Alive(ctx, id) }
func (b boxHalf) Stop(ctx context.Context, id string) error          { return b.half.Stop(ctx, id) }

type sandboxHalf struct {
	workspace.Sandbox
	half
}

func (s sandboxHalf) Alive(ctx context.Context, id string) (bool, error) {
	return s.half.Alive(ctx, id)
}
func (s sandboxHalf) Stop(ctx context.Context, id string) error { return s.half.Stop(ctx, id) }

// An attempt is stopped only where the Mac and the container both say so: a Docker that does not
// answer is not a stop, and a lost process in a container is found after a restart.
func TestAnAttemptIsStoppedInBothPlaces(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	silent := errors.Join(workspace.ErrAlive, workspace.ErrDockerSilent)
	for name, c := range map[string]struct {
		box, mac half
		alive    bool
		err      bool
	}{
		"nothing anywhere":       {},
		"a leftover in the box":  {box: half{alive: true}, alive: true},
		"a process on the Mac":   {mac: half{alive: true}, alive: true},
		"Docker does not answer": {box: half{err: silent}, err: true},
		"the sandbox cannot say": {mac: half{err: workspace.ErrAlive}, err: true},
	} {
		var asked []string
		c.box.name, c.mac.name, c.box.asked, c.mac.asked = "box", "mac", &asked, &asked
		s := stopsBoth{Sandbox: sandboxHalf{half: c.mac}, containers: boxHalf{half: c.box}}
		alive, err := s.Alive(ctx, "attempt-1")
		if alive != c.alive || (err != nil) != c.err {
			t.Errorf("%s: alive %v %v", name, alive, err)
		}
		asked = nil
		err = s.Stop(ctx, "attempt-1")
		if (err != nil) != c.err || c.err && !errors.Is(err, workspace.ErrAlive) {
			t.Errorf("%s: stop %v", name, err)
		}
		if !slices.Equal(asked, []string{"box stop", "mac stop"}) {
			t.Errorf("%s: asked %v", name, asked)
		}
	}
}

// What a check in a container changed holds git off the project from the moment Reel starts again, and
// the runtime that runs the checks tells the engine of it.
func TestAHeldProjectIsStillHeldAfterARestart(t *testing.T) {
	t.Parallel()
	ctx, data := context.Background(), sandbox(t)
	store, err := sqlite.Open(ctx, data)
	if err != nil {
		t.Fatal(err)
	}
	engine := &nodes.Engine{Version: "reel-test", Store: store, Content: files.New(data), Tasks: jig.Tasks{Now: time.Now}, Source: processtest.New(), Now: time.Now}
	project := filepath.Join(shortDir(t), "shop")
	p, err := engine.AddProject(ctx, project)
	if err == nil {
		err = engine.HoldGit(ctx, p.Path, []string{".git/config"})
	}
	if err := engine.SetTrust(ctx, p.ID, "", true); err != nil {
		t.Fatal(err)
	}
	if err := errors.Join(err, store.Close()); err != nil {
		t.Fatal(err)
	}
	// What a process that ended forgets.
	workspace.ReleaseGit(p.Path)
	t.Cleanup(func() { workspace.ReleaseGit(p.Path) })
	s := start(t, data)
	if workspace.GitHeld(p.Path) == nil {
		t.Errorf("git is not held off after a restart: %s", s.errs.String())
	}
	claude := &claudecode.Runtime{}
	newStarter(engine, data, &machine{runtimes: map[string]executors.Runtime{"claude-code": claude}}, slog.Default())
	if claude.Tampered == nil {
		t.Error("nobody is told of what a check changed")
	}
}
