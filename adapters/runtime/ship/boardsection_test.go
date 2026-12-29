package ship

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/process"
)

// The section of the board leaves as one commit that changes the process file alone, new or there, to the bytes the
// person saw. Where the file is another by then, or a link stands on the way to it, nothing is built.
func TestTheSectionOfABoardIsSentAsItWasShown(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	w, c := setWorld(t)
	const text = "schema: 1\n\nboard: {}\n"
	c = nodes.Commit{Parent: c.Parent, Message: "Move the cards of the team's board\n", At: c.At,
		Files: []nodes.FileEdit{{Path: process.ProjectPath, After: []byte(text)}}}
	sha := built(t, w, c)
	if err := w.ship.Push(ctx, w.person, "ada", "task/board-0123abcd", c, sha, free); err != nil {
		t.Fatal(err)
	}
	if got := git(t, w.origin, "diff-tree", "-r", "--name-only", c.Parent, sha); got != process.ProjectPath {
		t.Errorf("changed %q", got)
	}
	if got, err := tryGit(w.origin, "", "cat-file", "blob", sha+":"+process.ProjectPath); err != nil || got != text {
		t.Errorf("sent %q, %v", got, err)
	}
	if err := w.ship.Keep(ctx, w.person, "task/board-kept", c, sha, free); err != nil {
		t.Fatal(err)
	}
	if got := git(t, w.person, "log", "-1", "-g", "--format=%gs", "refs/heads/task/board-kept"); got != "reel: the section of the board" {
		t.Errorf("the log of the branch says %q", got)
	}

	write(t, w.person, process.ProjectPath, "schema: 1\n")
	git(t, w.person, "add", process.ProjectPath)
	git(t, w.person, "commit", "-qm", "theirs")
	git(t, w.person, "push", "-q", w.origin, "main")
	c.Parent = fetched(t, w)
	if _, err := w.ship.Build(ctx, w.person, c); !errors.Is(err, nodes.ErrFileChanged) {
		t.Errorf("a file that is there by now: %v", err)
	}
	c.Files[0].Had, c.Files[0].Before = true, []byte("schema: 1\n")
	built(t, w, c)

	if err := os.RemoveAll(filepath.Join(w.person, ".reel")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("elsewhere", filepath.Join(w.person, ".reel")); err != nil {
		t.Fatal(err)
	}
	git(t, w.person, "add", "-A", ".reel")
	git(t, w.person, "commit", "-qm", "a link")
	git(t, w.person, "push", "-q", w.origin, "main")
	c.Parent, c.Files = fetched(t, w), []nodes.FileEdit{{Path: process.ProjectPath, After: []byte(text)}}
	if _, err := w.ship.Build(ctx, w.person, c); !errors.Is(err, process.ErrInvalid) {
		t.Errorf("a link in place of the folder: %v", err)
	}
}
