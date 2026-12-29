package ship

import (
	"context"
	"errors"
	"io/fs"
	"maps"
	"net/http"
	"net/http/cgi"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	projectgit "github.com/fapost-reel/reel/adapters/project/git"
	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/forge"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/reach"
)

// copying is a world whose runtime keeps copies of the default branch.
func copying(t *testing.T) (*world, projectgit.Copies) {
	t.Helper()
	w := newWorld(t)
	copies := projectgit.Copies{Dir: filepath.Join(w.ship.Data, "bases")}
	w.ship.Copies = copies
	return w, copies
}

// advance puts a commit of somebody else's on the default branch of the forge, in a new file.
func advance(w *world, name string) string {
	w.t.Helper()
	theirs := filepath.Join(w.t.TempDir(), "theirs")
	git(w.t, w.person, "clone", "-q", w.origin, theirs)
	write(w.t, theirs, name, name+" content\n")
	git(w.t, theirs, "add", "-A")
	git(w.t, theirs, "commit", "-qm", name)
	git(w.t, theirs, "push", "-q", "origin", "main")
	return git(w.t, theirs, "rev-parse", "HEAD")
}

func fetched(t *testing.T, w *world) string {
	t.Helper()
	sha, err := w.ship.Fresh(context.Background(), w.person, "ada")
	if err != nil {
		t.Fatal(err)
	}
	return sha
}

func has(dir, commit string) bool {
	_, err := tryGit(dir, "", "cat-file", "-e", commit+"^{commit}")
	return err == nil
}

// whole fails unless every object the refs of the repository lead to is there.
func whole(t *testing.T, dir string) {
	t.Helper()
	git(t, dir, "fsck", "--connectivity-only")
}

func held(t *testing.T, w *world, commit, where string) {
	t.Helper()
	got, err := w.ship.Holding(context.Background(), w.person, commit)
	if err != nil || got != where {
		t.Errorf("%s is held by %q, %v; want %q", commit, got, err, where)
	}
}

func TestThePersonsRepositoryIsLeftAlone(t *testing.T) {
	t.Parallel()
	w, copies := copying(t)
	advance(w, "one.txt")
	before := files(t, w.person)

	first := fetched(t, w)
	second := advance(w, "two.txt")
	if got := fetched(t, w); got != second || got == first {
		t.Fatalf("fresh gave %s after %s, the forge holds %s", got, first, second)
	}
	copy := copies.Of(w.person)
	held(t, w, second, copy)
	held(t, w, w.base, w.person)
	whole(t, copy)
	if !maps.Equal(files(t, w.person), before) {
		t.Error("the person's checkout or its .git changed")
	}
	if has(w.person, second) {
		t.Error("the person's repository has the fetched commit")
	}

	// A repository of Reel's own, closed to others, with no working files and no automatic cleanup.
	if info, err := os.Stat(copy); err != nil || info.Mode().Perm() != 0o700 {
		t.Errorf("the copy is %v, %v", info.Mode(), err)
	}
	if entries, err := os.ReadDir(copy); err != nil || len(entries) != 1 || entries[0].Name() != ".git" {
		t.Errorf("the copy holds %v, %v", entries, err)
	}
	if got := git(t, copy, "config", "--get", "gc.auto"); got != "0" {
		t.Errorf("gc.auto is %q", got)
	}
	for _, name := range []string{"FETCH_HEAD", "hooks"} {
		if _, err := os.Lstat(filepath.Join(copy, ".git", name)); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("the copy has %s", name)
		}
	}
}

func TestABrokenFetchLeavesTheCopyWhole(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	w, copies := copying(t)
	advance(w, "before.txt")
	first := fetched(t, w)
	copy := copies.Of(w.person)

	// The forge names the new commit and then cannot send all of it.
	second := advance(w, "big.txt")
	blob := git(t, w.origin, "rev-parse", second+":big.txt")
	object := filepath.Join(w.origin, "objects", blob[:2], blob[2:])
	content, err := os.ReadFile(object)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(object); err != nil {
		t.Fatal(err)
	}
	if sha, err := w.ship.Fresh(ctx, w.person, "ada"); err == nil || sha != "" || executors.FailureOf(err).Kind != executors.Network {
		t.Fatalf("a fetch that fails half way gave %q, %v", sha, err)
	}
	held(t, w, first, copy)
	whole(t, copy)

	// What an interrupted fetch leaves does not stand in the way of the next one.
	leftovers := []string{filepath.Join(copy, ".git", "refs", "heads", "default.lock"), filepath.Join(copy, ".git", "objects", "pack", "tmp_pack_left")}
	for _, path := range leftovers {
		write(t, filepath.Dir(path), filepath.Base(path), "half")
	}
	if err := os.WriteFile(object, content, 0o600); err != nil {
		t.Fatal(err)
	}
	if got := fetched(t, w); got != second {
		t.Fatalf("fresh gave %s, want %s", got, second)
	}
	for _, path := range leftovers {
		if _, err := os.Lstat(path); err == nil {
			t.Errorf("%s stayed", path)
		}
	}
	held(t, w, first, copy)

	// A copy that is damaged, or gone, is made anew.
	for name, damage := range map[string]func() error{
		"no objects": func() error { return os.RemoveAll(filepath.Join(copy, ".git", "objects")) },
		"no HEAD":    func() error { return os.WriteFile(filepath.Join(copy, ".git", "HEAD"), []byte("garbage"), 0o600) },
		"no .git":    func() error { return os.RemoveAll(filepath.Join(copy, ".git")) },
		"gone":       func() error { return os.RemoveAll(copy) },
	} {
		if err := damage(); err != nil {
			t.Fatal(err)
		}
		if _, err := w.ship.Holding(ctx, w.person, second); !errors.Is(err, nodes.ErrNotFound) {
			t.Errorf("%s: holding a commit of a damaged copy: %v", name, err)
		}
		if got := fetched(t, w); got != second {
			t.Fatalf("%s: fresh gave %s", name, got)
		}
		whole(t, copy)
	}
	if left, err := os.ReadDir(copies.Dir); err != nil || len(left) != 1 {
		t.Errorf("beside the copy: %v, %v", left, err)
	}

	// Each failure says what kind it is, and none gives an older commit.
	w.forge.address = "/nowhere.git"
	if sha, err := w.ship.Fresh(ctx, w.person, "ada"); sha != "" || executors.FailureOf(err).Kind != executors.Network {
		t.Errorf("out of reach: %q, %v", sha, err)
	}
	held(t, w, second, copy)
	w.forge.address = w.origin
	w.ship.bound = time.Nanosecond
	if sha, err := w.ship.Fresh(ctx, w.person, "ada"); sha != "" || executors.FailureOf(err).Kind != executors.Timeout {
		t.Errorf("out of time: %q, %v", sha, err)
	}
	w.ship.bound = 0
	git(t, w.origin, "update-ref", "-d", "refs/heads/main")
	if sha, err := w.ship.Fresh(ctx, w.person, "ada"); sha != "" || executors.FailureOf(err).Kind != executors.Configuration {
		t.Errorf("no default branch: %q, %v", sha, err)
	}
	w.forge.accounts = nil
	if sha, err := w.ship.Fresh(ctx, w.person, ""); sha != "" || executors.FailureOf(err).Kind != executors.Authentication {
		t.Errorf("no account: %q, %v", sha, err)
	}
}

// locked is a forge that asks for a token and takes it from a helper, as GitHub does from gh.
type locked struct {
	*fakeForge
	settings []string
}

func (f locked) Remote(forge.Repository, string) (string, []string) { return f.address, f.settings }

func TestTheCopyHoldsNoToken(t *testing.T) {
	t.Setenv("NO_PROXY", "127.0.0.1")
	t.Setenv("no_proxy", "127.0.0.1")
	const token = "gho_0123456789abcdefghijklmnopqrstuvwxyz"
	ctx := context.Background()
	w, _ := copying(t)

	backend := &cgi.Handler{Path: filepath.Join(git(t, w.person, "--exec-path"), "git-http-backend"),
		Env: []string{"GIT_PROJECT_ROOT=" + filepath.Dir(w.origin), "GIT_HTTP_EXPORT_ALL=1", "PATH=" + os.Getenv("PATH"),
			"GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=/dev/null"}}
	var let, broken atomic.Bool
	server := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		switch _, given, ok := r.BasicAuth(); {
		case !ok:
			rw.Header().Set("WWW-Authenticate", `Basic realm="git"`)
			rw.WriteHeader(http.StatusUnauthorized)
		case given != token:
			rw.WriteHeader(http.StatusForbidden)
		case broken.Load() && strings.HasSuffix(r.URL.Path, "git-upload-pack"):
			rw.WriteHeader(http.StatusInternalServerError)
		default:
			let.Store(true)
			backend.ServeHTTP(rw, r)
		}
	}))
	defer server.Close()
	keep := filepath.Join(t.TempDir(), "token")
	write(t, filepath.Dir(keep), "token", token)
	w.forge.address = server.URL + "/" + filepath.Base(w.origin)
	w.ship.Forge = locked{w.forge, []string{"-c", "credential.helper=", "-c",
		`credential.helper=!f() { test "$1" = get || return 0; echo username=ada; echo "password=$(cat '` + keep + `')"; }; f`}}

	clean := func(err error) {
		t.Helper()
		if err != nil && strings.Contains(err.Error(), token) {
			t.Errorf("the token is in the error: %v", err)
		}
		for name, content := range files(t, w.ship.Data) {
			if strings.Contains(content, token) {
				t.Errorf("the token is in %s", name)
			}
		}
	}
	fetched(t, w)
	if !let.Load() {
		t.Fatal("the forge was never given the token")
	}
	clean(nil)

	advance(w, "one.txt")
	broken.Store(true)
	_, err := w.ship.Fresh(ctx, w.person, "ada")
	if err == nil {
		t.Fatal("a broken answer is no failure")
	}
	clean(err)

	write(t, filepath.Dir(keep), "token", token+"-old")
	_, err = w.ship.Fresh(ctx, w.person, "ada")
	if err == nil || executors.FailureOf(err).Kind != executors.Authentication {
		t.Fatalf("a token that is not taken: %v", err)
	}
	clean(err)
}

func TestABaseOnlyTheCopyHolds(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	// onlyCopy is a world whose run starts from a commit the person has not fetched.
	onlyCopy := func(t *testing.T) (*world, projectgit.Copies, executors.Request) {
		t.Helper()
		w, copies := copying(t)
		advance(w, "theirs.txt")
		sha := fetched(t, w)
		if has(w.person, sha) {
			t.Fatal("the person has the commit already")
		}
		git(t, w.node, "fetch", "-q", w.origin, "main")
		git(t, w.node, "checkout", "-q", sha)
		w.base = sha
		return w, copies, w.simple()
	}

	t.Run("the process and the knowledge", func(t *testing.T) {
		t.Parallel()
		w, copies, _ := onlyCopy(t)
		source := projectgit.Source{Copies: copies}
		if _, err := source.Process(ctx, w.person, w.base); err != nil {
			t.Error(err)
		}
		if got, err := source.Knowledge(ctx, w.person, w.base); err != nil || len(got.Docs) == 0 {
			t.Errorf("%v, %v", got, err)
		}
		if _, err := (projectgit.Source{}).Process(ctx, w.person, w.base); !errors.Is(err, nodes.ErrNotFound) {
			t.Errorf("without a copy: %v", err)
		}
		if _, err := source.Process(ctx, w.person, strings.Repeat("9", 40)); !errors.Is(err, nodes.ErrNotFound) {
			t.Errorf("a commit nobody has: %v", err)
		}
	})

	t.Run("a preview and a pull request", func(t *testing.T) {
		t.Parallel()
		w, _, req := onlyCopy(t)
		before := dotGit(t, w)
		if shown, err := w.ship.Preview(ctx, req); err != nil || shown.Commit == "" {
			t.Fatalf("%+v, %v", shown, err)
		}
		result, _ := run(t, w.ship, req)
		pr := completed(t, result)
		if got := git(t, w.origin, "log", "-1", "--format=%P", pr.Commit); got != w.base {
			t.Errorf("the parent is %s", got)
		}
		unchanged(t, w, before)
	})

	t.Run("ready, with the branch moved on", func(t *testing.T) {
		t.Parallel()
		w, _, _ := onlyCopy(t)
		advance(w, "later.txt")
		if err := w.ship.Ready(ctx, w.person, "ada", w.base, reach.Merge); err != nil {
			t.Error(err)
		}
		if err := w.ship.Ready(ctx, w.person, "ada", unpushed(w), reach.Merge); !errors.Is(err, ErrNotOnForge) {
			t.Errorf("a commit of the person's own: %v", err)
		}
	})

	// The level is lowered while the run is under way: the branch goes into the person's repository.
	for name, shallow := range map[string]bool{"a branch in the person's repository": false, "a branch in a shallow one": true} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			w, _, req := onlyCopy(t)
			into := w.person
			if shallow {
				into = filepath.Join(t.TempDir(), "shallow")
				git(t, w.person, "clone", "-q", "--depth=1", "file://"+w.person, into)
				git(t, into, "config", "user.name", "Ada Person")
				git(t, into, "config", "user.email", "ada@example.invalid")
				git(t, into, "remote", "set-url", "origin", "git@github.com:owner/name.git")
				// The copy is by the project's path, so this one has its own.
				w.person = into
				fetched(t, w)
				req.Run.Repository = into
			}
			req.Run.Reach = reach.Commit
			result, _ := run(t, w.ship, req)
			pr := completed(t, result)
			if got := git(t, into, "rev-parse", branchRef); got != pr.Commit {
				t.Errorf("the branch holds %s", got)
			}
			whole(t, into)
			if got := git(t, into, "show", branchRef+":theirs.txt"); got != "theirs.txt content" {
				t.Errorf("the branch holds %q", got)
			}
		})
	}
}

// A base that the person's repository shows to be gone from the default branch is not taken for one of
// it because Reel's copy still has it there.
func TestAStaleCopyDoesNotOverruleTheForge(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	// rewritten replaces the default branch by one without the commit Reel fetched.
	rewritten := func(w *world) {
		other := filepath.Join(w.t.TempDir(), "other")
		git(w.t, w.person, "clone", "-q", w.origin, other)
		git(w.t, other, "reset", "-q", "--hard", w.base)
		git(w.t, other, "commit", "-q", "--allow-empty", "-m", "rewritten")
		git(w.t, other, "push", "-q", "-f", "origin", "main")
	}
	t.Run("the person has the new tip", func(t *testing.T) {
		t.Parallel()
		w, _ := copying(t)
		advance(w, "gone.txt")
		sha := fetched(t, w)
		rewritten(w)
		git(t, w.person, "fetch", "-q", w.origin, "+main:refs/remotes/origin/main")
		if err := w.ship.Ready(ctx, w.person, "ada", sha, reach.Merge); !errors.Is(err, ErrNotOnForge) {
			t.Errorf("%v", err)
		}
	})
	t.Run("origin is another repository since", func(t *testing.T) {
		t.Parallel()
		w, _ := copying(t)
		advance(w, "gone.txt")
		sha := fetched(t, w)
		other := filepath.Join(t.TempDir(), "other.git")
		git(t, w.person, "clone", "-q", "--bare", w.origin, other)
		// Its default branch holds a commit that neither of the two repositories has.
		git(t, other, "update-ref", "refs/heads/main", git(t, other, "commit-tree", w.base+"^{tree}", "-p", w.base, "-m", "elsewhere"))
		w.forge.address = other
		git(t, w.person, "remote", "set-url", "origin", "git@github.com:owner/other.git")
		if err := w.ship.Ready(ctx, w.person, "ada", sha, reach.Merge); !errors.Is(err, ErrNotOnForge) {
			t.Errorf("%v", err)
		}
	})
}

func TestACopyThatCannotGiveItsCommitIsGivenUp(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	w, copies := copying(t)
	advance(w, "lost.txt")
	sha := fetched(t, w)
	copy := copies.Of(w.person)
	mend := func() bool {
		t.Helper()
		mended, err := w.ship.Mend(ctx, w.person, sha)
		if err != nil {
			t.Fatal(err)
		}
		return mended
	}
	if mend() {
		t.Fatal("a whole copy was given up")
	}
	blob := git(t, w.origin, "rev-parse", sha+":lost.txt")
	if err := os.Remove(filepath.Join(copy, ".git", "objects", blob[:2], blob[2:])); err != nil {
		t.Fatal(err)
	}
	// An up-to-date fetch does not notice.
	if got := fetched(t, w); got != sha {
		t.Fatal(got)
	}
	if !mend() {
		t.Fatal("a copy without a blob was kept")
	}
	if got := fetched(t, w); got != sha {
		t.Fatal(got)
	}
	whole(t, copy)
}

// What cannot be read is not the same as what is not there.
func TestACopyThatCannotBeReadIsNotAMissingCommit(t *testing.T) {
	t.Parallel()
	w, copies := copying(t)
	advance(w, "one.txt")
	sha := fetched(t, w)
	copy := copies.Of(w.person)
	if err := os.Chmod(copy, 0); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(copy, 0o700)
	if _, err := w.ship.Holding(context.Background(), w.person, sha); err == nil || errors.Is(err, nodes.ErrNotFound) {
		t.Errorf("%v", err)
	}
}

// packs takes the right to read the packs of a repository, and gives it back with the test.
func packs(t *testing.T, repository string) []string {
	t.Helper()
	git(t, repository, "repack", "-adq")
	list, err := filepath.Glob(filepath.Join(repository, ".git", "objects", "pack", "*.pack"))
	if err != nil || len(list) == 0 {
		t.Fatal(list, err)
	}
	for _, path := range list {
		if err := os.Chmod(path, 0); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod(path, 0o444) })
	}
	return list
}

// git says of a pack it cannot read only that the commit is not there.
func TestAPackThatCannotBeReadIsNotAMissingCommit(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	holding := func(t *testing.T, w *world, commit string) {
		t.Helper()
		if _, err := w.ship.Holding(ctx, w.person, commit); err == nil || errors.Is(err, nodes.ErrNotFound) {
			t.Errorf("%v", err)
		}
	}
	t.Run("the person's", func(t *testing.T) {
		t.Parallel()
		w, _ := copying(t)
		fetched(t, w)
		mine := unpushed(w)
		packs(t, w.person)
		holding(t, w, mine)
		// What the copy has as well is still had from there.
		if got, err := w.ship.Holding(ctx, w.person, w.base); err != nil || got == w.person {
			t.Errorf("%q, %v", got, err)
		}
	})
	// Of one that is damaged git says so, in the language of the system unless it is told another.
	t.Run("a damaged one", func(t *testing.T) {
		t.Parallel()
		w, _ := copying(t)
		fetched(t, w)
		mine := unpushed(w)
		for _, path := range packs(t, w.person) {
			if err := errors.Join(os.Chmod(path, 0o600), os.WriteFile(path, []byte("no pack"), 0o600)); err != nil {
				t.Fatal(err)
			}
		}
		holding(t, w, mine)
	})
	t.Run("the copy's", func(t *testing.T) {
		t.Parallel()
		w, copies := copying(t)
		advance(w, "one.txt")
		sha := fetched(t, w)
		list := packs(t, copies.Of(w.person))
		holding(t, w, sha)
		// Unreadable is no damage: the copy is not given up.
		if got, err := w.ship.Fresh(ctx, w.person, "ada"); err == nil {
			t.Errorf("fresh gave %s", got)
		}
		if mended, err := w.ship.Mend(ctx, w.person, sha); mended || err == nil {
			t.Errorf("mended %t, %v", mended, err)
		}
		for _, path := range list {
			if _, err := os.Lstat(path); err != nil {
				t.Errorf("the pack is gone: %v", err)
			}
		}
	})
}

// A git that was killed has answered nothing.
func TestAKilledGitKeepsTheCopy(t *testing.T) {
	ctx := context.Background()
	w, _ := copying(t)
	advance(w, "one.txt")
	sha := fetched(t, w)
	real, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	script := "#!/bin/sh\ncase \"$*\" in *--verify-objects*) kill -9 $$;; esac\nexec '" + real + "' \"$@\"\n"
	if err := os.WriteFile(filepath.Join(dir, "git"), []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	if mended, err := w.ship.Mend(ctx, w.person, sha); mended || err == nil {
		t.Errorf("mended %t, %v", mended, err)
	}
}

// A fetch waits for another one of the same copy no longer than its own context: a first download
// takes minutes, and a page that reads the default branch has a minute for it.
func TestAFetchWaitsForAnotherNoLongerThanItsContext(t *testing.T) {
	t.Parallel()
	w, copies := copying(t)
	release, err := w.ship.hold(context.Background(), copies.Of(w.person))
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	done := make(chan error, 1)
	go func() {
		_, err := w.ship.Fresh(ctx, w.person, "ada")
		done <- err
	}()
	select {
	case err := <-done:
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Error(err)
		}
	case <-time.After(30 * time.Second):
		t.Error("the fetch waits past its context")
	}
}

// What the copy holds is said without a word to the forge, and only while it is of the repository the project has now.
func TestTheBranchAsReelFetchedItLast(t *testing.T) {
	t.Parallel()
	w, _ := copying(t)
	last := func() string {
		t.Helper()
		sha, err := w.ship.Fetched(context.Background(), w.person)
		if err != nil {
			t.Fatal(err)
		}
		return sha
	}
	if got := last(); got != "" {
		t.Errorf("with no copy: %s", got)
	}
	first := fetched(t, w)
	advance(w, "one.txt")
	if got := last(); got != first {
		t.Errorf("the copy holds %s, not %s", first, got)
	}
	git(t, w.person, "remote", "set-url", "origin", "https://github.com/owner/other.git")
	if got := last(); got != "" {
		t.Errorf("of another repository: %s", got)
	}
	git(t, w.person, "remote", "remove", "origin")
	if got := last(); got != "" {
		t.Errorf("without an origin: %s", got)
	}
}
