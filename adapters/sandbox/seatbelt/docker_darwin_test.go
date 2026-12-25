package seatbelt

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/fapost-reel/reel/domain/workspace"
)

// fakeDocker is a program named docker in a folder of the test's own, which waits. No test starts
// the real one.
func fakeDocker(t *testing.T, name string) string {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	program := filepath.Join(dir, name)
	if err := os.WriteFile(program, []byte("#!/bin/sh\n/bin/sleep 60\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	return program
}

func TestStartDockerStartsNothingButDocker(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	fake := fakeDocker(t, "docker")
	other := fakeDocker(t, "other")
	linked := filepath.Join(filepath.Dir(other), "docker")
	if err := os.Symlink(other, linked); err != nil {
		t.Fatal(err)
	}
	for name, c := range map[string]struct {
		allowed []string
		command workspace.Command
	}{
		"a shell":                   {nil, workspace.Command{Path: "/bin/sh", Args: []string{"-c", "true"}}},
		"a docker of another place": {nil, workspace.Command{Path: fake}},
		"a link to another program": {[]string{linked}, workspace.Command{Path: linked}},
		"further files":             {[]string{fake}, workspace.Command{Path: fake, Extra: []*os.File{os.Stdin}}},
		"a terminal":                {[]string{fake}, workspace.Command{Path: fake, Terminal: true}},
	} {
		s := New()
		s.docker = c.allowed
		if p, err := s.StartDocker(ctx, "attempt-refused", c.command); err == nil {
			t.Errorf("%s was started", name)
			_ = p.Interrupt()
		}
	}
	for _, path := range dockerPaths() {
		if filepath.Base(path) != "docker" || !filepath.IsAbs(path) {
			t.Errorf("%s is no fixed path of docker", path)
		}
	}
}

// The mark finds Docker's client after a restart of Reel: another Sandbox stops it.
func TestAStartedDockerIsFoundByItsMarkAfterARestart(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	fake := fakeDocker(t, "docker")
	s := New()
	s.docker = []string{fake}
	attempt := "docker-" + filepath.Base(filepath.Dir(fake))
	p, err := s.StartDocker(ctx, attempt, workspace.Command{Path: fake})
	if err != nil {
		t.Fatal(err)
	}
	restarted := New()
	for i := 0; ; i++ {
		alive, err := restarted.Alive(ctx, attempt)
		if err != nil {
			t.Fatal(err)
		}
		if alive {
			break
		}
		if i > 200 {
			t.Fatal("the client carries no mark")
		}
	}
	if err := restarted.Stop(ctx, attempt); err != nil {
		t.Fatal(err)
	}
	_ = p.Wait()
	if alive, err := restarted.Alive(ctx, attempt); alive || err != nil {
		t.Errorf("alive %v, %v", alive, err)
	}
}
