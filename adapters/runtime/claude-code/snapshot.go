package claudecode

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/workspace"
	"github.com/fapost-reel/reel/internal/gitpatch"
)

// scanLimit bounds the files of a change that are searched for secrets as they are.
const scanLimit = 50 << 20

type gitRun func(args ...string) ([]byte, error)

// errTree marks a snapshot that failed on what lies in the tree.
var errTree = errors.New("git cannot take the tree")

// snapshot names the tree as it stands, without touching its .git: the index and the new
// objects go to the state directory. The tree's content decides what git runs, so git runs
// only inside the sandbox, with no network.
func (a *attempt) snapshot(ctx context.Context) (hash string, git gitRun, err error) {
	program, err := gitProgram(ctx)
	if err != nil {
		return "", nil, err
	}
	// Made anew each time: the node could write anything there.
	if err := a.root.RemoveAll("git"); err != nil {
		return "", nil, err
	}
	if err := a.root.MkdirAll("git/objects", 0o700); err != nil {
		return "", nil, err
	}
	if err := a.copyIndex(); err != nil {
		return "", nil, err
	}
	git = a.git(ctx, program)
	// Asked before the tree is read: a failure here is not the tree's doing.
	if _, err := git("cat-file", "-e", a.request.BaseCommit+"^{tree}"); err != nil {
		return "", nil, fmt.Errorf("git does not find the base commit: %w", err)
	}
	// What was in no commit has to outlive a power cut: a put-back reads it.
	kept := []string{"-c", "core.fsync=loose-object", "-c", "core.fsyncMethod=fsync"}
	if _, err := git(append(kept, "add", "-A")...); err != nil {
		return "", nil, fmt.Errorf("%w: %w", errTree, err)
	}
	out, err := git(append(kept, "write-tree")...)
	if err != nil {
		return "", nil, fmt.Errorf("%w: %w", errTree, err)
	}
	return strings.TrimSpace(string(out)), git, nil
}

// git runs git on the tree in the sandbox, with no network, over the index and the new objects a
// snapshot keeps in the state directory.
func (a *attempt) git(ctx context.Context, program string) gitRun {
	return a.gitIn(ctx, program, a.limits)
}

// gitIn is git under limits of its own.
func (a *attempt) gitIn(ctx context.Context, program string, limits workspace.Limits) gitRun {
	dir := filepath.Join(a.limits.State, "git")
	// The agent could write in the cache of its own xcrun, which says what /usr/bin/git starts.
	env := override(a.env(), "xcrun_db="+filepath.Join(dir, "xcrun_db"),
		"HOME="+dir, "XDG_CONFIG_HOME="+os.DevNull, "GIT_ATTR_NOSYSTEM=1",
		"GIT_INDEX_FILE="+filepath.Join(dir, "index"), "GIT_OBJECT_DIRECTORY="+filepath.Join(dir, "objects"),
		"GIT_ALTERNATE_OBJECT_DIRECTORIES="+strings.Join(append([]string{filepath.Join(a.limits.Tree, ".git", "objects")}, a.alternates...), ":"))
	// Nor any tool of the home folder: one removed while the agent worked must not cost what it left.
	limits, limits.Tools = limits.Offline(), nil
	return func(args ...string) ([]byte, error) {
		return a.runtime.Sandbox.Run(ctx, limits, workspace.Command{Path: program, Args: args, Env: env})
	}
}

// gitProgram is git itself. What macOS keeps in /usr/bin only looks for it, which takes a second for
// each call inside the sandbox.
func gitProgram(ctx context.Context) (string, error) {
	path, err := exec.LookPath("git")
	if path == "/usr/bin/git" {
		if found, err := exec.CommandContext(ctx, "/usr/bin/xcrun", "--find", "git").Output(); err == nil {
			return strings.TrimSpace(string(found)), nil
		}
	}
	return path, err
}

// copyIndex starts from the tree's own index, so that tracked files stay tracked. It keeps the
// index's time, by which git knows which files it has to read again.
func (a *attempt) copyIndex() error {
	from, err := os.Open(filepath.Join(a.limits.Tree, ".git", "index"))
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	} else if err != nil {
		return err
	}
	defer from.Close()
	info, err := from.Stat()
	if err != nil {
		return err
	}
	to, err := a.root.OpenFile("git/index", os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	_, err = io.Copy(to, from)
	if err := errors.Join(err, to.Close()); err != nil {
		return err
	}
	return a.root.Chtimes("git/index", info.ModTime(), info.ModTime())
}

// change adds to the agent's summary the patch from the base commit to the tree as it is now.
func (a *attempt) change(ctx context.Context, summary string) ([]byte, *executors.Result) {
	refuse := func(kind executors.ErrorKind, message string) ([]byte, *executors.Result) {
		res := failed(kind, message)
		return nil, &res
	}
	tree, patch, refusal := a.patch(ctx)
	switch {
	case refusal != nil:
		return nil, refusal
	case patch == nil && slices.ContainsFunc(a.request.Inputs, func(in executors.Input) bool { return in.Kind == artifacts.Conflict }):
		// The base commit of a resolution is the tip of the default branch.
		return refuse(a.nothing(), "the files are now as the default branch has them, so nothing of the task is left to send: "+
			"if the default branch holds this work already, close the pull request")
	case patch == nil:
		return refuse(a.nothing(), "the tree does not differ from the base commit")
	}
	content, err := artifacts.EncodeChange(artifacts.ChangeContent{Summary: summary, Base: a.request.BaseCommit, Tree: tree, Patch: string(patch)})
	if err != nil {
		return refuse(executors.Validation, err.Error())
	}
	return content, nil
}

// patch names the tree as it is now and gives the patch to it from the base commit, nil when they do
// not differ. A secret in a file the patch keeps as bytes is searched for here; in its text it is
// the caller's to find.
func (a *attempt) patch(ctx context.Context) (string, []byte, *executors.Result) {
	refuse := func(kind executors.ErrorKind, message string) (string, []byte, *executors.Result) {
		res := failed(kind, message)
		return "", nil, &res
	}
	tree, git, err := a.snapshot(ctx)
	if err != nil {
		return refuse(executors.Validation, err.Error())
	}
	base := a.request.BaseCommit
	// The person's settings must not shape what is compared.
	diff := func(args ...string) ([]byte, error) { return gitpatch.Diff(gitpatch.Git(git), base, tree, args...) }
	raw, err := diff("--raw", "-z", "--no-renames", "--no-abbrev")
	if err != nil {
		return refuse(executors.Unknown, "git cannot compare the trees: "+err.Error())
	}
	var blobs []string
	fields := strings.Split(string(raw), "\x00")
	for i := 0; i+1 < len(fields); i += 2 {
		entry := strings.Fields(strings.TrimPrefix(fields[i], ":"))
		if len(entry) != 5 {
			return refuse(executors.Unknown, "git listed the change in a form of its own")
		}
		if entry[1] == "160000" && entry[0] != "160000" {
			return refuse(executors.Validation, "the change adds a repository inside the repository: "+fields[i+1])
		}
		blobs = append(blobs, entry[2], entry[3])
	}
	if len(blobs) == 0 {
		return tree, nil, nil
	}
	patch, err := gitpatch.Patch(gitpatch.Git(git), base, tree, func(content string) (string, error) {
		return filepath.Join(a.limits.State, "git", "attributes"), a.root.WriteFile("git/attributes", []byte(content), 0o600)
	})
	switch {
	case err != nil:
		return refuse(executors.Unknown, "git cannot make the patch: "+err.Error())
	case len(patch) > patchLimit:
		return refuse(executors.Validation, "the patch is over 10 MB")
	case !utf8.Valid(patch):
		return refuse(executors.Validation, "the patch cannot be written as text")
	}
	// A file kept as bytes hides its words from a search of the patch.
	if bytes.Contains(patch, []byte("\nGIT binary patch\n")) {
		size, err := sizeOf(git, blobs, base, tree)
		if err != nil || size > scanLimit {
			return refuse(executors.Validation, "the changed files are too large to be searched for secrets")
		}
		text, err := diff("--text")
		if err != nil {
			return refuse(executors.Unknown, "git cannot show the change: "+err.Error())
		}
		if named := artifacts.NameSecrets(text); named != "" {
			return refuse(executors.Validation, "the change "+artifacts.HoldsSecret+": "+named)
		}
	}
	return tree, patch, nil
}

// sizeOf adds up the sizes of the named blobs of two trees.
func sizeOf(git gitRun, blobs []string, trees ...string) (total int, err error) {
	sizes := map[string]int{}
	for _, tree := range trees {
		list, err := git("ls-tree", "-r", "-l", "-z", "--full-tree", tree)
		if err != nil {
			return 0, err
		}
		for entry := range strings.SplitSeq(string(list), "\x00") {
			head, _, _ := strings.Cut(entry, "\t")
			if f := strings.Fields(head); len(f) == 4 {
				sizes[f[2]], _ = strconv.Atoi(f[3])
			}
		}
	}
	for _, blob := range blobs {
		total += sizes[blob]
	}
	return total, nil
}
