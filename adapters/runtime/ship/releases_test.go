package ship

import (
	"context"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/release"
)

// releasing is a world whose forge has a default branch that a test builds commit by commit, in a
// clone of somebody else's. The person's checkout stays as it was.
type releasing struct {
	*world
	dir string
}

func newReleasing(t *testing.T) *releasing {
	t.Helper()
	w, _ := copying(t)
	r := &releasing{world: w, dir: filepath.Join(t.TempDir(), "theirs")}
	git(t, w.person, "clone", "-q", w.origin, r.dir)
	return r
}

// commit changes a file of its own and commits it with the message.
func (r *releasing) commit(name, message string) string {
	r.t.Helper()
	write(r.t, r.dir, name, name+"\n")
	git(r.t, r.dir, "add", "-A")
	git(r.t, r.dir, "commit", "-qm", message)
	return r.head()
}

func (r *releasing) head() string { return git(r.t, r.dir, "rev-parse", "HEAD") }

// merged is a branch with one commit, merged as a forge merges a request.
func (r *releasing) merged(branch, message, title string) (side, merge string) {
	r.t.Helper()
	git(r.t, r.dir, "checkout", "-qb", branch)
	side = r.commit(strings.ReplaceAll(branch, "/", "-")+".txt", message)
	git(r.t, r.dir, "checkout", "-q", "main")
	git(r.t, r.dir, "merge", "-q", "--no-ff", "-m", "Merge pull request #7 from o/"+branch+"\n\n"+title, branch)
	return side, r.head()
}

func (r *releasing) tag(name, commit string) { git(r.t, r.dir, "tag", "-a", "-m", name, name, commit) }

func (r *releasing) push() {
	r.t.Helper()
	git(r.t, r.dir, "push", "-q", "origin", "main", "--tags")
}

func (r *releasing) since() release.Since {
	r.t.Helper()
	r.push()
	got, err := r.ship.SinceRelease(context.Background(), r.person, "ada", nil, release.Described{})
	if err != nil {
		r.t.Fatal(err)
	}
	return got
}

func shas(got release.Since) (out []string) {
	for _, c := range got.Commits {
		out = append(out, c.SHA)
	}
	return out
}

// The last release is the greatest number on the branch, and everything on its first-parent line
// after it comes, however it got there. Nothing is written in the person's folder.
func TestWhatCameSinceTheLastTag(t *testing.T) {
	t.Parallel()
	r := newReleasing(t)
	_, old := r.merged("task/old-release", "Release 0.9.0", "Release 0.9.0")
	r.tag("v0.9.0", old)
	_, last := r.merged("task/release", "Release 0.10.0", "Release 0.10.0")
	r.tag("v0.10.0", last)
	// Not of this branch: two commits away from it.
	git(t, r.dir, "checkout", "-qb", "aside")
	r.commit("aside1.txt", "aside 1")
	r.tag("v9.0.0", r.commit("aside2.txt", "aside 2"))
	git(t, r.dir, "checkout", "-q", "main")
	squash := r.commit("squash.txt", "Squashed (#12)\n\n- one")
	side, merge := r.merged("task/two", "Inner work", "Two")
	direct := r.commit("direct.txt", "Pushed as it is")
	r.push()
	before := files(t, r.person)

	got := r.since()
	if got.Tip != direct || got.Release != last || got.Tag.Name != "v0.10.0" || got.Tag.Number != "0.10.0" || got.Tagged.IsZero() || got.Through != "" {
		t.Fatalf("%+v", got)
	}
	if want := []string{direct, merge, squash}; !slices.Equal(shas(got), want) || slices.Contains(shas(got), side) {
		t.Errorf("commits %v, want %v", shas(got), want)
	}
	if c := got.Commits[1]; len(c.Parents) != 2 || c.Subject != "Merge pull request #7 from o/task/two" || c.Body != "Two\n" || c.At.IsZero() {
		t.Errorf("%+v", c)
	}
	if !maps.Equal(files(t, r.person), before) {
		t.Error("the person's checkout or its .git changed")
	}
	copy := r.ship.Copies.Of(r.person)
	if tags := git(t, copy, "tag"); tags != "" {
		t.Errorf("the copy has the tags %q", tags)
	}
	if refs := git(t, copy, "for-each-ref", "--format=%(refname)", "refs/reel"); refs != "refs/reel/release" {
		t.Errorf("refs of the copy: %q", refs)
	}
	if at := git(t, copy, "rev-parse", "refs/reel/release^{commit}"); at != last {
		t.Errorf("the tag in the copy is at %s", at)
	}

	// Asked anew each time: a tag that is gone there is gone here.
	git(t, r.dir, "push", "-q", "origin", ":refs/tags/v0.10.0")
	git(t, r.dir, "tag", "-d", "v0.10.0")
	if got := r.since(); got.Tag.Name != "v0.9.0" || got.Release != old || !slices.Contains(shas(got), last) {
		t.Errorf("%+v", got)
	}
}

// A tag one commit beside the line is one of the branch: on the branch that a merge brought in, or on
// a commit that stands on the line's and nowhere else, as Jig tags a build.
func TestATagBesideTheBranch(t *testing.T) {
	t.Parallel()
	r := newReleasing(t)
	side, merge := r.merged("task/release", "Release 0.1.0", "Release 0.1.0")
	r.tag("v0.1.0", side)
	after := r.commit("after.txt", "After")
	if got := r.since(); got.Release != merge || !slices.Equal(shas(got), []string{after}) {
		t.Errorf("on the merged branch: %+v", got)
	}

	git(t, r.dir, "checkout", "-qb", "build")
	build := r.commit("bundle.txt", "The bundle")
	r.tag("v0.2.0", build)
	git(t, r.dir, "checkout", "-q", "main")
	git(t, r.dir, "branch", "-qD", "build")
	later := r.commit("later.txt", "Later")
	if got := r.since(); got.Tag.Name != "v0.2.0" || got.Release != after || !slices.Equal(shas(got), []string{later}) {
		t.Errorf("beside the line: %+v", got)
	}
}

// What the notes describe is read from all that the release brought, the merged branch too. What came
// between it and the release is in the next one, and the release's own commit is not.
func TestWhatTheLastReleaseDescribed(t *testing.T) {
	t.Parallel()
	r := newReleasing(t)
	described := r.commit("feature.txt", "A feature")
	git(t, r.dir, "checkout", "-qb", "task/release")
	r.commit("notes.txt", "Release 0.1.0\n\nRelease-Notes-Through: "+described)
	git(t, r.dir, "checkout", "-q", "main")
	undescribed := r.commit("meanwhile.txt", "Meanwhile")
	git(t, r.dir, "merge", "-q", "--no-ff", "-m", "Merge pull request #8 from o/task/release\n\nRelease 0.1.0", "task/release")
	merge := r.head()
	r.tag("v0.1.0", merge)
	after := r.commit("after.txt", "After")

	got := r.since()
	if got.Through != described || got.Release != merge || !slices.Equal(shas(got), []string{after, undescribed}) {
		t.Errorf("%+v, want %v", got, []string{after, undescribed})
	}

	// A squash that dropped the line leaves it unknown what came between.
	squash := r.commit("next.txt", "Release 0.2.0 (#9)")
	r.tag("v0.2.0", squash)
	last := r.commit("last.txt", "Last")
	if got := r.since(); got.Through != "" || got.Release != squash || !slices.Equal(shas(got), []string{last}) {
		t.Errorf("no line: %+v", got)
	}

	// A line that names what is not on the branch says nothing.
	lost := r.commit("other.txt", "Release 0.3.0\n\nRelease-Notes-Through: "+strings.Repeat("a", 40))
	r.tag("v0.3.0", lost)
	if got := r.since(); got.Through != "" || got.Release != lost || len(got.Commits) != 0 {
		t.Errorf("a line of nothing: %+v", got)
	}
}

// With no tag the last release is the last commit that the line of its notes came with; with neither
// there is no release yet, and the whole branch comes.
func TestAReleaseWithNoTag(t *testing.T) {
	t.Parallel()
	r := newReleasing(t)
	first := r.since()
	whole := strings.Fields(git(t, r.dir, "rev-list", "--first-parent", "HEAD"))
	if first.Release != "" || first.Through != "" || first.Tag.Name != "" || !slices.Equal(shas(first), whole) || whole[0] != r.base {
		t.Fatalf("no release yet: %+v", first)
	}

	described := r.commit("feature.txt", "A feature")
	_, merge := r.merged("task/release", "Release 1.0.0\n\nRelease-Notes-Through: "+described[:12], "Release 1.0.0")
	after := r.commit("after.txt", "After")
	got := r.since()
	if got.Release != merge || got.Through != described || got.Tag.Name != "" || !slices.Equal(shas(got), []string{after}) {
		t.Errorf("%+v", got)
	}
}

// A release that is merged and not yet tagged is the last one all the same: what it told is not
// listed a second time. The last tag stays the tag.
func TestAReleaseThatIsNotTaggedYet(t *testing.T) {
	t.Parallel()
	r := newReleasing(t)
	tagged := r.commit("a.txt", "Release 0.1.0")
	r.tag("v0.1.0", tagged)
	described := r.commit("feature.txt", "A feature")
	_, merge := r.merged("task/release", "Release 0.2.0\n\nRelease-Notes-Through: "+described, "Release 0.2.0")
	after := r.commit("after.txt", "After")

	got := r.since()
	if got.Release != merge || got.Through != described || !got.Untagged || got.Tag.Name != "v0.1.0" || got.Tagged.IsZero() || !slices.Equal(shas(got), []string{after}) {
		t.Errorf("not tagged: %+v", got)
	}

	r.tag("v0.2.0", merge)
	if got := r.since(); got.Release != merge || got.Untagged || got.Tag.Name != "v0.2.0" || !slices.Equal(shas(got), []string{after}) {
		t.Errorf("tagged: %+v", got)
	}
}

// Several things released apart: Reel picks none of them.
func TestTagsOfSeveralPrefixes(t *testing.T) {
	t.Parallel()
	r := newReleasing(t)
	r.tag("api-1.2.0", r.commit("a.txt", "a"))
	r.tag("web-3.0.0", r.commit("b.txt", "b"))
	got := r.since()
	if !slices.Equal(got.Prefixes, []string{"api-", "web-"}) || got.Release != "" || got.Tag.Name != "" || len(got.Commits) != 0 {
		t.Errorf("%+v", got)
	}

	// Once a person says which tags are the releases, those alone tell the last one.
	after := r.commit("c.txt", "c")
	r.push()
	api := "api-"
	got, err := r.ship.SinceRelease(context.Background(), r.person, "ada", &api, release.Described{})
	if err != nil || got.Tag.Name != "api-1.2.0" || !slices.Equal(got.Prefixes, []string{"api-", "web-"}) || len(got.Commits) != 2 || got.Commits[0].SHA != after {
		t.Errorf("%+v, %v", got, err)
	}
}

// An origin that does not answer is an error, never a branch with nothing in it.
func TestASilentOriginTellsNoRelease(t *testing.T) {
	t.Parallel()
	r := newReleasing(t)
	r.tag("v0.1.0", r.commit("a.txt", "a"))
	r.since()
	r.forge.address = "/nowhere.git"
	got, err := r.ship.SinceRelease(context.Background(), r.person, "ada", nil, release.Described{})
	if executors.FailureOf(err).Kind != executors.Network || got.Tip != "" || len(got.Commits) != 0 {
		t.Errorf("%+v, %v", got, err)
	}
}

// Reel's record of its own release says how far the notes went, though the squash lost the line: what
// was merged between the notes and the release goes into the next one.
func TestReelsRecordStandsWhereTheLineIsLost(t *testing.T) {
	t.Parallel()
	r := newReleasing(t)
	noted := r.commit("noted.txt", "Noted")
	between := r.commit("between.txt", "Merged while the request waited")
	made := r.commit("release.txt", "Release 0.2.0 (#7)")
	r.tag("v0.2.0", made)
	after := r.commit("after.txt", "After")
	r.push()
	read := func(known release.Described) release.Since {
		t.Helper()
		got, err := r.ship.SinceRelease(context.Background(), r.person, "ada", nil, known)
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	if got := read(release.Described{Through: noted, Request: 7}); got.Through != noted || got.Release != made || !slices.Equal(shas(got), []string{after, between}) {
		t.Errorf("through %s: %v", got.Through, shas(got))
	}
	// A record of another release, or of none that is on the branch, says nothing.
	for _, known := range []release.Described{{Through: noted, Request: 8}, {Through: strings.Repeat("e", 40), Request: 7}} {
		if got := read(known); got.Through != "" || !slices.Equal(shas(got), []string{after}) {
			t.Errorf("%+v: through %s: %v", known, got.Through, shas(got))
		}
	}
	// Nor does it once a later release was made by hand.
	later := r.commit("later.txt", "Release 0.3.0")
	r.tag("v0.3.0", later)
	r.push()
	if got := read(release.Described{Through: noted, Request: 7}); got.Release != later || len(got.Commits) != 0 {
		t.Errorf("%+v", got)
	}
}

// A later title that happens to carry the number of the release's request is not the release: the
// forge's own word is taken first, and the release is what brought the commit that was sent.
func TestReelsRecordIsNotTakenFromALaterTitle(t *testing.T) {
	t.Parallel()
	read := func(r *releasing, known release.Described) release.Since {
		r.t.Helper()
		r.push()
		got, err := r.ship.SinceRelease(context.Background(), r.person, "ada", nil, known)
		if err != nil {
			r.t.Fatal(err)
		}
		return got
	}
	t.Run("merged", func(t *testing.T) {
		t.Parallel()
		r := newReleasing(t)
		noted := r.commit("noted.txt", "Noted")
		git(t, r.dir, "checkout", "-qb", "notes")
		sent := r.commit("notes.txt", "Release notes")
		git(t, r.dir, "checkout", "-q", "main")
		git(t, r.dir, "merge", "-q", "--no-ff", "-m", "Merge branch 'notes' into 'main'\n\nRelease 0.2.0\n\nSee merge request o/p!12", "notes")
		made := r.head()
		after := r.commit("fix.txt", "Fix login (#12)")
		got := read(r, release.Described{Through: noted, Request: 12, Sent: sent})
		if got.Release != made || !got.Recorded || !slices.Equal(shas(got), []string{after}) {
			t.Errorf("release %s, want %s: %v", got.Release, made, shas(got))
		}
	})
	t.Run("squashed", func(t *testing.T) {
		t.Parallel()
		r := newReleasing(t)
		noted := r.commit("noted.txt", "Noted")
		made := r.commit("notes.txt", "Release 0.2.0 (#12)")
		after := r.commit("fix.txt", "Follow up (#12)")
		got := read(r, release.Described{Through: noted, Request: 12, Sent: strings.Repeat("f", 40)})
		if got.Release != made || !slices.Equal(shas(got), []string{after}) {
			t.Errorf("release %s, want %s: %v", got.Release, made, shas(got))
		}
	})
}

// Among several things released apart Reel's record counts for its own tags alone, and for none
// where it does not know which those are.
func TestReelsRecordCountsForItsOwnPrefix(t *testing.T) {
	t.Parallel()
	r := newReleasing(t)
	r.tag("api-1.2.0", r.commit("a.txt", "a"))
	r.tag("web-3.0.0", r.commit("b.txt", "b"))
	noted := r.commit("noted.txt", "Noted")
	made := r.commit("notes.txt", "Release (#7)")
	after := r.commit("after.txt", "After")
	r.push()
	web, api := "web-", "api-"
	for _, c := range []struct {
		of, asked *string
		counts    bool
	}{{&web, &api, false}, {nil, &api, false}, {&api, &api, true}} {
		got, err := r.ship.SinceRelease(context.Background(), r.person, "ada", c.asked, release.Described{Through: noted, Request: 7, Prefix: c.of})
		if err != nil {
			t.Fatal(err)
		}
		if got.Recorded != c.counts || c.counts && (got.Release != made || !slices.Equal(shas(got), []string{after})) || !c.counts && got.Release == made {
			t.Errorf("of %v: recorded %v, release %s, %v", c.of, got.Recorded, got.Release, shas(got))
		}
	}
}

// A release with no tag is untagged also where no tag came before it.
func TestAReleaseWithNoTagAtAllIsUntagged(t *testing.T) {
	t.Parallel()
	r := newReleasing(t)
	noted := r.commit("noted.txt", "Noted")
	made := r.commit("notes.txt", "Release 0.1.0\n\nRelease-Notes-Through: "+noted)
	if got := r.since(); got.Release != made || !got.Untagged || got.Tag.Name != "" {
		t.Errorf("%+v", got)
	}
	r = newReleasing(t)
	noted = r.commit("noted.txt", "Noted")
	made = r.commit("notes.txt", "Release 0.1.0 (#7)")
	r.push()
	got, err := r.ship.SinceRelease(context.Background(), r.person, "ada", nil, release.Described{Through: noted, Request: 7})
	if err != nil || got.Release != made || !got.Untagged {
		t.Errorf("%+v %v", got, err)
	}
}

// A branch sent with no request is known by the commit that was sent alone: no commit without a
// number is taken for it.
func TestReelsRecordOfABranchWithNoRequest(t *testing.T) {
	t.Parallel()
	r := newReleasing(t)
	noted := r.commit("noted.txt", "Noted")
	r.commit("by-hand.txt", "Nothing to do with it")
	read := func(known release.Described) release.Since {
		t.Helper()
		r.push()
		got, err := r.ship.SinceRelease(context.Background(), r.person, "ada", nil, known)
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	if got := read(release.Described{Through: noted, Sent: strings.Repeat("f", 40)}); got.Recorded {
		t.Errorf("%+v", got)
	}
	git(t, r.dir, "checkout", "-qb", "notes")
	sent := r.commit("notes.txt", "Release notes")
	git(t, r.dir, "checkout", "-q", "main")
	git(t, r.dir, "merge", "-q", "--no-ff", "-m", "Release 0.1.0", "notes")
	made := r.head()
	if got := read(release.Described{Through: noted, Sent: sent}); !got.Recorded || got.Release != made || got.Through != noted {
		t.Errorf("%+v", got)
	}
}
