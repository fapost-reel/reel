package main

// A release is a commit that was the tip of origin's main, carries the tag "vX.Y.Z", holds X.Y.Z in
// VERSION and says in CHANGELOG.md what it brings. All of it is read from origin. CI tags the merge
// that raises VERSION, once its checks have passed ("tag"); "make stable" takes the newest one.

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/fapost-reel/reel/adapters/builds/local"
	"github.com/fapost-reel/reel/domain/builds"
	"github.com/fapost-reel/reel/domain/release"
)

// released is a commit of origin's main that may be released.
type released struct {
	commit, version string
	at              time.Time
	// news are the sections of the change log up to its number.
	news []release.Section
}

// clone makes a clone of origin's main in work. A release is read in its whole history, from GitHub
// with the access of this clone's own account. That GitHub answers that account is proved first:
// else it would be found out only after the tests, which take minutes.
func (m maker) clone(ctx context.Context, work string, history bool) (string, error) {
	var from []string
	if history {
		r, account, err := m.account(ctx)
		if err == nil {
			_, err = m.forge.CheckRuns(ctx, r, account, "main", check)
		}
		if err != nil {
			return "", fmt.Errorf("GitHub cannot be asked, so nothing was built: %w", err)
		}
		address, settings := m.forge.Remote(r, account)
		from = append(settings, address)
	} else {
		origin, err := m.git(ctx, m.repo, "remote", "get-url", "origin")
		if err != nil {
			return "", fmt.Errorf("the address of origin cannot be read: %w", err)
		}
		from = []string{"--depth", "1", origin}
	}
	clone := filepath.Join(work, "reel")
	args := append([]string{"clone", "--quiet", "--branch", "main"}, from...)
	if _, err := m.run(ctx, work, nil, "git", append(args, clone)...); err != nil {
		return "", fmt.Errorf("origin's main cannot be cloned: %w", err)
	}
	return clone, nil
}

// git is one line of what git says in dir.
func (m maker) git(ctx context.Context, dir string, args ...string) (string, error) {
	said, err := m.run(ctx, dir, nil, "git", args...)
	return strings.TrimSpace(string(said)), err
}

// readTime is the time of a commit, as git says it with %cI.
func readTime(commit, when string) (time.Time, error) {
	at, err := time.Parse(time.RFC3339, when)
	if err != nil {
		return time.Time{}, fmt.Errorf("the time of the commit %s cannot be read: %w", commit, err)
	}
	return at.UTC(), nil
}

// tags are the numbers that are tagged in the clone.
func (m maker) tags(ctx context.Context, clone string) ([]string, error) {
	said, err := m.git(ctx, clone, "tag", "--list", "v*")
	if err != nil {
		return nil, err
	}
	var out []string
	for _, tag := range strings.Fields(said) {
		if version, ok := release.Of(tag); ok {
			out = append(out, version)
		}
	}
	return out, nil
}

func highest(versions []string) (out string) {
	for _, v := range versions {
		if out == "" || release.Later(out, v) {
			out = v
		}
	}
	return out
}

// releasable reads the commit and says why it may not be released: it was never the tip of main, or
// it lacks its number or its notes. The tag is not asked about.
func (m maker) releasable(ctx context.Context, clone, commit string) (released, error) {
	r := released{commit: commit}
	tips, err := m.git(ctx, clone, "rev-list", "--first-parent", "origin/main")
	if err != nil {
		return r, err
	}
	if !slices.Contains(strings.Fields(tips), commit) {
		return r, fmt.Errorf("its commit %s was never the tip of origin's main, the only commits the checks are run on", commit)
	}
	if r.version, err = m.git(ctx, clone, "show", commit+":VERSION"); err != nil {
		return r, fmt.Errorf("VERSION of its commit cannot be read: %w", err)
	}
	if !release.Valid(r.version) || r.version == "0.0.0" {
		return r, fmt.Errorf("VERSION of its commit holds %q, which is no number of a release", r.version)
	}
	changelog, err := m.run(ctx, clone, nil, "git", "show", commit+":CHANGELOG.md")
	if err != nil {
		return r, fmt.Errorf("CHANGELOG.md of its commit cannot be read: %w", err)
	}
	own := false
	for _, s := range release.Notes(changelog) {
		if !release.Later(r.version, s.Version) {
			r.news = append(r.news, s)
			own = own || s.Version == r.version
		}
	}
	if !own {
		return r, fmt.Errorf("CHANGELOG.md of its commit says nothing under \"## %s\"", r.version)
	}
	when, err := m.git(ctx, clone, "show", "-s", "--format=%cI", commit)
	if err != nil {
		return r, err
	}
	r.at, err = readTime(commit, when)
	return r, err
}

// newest is the release with the highest number. When its tag is no release that is said: an older
// one is not taken in its place.
func (m maker) newest(ctx context.Context, clone string) (released, error) {
	tagged, err := m.tags(ctx, clone)
	if err != nil {
		return released{}, err
	}
	version := highest(tagged)
	if version == "" {
		return released{}, errors.New("Reel has no release yet, so nothing was built. A Reel built with `make build` works as before; CI makes the first release when the pull request that raises VERSION is merged.")
	}
	tag := "v" + version
	commit, err := m.git(ctx, clone, "rev-parse", "refs/tags/"+tag+"^{commit}")
	if err != nil {
		return released{}, fmt.Errorf("the commit of %s cannot be read: %w", tag, err)
	}
	r, err := m.releasable(ctx, clone, commit)
	if err == nil && r.version != version {
		err = fmt.Errorf("VERSION of its commit holds %s", r.version)
	}
	if err != nil {
		return r, fmt.Errorf("the tag %s is on no release: %w", tag, err)
	}
	return r, nil
}

// standing says what keeps the release from being put among the builds. done is true where there is
// nothing to do.
func (m maker) standing(folder local.Folder, r released) (done bool, err error) {
	list, err := folder.List()
	if err != nil {
		return false, err
	}
	for _, b := range list {
		if builds.Number(b) == r.version && b.Commit != r.commit {
			return false, fmt.Errorf("%s is the number of a build of another commit, %s: the tag was moved. A release that changed needs a new number", r.version, b.Commit)
		}
	}
	state, ok, err := folder.Load()
	if err != nil || !ok {
		return false, err
	}
	current, err := folder.Read(state.Current)
	if err != nil {
		return false, nil
	}
	switch number := builds.Number(current); {
	case number != "" && !release.Later(number, r.version):
		fmt.Fprintf(m.out, "%s is stable already.\n", number)
		return true, nil
	case number == "" && current.Commit != r.commit && !r.at.After(current.At):
		return false, fmt.Errorf("the build that runs, %s, was made from a later commit than the release %s, so This Mac would not offer it: the next release replaces it", current.Commit, r.version)
	}
	return false, nil
}

// tagger is who the tag of CI is made by.
var tagger = []string{"-c", "user.name=github-actions[bot]", "-c", "user.email=41898282+github-actions[bot]@users.noreply.github.com"}

// tag is what CI does after the checks of a push to main passed on checked: where VERSION holds a
// number that origin has no tag for, it tags the merge that raised it. It works in the checkout
// itself, whose git config holds the job's token. A tag that is there is never moved. Of a tag it sent or
// found as it sent its own, and of one that stands on checked, it says the number and the commit in GITHUB_OUTPUT, for the job that builds the program.
func (m maker) tag(ctx context.Context, checked string) error {
	if os.Getenv("GITHUB_ACTIONS") != "true" {
		return errors.New("only CI tags a release, in GitHub Actions: merge the pull request that raises VERSION, and the tag follows from it")
	}
	// In a shallow clone the oldest commit there is would seem to have raised the number.
	shallow, err := m.git(ctx, m.repo, "rev-parse", "--is-shallow-repository")
	if err != nil {
		return err
	}
	if shallow != "false" {
		return errors.New("the checkout lacks the history of main: check it out with fetch-depth: 0")
	}
	checked, err = m.git(ctx, m.repo, "rev-parse", "--verify", "--end-of-options", checked+"^{commit}")
	if err != nil {
		return fmt.Errorf("the checked commit is not in the checkout: %w", err)
	}
	version, err := m.git(ctx, m.repo, "show", checked+":VERSION")
	if err != nil {
		return fmt.Errorf("VERSION of %s cannot be read: %w", checked, err)
	}
	if !release.Valid(version) {
		return fmt.Errorf("VERSION holds %q, which is no number X.Y.Z: correct it", version)
	}
	sent, err := m.sent(ctx)
	if err != nil {
		return err
	}
	name := "v" + version
	// Opened before a tag is made: one the next job does not hear of has no program, and no run says so.
	output, err := os.OpenFile(os.Getenv("GITHUB_OUTPUT"), os.O_WRONLY|os.O_APPEND, 0)
	if err != nil {
		return fmt.Errorf("GITHUB_OUTPUT cannot be written, so nothing is tagged: nobody would build the program: %w", err)
	}
	defer output.Close()
	tell := func(commit string) error {
		if _, err := fmt.Fprintf(output, "version=%s\ncommit=%s\n", version, commit); err != nil {
			return fmt.Errorf("%s is tagged, but GITHUB_OUTPUT did not take it, so its program is not built: %w", name, err)
		}
		return nil
	}
	if at, ok := sent[version]; ok {
		if at == checked {
			fmt.Fprintf(m.out, "%s is tagged already, on this commit: its program is built.\n", name)
			return tell(at)
		}
		fmt.Fprintf(m.out, "%s is tagged already, on %s: there is nothing to do.\n", name, at)
		return nil
	}
	last := highest(slices.Collect(maps.Keys(sent)))
	switch {
	case last == "" && version == "0.0.0":
		fmt.Fprintln(m.out, "VERSION holds 0.0.0: there is no release yet.")
		return nil
	case last != "" && !release.Later(last, version):
		return fmt.Errorf("v%s is released already, so VERSION has to be raised past it: it holds %s", last, version)
	}
	commit, err := m.raise(ctx, checked, version)
	if err != nil {
		return err
	}
	r, err := m.releasable(ctx, m.repo, commit)
	if err != nil {
		return fmt.Errorf("%s cannot be released: %w", version, err)
	}

	// The commit of this run passed, or the job would not have begun. An earlier one is asked about.
	if r.commit != checked {
		said, err := m.checkRuns(ctx, r.commit)
		if err != nil {
			return fmt.Errorf("%s is not tagged, since GitHub cannot be asked whether the check “%s” passed on %s: %w. The next push asks again", name, check, r.commit, err)
		}
		status, conclusion, err := newestRun(said, r.commit)
		switch {
		case err != nil:
			return fmt.Errorf("%s is not tagged, since GitHub's answer about %s cannot be read: %w. The next push asks again", name, r.commit, err)
		case status == "":
			return fmt.Errorf("%s is not tagged: the check “%s” has no run on %s, so nothing says that it passed. Raise the number", name, check, r.commit)
		case status != "completed":
			fmt.Fprintf(m.out, "The check “%s” of %s is %s: its own run, or the next push, tags %s.\n", check, r.commit, status, name)
			return nil
		case conclusion != "success":
			return fmt.Errorf("%s is not tagged: the check “%s” of %s ended in %s. Run it again, or raise the number", name, check, r.commit, conclusion)
		}
	}

	var notes strings.Builder
	for _, s := range r.news {
		if s.Version == version {
			notes.WriteString(s.Text)
		}
	}
	// -f replaces only a tag of this checkout, which origin does not have; the push is without force.
	if _, err := m.git(ctx, m.repo, append(slices.Clone(tagger), "tag", "-f", "-a", "--cleanup=verbatim", "-m", "Reel "+version+"\n\n"+notes.String()+"\n", name, r.commit)...); err != nil {
		return fmt.Errorf("%s cannot be tagged: %w", name, err)
	}
	if _, err := m.git(ctx, m.repo, "push", "--no-follow-tags", "origin", "refs/tags/"+name); err != nil {
		// Another run may have been first, or this push went through and its answer was lost.
		if now, failed := m.sent(ctx); failed == nil && now[version] == r.commit {
			fmt.Fprintf(m.out, "Another run has tagged %s on %s meanwhile.\n", name, r.commit)
			return tell(r.commit)
		}
		return fmt.Errorf("origin did not take %s of %s: %w. A person who may change workflows can send this tag, or raise the number", name, r.commit, err)
	}
	if err := tell(r.commit); err != nil {
		return err
	}
	fmt.Fprintf(m.out, "%s is released, on %s. `make stable` builds it on a Mac.\n", name, r.commit)
	return nil
}

// sent are the releases origin has a tag for, each with the commit of its tag. The tags of the
// checkout are not asked: one that was never sent would hide that the number has no release.
func (m maker) sent(ctx context.Context) (map[string]string, error) {
	said, err := m.git(ctx, m.repo, "ls-remote", "--tags", "origin")
	if err != nil {
		return nil, fmt.Errorf("the tags of origin cannot be read: %w", err)
	}
	out := map[string]string{}
	// An annotated tag has two lines: its object, then, with "^{}", the commit.
	for line := range strings.SplitSeq(said, "\n") {
		object, ref, _ := strings.Cut(line, "\t")
		name, peeled := strings.CutSuffix(strings.TrimPrefix(ref, "refs/tags/"), "^{}")
		if version, ok := release.Of(name); ok && (peeled || out[version] == "") {
			out[version] = object
		}
	}
	return out, nil
}

// raise is the commit of main's first-parent line that raised VERSION to version, which checked
// holds. Not the newest change of the file: a changed line end is no raise.
func (m maker) raise(ctx context.Context, checked, version string) (string, error) {
	said, err := m.git(ctx, m.repo, "log", "--first-parent", "--format=%H", checked, "--", "VERSION")
	if err != nil {
		return "", err
	}
	raised := checked
	for _, commit := range strings.Fields(said) {
		there, err := m.git(ctx, m.repo, "ls-tree", "--name-only", commit, "--", "VERSION")
		if err != nil {
			return "", err
		}
		if there == "" {
			break
		}
		held, err := m.git(ctx, m.repo, "show", commit+":VERSION")
		if err != nil {
			return "", fmt.Errorf("VERSION of %s cannot be read: %w", commit, err)
		}
		if held != version {
			break
		}
		raised = commit
	}
	return raised, nil
}
