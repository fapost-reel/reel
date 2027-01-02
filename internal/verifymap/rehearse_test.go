package verifymap

// scripts/rehearse-release is run in a repository of the test's own, with programs already built, which
// are stubs, as is sandbox-exec. It gets no further than the demo, before anything of macOS is asked.

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// rehearsal is the script ready to run with a reel-demo of these lines, and the folder it works in.
func rehearsal(t *testing.T, ctx context.Context, demo string) (cmd *exec.Cmd, in string) {
	t.Helper()
	dir := t.TempDir()
	repo, stubs, in := filepath.Join(dir, "repo"), filepath.Join(dir, "stubs"), filepath.Join(dir, "in")
	script, err := os.ReadFile(filepath.Join(root, "scripts/rehearse-release"))
	if err != nil {
		t.Fatal(err)
	}
	m := &mac{t: t}
	m.write(filepath.Join(repo, "scripts/rehearse-release"), string(script), 0o755)
	m.write(filepath.Join(repo, "VERSION"), "0.1.0\n", 0o644)
	m.write(filepath.Join(stubs, "sandbox-exec"), "#!/bin/sh\nshift 2\nexec \"$@\"\n", 0o755)
	m.write(filepath.Join(stubs, "reel-demo"), "#!/bin/sh\n"+demo, 0o755)
	m.write(filepath.Join(stubs, "reel"), program("reel"), 0o755)
	if err := os.Mkdir(in, 0o755); err != nil {
		t.Fatal(err)
	}
	env := []string{"HOME=" + dir, "PATH=" + stubs + ":/usr/bin:/bin", "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1",
		"GIT_AUTHOR_NAME=a", "GIT_AUTHOR_EMAIL=a@example.invalid", "GIT_COMMITTER_NAME=a", "GIT_COMMITTER_EMAIL=a@example.invalid"}
	for _, args := range [][]string{{"init", "-q"}, {"add", "."}, {"commit", "-qm", "released"}, {"tag", "v0.1.0"},
		{"commit", "-qm", "since", "--allow-empty"}} {
		git := exec.CommandContext(ctx, "git", append([]string{"-C", repo}, args...)...)
		git.Env = env
		if out, err := git.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	cmd = exec.CommandContext(ctx, filepath.Join(repo, "scripts/rehearse-release"))
	cmd.Env = append(env, "REHEARSE_IN="+in, "OLD="+stubs, "NEW="+filepath.Join(stubs, "reel"))
	cmd.WaitDelay = 5 * time.Second
	return cmd, in
}

func empty(t *testing.T, dir string) {
	t.Helper()
	left, err := os.ReadDir(dir)
	if err != nil || len(left) != 0 {
		t.Errorf("left in %s: %v %v", dir, left, err)
	}
}

func TestARehearsalThatFailsSaysWhyAndLeavesNothing(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	cmd, in := rehearsal(t, ctx, "echo 'the demo has no room' >&2\nexit 1\n")
	said, err := cmd.CombinedOutput()
	if err == nil || !strings.Contains(string(said), "rehearse-release: records: the demo of v0.1.0 failed: the demo has no room") {
		t.Errorf("%v\n%s", err, said)
	}
	empty(t, in)
}

func TestAStoppedRehearsalLeavesNothing(t *testing.T) {
	t.Parallel()
	for _, signal := range []os.Signal{syscall.SIGINT, syscall.SIGTERM} {
		ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
		defer cancel()
		mark := filepath.Join(t.TempDir(), "pid")
		cmd, in := rehearsal(t, ctx, "echo $$ >'"+mark+"'\nexec sleep 50\n")
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		pid := 0
		for pid == 0 && ctx.Err() == nil {
			time.Sleep(20 * time.Millisecond)
			if said, err := os.ReadFile(mark); err == nil && strings.HasSuffix(string(said), "\n") {
				pid, _ = strconv.Atoi(strings.TrimSpace(string(said)))
			}
		}
		if pid == 0 {
			t.Fatal("the demo was not started")
		}
		if err := cmd.Process.Signal(signal); err != nil {
			t.Fatal(err)
		}
		asked := time.Now()
		var exit *exec.ExitError
		if err := cmd.Wait(); !errors.As(err, &exit) || time.Since(asked) > 20*time.Second {
			t.Errorf("%v: ended with %v after %v", signal, err, time.Since(asked))
		}
		if err := syscall.Kill(pid, 0); !errors.Is(err, syscall.ESRCH) {
			t.Errorf("%v: the demo still runs (%v)", signal, err)
			_ = syscall.Kill(pid, syscall.SIGKILL)
		}
		empty(t, in)
	}
}
