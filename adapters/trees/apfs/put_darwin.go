package apfs

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/fapost-reel/reel/domain/workspace"
	"github.com/fapost-reel/reel/internal/gitpatch"
)

// Put puts into a tree just made a patch that was made from the commit was, which the tree's history
// holds. Git runs in the sandbox, for an agent wrote the patch, over
// an index and objects of its own, so that the tree's .git stays at its commit.
func (t *Trees) Put(ctx context.Context, tree workspace.Tree, was string, patch []byte) (hash string, err error) {
	commit, err := t.unused(ctx, tree)
	if err != nil {
		return "", err
	}
	err = t.inMain(ctx, tree.Path, func(in mainGit) error {
		env, err := scratch(in, tree.Path)
		if err != nil {
			return err
		}
		git := func(args ...string) ([]byte, error) {
			out, err := in.ask(env, args...)
			return []byte(out), err
		}
		file := filepath.Join(in.state, "patch")
		if err := os.WriteFile(file, patch, 0o600); err != nil {
			return err
		}
		paths, err := touched(git, file)
		if err != nil {
			return refused(ctx, err)
		}
		if slices.ContainsFunc(paths, func(p string) bool { return strings.EqualFold(p, personal) }) {
			return fmt.Errorf("apfs: %w: it holds %s, a person's own settings", workspace.ErrMoved, personal)
		}
		// git applies a patch over a file that changed where the lines around still fit, and a rename or
		// a mode over any content: a mix that nobody has read. So the two commits are asked first.
		others, err := otherwise(git, was, commit, paths)
		if err != nil {
			return refused(ctx, err)
		}
		if len(others) > 0 {
			return fmt.Errorf("apfs: %w, which changed %s", workspace.ErrMoved, named(others, namedLimit))
		}
		if _, err := git("read-tree", commit); err != nil {
			return err
		}
		// git changes no file unless the whole patch fits. What fits and is still another change leaves a
		// tree that whoever made it removes.
		if _, err := git("apply", "--whitespace=nowarn", file); err != nil {
			return refused(ctx, err)
		}
		if _, err := git("add", "-A"); err != nil {
			return err
		}
		out, err := git("write-tree")
		if err != nil {
			return err
		}
		hash = strings.TrimSpace(string(out))
		// Compared with the files in place: git reads how a file is compared from the tree's own
		// .gitattributes, which the change may set.
		made, err := gitpatch.Patch(git, commit, hash, func(content string) (string, error) {
			name := filepath.Join(in.state, "attributes")
			return name, os.WriteFile(name, []byte(content), 0o600)
		})
		if err != nil {
			return err
		}
		if !bytes.Equal(made, patch) {
			return refused(ctx, errors.New("the patch comes out another one"))
		}
		return nil
	})
	if err != nil {
		return "", err
	}
	return hash, nil
}

// unused is the commit of a tree of Create that was neither placed nor worked in: no node ever wrote
// what git reads here.
func (t *Trees) unused(ctx context.Context, tree workspace.Tree) (string, error) {
	root, err := filepath.EvalSymlinks(t.root)
	if err != nil {
		return "", fmt.Errorf("apfs: %w", err)
	}
	n, err := made(root, tree)
	if err != nil {
		return "", err
	}
	refuse := func(why string) (string, error) {
		return "", fmt.Errorf("apfs: nothing is put into the tree of run %s: %s", tree.Run, why)
	}
	if n.At != "" || tree.Path != filepath.Join(root, tree.Run, "tree") {
		return refuse("it was placed")
	}
	git, err := t.git()
	if err != nil {
		return "", err
	}
	head, err := command(ctx, git, tree.Path, "rev-parse", "--verify", "HEAD").Output()
	if err != nil || strings.TrimSpace(string(head)) != n.Commit {
		return refuse("it is not at its commit")
	}
	changed, err := command(ctx, git, tree.Path, "status", "--porcelain", "--untracked-files=all").Output()
	if err != nil || len(changed) > 0 {
		return refuse("it was worked in")
	}
	return n.Commit, nil
}

// scratch is git's environment for an index and objects in the state directory, which read the
// objects of the repository at dir.
func scratch(in mainGit, dir string) ([]string, error) {
	objects := filepath.Join(in.state, "objects")
	if err := os.Mkdir(objects, 0o700); err != nil {
		return nil, err
	}
	return []string{"GIT_INDEX_FILE=" + filepath.Join(in.state, "index"), "GIT_OBJECT_DIRECTORY=" + objects,
		"GIT_ALTERNATE_OBJECT_DIRECTORIES=" + filepath.Join(dir, ".git", "objects")}, nil
}

// personal is Jig's file of a person's own settings, which no tree of Reel's holds.
const personal = ".ai/config.local.yaml"

// refused says that the patch does not give the same change on the commit.
func refused(ctx context.Context, cause error) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return fmt.Errorf("apfs: %w: %v", workspace.ErrMoved, cause)
}

// touched are the paths a patch changes, as git reads them, both names of a rename: read forwards it
// names the new one, backwards the old one.
func touched(git gitpatch.Git, file string) ([]string, error) {
	var paths []string
	for _, args := range [][]string{{file}, {"-R", file}} {
		out, err := git(append([]string{"apply", "--numstat", "-z"}, args...)...)
		if err != nil {
			return nil, err
		}
		for record := range strings.SplitSeq(string(out), "\x00") {
			if f := strings.SplitN(record, "\t", 3); len(f) == 3 {
				paths = append(paths, f[2])
			}
		}
	}
	slices.Sort(paths)
	return slices.Compact(paths), nil
}

// otherwise are the paths that the two commits hold otherwise: what is in them, or how.
func otherwise(git gitpatch.Git, was, commit string, paths []string) ([]string, error) {
	held := func(commit string) (map[string]string, error) {
		// With the folders, for a path that is a file in one commit and a folder in the other.
		out, err := git("ls-tree", "-r", "-t", "-z", "--full-tree", commit)
		there := map[string]string{}
		for entry := range strings.SplitSeq(string(out), "\x00") {
			head, name, _ := strings.Cut(entry, "\t")
			there[name] = head
		}
		return there, err
	}
	before, err := held(was)
	if err != nil {
		return nil, err
	}
	now, err := held(commit)
	return slices.DeleteFunc(slices.Clone(paths), func(p string) bool { return before[p] == now[p] }), err
}

// namedLimit is how many files a refusal of Put names.
const namedLimit = 20

func named(paths []string, limit int) string {
	if len(paths) > limit {
		paths = append(paths[:limit:limit], "and "+strconv.Itoa(len(paths)-limit)+" more")
	}
	return strings.Join(paths, ", ")
}
