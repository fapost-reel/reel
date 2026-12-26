package ship

import (
	"context"
	"errors"
	"os/exec"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/release"
)

// releaseRef is the one ref of a copy that holds a tag: the last release's, under a name of Reel's
// own, so that no tag of the project's is made there.
const releaseRef = "refs/reel/release"

// SinceRelease reads what the default branch of the project's origin holds since its last release.
// The branch and the tags are asked of the forge in this call. The checkout at root is read for where
// its origin is, and nothing is written there. prefix, when set, chooses among tags of several.
func (r *Runtime) SinceRelease(ctx context.Context, root, account string, prefix *string, known release.Described) (release.Since, error) {
	var none release.Since
	tip, err := r.Fresh(ctx, root, account)
	if err != nil {
		return none, err
	}
	git, err := program()
	if err != nil {
		return none, err
	}
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	repository, account, _, err := r.target(ctx, git, root, account)
	if err != nil {
		return none, err
	}
	there := r.remote(git, "/", repository, account)
	listed, err := tagsThere(ctx, there)
	if err != nil {
		return none, err
	}
	out := release.Since{Tip: tip}
	tags, prefixes := release.Ranked(listed)
	several := len(prefixes) > 1
	if several {
		out.Prefixes = prefixes
		if prefix == nil || !slices.Contains(prefixes, *prefix) {
			return out, nil
		}
		tags = slices.DeleteFunc(tags, func(t release.Tag) bool { return t.Prefix != *prefix })
	}

	dir := r.Copies.Of(root)
	held, err := r.hold(ctx, dir)
	if err != nil {
		return none, err
	}
	defer held()
	mine := source(git, dir)
	line, err := firstParents(ctx, mine, tip)
	if err != nil {
		return none, err
	}

	// at is where on the line the last release came, -1 for none.
	at := -1
	for _, tag := range tags {
		if at, err = line.beside(ctx, there, mine, dir, tag); err != nil {
			return none, err
		}
		if at < 0 {
			continue
		}
		if err := fetchTag(ctx, there, dir, tag.Name); err != nil {
			return none, err
		}
		made, err := mine.text(ctx, "for-each-ref", "--format=%(creatordate:unix)", releaseRef)
		if err != nil {
			return none, refuse(executors.Configuration, "%w", err)
		}
		out.Tag, out.Tagged = tag, unix(made)
		break
	}
	// A release that is merged and not yet tagged tells of itself in its commit, and the nearer the
	// tip of the two is the last. Among several things released apart such a commit does not say
	// whose it is, and taking another's would leave changes untold.
	if !several {
		described, err := line.described(ctx, mine)
		if err != nil {
			return none, err
		}
		if described >= 0 && (at < 0 || described < at) {
			out.Untagged, at = true, described
		}
	}

	// Reel's own record stands before the branch's words, when no release was made after that one.
	// Among several things released apart it counts for its own tags alone.
	recorded := -1
	ours := !several || known.Prefix != nil && *known.Prefix == *prefix
	if through, ok := line.at[known.Through]; ok && ours {
		made, err := line.releaseOf(ctx, mine, through, known)
		if err != nil {
			return none, err
		}
		if made >= 0 && (at < 0 || made <= at) {
			out.Untagged = out.Untagged || at != made
			at, recorded, out.Recorded = made, through, true
		}
	}

	// end is how much of the line, from its tip, no release described.
	end := len(line.commits)
	if at >= 0 {
		out.Release, end = line.commits[at].SHA, at
		through := recorded
		if through < 0 {
			if through, err = line.through(ctx, mine, at); err != nil {
				return none, err
			}
		}
		if through > at {
			out.Through, end = line.commits[through].SHA, through
		}
	}
	for i, c := range line.commits[:end] {
		if i != at {
			out.Commits = append(out.Commits, c)
		}
	}
	return out, nil
}

// tagsThere are the tags of the repository with the commits they name.
func tagsThere(ctx context.Context, there remote) ([]release.Tag, error) {
	g, args := there.git("ls-remote", "--tags", there.address)
	out, err := g.run(ctx, nil, args...)
	if err != nil {
		return nil, there.explained(err)
	}
	commits := map[string]string{}
	for line := range strings.SplitSeq(string(out), "\n") {
		object, ref, _ := strings.Cut(line, "\t")
		name, ok := strings.CutPrefix(ref, "refs/tags/")
		if !ok || !fullCommit.MatchString(object) {
			continue
		}
		// An annotated tag is listed twice, and its second line names the commit.
		if plain, peeled := strings.CutSuffix(name, "^{}"); peeled {
			commits[plain] = object
		} else if _, known := commits[name]; !known {
			commits[name] = object
		}
	}
	var tags []release.Tag
	for name, commit := range commits {
		tags = append(tags, release.Tag{Name: name, Commit: commit})
	}
	return tags, nil
}

// fetchTag takes one tag of the forge's into the copy at dir, under releaseRef. The name is the
// forge's word, so git is asked whether it is one before it goes into a refspec.
func fetchTag(ctx context.Context, there remote, dir, name string) error {
	mine := source(there.program, dir)
	if _, err := mine.run(ctx, nil, "check-ref-format", "refs/tags/"+name); err != nil {
		return refuse(executors.Validation, "the forge names a tag that is no tag name: %w", err)
	}
	g, args := there.git("fetch", "-q", "--no-tags", "--no-recurse-submodules", "--no-write-fetch-head",
		there.address, "+refs/tags/"+name+":"+releaseRef)
	g.args = append(slices.Clip(g.args), "--git-dir="+filepath.Join(dir, ".git"))
	if _, err := g.run(ctx, nil, args...); err != nil {
		return there.explained(err)
	}
	return nil
}

// firstParentLine is the branch as it moved: its tip, the commit it stood on before, and so on.
type firstParentLine struct {
	commits []release.Commit
	// at is the place of a commit of the line, brought that of the merge whose other side it is.
	at, brought map[string]int
}

func firstParents(ctx context.Context, mine repo, tip string) (firstParentLine, error) {
	line := firstParentLine{at: map[string]int{}, brought: map[string]int{}}
	// Every field ends at a NUL, which no commit's text holds.
	out, err := mine.run(ctx, nil, "log", "-z", "--first-parent", "--format=%H%x00%P%x00%ct%x00%s%x00%b", tip, "--")
	if err != nil {
		return line, refuse(executors.Configuration, "%w", err)
	}
	fields := strings.Split(strings.TrimSuffix(string(out), "\x00"), "\x00")
	if len(fields)%5 != 0 {
		return line, refuse(executors.Unknown, "git did not list the commits")
	}
	for record := range slices.Chunk(fields, 5) {
		c := release.Commit{SHA: record[0], Parents: strings.Fields(record[1]), At: unix(record[2]), Subject: record[3], Body: record[4]}
		n := len(line.commits)
		line.at[c.SHA] = n
		for _, side := range c.Parents[min(1, len(c.Parents)):] {
			line.brought[side] = n
		}
		line.commits = append(line.commits, c)
	}
	return line, nil
}

// unix is a time as git writes it in seconds, zero when it cannot be read.
func unix(seconds string) time.Time {
	n, err := strconv.ParseInt(seconds, 10, 64)
	if err != nil {
		return time.Time{}
	}
	return time.Unix(n, 0).UTC()
}

// beside is where on the line a tag stands: at its commit, at the merge that brought it in, or at
// the commit of the line it was made on. -1 says that it is of something else. A commit that the copy
// has not is fetched to be looked at.
func (l firstParentLine) beside(ctx context.Context, there remote, mine repo, dir string, tag release.Tag) (int, error) {
	if at, ok := l.at[tag.Commit]; ok {
		return at, nil
	}
	if at, ok := l.brought[tag.Commit]; ok {
		return at, nil
	}
	parents := func() (string, error) {
		return mine.text(ctx, "rev-list", "--parents", "--max-count=1", tag.Commit+"^{commit}", "--")
	}
	said, err := parents()
	fetched := false
	if err != nil {
		if err := fetchTag(ctx, there, dir, tag.Name); err != nil {
			return -1, err
		}
		fetched = true
		said, err = parents()
	}
	// A tag of a tree or a file names no commit.
	if fields := strings.Fields(said); err == nil && len(fields) > 1 {
		if at, ok := l.at[fields[1]]; ok {
			return at, nil
		}
	}
	if fetched {
		if _, err := mine.run(ctx, nil, "update-ref", "-d", releaseRef); err != nil {
			return -1, refuse(executors.Configuration, "%w", err)
		}
	}
	return -1, ctx.Err()
}

// described is where on the line the newest commit that says what a release describes came, -1 when
// none says it.
func (l firstParentLine) described(ctx context.Context, mine repo) (int, error) {
	tip := l.commits[0].SHA
	out, err := mine.run(ctx, nil, "log", "-z", "--date-order", "--grep=^Release-Notes-Through:", "--format=%H%x00%B", tip, "--")
	if err != nil {
		return -1, refuse(executors.Configuration, "%w", err)
	}
	fields := strings.Split(string(out), "\x00")
	for i := 0; i+1 < len(fields); i += 2 {
		commit := fields[i]
		if through := release.Through(fields[i+1]); through == "" {
			continue
		}
		// The line's commits that hold it are those from the tip down to the one that brought it.
		var failed error
		held := sort.Search(len(l.commits), func(n int) bool {
			ok, err := ancestor(ctx, mine, commit, l.commits[n].SHA)
			failed = errors.Join(failed, err)
			return !ok
		})
		if failed != nil {
			return -1, failed
		}
		return held - 1, nil
	}
	return -1, nil
}

func ancestor(ctx context.Context, mine repo, commit, of string) (bool, error) {
	_, err := mine.run(ctx, nil, "merge-base", "--is-ancestor", commit, of)
	var exit *exec.ExitError
	switch {
	case err == nil:
		return true, nil
	// git says 1 when it is not.
	case errors.As(err, &exit) && exit.ExitCode() == 1 && ctx.Err() == nil:
		return false, nil
	}
	return false, refuse(executors.Configuration, "%w", err)
}

// through is where on the line the commit stands that the release at a place says its notes describe,
// -1 when it says none or names what is not on the line. All that the release brought is read, a
// merged branch with it.
func (l firstParentLine) through(ctx context.Context, mine repo, at int) (int, error) {
	c := l.commits[at]
	brought := []string{c.SHA}
	if len(c.Parents) > 0 {
		brought = []string{c.Parents[0] + ".." + c.SHA}
	}
	out, err := mine.run(ctx, nil, append(append([]string{"log", "-z", "--format=%B"}, brought...), "--")...)
	if err != nil {
		return -1, refuse(executors.Configuration, "%w", err)
	}
	for message := range strings.SplitSeq(string(out), "\x00") {
		named := release.Through(message)
		if named == "" {
			continue
		}
		full, err := mine.text(ctx, "rev-parse", "--verify", "--quiet", named+"^{commit}")
		var exit *exec.ExitError
		if err != nil && !(errors.As(err, &exit) && ctx.Err() == nil) {
			return -1, refuse(executors.Configuration, "%w", err)
		}
		if n, ok := l.at[full]; ok {
			return n, nil
		}
		return -1, nil
	}
	return -1, nil
}

// releaseOf is where on the line the release of Reel's record came, after the commit its notes go
// to: the first that brought the commit Reel sent, and, after a squash, the oldest with the number of
// its request. -1 where none is.
func (l firstParentLine) releaseOf(ctx context.Context, mine repo, through int, known release.Described) (int, error) {
	after := l.commits[:through]
	if fullCommit.MatchString(known.Sent) {
		// A squash leaves the sent commit out of the branch, and out of a copy of it.
		if _, err := mine.run(ctx, nil, "cat-file", "-e", known.Sent+"^{commit}"); err == nil {
			var failed error
			held := sort.Search(len(after), func(n int) bool {
				ok, err := ancestor(ctx, mine, known.Sent, after[n].SHA)
				failed = errors.Join(failed, err)
				return !ok
			})
			if failed != nil {
				return -1, failed
			}
			if held > 0 {
				return held - 1, nil
			}
		} else if ctx.Err() != nil {
			return -1, ctx.Err()
		}
	}
	// A branch sent with no request has no number to know it by.
	for n := len(after) - 1; n >= 0 && known.Request > 0; n-- {
		if release.Land(after[n]).Request == known.Request {
			return n, nil
		}
	}
	return -1, nil
}
