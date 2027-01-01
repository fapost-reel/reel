package ship

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/forge"
	"github.com/fapost-reel/reel/domain/reach"
	"github.com/fapost-reel/reel/internal/gitpatch"
)

// A pull request that conflicts with its base branch is resolved by a run of its own. Here is what
// that run is told, read from a repository of Reel's own, and how its work joins the branch.

// mergedTold is how many subjects of what was merged into the base branch are told, subjectTold how
// long one is.
const (
	mergedTold  = 50
	subjectTold = 300
)

// Conflict joins what the branch of a pull request holds with the tip of into and says where the two
// could not be settled. It changes nothing on the forge or in the person's repository. A merge that
// has no conflict is a failure that passes: the next look brings the branch up to date.
func (r *Runtime) Conflict(ctx context.Context, root, account string, pull artifacts.PullRequestContent, into string) (artifacts.Joined, error) {
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	var none artifacts.Joined
	f, err := r.bringBranch(ctx, root, account, pull, into, "")
	defer os.RemoveAll(f.dir)
	if err != nil {
		return none, err
	}
	// A commit on top of the run's own leaves that one reachable, and what it holds nobody here read.
	if f.held != pull.Commit {
		return none, fmt.Errorf("%w: the branch holds another commit, %s", forge.ErrRefused, f.held)
	}
	broken := func(err error) (artifacts.Joined, error) { return none, refuse(executors.Validation, "%w", err) }
	_, err = f.bare.run(ctx, nil, "merge-base", "--is-ancestor", f.base, pull.Commit)
	switch {
	case err == nil:
		return none, refuse(executors.Network, "the branch holds the default branch already")
	case !saidNo(ctx, err):
		return broken(err)
	}
	said, err := f.bare.run(ctx, nil, "merge-tree", "--write-tree", "-z", pull.Commit, f.base)
	switch {
	case err == nil:
		return none, refuse(executors.Network, "it merges clean: the next look brings the branch up to date")
	case !saidNo(ctx, err):
		return broken(err)
	}
	tree, files, err := unsettled(string(said))
	if err != nil {
		return broken(err)
	}
	parted, err := f.bare.text(ctx, "merge-base", pull.Commit, f.base)
	if err != nil {
		return broken(err)
	}
	git := func(args ...string) ([]byte, error) { return f.bare.run(ctx, nil, args...) }
	patch, err := gitpatch.Patch(git, f.base, tree, func(content string) (string, error) {
		name := filepath.Join(f.dir, "attributes")
		return name, os.WriteFile(name, []byte(content), 0o600)
	})
	if err != nil {
		return broken(err)
	}
	c := artifacts.ConflictContent{Branch: pull.Branch, Into: into, Commit: pull.Commit, Main: f.base, Parted: parted,
		Number: pull.Number, URL: pull.URL, Files: files, Joined: artifacts.JoinedFiles(string(patch))}
	// side is what one side did since the two parted: its files, and its patch file by file.
	side := func(tip string) (names []string, patches map[string]string, err error) {
		list, err := f.bare.run(ctx, nil, "diff-tree", "-r", "-z", "--no-renames", "--name-only", parted, tip)
		if err != nil {
			return nil, nil, err
		}
		for path := range strings.SplitSeq(string(list), "\x00") {
			if path != "" {
				names = append(names, path)
			}
		}
		// Bytes of a binary file would fill the bound and tell a reader nothing.
		text, err := gitpatch.Diff(git, parted, tip, "--no-renames", "--full-index", "--unified=3")
		return names, artifacts.PatchByFile(string(text)), err
	}
	mine, did, err := side(pull.Commit)
	if err != nil {
		return broken(err)
	}
	theirs, done, err := side(f.base)
	if err != nil {
		return broken(err)
	}
	var shared []string
	for _, path := range mine {
		if name := artifacts.ConflictName(path); slices.Contains(theirs, path) {
			shared = append(shared, path)
			// In other than UTF-8 two lines could be told as one, so such a file is named without them.
			both := artifacts.BothChanged{Path: name, Task: did[name], Main: done[name]}
			if !utf8.ValidString(both.Task + both.Main) {
				both = artifacts.BothChanged{Path: name, Cut: true}
			}
			c.Both = append(c.Both, both)
		}
	}
	args := []string{"--literal-pathspecs", "log", "--first-parent", "-n", strconv.Itoa(mergedTold), "--format=%s", parted + ".." + f.base, "--"}
	subjects, err := f.bare.run(ctx, nil, append(args, shared...)...)
	if err != nil {
		return broken(err)
	}
	for subject := range strings.SplitSeq(strings.ToValidUTF8(string(subjects), "�"), "\n") {
		if subject != "" {
			c.Merged = append(c.Merged, cut(subject, subjectTold))
		}
	}
	return artifacts.Joined{Conflict: c, Patch: string(patch)}, nil
}

// unsettled reads "git merge-tree --write-tree -z" of two commits that conflict: the tree with the
// markers, and each file that is not merged with git's words for why.
func unsettled(said string) (tree string, files []artifacts.ConflictFile, err error) {
	fields := strings.Split(said, "\x00")
	unread := errors.New("git told a conflict in a form of its own")
	tree = fields[0]
	var paths []string
	kinds := map[string][]string{}
	i := 1
	for ; i < len(fields) && fields[i] != ""; i++ {
		_, path, ok := strings.Cut(fields[i], "\t")
		if !ok {
			return "", nil, unread
		}
		if !slices.Contains(paths, path) {
			paths = append(paths, path)
		}
	}
	// Each message: how many paths, the paths, what it is, its words.
	for i++; i < len(fields) && fields[i] != ""; {
		n, err := strconv.Atoi(fields[i])
		if err != nil || n < 0 || i+n+2 >= len(fields) {
			return "", nil, unread
		}
		// Git writes one of its kinds without the space.
		if kind, ok := strings.CutPrefix(fields[i+n+1], "CONFLICT"); ok {
			kind = strings.TrimSuffix(strings.TrimPrefix(strings.TrimSpace(kind), "("), ")")
			for _, path := range fields[i+1 : i+n+1] {
				if !slices.Contains(kinds[path], kind) {
					kinds[path] = append(kinds[path], kind)
				}
			}
		}
		i += n + 3
	}
	// A conflict of folders leaves no file unmerged, and is still told.
	var more []string
	for path := range kinds {
		if !slices.Contains(paths, path) {
			more = append(more, path)
		}
	}
	slices.Sort(more)
	paths = append(paths, more...)
	if tree == "" || len(paths) == 0 {
		return "", nil, unread
	}
	for _, path := range paths {
		kind := strings.Join(kinds[path], ", ")
		if kind == "" {
			kind = "contents"
		}
		files = append(files, artifacts.ConflictFile{Path: artifacts.ConflictName(path), Kind: kind})
	}
	return tree, files, nil
}

// join finishes the preparation of a resolution: its commit joins what the branch holds with the
// base, and goes into the pull request that is there, which keeps its title and text.
func (s *shipping) join(ctx context.Context, out sending, in inputs, defuse func(string) string) (sending, error) {
	c, run := *in.conflict, s.request.Run
	no := func(format string, args ...any) (sending, error) {
		return sending{}, refuse(executors.Validation, format, args...)
	}
	switch {
	case out.level == reach.Commit:
		return no("the level of the project is commit: the resolution belongs in the pull request, and nothing was sent")
	case c.Branch != branchOf(run) || c.Main != s.request.BaseCommit:
		return no("the conflict is not of this run's branch and base")
	}
	if err := artifacts.CheckResolved(c, in.change); err != nil {
		return no("%w", err)
	}
	// The last lock, on the bytes of every file: git shows no lines of one it takes for binary.
	found, err := out.bare.run(ctx, nil, "grep", "-a", "-l", "-z", "-F", "-e", "<<<<<<< "+c.Commit,
		"-e", "||||||| "+c.Parted, "-e", ">>>>>>> "+c.Main, out.tree)
	switch {
	case err == nil:
		var files []string
		for name := range strings.SplitSeq(string(found), "\x00") {
			if name != "" {
				files = append(files, string(artifacts.Redact([]byte(strings.TrimPrefix(name, out.tree+":")))))
			}
		}
		return no("conflict markers of this merge are still in %s: nothing was sent", strings.Join(files[:min(len(files), 20)], ", "))
	case !saidNo(ctx, err):
		return no("the files could not be searched for conflict markers: %w", err)
	}
	// The commit the branch holds is a parent of the new one, so it has to be here.
	there := s.runtime.remote(s.program, out.bare.dir, out.repository, out.account)
	held, why, err := fetchBranch(ctx, out.bare, there, s.request.BaseCommit,
		artifacts.PullRequestContent{Branch: c.Branch, Commit: c.Commit})
	switch {
	case err != nil:
		return sending{}, err
	case why != "":
		return no("%s: nothing is sent now", why)
	}
	var said string
	if lines := artifacts.ConflictLines(in.change.Summary); len(lines) > 0 {
		said = "## Conflicts\n" + strings.Join(lines, "\n")
	}
	// The text of the request is of the run before, so what this one leaves unchecked stands in its commit.
	if notes := s.request.Run.Notes; len(notes) > 0 {
		said = strings.TrimPrefix(said+"\n\n## Notes\n"+bullets(notes), "\n\n")
	}
	if out.shown.Commit, out.who, err = s.commit(ctx, out.bare, out.tree, "Merge "+c.Into+" into "+c.Branch, said, defuse,
		c.Commit, c.Main); err != nil {
		return sending{}, err
	}
	if held != c.Commit && held != out.shown.Commit {
		return no("the branch holds another commit, %s: nothing is sent now", held)
	}
	out.shown.Branch, out.shown.Base, out.joins, out.arrived = c.Branch, out.base, &c, held == out.shown.Commit
	out.shown.Digest = digest(out.level, out.base, out.shown)
	return out, nil
}

// stillOpen refuses to send a resolution where its pull request is merged or closed: none is ever
// opened in its place.
func (s *shipping) stillOpen(ctx context.Context, out sending) error {
	pr, found, err := s.runtime.Forge.Find(ctx, out.repository, out.account, out.shown.Branch)
	switch {
	case err != nil:
		return err
	case !found || pr.Number != out.joins.Number:
		return refuse(executors.Validation, "pull request %d is not open any more: nothing is sent now", out.joins.Number)
	}
	return nil
}
