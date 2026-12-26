package main

// A release is a commit that was the tip of origin's main, carries the tag "vX.Y.Z", holds X.Y.Z in
// VERSION and says in CHANGELOG.md what it brings. All of it is read from origin. "make stable" takes
// the newest one; "make release" helps a person put the tag and decides nothing by itself.

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"golang.org/x/term"

	"github.com/fapost-reel/reel/adapters/builds/local"
	"github.com/fapost-reel/reel/domain/builds"
	"github.com/fapost-reel/reel/domain/release"
)

// terminal asks at in, and refuses where no person can be typing there.
func terminal(in *os.File, out io.Writer) func(string) (string, error) {
	return func(prompt string) (string, error) {
		if !term.IsTerminal(int(in.Fd())) {
			return "", errors.New("there is no terminal to type the number in: `make release` is for a person")
		}
		fmt.Fprint(out, prompt)
		line, err := bufio.NewReader(in).ReadString('\n')
		return strings.TrimSpace(line), err
	}
}

// released is a commit of origin's main that may be released.
type released struct {
	commit, version string
	at              time.Time
	// news are the sections of the change log up to its number.
	news []release.Section
}

// access has git take the access of this clone's own account, never of the one gh has active on the Mac.
func (m maker) access() []string {
	helper := "!cd '" + strings.ReplaceAll(m.repo, "'", `'\''`) + "' && .ai/scripts/jig gh auth git-credential"
	return []string{"-c", "credential.helper=", "-c", "credential.helper=" + helper}
}

// clone makes a clone of origin's main in work. A release is read in its whole history, and with the
// access its tag is sent with.
func (m maker) clone(ctx context.Context, work string, history bool) (string, error) {
	origin, err := m.run(ctx, m.repo, nil, "git", "remote", "get-url", "origin")
	if err != nil {
		return "", fmt.Errorf("the address of origin cannot be read: %w", err)
	}
	clone := filepath.Join(work, "reel")
	args := []string{"clone", "--quiet", "--branch", "main"}
	if history {
		args = append(args, m.access()...)
	} else {
		args = append(args, "--depth", "1")
	}
	if _, err := m.run(ctx, work, nil, "git", append(args, strings.TrimSpace(string(origin)), clone)...); err != nil {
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
		return released{}, errors.New("Reel has no release yet, so nothing was built. A Reel built with `make build` works as before; the first release is made with `make release`.")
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

// cut tags a commit of origin's main as a release, after the person typed its number. commit is ""
// for the tip.
func (m maker) cut(ctx context.Context, commit string) error {
	work, err := os.MkdirTemp("", "reel-release")
	if err != nil {
		return err
	}
	defer os.RemoveAll(work)
	clone, err := m.clone(ctx, work, true)
	if err != nil {
		return err
	}
	if commit == "" {
		commit = "origin/main"
	}
	full, err := m.git(ctx, clone, "rev-parse", "--verify", "--end-of-options", commit+"^{commit}")
	if err != nil {
		return fmt.Errorf("origin has no commit %s: %w", commit, err)
	}
	r, err := m.releasable(ctx, clone, full)
	if err != nil {
		return fmt.Errorf("this cannot be released: %w", err)
	}
	tagged, err := m.tags(ctx, clone)
	if err != nil {
		return err
	}
	if last := highest(tagged); last != "" && !release.Later(last, r.version) {
		return fmt.Errorf("v%s is released already, so VERSION has to be raised past it: it holds %s", last, r.version)
	}
	if m.github(ctx, r.commit) != builds.Passed {
		return fmt.Errorf("the checks of %s on GitHub are not known to have passed: a release waits for the check “%s”", r.commit, check)
	}

	// What was merged after the number was raised is released too, and the notes may not tell it.
	raised, err := m.git(ctx, clone, "log", "--first-parent", "-1", "--format=%H", r.commit, "--", "VERSION")
	if err != nil {
		return err
	}
	later, err := m.git(ctx, clone, "log", "--first-parent", "--format=  %s", raised+".."+r.commit)
	if err != nil {
		return err
	}
	var notes strings.Builder
	for _, s := range r.news {
		if s.Version == r.version {
			notes.WriteString(s.Text)
		}
	}
	fmt.Fprintf(m.out, "Release %s of the commit %s\n\n%s\n\n", r.version, r.commit, notes.String())
	if later != "" {
		fmt.Fprintf(m.out, "Merged after the number was raised, and so perhaps not in these notes:\n  %s\n\n", later)
	}
	typed, err := m.ask("Type the number to tag it and send the tag to origin: ")
	if err != nil {
		return fmt.Errorf("nothing was tagged: %w", err)
	}
	if typed != r.version {
		return fmt.Errorf("nothing was tagged: %q was typed, not %s", typed, r.version)
	}

	tag := "v" + r.version
	var as []string
	for _, key := range []string{"user.name", "user.email"} {
		if value, err := m.git(ctx, m.repo, "config", "--get", key); err == nil && value != "" {
			as = append(as, "-c", key+"="+value)
		}
	}
	if _, err := m.git(ctx, clone, append(as, "tag", "-a", "--cleanup=verbatim", "-m", "Reel "+r.version+"\n\n"+notes.String()+"\n", tag, r.commit)...); err != nil {
		return fmt.Errorf("%s cannot be tagged: %w", tag, err)
	}
	if _, err := m.git(ctx, clone, append(m.access(), "push", "origin", "refs/tags/"+tag)...); err != nil {
		return fmt.Errorf("origin did not confirm %s: %w. Look with `git ls-remote --tags origin` whether it is there: if so, it is released", tag, err)
	}
	fmt.Fprintf(m.out, "%s is released. `make stable` builds it on this Mac.\n", tag)
	return nil
}
