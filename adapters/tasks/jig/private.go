package jig

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"time"

	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/workspace"
)

// private refuses a project whose git would take a task's files or the queue into a commit. They
// are the person's own, as in Jig, and a manual run sends what git sees in the checkout.
func private(root, id string) error {
	if _, err := os.Stat(filepath.Join(root, ".git")); errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	ctx, done := context.WithTimeout(context.Background(), 10*time.Second)
	defer done()
	task := ".ai/workspace/tasks/" + id + "/"
	paths := []string{task + briefFile, task + stateFile, ".ai/runtime/queue", ".ai/runtime/revision/1"}
	cmd := git(ctx, root, append([]string{"check-ignore", "--"}, paths...)...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	// It names those it ignores, one a line, and ends with 1 when there is none.
	if exit := (*exec.ExitError)(nil); err != nil && !(errors.As(err, &exit) && exit.ExitCode() == 1) {
		return fmt.Errorf("%w: git does not say whether it ignores the task's files (%w: %s): put that right, then try again",
			nodes.ErrRefused, err, bytes.TrimSpace(stderr.Bytes()))
	}
	if bytes.Count(out, []byte("\n")) < len(paths) {
		return fmt.Errorf("%w: git does not ignore .ai/workspace and .ai/runtime here, so the task's own files would be sent with the work: add both to .gitignore, commit, then try again", nodes.ErrRefused)
	}
	return nil
}

// git is a command in the repository of root that only reads. It runs outside the sandbox: a
// program the project's settings name must not start, and the file monitor would stay and write into
// the person's .git. It reads no settings of the person or the system: the git of a run reads none
// either.
func git(ctx context.Context, root string, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, "git", append([]string{"-C", root, "-c", "core.fsmonitor=false", "-c", "core.hooksPath=/dev/null"}, args...)...)
	cmd.Env = []string{
		"PATH=" + os.Getenv("PATH"),
		"GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=/dev/null", "GIT_OPTIONAL_LOCKS=0", "GIT_TERMINAL_PROMPT=0",
	}
	cmd.Err = cmp.Or(workspace.GitHeld(root), cmd.Err)
	return cmd
}
