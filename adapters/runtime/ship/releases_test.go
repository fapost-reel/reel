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
		got, err := r.ship.SinceRelease(context.Background(), r.person, "ada", c.asked, release.Described{Through: noted, Request: 7, Number: "3.1.0", Prefix: c.of})
		if err != nil {
			t.Fatal(err)
		}
		if got.Recorded != c.counts || c.counts && (got.Release != "" || !slices.Equal(shas(got), []string{after, made})) {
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
	if err != nil || !got.Recorded || got.Release != "" || !got.Untagged || !slices.Equal(shas(got), []string{made}) {
		t.Errorf("%+v %v", got, err)
	}
}

// drafted is a release as Reel has sent it: its branch on the forge, changed from the commit the
// notes go to, and not merged.
func (r *releasing) drafted(changes ...string) (noted, sent string) {
	r.t.Helper()
	write(r.t, r.dir, "VERSION", "1.0.0\n")
	noted = r.commit("CHANGES.txt", "Noted")
	git(r.t, r.dir, "checkout", "-qb", "notes")
	if len(changes) == 0 {
		changes = []string{"VERSION"}
	}
	for _, name := range changes {
		write(r.t, r.dir, name, "1.1.0 "+name+"\n")
		git(r.t, r.dir, "add", "-A")
		git(r.t, r.dir, "commit", "-qm", "Release 1.1.0")
	}
	sent = r.head()
	r.push()
	git(r.t, r.dir, "push", "-q", "origin", "notes")
	git(r.t, r.dir, "checkout", "-q", "main")
	return noted, sent
}

// squashed merges the branch as a forge does that leaves no word of the request.
func (r *releasing) squashed(message string) string {
	r.t.Helper()
	git(r.t, r.dir, "merge", "-q", "--squash", "notes")
	git(r.t, r.dir, "commit", "-qm", message)
	return r.head()
}

// read is what is told of a release Reel knows to be merged, and what the branch shows of it.
func (r *releasing) read(noted, sent string) (release.Since, release.Evidence) {
	r.t.Helper()
	r.push()
	known := release.Described{Through: noted, Request: 12, Sent: sent, Number: "1.1.0"}
	got, err := r.ship.SinceRelease(context.Background(), r.person, "ada", nil, known)
	if err != nil {
		r.t.Fatal(err)
	}
	brought, err := r.ship.Brought(context.Background(), r.person, "ada", got.Tip, known)
	if err != nil {
		r.t.Fatal(err)
	}
	return got, brought
}

// What was sent is found in the branch by its commit or by what it holds, never by a number.
func TestTheReleaseIsFoundByWhatWasSent(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		merge    func(r *releasing) (made string, before []string)
		evidence release.Evidence
	}{
		"squashed, fast-forward": {func(r *releasing) (string, []string) { return r.squashed("Release"), nil }, release.ByContent},
		"squashed after another merge": {func(r *releasing) (string, []string) {
			between := r.commit("between.txt", "Between")
			return r.squashed("Release"), []string{between}
		}, release.ByContent},
		"rebased": {func(r *releasing) (string, []string) {
			between := r.commit("between.txt", "Between")
			git(r.t, r.dir, "cherry-pick", "notes~1", "notes")
			first := git(r.t, r.dir, "rev-parse", "HEAD~1")
			// The commit that completes what was sent is the release.
			return r.head(), []string{first, between}
		}, release.ByContent},
		"merged": {func(r *releasing) (string, []string) {
			git(r.t, r.dir, "merge", "-q", "--no-ff", "-m", "Merge branch 'notes'", "notes")
			return r.head(), nil
		}, release.ByCommit},
		"fast-forwarded": {func(r *releasing) (string, []string) {
			git(r.t, r.dir, "merge", "-q", "--ff-only", "notes")
			return r.head(), []string{git(r.t, r.dir, "rev-parse", "HEAD~1")}
		}, release.ByCommit},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := newReleasing(t)
			noted, sent := r.drafted("VERSION", "CHANGES.txt")
			made, before := c.merge(r)
			after := r.commit("fix.txt", "Fix login (#12)")
			// A later release changes the same files: the oldest that held what was sent stays.
			write(t, r.dir, "VERSION", "1.2.0\n")
			git(t, r.dir, "add", "-A")
			git(t, r.dir, "commit", "-qm", "Raise (#12)")
			later := r.head()
			got, brought := r.read(noted, sent)
			want := append([]string{later, after}, before...)
			slices.Sort(want)
			listed := shas(got)
			slices.Sort(listed)
			if brought != c.evidence || got.Release != made || got.Through != noted || !got.Recorded || !slices.Equal(listed, want) {
				t.Errorf("evidence %d, release %s, want %s: %v, want %v", brought, got.Release, made, listed, want)
			}
		})
	}
}

// The sent commit may be in the person's own repository alone.
func TestTheSentCommitIsReadFromTheCheckout(t *testing.T) {
	t.Parallel()
	r := newReleasing(t)
	noted := r.commit("noted.txt", "Noted")
	r.push()
	git(t, r.person, "fetch", "-q", r.origin, "main")
	git(t, r.person, "checkout", "-qb", "notes", noted)
	write(t, r.person, "VERSION", "1.1.0\n")
	git(t, r.person, "add", "VERSION")
	git(t, r.person, "commit", "-qm", "Release 1.1.0")
	sent := git(t, r.person, "rev-parse", "HEAD")
	write(t, r.dir, "VERSION", "1.1.0\n")
	git(t, r.dir, "add", "-A")
	git(t, r.dir, "commit", "-qm", "Release")
	made := r.head()
	if got, brought := r.read(noted, sent); brought != release.ByContent || got.Release != made {
		t.Errorf("evidence %d, release %s", brought, got.Release)
	}
}

// With nothing to show which commit the release is, a release that is known to be merged is counted
// from where its notes go: its own commit is listed with the rest, whatever the titles say.
func TestAReleaseWithNoEvidenceIsCountedFromItsNotes(t *testing.T) {
	t.Parallel()
	r := newReleasing(t)
	noted := r.commit("noted.txt", "Noted")
	made := r.commit("release.txt", "Release 1.1.0 (#12)")
	after := r.commit("fix.txt", "Fix login (#12)")
	got, brought := r.read(noted, strings.Repeat("f", 40))
	if brought != release.NoEvidence || got.Release != "" || got.Through != noted || !got.Recorded || !got.Untagged || !slices.Equal(shas(got), []string{after, made}) {
		t.Errorf("evidence %d, %+v", brought, got)
	}
}

// An open request has brought nothing, however its number stands in a later title.
func TestAnOpenRequestHasBroughtNothing(t *testing.T) {
	t.Parallel()
	r := newReleasing(t)
	noted, sent := r.drafted()
	r.commit("fix.txt", "Fix login (#12)")
	if _, brought := r.read(noted, sent); brought != release.NoEvidence {
		t.Errorf("evidence %d", brought)
	}
}

// Where nothing shows the release's commit, a tag says which release is the later: one of its own
// number marks it, a greater one is a release made since.
func TestATagStandsAgainstARecordWithNoEvidence(t *testing.T) {
	t.Parallel()
	for tag, want := range map[string]int{"v1.1.0": 2, "v1.2.0": 0, "v1.0.0": 2} {
		t.Run(tag, func(t *testing.T) {
			t.Parallel()
			r := newReleasing(t)
			noted := r.commit("noted.txt", "Noted")
			between := r.commit("between.txt", "Merged while the request waited")
			made := r.commit("release.txt", "Release")
			r.tag(tag, made)
			got, _ := r.read(noted, strings.Repeat("f", 40))
			listed := shas(got)
			switch {
			case tag == "v1.1.0" && (got.Release != "" || got.Untagged || got.Tag.Name != tag || !slices.Equal(listed, []string{made, between})):
				t.Errorf("its own tag: %+v", got)
			case tag == "v1.2.0" && (got.Recorded || got.Release != made || len(listed) != want):
				t.Errorf("a later one: %+v", got)
			case tag == "v1.0.0" && (got.Release != "" || !got.Untagged || !slices.Equal(listed, []string{made, between})):
				t.Errorf("an earlier one: %+v", got)
			}
		})
	}
}

// A tag says that a release is tagged, never which commit it was: one set on a later commit hides
// nothing.
func TestATagOnALaterCommitHidesNothing(t *testing.T) {
	t.Parallel()
	r := newReleasing(t)
	noted := r.commit("noted.txt", "Noted")
	made := r.commit("release.txt", "Release")
	after := r.commit("fix.txt", "Fix")
	r.tag("v1.1.0", after)
	got, _ := r.read(noted, strings.Repeat("f", 40))
	if got.Release != "" || got.Untagged || got.Tag.Name != "v1.1.0" || got.Tagged.IsZero() || !slices.Equal(shas(got), []string{after, made}) {
		t.Errorf("%+v", got)
	}
}

// A release that says how far its notes go, tagged at the tip after more was merged: the tag is its
// own, and what was merged since is still to be told. Another tag at it or after it keeps the
// greatest a release of its own.
func TestATagSetAfterAReleaseThatSaysItsNotes(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"the tip", "an older tag below", "tagged itself"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := newReleasing(t)
			old := r.commit("old.txt", "Old")
			if name == "an older tag below" {
				r.tag("v1.0.0", old)
			}
			noted := r.commit("noted.txt", "Noted")
			made := r.commit("release.txt", "Release 1.2.0\n\nRelease-Notes-Through: "+noted)
			if name == "tagged itself" {
				r.tag("v1.1.0", made)
			}
			between := r.commit("between.txt", "Between")
			tagged := r.commit("x.txt", "Tagged")
			r.tag("v1.2.0", tagged)
			got := r.since()
			release, listed := made, []string{tagged, between}
			if name == "tagged itself" {
				release, listed = tagged, nil
			}
			if got.Release != release || got.Untagged || got.Tag.Name != "v1.2.0" || !slices.Equal(shas(got), listed) {
				t.Errorf("release %s, want %s: %v, %+v", got.Release, release, shas(got), got.Tag)
			}
			if name != "the tip" {
				return
			}
			// The same with Reel's record, which nothing but the line of the notes bears out.
			got, _ = r.read(noted, strings.Repeat("f", 40))
			if got.Release != made || got.Untagged || !got.Recorded || !slices.Equal(shas(got), listed) {
				t.Errorf("with the record: %+v", got)
			}
		})
	}
}

// A greater tag after a release of Reel's that says nothing of itself is not handed to an older one.
func TestATagIsNotHandedBehindReelsRecord(t *testing.T) {
	t.Parallel()
	r := newReleasing(t)
	before := r.commit("old.txt", "Old")
	r.commit("release.txt", "Release 1.0.0\n\nRelease-Notes-Through: "+before)
	noted := r.commit("noted.txt", "Noted")
	r.commit("notes.txt", "Release")
	later := r.commit("later.txt", "Release by hand")
	r.tag("v1.3.0", later)
	got, _ := r.read(noted, strings.Repeat("f", 40))
	if got.Release != later || got.Recorded || len(got.Commits) != 0 {
		t.Errorf("%+v", got)
	}
}

// A commit proven to be the release may hold more than what was sent: it is then listed too.
func TestAReleaseThatBroughtMoreThanWasSentIsListed(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		merge    func(r *releasing) string
		evidence release.Evidence
	}{
		"a branch cut from the release's": {func(r *releasing) string {
			git(r.t, r.dir, "checkout", "-qb", "feature", "notes")
			r.commit("feature.txt", "Feature")
			git(r.t, r.dir, "checkout", "-q", "main")
			git(r.t, r.dir, "merge", "-q", "--no-ff", "-m", "Merge branch 'feature'", "feature")
			return r.head()
		}, release.ByCommit},
		"squashed with one more file": {func(r *releasing) string {
			git(r.t, r.dir, "merge", "-q", "--squash", "notes")
			write(r.t, r.dir, "extra.txt", "extra\n")
			git(r.t, r.dir, "add", "-A")
			git(r.t, r.dir, "commit", "-qm", "Release")
			return r.head()
		}, release.ByContent},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := newReleasing(t)
			noted, sent := r.drafted("VERSION", "CHANGES.txt")
			made := c.merge(r)
			after := r.commit("fix.txt", "Fix")
			got, brought := r.read(noted, sent)
			if brought != c.evidence || got.Release != made || got.Through != noted || !slices.Equal(shas(got), []string{after, made}) {
				t.Errorf("evidence %d, release %s, want %s: %v", brought, got.Release, made, shas(got))
			}
		})
	}
}

// chosen reads the releases of the tags with the prefix "v".
func (r *releasing) chosen(known release.Described) release.Since {
	r.t.Helper()
	r.push()
	v := "v"
	got, err := r.ship.SinceRelease(context.Background(), r.person, "ada", &v, known)
	if err != nil {
		r.t.Fatal(err)
	}
	return got
}

// severalOf is a world with things released apart, whose releases before the last are tagged.
func severalOf(t *testing.T) *releasing {
	t.Helper()
	r := newReleasing(t)
	r.tag("1.0.0", r.commit("plain.txt", "Plain 1.0.0"))
	r.tag("v1.1.0", r.commit("old.txt", "Release 1.1.0"))
	return r
}

// described commits a release that says how far its notes go: to the commit before it.
func (r *releasing) described(name string) (noted, made string) {
	r.t.Helper()
	noted = r.commit(name+".noted", "Noted "+name)
	return noted, r.commit(name, "Release\n\nRelease-Notes-Through: "+noted)
}

// Among tags of several prefixes too a tag set after more was merged hides nothing: it is of the
// Among tags of several prefixes no line says whose release it is of: a tag set after more was
// merged leaves unknown which commit it was, unless the line at the tag alone is there, and all since
// the furthest notes of the releases before it is told.
func TestATagOfSeveralPrefixesSetAfterMoreWasMerged(t *testing.T) {
	t.Parallel()
	later := func(r *releasing) (y, x, z string) {
		y = r.commit("y.txt", "Y")
		x = r.commit("x.txt", "X")
		r.tag("v1.2.0", x)
		return y, x, r.commit("z.txt", "Z")
	}
	check := func(t *testing.T, got release.Since, made, noted string, listed ...string) {
		t.Helper()
		if got.Release != made || got.Through != noted || got.Untagged || got.Tag.Name != "v1.2.0" || got.Tagged.IsZero() || !slices.Equal(shas(got), listed) {
			t.Errorf("release %s, want %s, through %s, want %s: %v, want %v", got.Release, made, got.Through, noted, shas(got), listed)
		}
	}
	t.Run("one release before the tag", func(t *testing.T) {
		t.Parallel()
		r := severalOf(t)
		noted, made := r.described("release.txt")
		y, x, z := later(r)
		check(t, r.chosen(release.Described{}), "", noted, z, x, y, made)
		// With Reel's record of it, which nothing but the line bears out.
		v := "v"
		got := r.chosen(release.Described{Through: noted, Request: 12, Sent: strings.Repeat("f", 40), Number: "1.2.0", Prefix: &v})
		check(t, got, "", noted, z, x, y, made)
		if !got.Recorded {
			t.Error("not by the record")
		}
	})
	t.Run("notes cut later, merged first", func(t *testing.T) {
		t.Parallel()
		r := severalOf(t)
		ours := r.commit("noted.txt", "Noted")
		gap := r.commit("gap.txt", "Gap")
		api := r.commit("api.txt", "Release\n\nRelease-Notes-Through: "+gap)
		made := r.commit("release.txt", "Release\n\nRelease-Notes-Through: "+ours)
		y, x, z := later(r)
		check(t, r.chosen(release.Described{}), "", ours, z, x, y, made, api, gap)
	})
	t.Run("notes that go to no commit of the line", func(t *testing.T) {
		t.Parallel()
		r := severalOf(t)
		before := r.commit("before.txt", "Before")
		made := r.commit("release.txt", "Release\n\nRelease-Notes-Through: "+strings.Repeat("e", 40))
		y, x, z := later(r)
		check(t, r.chosen(release.Described{}), "", before, z, x, y, made)
	})
	t.Run("another thing's tagged release is not ours", func(t *testing.T) {
		t.Parallel()
		r := severalOf(t)
		_, other := r.described("api.txt")
		r.tag("api-2.0.0", other)
		noted, made := r.described("release.txt")
		y, x, z := later(r)
		check(t, r.chosen(release.Described{}), "", noted, z, x, y, made)
	})
	t.Run("tagged on its own commit", func(t *testing.T) {
		t.Parallel()
		r := severalOf(t)
		_, other := r.described("api.txt")
		r.tag("api-2.0.0", other)
		noted, made := r.described("release.txt")
		r.tag("v1.2.0", made)
		check(t, r.chosen(release.Described{}), made, noted)
	})
	t.Run("a release after the tag is not recognised", func(t *testing.T) {
		t.Parallel()
		r := severalOf(t)
		made := r.commit("release.txt", "Release 1.2.0")
		r.tag("v1.2.0", made)
		notedAfter, after := r.described("untagged.txt")
		got := r.chosen(release.Described{})
		if got.Release != made || got.Untagged || !slices.Equal(shas(got), []string{after, notedAfter}) {
			t.Errorf("release %s, want %s: %v", got.Release, made, shas(got))
		}
	})
}

// Among several things Reel's proof of its release stands against another's line, and against a tag
// whose number is not later than its own; against a later tag it does not.
func TestReelsProofStandsAmongSeveralPrefixes(t *testing.T) {
	t.Parallel()
	for tag, ours := range map[string]bool{"v1.1.5": true, "v1.2.0": true, "v1.3.0": false} {
		t.Run(tag, func(t *testing.T) {
			t.Parallel()
			r := severalOf(t)
			noted, sent := r.drafted()
			made := r.squashed("Release")
			notedOther, other := r.described("api.txt")
			x := r.commit("x.txt", "X")
			r.tag(tag, x)
			v := "v"
			got := r.chosen(release.Described{Through: noted, Request: 12, Sent: sent, Number: "1.2.0", Prefix: &v})
			switch {
			case ours && (got.Release != made || got.Through != noted || !got.Recorded || got.Untagged != (tag == "v1.1.5") || !slices.Contains(shas(got), other) || slices.Contains(shas(got), made)):
				t.Errorf("release %s, want %s: %v, %+v", got.Release, made, shas(got), got)
			case !ours && (got.Recorded || got.Release != "" || got.Through != notedOther):
				t.Errorf("a later tag: %+v", got)
			}
			// Nor does the record stand against that tag where nothing proves it.
			if !ours {
				got = r.chosen(release.Described{Through: noted, Request: 12, Sent: strings.Repeat("f", 40), Number: "1.2.0", Prefix: &v})
				if got.Recorded || got.Through != notedOther {
					t.Errorf("a later tag, unproven: %+v", got)
				}
			}
		})
	}
}

// A proven release whose line was lost is the boundary also where a later commit carries a tag whose
// number is not later than its own.
func TestATagOfAnEarlierNumberAfterAProvenRelease(t *testing.T) {
	t.Parallel()
	r := newReleasing(t)
	noted, sent := r.drafted()
	made := r.squashed("Release")
	after := r.commit("x.txt", "X")
	r.tag("v1.1.5", after)
	r.push()
	got, err := r.ship.SinceRelease(context.Background(), r.person, "ada", nil, release.Described{Through: noted, Request: 12, Sent: sent, Number: "1.2.0"})
	if err != nil {
		t.Fatal(err)
	}
	if got.Release != made || got.Through != noted || !got.Untagged || !got.Recorded || !slices.Equal(shas(got), []string{after}) {
		t.Errorf("release %s, want %s: %v, %+v", got.Release, made, shas(got), got)
	}
}
