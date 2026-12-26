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
	// others are the tags of the things released apart from the chosen one.
	var others []release.Tag
	several := len(prefixes) > 1
	if several {
		out.Prefixes = prefixes
		if prefix == nil || !slices.Contains(prefixes, *prefix) {
			return out, nil
		}
		others = slices.DeleteFunc(slices.Clone(tags), func(t release.Tag) bool { return t.Prefix == *prefix })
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

	// at is where on the line the last release came, -1 for none; last is the place of its tag among
	// the tags, -1 where no tag stands on the line.
	at, last := -1, -1
	for i, tag := range tags {
		if at, err = line.beside(ctx, there, mine, dir, tag); err != nil {
			return none, err
		}
		if at >= 0 {
			last, out.Tag = i, tag
			break
		}
	}
	// Among several things released apart a tag set after more was merged leaves unknown which commit
	// its release was, and from is then where what is to be told ends, -1 otherwise.
	tagAt, from := at, -1
	if several && at >= 0 {
		if at, from, err = line.releasedBy(ctx, there, mine, dir, at, tags[last+1:], others); err != nil {
			return none, err
		}
	}
	// A release that is merged and not yet tagged tells of itself in its commit, and the nearer the
	// tip of the two is the last. Among several things released apart such a commit does not say
	// whose it is, and taking another's would leave changes untold.
	if !several {
		places, err := line.described(ctx, mine, len(line.commits), 1)
		if err != nil {
			return none, err
		}
		described := -1
		if len(places) > 0 {
			described = places[0]
		}
		through, noted := line.at[known.Through]
		switch {
		case described < 0:
		case at < 0 || described < at:
			out.Untagged, at = true, described
		// A tag set after more was merged is still of the release before it, unless another tag says
		// that release was tagged by itself, or Reel's record that a later one was cut since.
		case described > at && !(noted && through <= described):
			tagged, err := line.taggedSince(ctx, there, mine, dir, tags[last+1:], described)
			if err != nil {
				return none, err
			}
			if !tagged {
				at = described
			}
		}
	}
	// Read after the other tags were looked at, which use the same ref.
	if last >= 0 {
		if err := fetchTag(ctx, there, dir, out.Tag.Name); err != nil {
			return none, err
		}
		made, err := mine.text(ctx, "for-each-ref", "--format=%(creatordate:unix)", releaseRef)
		if err != nil {
			return none, refuse(executors.Configuration, "%w", err)
		}
		out.Tagged = unix(made)
	}

	// recorded is the commit Reel's record says the notes of the last release go to, -1 where the
	// record does not stand. Among several things released apart it counts for its own tags alone.
	// unsent is the place of a release's commit that brought more than was sent, which is told too.
	recorded, unsent := -1, -1
	ours := !several || known.Prefix != nil && *known.Prefix == *prefix
	if through, ok := line.at[known.Through]; ok && ours {
		made, more := -1, false
		has, err := r.take(ctx, there, mine, root, dir, known.Sent, known.Through)
		if err != nil {
			return none, err
		}
		if has {
			if made, _, more, err = line.sentAt(ctx, mine, through, known.Sent); err != nil {
				return none, err
			}
		}
		// A tag of the release's own number is of this release, wherever it stands.
		tagged := out.Tag.Name != "" && out.Tag.Number == known.Number
		named := -1
		if made < 0 && at >= 0 && at < through {
			if named, err = line.through(ctx, mine, at); err != nil {
				return none, err
			}
		}
		// The place a later release would stand at.
		stands := at
		if from >= 0 {
			stands = tagAt
		}
		switch {
		case made >= 0:
			// Among several things a line says nothing of whose it is: only a later tag stands against the
			// proof.
			later := out.Tag.Name != "" && release.Later(known.Number, out.Tag.Number)
			// A boundary that a tag set, of a number not later than this release's, is not of a release
			// made since: a line nearer the tip is.
			earlier := at == tagAt && at >= 0 && !out.Untagged && !release.Later(known.Number, out.Tag.Number)
			if several && !later || !several && (at < 0 || made <= at || tagged || earlier) {
				out.Untagged = !tagged && (out.Untagged || at != made)
				at, recorded = made, through
				if more {
					unsent = made
				}
			}
		// The branch's own release says it was cut with the same notes.
		case named == through:
			out.Untagged, recorded = out.Untagged && !tagged, through
		// A greater tag, or notes that go further, are of a release made since.
		case stands >= 0 && stands < through && !tagged && (!out.Untagged && release.Later(known.Number, out.Tag.Number) || out.Untagged && named >= 0 && named < through):
		// Nothing shows which commit the release is, a tag of its number included: all since its notes
		// is listed.
		default:
			at, out.Untagged, recorded = -1, !tagged, through
		}
		out.Recorded = recorded >= 0
	}

	// end is how much of the line, from its tip, no release described.
	end, through := len(line.commits), recorded
	if at >= 0 {
		out.Release, end = line.commits[at].SHA, at
		if through < 0 {
			if through, err = line.through(ctx, mine, at); err != nil {
				return none, err
			}
		}
	} else if through < 0 {
		through = from
	}
	// Past the first commit of the line there is none to name.
	if through > at {
		end = through
		if through < len(line.commits) {
			out.Through = line.commits[through].SHA
		}
	}
	for i, c := range line.commits[:end] {
		if i != at || i == unsent {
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

// taggedSince reports whether one of the tags stands on the line at the place or nearer the tip. The
// tags come greatest first: past the first that stands further back the others are not fetched for.
func (l firstParentLine) taggedSince(ctx context.Context, there remote, mine repo, dir string, tags []release.Tag, place int) (bool, error) {
	// Those whose commit is named by the line are known without asking.
	for _, tag := range tags {
		at, ok := l.at[tag.Commit]
		if !ok {
			at, ok = l.brought[tag.Commit]
		}
		if ok && at <= place {
			return true, nil
		}
	}
	for _, tag := range tags {
		at, err := l.beside(ctx, there, mine, dir, tag)
		if err != nil || at >= 0 {
			return err == nil && at <= place, err
		}
	}
	return false, nil
}

// releasedBy is where the release of the tag at the place came, among several things released apart:
// at is the tag's own place, unless commits that say how far a release's notes go stand between it and
// the tag of the same prefix before it. Such a line names no prefix, so none of them is then known to
// be this thing's: at is -1, and from the furthest back that any of their notes go, or their own
// commit where its notes name none of the line, since too long a list is the lesser harm. A commit
// that a tag of another prefix stands at is that thing's. lower are the tags of the prefix after the
// one at place, greatest first.
func (l firstParentLine) releasedBy(ctx context.Context, there remote, mine repo, dir string, place int, lower, others []release.Tag) (at, from int, err error) {
	before := len(l.commits)
	for _, tag := range lower {
		at, err := l.beside(ctx, there, mine, dir, tag)
		if err != nil {
			return -1, -1, err
		}
		// One set out of order, nearer the tip, bounds nothing.
		if at >= place {
			before = at
			break
		}
	}
	lines, err := l.described(ctx, mine, before, 0)
	if err != nil {
		return -1, -1, err
	}
	var taken map[int]bool
	var own []int
	older := false
	for _, n := range lines {
		if n < place || n >= before {
			continue
		}
		if n > place {
			if taken == nil {
				taken = map[int]bool{}
				for _, tag := range others {
					at, err := l.beside(ctx, there, mine, dir, tag)
					if err != nil {
						return -1, -1, err
					}
					taken[at] = true
				}
			}
			if taken[n] {
				continue
			}
			older = true
		}
		own = append(own, n)
	}
	if !older {
		return place, -1, nil
	}
	for _, n := range own {
		through, err := l.through(ctx, mine, n)
		if err != nil {
			return -1, -1, err
		}
		from = max(from, through, n+1)
	}
	return -1, from, nil
}

// described are the places on the line of the commits that say what a release describes and came
// after the commit at before, the newest commit's first, at most limit of them when limit is not 0.
func (l firstParentLine) described(ctx context.Context, mine repo, before, limit int) ([]int, error) {
	revisions := l.commits[0].SHA
	if before < len(l.commits) {
		revisions = l.commits[before].SHA + ".." + revisions
	}
	out, err := mine.run(ctx, nil, "log", "-z", "--date-order", "--grep=^Release-Notes-Through:", "--format=%H%x00%B", revisions, "--")
	if err != nil {
		return nil, refuse(executors.Configuration, "%w", err)
	}
	var places []int
	fields := strings.Split(string(out), "\x00")
	for i := 0; i+1 < len(fields) && (limit == 0 || len(places) < limit); i += 2 {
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
			return nil, failed
		}
		if held > 0 {
			places = append(places, held-1)
		}
	}
	return places, nil
}

func ancestor(ctx context.Context, mine repo, commit, of string) (bool, error) {
	_, err := mine.run(ctx, nil, "merge-base", "--is-ancestor", commit, of)
	return yes(ctx, err)
}

// yes reads the answer of a command of git's that says no with the code 1.
func yes(ctx context.Context, err error) (bool, error) {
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

// sentAt is where on the line what was sent came into the branch, after the commit at through, and
// how that is seen: the sent commit itself, or what it holds. No word of a message is read. -1 where
// the branch does not show it. more says that the commit there holds more than what was sent.
func (l firstParentLine) sentAt(ctx context.Context, mine repo, through int, sent string) (at int, how release.Evidence, more bool, err error) {
	after := l.commits[:through]
	if len(after) == 0 {
		return -1, release.NoEvidence, false, nil
	}
	var failed error
	held := sort.Search(len(after), func(n int) bool {
		ok, err := ancestor(ctx, mine, sent, after[n].SHA)
		failed = errors.Join(failed, err)
		return !ok
	})
	if failed != nil {
		return -1, release.NoEvidence, false, failed
	}
	if held > 0 {
		// Alone where it is the sent commit or the merge of it and nothing else.
		c := after[held-1]
		alone := c.SHA == sent || len(c.Parents) == 2 && c.Parents[1] == sent
		return held - 1, release.ByCommit, !alone, nil
	}
	// A squash or a rebase makes new commits. What was sent is then known by the files it changed.
	base := l.commits[through].SHA
	changed, err := mine.run(ctx, nil, "diff", "--name-only", "--no-renames", "-z", base, sent, "--")
	if err != nil {
		return -1, release.NoEvidence, false, refuse(executors.Configuration, "%w", err)
	}
	// With no file named, git would compare whole trees.
	if len(changed) == 0 {
		return -1, release.NoEvidence, false, nil
	}
	paths := append([]string{"--"}, strings.Split(strings.TrimSuffix(string(changed), "\x00"), "\x00")...)
	touched, err := mine.run(ctx, nil, append([]string{"--literal-pathspecs", "rev-list", "--first-parent", base + ".." + l.commits[0].SHA}, paths...)...)
	if err != nil {
		return -1, release.NoEvidence, false, refuse(executors.Configuration, "%w", err)
	}
	same := func(commit string) (bool, error) {
		_, err := mine.run(ctx, nil, append([]string{"--literal-pathspecs", "diff", "--quiet", "--no-ext-diff", commit, sent}, paths...)...)
		return yes(ctx, err)
	}
	// Oldest first, and one by one: a later release changes the same files again.
	for _, commit := range slices.Backward(strings.Fields(string(touched))) {
		n, ok := l.at[commit]
		if !ok || n >= through {
			continue
		}
		now, err := same(commit)
		if err != nil {
			return -1, release.NoEvidence, false, err
		}
		if !now {
			continue
		}
		before, err := same(l.commits[n+1].SHA)
		if err != nil {
			return -1, release.NoEvidence, false, err
		}
		if !before {
			own, err := mine.run(ctx, nil, "diff", "--name-only", "--no-renames", "-z", l.commits[n+1].SHA, commit, "--")
			if err != nil {
				return -1, release.NoEvidence, false, refuse(executors.Configuration, "%w", err)
			}
			beyond := slices.ContainsFunc(strings.Split(strings.TrimSuffix(string(own), "\x00"), "\x00"), func(name string) bool {
				return !slices.Contains(paths[1:], name)
			})
			return n, release.ByContent, beyond, nil
		}
	}
	return -1, release.NoEvidence, false, nil
}

// take brings the sent commit into the copy at dir, from the person's repository or from the forge,
// and says whether it is there. After a squash it is on no branch that a copy fetches.
func (r *Runtime) take(ctx context.Context, there remote, mine repo, root, dir, sent, base string) (bool, error) {
	if !fullCommit.MatchString(sent) || !fullCommit.MatchString(base) {
		return false, nil
	}
	has := func() bool {
		_, err := mine.run(ctx, nil, "cat-file", "-e", sent+"^{commit}")
		return err == nil
	}
	if has() {
		return true, nil
	}
	// Each way may fail for a commit that is not there: what counts is whether it is here after.
	if from, err := r.Holding(ctx, root, sent); err == nil && from != dir {
		_ = transfer(ctx, source(there.program, from), mine, sent, "^"+base)
	}
	if !has() {
		g, args := there.git("fetch", "-q", "--no-tags", "--no-recurse-submodules", "--no-write-fetch-head", there.address, sent)
		g.args = append(slices.Clip(g.args), "--git-dir="+filepath.Join(dir, ".git"))
		_, _ = g.run(ctx, nil, args...)
	}
	return has(), ctx.Err()
}

// Brought says how the branch up to tip shows that what was sent of a release is on it.
func (r *Runtime) Brought(ctx context.Context, root, account, tip string, sent release.Described) (release.Evidence, error) {
	git, err := program()
	if err != nil {
		return release.NoEvidence, err
	}
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	repository, account, _, err := r.target(ctx, git, root, account)
	if err != nil {
		return release.NoEvidence, err
	}
	dir := r.Copies.Of(root)
	held, err := r.hold(ctx, dir)
	if err != nil {
		return release.NoEvidence, err
	}
	defer held()
	mine := source(git, dir)
	line, err := firstParents(ctx, mine, tip)
	if err != nil {
		return release.NoEvidence, err
	}
	through, ok := line.at[sent.Through]
	if !ok {
		return release.NoEvidence, nil
	}
	if has, err := r.take(ctx, r.remote(git, "/", repository, account), mine, root, dir, sent.Sent, sent.Through); !has {
		return release.NoEvidence, err
	}
	_, how, _, err := line.sentAt(ctx, mine, through, sent.Sent)
	return how, err
}
