package apfs

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"syscall"
	"testing"

	"github.com/fapost-reel/reel/domain/workspace"
)

// placed makes a tree of run-1 and the folder beside an invented project that it goes to. The
// projects' folder has a blank in its name.
func placed(t *testing.T) (trees *Trees, root, beside string, tree workspace.Tree) {
	t.Helper()
	repo, commit := repository(t)
	trees, root = newTrees(t)
	tree, err := trees.Create(context.Background(), "run-1", repo, repo, commit, nil)
	if err != nil {
		t.Fatal(err)
	}
	beside = filepath.Join(real(t), "my projects", "shop.worktrees", "reel-runs")
	return trees, root, beside, tree
}

func gone(t *testing.T, paths ...string) {
	t.Helper()
	for _, path := range paths {
		if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("%s is still there: %v", path, err)
		}
	}
}

func listed(t *testing.T, trees *Trees) []workspace.Tree {
	t.Helper()
	list, err := trees.List(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return list
}

func TestAPlacedTreeIsFoundAndRemovedBesideTheProject(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	trees, root, beside, tree := placed(t)
	at, err := trees.Place(ctx, tree, beside)
	if err != nil {
		t.Fatal(err)
	}
	if at.Path != filepath.Join(beside, "run-1", "tree") || at.Run != "run-1" {
		t.Fatalf("%+v", at)
	}
	gone(t, tree.Path)
	if word := read(t, filepath.Join(at.Path, ".git", "reel-probe")); len(word) < 20 {
		t.Errorf("the word of the tree is %q", word)
	}
	if status := git(t, at.Path, "status", "--porcelain"); status != "" {
		t.Errorf("the placed tree is not clean: %s", status)
	}
	if got := listed(t, trees); !slices.Equal(got, []workspace.Tree{at}) {
		t.Errorf("listed %v", got)
	}
	if _, err := trees.Place(ctx, at, beside); err == nil {
		t.Error("a tree was placed twice")
	}
	if err := trees.Remove(ctx, at); err != nil {
		t.Fatal(err)
	}
	gone(t, at.Path, beside, filepath.Join(root, "run-1"))
	if _, err := os.Lstat(filepath.Dir(beside)); err != nil {
		t.Errorf("the project's .worktrees went: %v", err)
	}
	// A second time, after somebody else made a folder there: nothing of it is touched.
	write(t, filepath.Join(at.Path, "theirs"), "x\n")
	if err := trees.Remove(ctx, at); err == nil {
		t.Error("a tree was removed twice")
	}
	if _, err := os.Lstat(filepath.Join(at.Path, "theirs")); err != nil {
		t.Errorf("a second Remove took what is not Reel's: %v", err)
	}
}

// What other tools keep beside the project, and the trees of other runs, stay.
func TestRemoveLeavesWhatIsBesideTheTree(t *testing.T) {
	t.Parallel()
	trees, _, beside, tree := placed(t)
	write(t, filepath.Join(beside, "run-2", "tree", "file"), "another run\n")
	at, err := trees.Place(context.Background(), tree, beside)
	if err != nil {
		t.Fatal(err)
	}
	if err := trees.Remove(context.Background(), at); err != nil {
		t.Fatal(err)
	}
	gone(t, filepath.Dir(at.Path))
	if got := read(t, filepath.Join(beside, "run-2", "tree", "file")); got != "another run\n" {
		t.Errorf("the other tree holds %q", got)
	}
}

func TestALinkOnTheWayToAPlacedTreeStopsPlaceAndRemove(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	for name, link := range map[string]func(beside string) string{
		"the project's .worktrees": func(beside string) string { return filepath.Dir(beside) },
		"reel-runs":                func(beside string) string { return beside },
		"the run's folder":         func(beside string) string { return filepath.Join(beside, "run-1") },
		"the tree":                 func(beside string) string { return filepath.Join(beside, "run-1", "tree") },
	} {
		for _, when := range []string{"before Place", "after Place"} {
			trees, _, beside, tree := placed(t)
			elsewhere := real(t)
			// The place a link leads to holds what looks like the tree.
			victim := filepath.Join(elsewhere, "reel-runs", "run-1", "tree", "file")
			write(t, victim, "theirs\n")
			path := link(beside)
			into := map[string]string{"shop.worktrees": elsewhere, "reel-runs": filepath.Join(elsewhere, "reel-runs"),
				"run-1": filepath.Join(elsewhere, "reel-runs", "run-1"), "tree": filepath.Dir(victim)}[filepath.Base(path)]
			at := workspace.Tree{Run: "run-1", Path: filepath.Join(beside, "run-1", "tree")}
			if when == "after Place" {
				if _, err := trees.Place(ctx, tree, beside); err != nil {
					t.Fatal(err)
				}
				if err := os.Rename(path, path+".away"); err != nil {
					t.Fatal(err)
				}
			}
			if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(into, path); err != nil {
				t.Fatal(err)
			}
			if when == "before Place" {
				if _, err := trees.Place(ctx, tree, beside); err == nil {
					t.Errorf("%s, %s: placed through a link", name, when)
				}
				at = tree
			}
			err := trees.Remove(ctx, at)
			if when == "after Place" && err == nil {
				t.Errorf("%s, %s: removed through a link", name, when)
			}
			if got := read(t, victim); got != "theirs\n" {
				t.Errorf("%s, %s: the file behind the link holds %q", name, when, got)
			}
		}
	}
}

func TestAForgedMarkerSendsNoRemovalElsewhere(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	trees, root, _, tree := placed(t)
	victim := real(t)
	for name, at := range map[string]string{
		"any folder":           victim,
		"another run":          filepath.Join(victim, "shop.worktrees", "reel-runs", "run-2", "tree"),
		"no reel-runs":         filepath.Join(victim, "shop.worktrees", "other", "run-1", "tree"),
		"beside no project":    filepath.Join(victim, "shop", "reel-runs", "run-1", "tree"),
		"not clean":            victim + "/shop.worktrees/reel-runs/run-1/../run-1/tree",
		"the folder of a tree": filepath.Join(victim, "shop.worktrees", "reel-runs", "run-1"),
	} {
		write(t, filepath.Join(at, "theirs"), "x\n")
		content, err := json.Marshal(map[string]string{"at": at})
		if err != nil {
			t.Fatal(err)
		}
		write(t, filepath.Join(root, "run-1", "reel.json"), string(content))
		for _, path := range []string{at, tree.Path} {
			if err := trees.Remove(ctx, workspace.Tree{Run: "run-1", Path: path}); err == nil {
				t.Errorf("%s: removed %s", name, path)
			}
		}
		if _, err := os.Lstat(filepath.Join(at, "theirs")); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// A crash at any step leaves a marker that says what to take away.
func TestACrashDuringPlaceLeavesNothingForGood(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	for name, crash := range map[string]func(from, to string) error{
		"between the marker and the move": func(string, string) error { return errors.New("crash") },
		"after the move": func(from, to string) error {
			return errors.Join(os.Rename(from, to), errors.New("crash"))
		},
		"during a copy to another volume": func(from, to string) error {
			return errors.Join(os.MkdirAll(filepath.Join(to, ".git"), 0o755), errors.New("crash"))
		},
	} {
		trees, root, beside, tree := placed(t)
		trees.move = crash
		if _, err := trees.Place(ctx, tree, beside); err == nil {
			t.Fatalf("%s: no error", name)
		}
		// As after a restart: the trees are those the markers say.
		found := listed(t, trees)
		if len(found) != 1 {
			t.Fatalf("%s: listed %v", name, found)
		}
		if err := trees.Remove(ctx, found[0]); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		gone(t, filepath.Join(root, "run-1"), beside)
	}
}

// The tree as the caller knew it before Place removes it too.
func TestAFailedPlaceIsRemovedByTheOldTree(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	trees, root, beside, tree := placed(t)
	trees.move = func(from, to string) error { return errors.Join(os.Rename(from, to), errors.New("crash")) }
	if _, err := trees.Place(ctx, tree, beside); err == nil {
		t.Fatal("no error")
	}
	if err := trees.Remove(ctx, tree); err != nil {
		t.Fatal(err)
	}
	gone(t, filepath.Join(root, "run-1"), beside)
}

func TestATreeGoesToAnotherVolumeByACopy(t *testing.T) {
	t.Parallel()
	trees, _, beside, tree := placed(t)
	trees.move = func(from, to string) error {
		return &os.LinkError{Op: "rename", Old: from, New: to, Err: syscall.EXDEV}
	}
	at, err := trees.Place(context.Background(), tree, beside)
	if err != nil {
		t.Fatal(err)
	}
	gone(t, tree.Path)
	if status := git(t, at.Path, "status", "--porcelain"); status != "" || read(t, filepath.Join(at.Path, ".git", "reel-probe")) == "" {
		t.Errorf("the copy is not the tree: %s", status)
	}
}

// A project that was moved or deleted has no folder left: the tree counts as removed.
func TestAPlacedTreeThatIsGoneIsRemoved(t *testing.T) {
	t.Parallel()
	trees, root, beside, tree := placed(t)
	at, err := trees.Place(context.Background(), tree, beside)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(filepath.Dir(filepath.Dir(beside))); err != nil {
		t.Fatal(err)
	}
	if err := trees.Remove(context.Background(), at); err != nil {
		t.Fatal(err)
	}
	gone(t, filepath.Join(root, "run-1"))
}

func TestPlaceTakesNoOtherFolderThanReelRuns(t *testing.T) {
	t.Parallel()
	trees, _, beside, tree := placed(t)
	for _, other := range []string{filepath.Dir(beside), filepath.Join(filepath.Dir(beside), "runs"), "reel-runs"} {
		if _, err := trees.Place(context.Background(), tree, other); err == nil {
			t.Errorf("placed into %s", other)
		}
	}
}
