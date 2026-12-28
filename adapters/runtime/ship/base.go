package ship

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/forge"
)

// Copies says where Reel keeps its copy of a project's default branch and which repository has a
// commit.
type Copies interface {
	Of(root string) string
	// Readable fails when what the repository at dir stores cannot be read.
	Readable(dir, commit string) error
	Holding(ctx context.Context, root, commit string) (string, error)
}

// copyRef is the one ref of a copy: the default branch as the forge gave it last, whatever its name
// is there.
const copyRef = "refs/heads/default"

// fromKey is the setting of a copy that says which repository and branch copyRef is of, by names
// that hold no secret.
const fromKey = "reel.from"

// fetchedKey is the setting of a copy that says when what copyRef holds was asked of the forge.
const fetchedKey = "reel.fetched"

func fetchedFrom(repository forge.Repository, branch string) string {
	return repository.Host + "/" + repository.Owner + "/" + repository.Name + " " + branch
}

// Holding is the repository that has the commit: the checkout at root or Reel's copy of it.
func (r *Runtime) Holding(ctx context.Context, root, commit string) (string, error) {
	if r.Copies == nil {
		return root, nil
	}
	return r.Copies.Holding(ctx, root, commit)
}

// Mend reads all that stands on the commit in Reel's copy, and gives the copy up when something of it
// is missing or damaged: the next Fresh then makes it anew. It says whether it did. An up-to-date
// fetch does not notice such damage, and reading it all is for when something has failed.
func (r *Runtime) Mend(ctx context.Context, root, commit string) (bool, error) {
	if r.Copies == nil || !fullCommit.MatchString(commit) {
		return false, nil
	}
	git, err := program()
	if err != nil {
		return false, err
	}
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	dir := r.Copies.Of(root)
	release, err := r.hold(ctx, dir)
	if err != nil {
		return false, err
	}
	defer release()
	if _, err := os.Stat(filepath.Join(dir, ".git")); err != nil {
		return false, nil
	}
	sound, err := r.intact(ctx, git, dir, commit, "rev-list", "--objects", "--verify-objects", "--quiet", commit)
	if err != nil || sound {
		return false, err
	}
	// The ref is what a copy is judged by: without it the next one is made beside this one.
	if _, err := ofReel(git, dir).run(ctx, nil, "update-ref", "-d", copyRef); err != nil {
		return false, refuse(executors.Configuration, "%w", err)
	}
	return true, nil
}

// hold takes the copy at dir for this one caller until release is called. It waits no longer than
// ctx: another caller may be at a download of many minutes.
func (r *Runtime) hold(ctx context.Context, dir string) (release func(), err error) {
	held, _ := r.fetching.LoadOrStore(dir, make(chan struct{}, 1))
	lock := held.(chan struct{})
	select {
	case lock <- struct{}{}:
		return func() { <-lock }, nil
	case <-ctx.Done():
		return nil, fmt.Errorf("another fetch of the copy is under way: %w", ctx.Err())
	}
}

// Fresh fetches the default branch of the project's origin into Reel's copy and returns the commit
// the forge gave in this call, or an error: never an older one. The checkout at root is read for
// where its origin is, and nothing is written there.
func (r *Runtime) Fresh(ctx context.Context, root, account string) (string, error) {
	if r.Forge == nil || r.Copies == nil || !filepath.IsAbs(r.Data) {
		return "", refuse(executors.Configuration, "the runtime has no forge or keeps no copies")
	}
	if err := checkout(root); err != nil {
		return "", err
	}
	git, err := program()
	if err != nil {
		return "", err
	}
	bound := r.bound
	if bound == 0 {
		bound = limit
	}
	ctx, cancel := context.WithTimeout(ctx, bound)
	defer cancel()
	sha, err := r.fresh(ctx, git, root, account)
	// Whatever was under way when the time ran out says less than that.
	if err != nil && errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return "", refuse(executors.Timeout, "the default branch was not fetched in %s: %w", bound, err)
	}
	return sha, err
}

func (r *Runtime) fresh(ctx context.Context, git, root, account string) (string, error) {
	repository, account, branch, err := r.target(ctx, git, root, account)
	if err != nil {
		return "", err
	}
	there := r.remote(git, "/", repository, account)
	tip, err := there.head(ctx, branch)
	if err != nil {
		return "", err
	}
	if tip == "" {
		return "", refuse(executors.Configuration, "%w: there is no branch %s there; push it first", ErrNotOnForge, branch)
	}

	dir := r.Copies.Of(root)
	// One fetch at a time writes a copy, so what is in the way of one was left by another that ended.
	release, err := r.hold(ctx, dir)
	if err != nil {
		return "", err
	}
	defer release()
	from := fetchedFrom(repository, branch)

	sound, err := r.intact(ctx, git, dir, "", "cat-file", "-e", copyRef+"^{tree}")
	if err != nil {
		return "", err
	}
	if sound {
		sweep(dir)
		sha, err := fetch(ctx, there, dir, branch, from)
		if err == nil {
			return sha, nil
		}
		// The forge answered a moment ago. Only a copy that lacks something is given up.
		if sound, checked := r.intact(ctx, git, dir, "", "fsck", "--connectivity-only", "--no-dangling"); checked != nil || sound {
			return "", err
		}
	}
	return anew(ctx, there, dir, branch, from, tip)
}

// intact reports whether the copy has its .git and passes the check, which reads the commit when one
// is named. Only git's own answer says that a copy is damaged: a git that was ended or did not run,
// and a file it may not read, are an error that says nothing about the copy.
func (r *Runtime) intact(ctx context.Context, git, dir, commit string, check ...string) (bool, error) {
	// Named outright: without its .git, git would look in the folders above.
	gitDir := filepath.Join(dir, ".git")
	if _, err := os.Stat(gitDir); errors.Is(err, fs.ErrNotExist) {
		return false, nil
	} else if err != nil {
		return false, refuse(executors.Configuration, "%w", err)
	}
	_, err := ofReel(git, dir).run(ctx, nil, check...)
	var exit *exec.ExitError
	switch {
	case err == nil:
		return true, nil
	case ctx.Err() != nil || !errors.As(err, &exit) || exit.ExitCode() < 0 || strings.Contains(err.Error(), "Permission denied"):
		return false, refuse(executors.Configuration, "%w", err)
	}
	if unread := r.Copies.Readable(dir, commit); unread != nil {
		return false, refuse(executors.Configuration, "Reel's copy cannot be read: %w", unread)
	}
	return false, nil
}

// sweep removes what an interrupted fetch leaves in a copy. A lock left behind would stop every
// fetch after it.
func sweep(dir string) {
	_ = filepath.WalkDir(filepath.Join(dir, ".git"), func(path string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() && (strings.HasSuffix(d.Name(), ".lock") || strings.HasSuffix(d.Name(), ".keep") || strings.HasPrefix(d.Name(), "tmp_")) {
			_ = os.Remove(path)
		}
		return nil
	})
}

// fetch brings the branch with its history into the copy and returns its commit. No tag, submodule or
// hook comes with it, and no setting of git's but the copy's own is read. from is kept beside it.
func fetch(ctx context.Context, there remote, dir, branch, from string) (string, error) {
	mine := ofReel(there.program, dir)
	record := func(key, value string) error {
		if _, err := mine.run(ctx, nil, "config", key, value); err != nil {
			return refuse(executors.Configuration, "%w", err)
		}
		return nil
	}
	// What it said of another ref is taken back before the ref moves: a stop in between leaves none.
	if said, err := mine.text(ctx, "config", "--get", fromKey); err == nil && said != from {
		if err := record(fromKey, ""); err != nil {
			return "", err
		}
	}
	g, args := there.git("fetch", "-q", "--no-tags", "--no-recurse-submodules", "--no-write-fetch-head",
		there.address, "+refs/heads/"+branch+":"+copyRef)
	g.args = append(slices.Clip(g.args), "--git-dir="+filepath.Join(dir, ".git"))
	asked := time.Now()
	if _, err := g.run(ctx, nil, args...); err != nil {
		return "", there.explained(err)
	}
	if err := record(fromKey, from); err != nil {
		return "", err
	}
	if err := record(fetchedKey, asked.UTC().Format(time.RFC3339)); err != nil {
		return "", err
	}
	sha, err := mine.text(ctx, "rev-parse", "--verify", copyRef+"^{commit}")
	if err != nil {
		return "", refuse(executors.Configuration, "%w", err)
	}
	return sha, nil
}

// anew makes the copy beside its place and moves it there once it is whole, so that a fetch that
// fails half way leaves what was. tip tells the form of the forge's hashes.
func anew(ctx context.Context, there remote, dir, branch, from, tip string) (string, error) {
	fail := func(err error) (string, error) { return "", refuse(executors.Configuration, "%w", err) }
	parent := filepath.Dir(dir)
	if err := os.MkdirAll(parent, 0o700); err != nil {
		return fail(err)
	}
	// What a daemon that was killed left of an earlier try. Read and compared, not globbed: a path may
	// hold what a pattern takes for its own.
	beside, err := os.ReadDir(parent)
	if err != nil {
		return fail(err)
	}
	for _, e := range beside {
		if strings.HasPrefix(e.Name(), filepath.Base(dir)+".") {
			if err := os.RemoveAll(filepath.Join(parent, e.Name())); err != nil {
				return fail(err)
			}
		}
	}
	made, err := os.MkdirTemp(parent, filepath.Base(dir)+".new-")
	if err != nil {
		return fail(err)
	}
	// Gone once it is in place.
	defer os.RemoveAll(made)
	format := "sha1"
	if len(tip) == 64 {
		format = "sha256"
	}
	// An empty template: no hooks.
	mine := repo{program: there.program, dir: made, env: isolated(os.DevNull)}
	if _, err := mine.run(ctx, nil, "init", "-q", "--template=", "--object-format="+format, made); err != nil {
		return fail(err)
	}
	mine.args = []string{"--git-dir=" + filepath.Join(made, ".git")}
	// Runs stand on old commits, so nothing tidies them away.
	for _, setting := range [][2]string{{"gc.auto", "0"}, {"maintenance.auto", "false"}} {
		if _, err := mine.run(ctx, nil, "config", setting[0], setting[1]); err != nil {
			return fail(err)
		}
	}
	sha, err := fetch(ctx, there, made, branch, from)
	if err != nil {
		return "", err
	}
	if _, err := os.Lstat(dir); err == nil {
		if err := os.Rename(dir, made+"-old"); err != nil {
			return fail(err)
		}
		defer os.RemoveAll(made + "-old")
	}
	if err := os.Rename(made, dir); err != nil {
		return fail(err)
	}
	return sha, nil
}

// shared are the commits of base's history that the repository into has on its refs, as exclusions
// for a pack: what is there with all it leads to. Where that cannot be told, nothing is excluded and
// all is sent. A shallow repository has its commits without their history, so it gets all too.
func shared(ctx context.Context, bare, into repo, root, base string) []string {
	if _, err := os.Lstat(filepath.Join(root, ".git", "shallow")); !errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	history, err := bare.run(ctx, nil, "rev-list", base)
	if err != nil {
		return nil
	}
	theirs, err := into.run(ctx, nil, "rev-list", "--all")
	if err != nil {
		return nil
	}
	wanted := map[string]bool{}
	for commit := range strings.FieldsSeq(string(history)) {
		wanted[commit] = true
	}
	var excluded []string
	for commit := range strings.FieldsSeq(string(theirs)) {
		if wanted[commit] {
			excluded = append(excluded, "^"+commit)
		}
	}
	return excluded
}
