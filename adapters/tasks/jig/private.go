package jig

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"time"

	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/internal/foldergit"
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
	out, err := git(ctx, root, append([]string{"check-ignore", "--"}, paths...)...)
	// It names those it ignores, one a line, and ends with 1 when there is none.
	if exit := (*exec.ExitError)(nil); err != nil && !(errors.As(err, &exit) && exit.ExitCode() == 1) {
		return fmt.Errorf("%w: git does not say whether it ignores the task's files (%w): put that right, then try again",
			nodes.ErrRefused, err)
	}
	if bytes.Count(out, []byte("\n")) < len(paths) {
		return fmt.Errorf("%w: git does not ignore .ai/workspace and .ai/runtime here, so the task's own files would be sent with the work: add both to .gitignore, commit, then try again", nodes.ErrRefused)
	}
	return nil
}

// git runs a command in the repository of root that only reads, and gives what it printed. It runs
// outside the sandbox, so git reads none of the folder's settings. Nor those of the person or the
// system: the git of a run reads none either. An error says what git said.
func git(ctx context.Context, root string, args ...string) ([]byte, error) {
	folder, err := foldergit.Open(ctx, "git", root)
	if err != nil {
		return nil, err
	}
	defer folder.Close()
	cmd := folder.Command(ctx, args...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if said := bytes.TrimSpace(stderr.Bytes()); err != nil && len(said) > 0 {
		err = fmt.Errorf("%w: %s", err, said)
	}
	return out, err
}
