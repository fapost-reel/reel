// Package git reads a project's process and knowledge from a commit of its repository. The
// working tree is never read, so an edit counts only once a person has committed it.
package git

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"regexp"
	"strconv"
	"strings"

	"github.com/fapost-reel/reel/domain/attach"
	"github.com/fapost-reel/reel/domain/hooks"
	"github.com/fapost-reel/reel/domain/knowledge"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/process"
	"github.com/fapost-reel/reel/domain/tracker"
	"github.com/fapost-reel/reel/domain/workspace"
	"github.com/fapost-reel/reel/internal/foldergit"
)

// Source implements nodes.Source with the git of this machine. A commit the project's repository
// lacks is read from Reel's copy of it.
type Source struct{ Copies Copies }

var _ nodes.Source = Source{}

const (
	reelDir      = ".reel"
	knowledgeDir = ".ai/knowledge"
)

// Process is the project's process at a commit: Reel's defaults with what .reel/ says.
func (s Source) Process(ctx context.Context, root, commit string) (process.Process, error) {
	var none process.Process
	root, sha, err := s.Copies.holding(ctx, root, commit)
	if err != nil {
		return none, err
	}
	// What looks like Reel's and is not read would leave the defaults in force while the person
	// thinks otherwise. So .reel holds only what is read, and a README.
	top, err := list(ctx, root, sha)
	if err != nil {
		return none, err
	}
	for _, e := range top {
		if e.path != reelDir && strings.EqualFold(e.path, reelDir) {
			return none, fmt.Errorf("%w: %s is not read: the folder is %s", process.ErrInvalid, e.path, reelDir)
		}
	}
	entries, err := list(ctx, root, "-r", sha, "--", reelDir)
	if err != nil {
		return none, err
	}
	var wanted []entry
	for _, e := range entries {
		refuse := func(why string) error {
			return fmt.Errorf("%w: %s %s", process.ErrInvalid, e.path, why)
		}
		// The scripts after a merge and their list are read by Hooks alone, and a fault in them stops
		// no run.
		if e.path == hooks.File || e.path == hooks.Folder || strings.HasPrefix(e.path, hooks.Folder+"/") {
			continue
		}
		if !e.regular() {
			return none, refuse("is not a regular file")
		}
		if e.path == reelDir {
			return none, refuse("is a file, not a folder")
		}
		rel := strings.TrimPrefix(e.path, reelDir+"/")
		first, _, _ := strings.Cut(rel, "/")
		switch {
		case rel == "process.yaml", strings.HasPrefix(rel, "instructions/"):
			wanted = append(wanted, e)
		case rel == "instructions":
			return none, refuse("is a file, not a folder")
		case strings.EqualFold(first, "process.yaml"), strings.EqualFold(first, "process.yml"), strings.EqualFold(first, "process.json"):
			return none, refuse("is not read: the process file is " + process.ProjectPath)
		// tracker.File is read by Tracker alone, the record of attaching by nobody but detaching.
		case rel != "README.md" && e.path != tracker.File && e.path != attach.RecordPath:
			return none, refuse("is not read: instructions are in " + process.InstructionsDir)
		}
	}
	contents, err := read(ctx, root, wanted)
	if err != nil {
		return none, err
	}
	base, err := decode(process.DefaultPath, process.DefaultFile())
	if err != nil {
		return none, err
	}
	var project *process.File
	instructions := map[string][]byte{}
	for path, content := range contents {
		if path != process.ProjectPath {
			instructions[strings.TrimPrefix(path, process.InstructionsDir+"/")] = content
			continue
		}
		file, err := decode(path, content)
		if err != nil {
			return none, err
		}
		project = &file
	}
	return process.Build(base, project, instructions)
}

// Knowledge is the Markdown of .ai/knowledge at a commit, the files its documents link and the
// tree they are judged against.
func (s Source) Knowledge(ctx context.Context, root, commit string) (knowledge.Base, error) {
	var none knowledge.Base
	root, sha, err := s.Copies.holding(ctx, root, commit)
	if err != nil {
		return none, err
	}
	return KnowledgeOf(ctx, root, sha)
}

// KnowledgeOf is Knowledge of a tree, or a commit, of the repository at root, which may be a bare
// one of Reel's own.
func KnowledgeOf(ctx context.Context, root, tree string) (knowledge.Base, error) {
	var none knowledge.Base
	entries, err := list(ctx, root, "-r", tree)
	if err != nil {
		return none, err
	}
	base := knowledge.Base{Tree: map[string]knowledge.File{}, Sources: map[string][]byte{}, YAML: frontmatter}
	byPath := map[string]entry{}
	var wanted []entry
	for _, e := range entries {
		base.Tree[e.path] = knowledge.File{Object: e.object, Regular: e.regular()}
		byPath[e.path] = e
		// A link or a file in place of a folder would otherwise leave nothing to list, and say
		// nothing.
		above := e.path == ".ai" || e.path == knowledgeDir
		if !above && !strings.HasPrefix(e.path, knowledgeDir+"/") {
			continue
		}
		switch {
		case !e.regular():
			return none, refused(e.path + " is not a regular file")
		case above:
			return none, refused(e.path + " is a file, not a folder")
		case strings.HasSuffix(e.path, ".md"):
			wanted = append(wanted, e)
		}
	}
	if base.Docs, err = read(ctx, root, wanted); err != nil {
		return none, err
	}
	var linked []entry
	for _, path := range base.Linked() {
		linked = append(linked, byPath[path])
	}
	if base.Sources, err = read(ctx, root, linked); err != nil {
		return none, err
	}
	return base, nil
}

// refused is knowledge the commit holds in a form that is not read: a fault of the knowledge,
// which no other commit of the run would mend.
func refused(reason string) error {
	return fmt.Errorf("%w: %w", nodes.ErrRefused, knowledge.Refusal(reason))
}

// git runs one git command in the repository, with no settings of the user or the system, no
// network and nothing of the environment that could point it at another repository.
func git(ctx context.Context, root string, stdin io.Reader, args ...string) ([]byte, error) {
	out, err := gitWith(ctx, root, nil, stdin, args...)
	if err != nil {
		return nil, err
	}
	return out, nil
}

// gitWith is git with more of an environment. What it printed is given beside an error too.
func gitWith(ctx context.Context, root string, env []string, stdin io.Reader, args ...string) ([]byte, error) {
	// The folder is a person's as often as Reel's: git reads none of its settings.
	folder, err := foldergit.Open(ctx, "git", root)
	if err != nil {
		return nil, fmt.Errorf("git %s in %s: %w", args[0], root, err)
	}
	defer folder.Close()
	cmd := folder.Command(ctx, args...)
	cmd.Env = append(cmd.Env, env...)
	var stderr bytes.Buffer
	cmd.Stdin, cmd.Stderr = stdin, &stderr
	out, err := cmd.Output()
	if err != nil {
		return out, fmt.Errorf("git %s in %s: %w: %s", args[0], root, err, bytes.TrimSpace(stderr.Bytes()))
	}
	return out, nil
}

// fullHash is a commit named by nothing but itself. A branch or a short hash may come to mean
// another commit while a run that pinned it still goes on.
var fullHash = regexp.MustCompile(`^([0-9a-f]{40}|[0-9a-f]{64})$`)

// Head is the full hash of the commit a checkout stands on.
func Head(ctx context.Context, root string) (string, error) {
	out, err := git(ctx, root, nil, "rev-parse", "--verify", "--quiet", "--end-of-options", "HEAD^{commit}")
	var exit *exec.ExitError
	if errors.As(err, &exit) && exit.ExitCode() == 1 {
		return "", fmt.Errorf("%w: there is no commit in %s", nodes.ErrNotFound, root)
	}
	return string(bytes.TrimSpace(out)), err
}

// Branch is the branch a checkout stands on, "" where it stands on a commit of none.
func Branch(ctx context.Context, root string) (string, error) {
	out, err := git(ctx, root, nil, "symbolic-ref", "--quiet", "HEAD")
	var exit *exec.ExitError
	if errors.As(err, &exit) && exit.ExitCode() == 1 {
		return "", nil
	}
	return strings.TrimPrefix(strings.TrimSuffix(string(out), "\n"), "refs/heads/"), err
}

// resolve refuses what is not the full hash of a commit the repository has.
func resolve(ctx context.Context, root, commit string) (string, error) {
	if !fullHash.MatchString(commit) {
		return "", fmt.Errorf("%w: %q is not the full hash of a commit", nodes.ErrRefused, commit)
	}
	out, err := git(ctx, root, nil, "rev-parse", "--verify", "--quiet", "--end-of-options", commit+"^{commit}")
	var exit *exec.ExitError
	if errors.As(err, &exit) && exit.ExitCode() == 1 {
		if unread := unreadable(root, commit, err); unread != nil {
			return "", unread
		}
		return "", fmt.Errorf("%w: there is no commit %s in %s", nodes.ErrNotFound, commit, root)
	}
	return string(bytes.TrimSpace(out)), err
}

type entry struct{ mode, object, path string }

// regular reports a file; a link is 120000 and a submodule 160000.
func (e entry) regular() bool { return e.mode == "100644" || e.mode == "100755" }

// list is git ls-tree: the entries of a commit under the paths, relative to root.
func list(ctx context.Context, root string, args ...string) ([]entry, error) {
	out, err := git(ctx, root, nil, append([]string{"ls-tree", "-z"}, args...)...)
	if err != nil {
		return nil, err
	}
	var entries []entry
	for record := range strings.SplitSeq(string(out), "\x00") {
		if record == "" {
			continue
		}
		head, path, ok := strings.Cut(record, "\t")
		fields := strings.Fields(head)
		if !ok || len(fields) != 3 {
			return nil, fmt.Errorf("git ls-tree in %s: unexpected entry %q", root, record)
		}
		entries = append(entries, entry{fields[0], fields[2], path})
	}
	return entries, nil
}

// read gives the contents of the entries by path, as they are stored: no filter and no
// conversion of line endings.
func read(ctx context.Context, root string, entries []entry) (map[string][]byte, error) {
	contents := map[string][]byte{}
	if len(entries) == 0 {
		return contents, nil
	}
	var objects strings.Builder
	for _, e := range entries {
		objects.WriteString(e.object + "\n")
	}
	out, err := git(ctx, root, strings.NewReader(objects.String()), "cat-file", "--batch")
	if err != nil {
		return nil, err
	}
	r := bufio.NewReader(bytes.NewReader(out))
	for _, e := range entries {
		head, err := r.ReadString('\n')
		fields := strings.Fields(head)
		if err != nil || len(fields) != 3 || fields[1] != "blob" {
			return nil, fmt.Errorf("git cat-file in %s: %s cannot be read: %q", root, e.path, strings.TrimSpace(head))
		}
		size, err := strconv.Atoi(fields[2])
		if err != nil {
			return nil, err
		}
		// One newline follows each content.
		content := make([]byte, size+1)
		if _, err := io.ReadFull(r, content); err != nil {
			return nil, fmt.Errorf("git cat-file in %s: %s: %w", root, e.path, err)
		}
		contents[e.path] = content[:size]
	}
	return contents, nil
}

// Base is the commit a run begins from that nobody starts by hand and nothing is fetched for, as at
// the level commit: the default branch of origin as it was last fetched, so that what a person has
// checked out says nothing, or the commit the checkout stands on when there is none.
func Base(ctx context.Context, root string) (string, error) {
	out, err := git(ctx, root, nil, "rev-parse", "--verify", "--quiet", "--end-of-options", "refs/remotes/origin/HEAD^{commit}")
	var exit *exec.ExitError
	if errors.As(err, &exit) && exit.ExitCode() == 1 {
		return Head(ctx, root)
	}
	return string(bytes.TrimSpace(out)), err
}

// CommonDir is the git folder that every working copy of the repository of dir shares, as a real
// path: two folders are of one project when theirs is the same.
func CommonDir(_ context.Context, dir string) (string, error) {
	// git itself would answer with the stand-in it is given.
	if err := workspace.GitHeld(dir); err != nil {
		return "", err
	}
	at, err := foldergit.Find(dir)
	return at.Common, err
}
