package ship

import (
	"context"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/reach"
)

const branchRef = "refs/heads/" + branch

// local is a run that ends at a commit, in a project with no origin and with no forge at all.
func local(t *testing.T) (*world, executors.Request) {
	t.Helper()
	w := newWorld(t)
	git(t, w.person, "remote", "remove", "origin")
	w.ship.Forge = nil
	req := w.simple()
	req.Run.Reach = reach.Commit
	return w, req
}

// onlyAdded fails unless .git differs from before by new objects, the run's ref and its reflog alone.
func onlyAdded(t *testing.T, w *world, before map[string]string) {
	t.Helper()
	after := files(t, filepath.Join(w.person, ".git"))
	for name, content := range before {
		if got, ok := after[name]; !ok || got != content {
			t.Errorf("%s was changed or removed", name)
		}
	}
	for name := range after {
		if _, ok := before[name]; ok || strings.HasPrefix(name, "objects/") || name == branchRef || name == "logs/"+branchRef {
			continue
		}
		t.Errorf("%s was added", name)
	}
}

// outside is every file of the checkout but its .git.
func outside(t *testing.T, w *world) map[string]string {
	t.Helper()
	all := files(t, w.person)
	maps.DeleteFunc(all, func(name, _ string) bool { return strings.HasPrefix(name, ".git/") })
	return all
}

func unchanged(t *testing.T, w *world, before map[string]string) {
	t.Helper()
	if !maps.Equal(files(t, filepath.Join(w.person, ".git")), before) {
		t.Error(".git changed")
	}
}

func dotGit(t *testing.T, w *world) map[string]string {
	t.Helper()
	return files(t, filepath.Join(w.person, ".git"))
}

func TestACommitOnlyAddsABranch(t *testing.T) {
	// Not parallel: one part sets variables of the process.
	for name, setup := range map[string]func(*world){
		"loose refs":  func(*world) {},
		"packed refs": func(w *world) { git(w.t, w.person, "pack-refs", "--all") },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			w, req := local(t)
			setup(w)
			want := treeOf(t, req.Inputs[2].Content)
			before, around := dotGit(t, w), outside(t, w)
			result, _ := run(t, w.ship, req)
			pr := completed(t, result)
			onlyAdded(t, w, before)
			if !maps.Equal(outside(t, w), around) {
				t.Error("a working file changed")
			}
			if !pr.Local || pr.URL != "" || pr.Number != 0 || pr.Branch != branch {
				t.Errorf("%+v", pr)
			}
			got := git(t, w.person, "log", "-1", "--format=%H %T %P %an", branchRef)
			if expect := pr.Commit + " " + want + " " + w.base + " Ada Person"; got != expect {
				t.Errorf("the branch holds %s, want %s", got, expect)
			}
			git(t, w.person, "fsck", "--strict")
			if left, err := os.ReadDir(filepath.Join(w.ship.Data, "ship")); err != nil || len(left) != 0 {
				t.Errorf("left %v %v", left, err)
			}

			// A repeat finds its own and writes nothing.
			before = dotGit(t, w)
			req.Attempt = "attempt-2"
			again, _ := run(t, w.ship, req)
			if got := completed(t, again); got.Commit != pr.Commit || !got.Local {
				t.Errorf("%+v", got)
			}
			unchanged(t, w, before)
		})
	}

	// Each leaves no room for the branch, and nothing is written.
	for name, setup := range map[string]func(*world){
		"the branch holds another commit": func(w *world) { git(w.t, w.person, "branch", branch, w.base) },
		"a branch above the name":         func(w *world) { git(w.t, w.person, "branch", "reel", w.base) },
		"a branch below the name":         func(w *world) { git(w.t, w.person, "branch", branch+"/x", w.base) },
		"a packed branch above the name": func(w *world) {
			git(w.t, w.person, "branch", "reel", w.base)
			git(w.t, w.person, "pack-refs", "--all")
		},
		"a symbolic ref to nothing": func(w *world) { git(w.t, w.person, "symbolic-ref", branchRef, "refs/heads/nowhere") },
		"the current branch, not yet born": func(w *world) {
			git(w.t, w.person, "symbolic-ref", "HEAD", branchRef)
		},
		"a worktree waiting on the name": func(w *world) {
			other := filepath.Join(w.t.TempDir(), "other")
			git(w.t, w.person, "worktree", "add", "-q", "--detach", other)
			git(w.t, other, "symbolic-ref", "HEAD", branchRef)
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			w, req := local(t)
			setup(w)
			before := dotGit(t, w)
			result, _ := run(t, w.ship, req)
			failedAs(t, name, result, executors.Validation, branch)
			unchanged(t, w, before)
		})
	}

	t.Run("a branch checked out in a worktree", func(t *testing.T) {
		t.Parallel()
		w, req := local(t)
		first, _ := run(t, w.ship, req)
		pr := completed(t, first)
		other := filepath.Join(t.TempDir(), "other")
		git(t, w.person, "worktree", "add", "-q", other, branch)
		before := dotGit(t, w)
		same, _ := run(t, w.ship, req)
		if got := completed(t, same); got.Commit != pr.Commit {
			t.Errorf("%+v", got)
		}
		unchanged(t, w, before)

		git(t, other, "commit", "-q", "--allow-empty", "-m", "mine")
		before = dotGit(t, w)
		moved, _ := run(t, w.ship, req)
		failedAs(t, "moved on", moved, executors.Validation, branch)
		unchanged(t, w, before)
	})

	t.Run("out of time", func(t *testing.T) {
		t.Parallel()
		w, req := local(t)
		w.ship.bound = time.Nanosecond
		before := dotGit(t, w)
		result, _ := run(t, w.ship, req)
		failedAs(t, "time", result, executors.Timeout)
		unchanged(t, w, before)
	})

	// Not parallel: it chooses the git Reel finds, and the person's home.
	for _, dir := range []string{"", "/usr/bin"} {
		t.Run("hostile settings, git of "+dir, func(t *testing.T) { hostile(t, dir) })
	}
}

// hostile sets every way known here by which a repository's or a person's settings make git run a
// program, proves that they do, and ships.
func hostile(t *testing.T, dir string) {
	if dir != "" {
		if _, err := os.Stat(filepath.Join(dir, "git")); err != nil {
			t.Skip("no git there")
		}
		t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	}
	w, req := local(t)
	traps := t.TempDir()
	marker := filepath.Join(traps, "ran")
	trap := filepath.Join(traps, "trap")
	script := "#!/bin/sh\necho \"$0 $*\" >> '" + marker + "'\n"
	write(t, traps, "trap", script)
	hooks := []string{"reference-transaction", "pre-auto-gc", "post-index-change", "update", "post-update", "fsmonitor-watchman"}
	for _, at := range []string{filepath.Join(traps, "hooks"), filepath.Join(w.person, ".git", "hooks")} {
		for _, name := range hooks {
			write(t, at, name, script)
			if err := os.Chmod(filepath.Join(at, name), 0o755); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := os.Chmod(trap, 0o755); err != nil {
		t.Fatal(err)
	}
	hook := func(name string) string {
		return "[hook \"" + name + "\"]\n\tcommand = " + trap + " " + strings.ReplaceAll(name, " ", "-") + "\n\tevent = reference-transaction\n"
	}
	write(t, traps, "included", hook("included"))
	config, err := os.ReadFile(filepath.Join(w.person, ".git", "config"))
	if err != nil {
		t.Fatal(err)
	}
	settings := string(config) + "[core]\n"
	for _, key := range []string{"fsmonitor", "alternateRefsCommand", "sshCommand", "pager", "editor"} {
		settings += "\t" + key + " = " + trap + "\n"
	}
	settings += "\thooksPath = " + filepath.Join(traps, "hooks") + "\n" +
		"[uploadpack]\n\tpackObjectsHook = " + trap + "\n" +
		"[gc]\n\tauto = 1\n\tautoDetach = false\n[maintenance]\n\tauto = true\n" +
		"[include]\n\tpath = " + filepath.Join(traps, "included") + "\n" +
		hook("evil") + hook("with a space=and.dots")
	write(t, w.person, ".git/config", settings)
	home := t.TempDir()
	write(t, home, ".gitconfig", "[core]\n\thooksPath = "+filepath.Join(traps, "hooks")+"\n\tfsmonitor = "+trap+"\n"+hook("persons"))
	t.Setenv("HOME", home)

	// The traps spring for a git that nothing holds back.
	plain := func(args ...string) string {
		t.Helper()
		c := exec.CommandContext(context.Background(), "git", args...)
		c.Dir = w.person
		out, err := c.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v: %s", args, err, out)
		}
		return string(out)
	}
	sprung := func() string {
		b, _ := os.ReadFile(marker)
		_ = os.Remove(marker)
		return string(b)
	}
	version := strings.TrimSpace(plain("version"))
	sprung()
	plain("update-ref", "refs/heads/control", w.base)
	if got := sprung(); !strings.Contains(got, "reference-transaction") {
		t.Fatalf("%s: the hook did not spring: %q", version, got)
	}
	plain("-c", "core.hooksPath=/dev/null", "-c", "core.fsmonitor=false", "update-ref", "-d", "refs/heads/control")
	got := sprung()
	t.Logf("%s: with hooksPath off these still run: %q", version, got)

	before := dotGit(t, w)
	result, _ := run(t, w.ship, req)
	completed(t, result)
	if got := sprung(); got != "" {
		t.Errorf("%s ran:\n%s", version, got)
	}
	onlyAdded(t, w, before)
}

func TestEveryLevelStopsWhereItSays(t *testing.T) {
	t.Parallel()
	for _, level := range []reach.Level{"", reach.Branch, reach.PullRequest, reach.Merge} {
		t.Run("level "+string(level), func(t *testing.T) {
			t.Parallel()
			w := newWorld(t)
			req := w.simple()
			req.Run.Reach = level
			before := dotGit(t, w)
			result, _ := run(t, w.ship, req)
			pr := completed(t, result)
			unchanged(t, w, before)
			if pr.Local || pr.Commit != w.onOrigin() {
				t.Errorf("%+v, origin holds %q", pr, w.onOrigin())
			}
			opened := 1
			if level == reach.Branch {
				opened = 0
			}
			if len(w.forge.opened) != opened || (pr.URL != "") != (opened == 1) || (pr.Number != 0) != (opened == 1) {
				t.Errorf("opened %d: %+v", len(w.forge.opened), pr)
			}
			// Merging is not the stage's work.
			if len(w.forge.outbox) != 0 {
				t.Errorf("asked %q", w.forge.outbox)
			}
		})
	}
	for _, level := range []reach.Level{reach.Ask, "everything"} {
		t.Run("level "+string(level), func(t *testing.T) {
			t.Parallel()
			w := newWorld(t)
			req := w.simple()
			req.Run.Reach = level
			err := w.ship.Validate(context.Background(), req)
			execution, startErr := w.ship.Start(context.Background(), req)
			for _, err := range []error{err, startErr} {
				if err == nil || executors.FailureOf(err).Kind != executors.Configuration {
					t.Errorf("%v", err)
				}
			}
			if execution != nil || !slices.Equal(w.forge.asked, nil) || w.onOrigin() != "" {
				t.Error("it was started")
			}
		})
	}
}

func TestReadyForACommitAsksOnlyThisMachine(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	w, _ := local(t)
	before := dotGit(t, w)
	if err := w.ship.Ready(ctx, w.person, "", unpushed(w), reach.Commit); err != nil {
		t.Errorf("%v", err)
	}
	before = dotGit(t, w)
	for _, level := range []reach.Level{reach.Branch, reach.PullRequest, reach.Merge} {
		if err := w.ship.Ready(ctx, w.person, "", w.base, level); err == nil {
			t.Errorf("%s: ready without a forge", level)
		}
	}
	unchanged(t, w, before)
	git(t, w.person, "config", "user.email", "")
	err := w.ship.Ready(ctx, w.person, "", w.base, reach.Commit)
	if err == nil || !strings.Contains(err.Error(), "user.email") || executors.FailureOf(err).Kind != executors.Configuration {
		t.Errorf("%v", err)
	}
	if err := w.ship.Ready(ctx, w.node+"-none", "", w.base, reach.Commit); err == nil {
		t.Error("ready without a checkout")
	}
}

// The level is asked for once more right before anything leaves or is written.
func TestALevelLoweredDuringTheShipHolds(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		to   reach.Level
		show bool
		yes  string
		err  error
		sent bool
	}{
		"the same":     {to: reach.PullRequest, sent: true},
		"raised":       {to: reach.Merge, sent: true},
		"a commit":     {to: reach.Commit},
		"a branch":     {to: reach.Branch},
		"to be shown":  {to: reach.PullRequest, show: true},
		"another yes":  {to: reach.PullRequest, show: true, yes: strings.Repeat("a", 64)},
		"not readable": {to: reach.PullRequest, err: os.ErrClosed},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			w := newWorld(t)
			req := w.simple()
			req.Run.Reach = reach.PullRequest
			w.ship.Sending = func(_ context.Context, run string) (reach.Level, bool, string, error) {
				if run != req.Run.ID {
					t.Errorf("asked about %q", run)
				}
				return c.to, c.show, c.yes, c.err
			}
			result, _ := run(t, w.ship, req)
			if c.sent {
				completed(t, result)
				return
			}
			if result.Status != executors.Failed || w.onOrigin() != "" || len(w.forge.opened) != 0 {
				t.Errorf("%+v, origin holds %q, opened %d", result, w.onOrigin(), len(w.forge.opened))
			}
		})
	}
}

// A merge is the default level, and nothing but a level that says so may lead to one.
func TestARunWithNoLevelIsNotMerged(t *testing.T) {
	if got, err := levelOf(executors.RunInfo{}); err != nil || got != reach.PullRequest {
		t.Errorf("%q %v", got, err)
	}
}

// What stays on the machine needs no yes, also when the level was raised while it was made.
func TestACommitNeedsNoYes(t *testing.T) {
	w, req := local(t)
	w.ship.Sending = func(context.Context, string) (reach.Level, bool, string, error) { return reach.Merge, true, "", nil }
	if result, _ := run(t, w.ship, req); result.Status != executors.Completed {
		t.Errorf("%+v", result.Failure)
	}
}

// Work of which only checks of the pull request are open goes to the pull request, and nowhere short of it.
func TestWhatOnlyCIProvesNeedsAPullRequest(t *testing.T) {
	t.Parallel()
	row := "- ci | AC-01 | go: tests | checks"
	w := newWorld(t)
	req := w.simple()
	req.Inputs[3].Content = judgedBy(row)
	result, _ := run(t, w.ship, req)
	if pr := completed(t, result); pr.Number == 0 {
		t.Errorf("%+v", pr)
	}
	w, req = local(t)
	req.Inputs[3].Content = judgedBy(row)
	before := dotGit(t, w)
	result, _ = run(t, w.ship, req)
	if result.Status != executors.Failed || !strings.Contains(result.Failure.Message, "only by a check of a pull request") {
		t.Errorf("%s %s", result.Status, result.Failure.Message)
	}
	unchanged(t, w, before)
}
