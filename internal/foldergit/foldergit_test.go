package foldergit

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/fapost-reel/reel/domain/workspace"
)

// plain is git as anyone runs it: it reads the folder's own settings. It is the control of every
// test of what must not run.
func plain(program, root, input string, args ...string) (string, error) {
	cmd := exec.Command(program, append([]string{"-C", root}, args...)...)
	cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=/dev/null", "GIT_OPTIONAL_LOCKS=0",
		"GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@example.invalid", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@example.invalid"}
	cmd.Stdin = strings.NewReader(input)
	var out, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &stderr
	if err := cmd.Run(); err != nil {
		return out.String(), fmt.Errorf("%w: %s", err, stderr.String())
	}
	return out.String(), nil
}

func git(t *testing.T, root string, args ...string) string {
	t.Helper()
	out, err := plain("git", root, "", args...)
	if err != nil {
		t.Fatalf("git %v: %v", args, err)
	}
	return strings.TrimSpace(out)
}

// run is git through the package, in the folder.
func run(t *testing.T, program, root string, args ...string) (string, error) {
	t.Helper()
	folder, err := Open(t.Context(), program, root)
	if err != nil {
		return "", err
	}
	defer folder.Close()
	cmd := folder.Command(t.Context(), args...)
	var out, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &stderr
	if err := cmd.Run(); err != nil {
		return out.String(), fmt.Errorf("%w: %s", err, stderr.String())
	}
	return out.String(), nil
}

// same holds that the folder's ordinary answer is the one plain git gives.
func same(t *testing.T, root string, args ...string) string {
	t.Helper()
	want, err := plain("git", root, "", args...)
	if err != nil {
		t.Fatalf("git %v: %v", args, err)
	}
	got, err := run(t, "git", root, args...)
	if err != nil || got != want {
		t.Errorf("git %v: %q, %v; git itself says %q", args, got, err, want)
	}
	return got
}

func write(t *testing.T, path, content string) {
	t.Helper()
	if err := errors.Join(os.MkdirAll(filepath.Dir(path), 0o755), os.WriteFile(path, []byte(content), 0o644)); err != nil {
		t.Fatal(err)
	}
}

// repository has two commits on main: a.txt, then sub/b.
func repository(t *testing.T, init ...string) string {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	git(t, root, append([]string{"init", "-q", "-b", "main"}, init...)...)
	write(t, filepath.Join(root, "a.txt"), "a\n")
	write(t, filepath.Join(root, ".gitattributes"), "*.txt filter=x\n")
	git(t, root, "add", "-A")
	git(t, root, "commit", "-qm", "one")
	write(t, filepath.Join(root, "sub/b"), "b\n")
	git(t, root, "add", "-A")
	git(t, root, "commit", "-qm", "two")
	return root
}

// planted is a program that only leaves a mark that it ran, and the mark. No other test may fork while it is
// written: its child would hold the file open for writing, and Linux refuses to run such a file.
func planted(t *testing.T) (program, mark string) {
	t.Helper()
	dir := t.TempDir()
	program, mark = filepath.Join(dir, "program"), filepath.Join(dir, "ran")
	syscall.ForkLock.RLock()
	defer syscall.ForkLock.RUnlock()
	if err := os.WriteFile(program, []byte("#!/bin/sh\necho ran >> '"+mark+"'\nexit 1\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	return program, mark
}

func ran(mark string) bool {
	_, err := os.Stat(mark)
	return err == nil
}

// touched makes git read the file again.
func touched(t *testing.T, path string) {
	t.Helper()
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	later := info.ModTime().Add(time.Hour)
	if err := os.Chtimes(path, later, later); err != nil {
		t.Fatal(err)
	}
}

// quiet runs the arguments as plain git, which has to start the planted program, then through the
// package, which must not. It gives what the package's git said.
func quiet(t *testing.T, gitProgram, root, mark string, before func(), args ...string) (string, error) {
	t.Helper()
	before()
	said, err := plain(gitProgram, root, "", args...)
	if !ran(mark) {
		t.Fatalf("the control of git %v starts nothing, so the test holds nothing: %q, %v", args, said, err)
	}
	if err := os.Remove(mark); err != nil {
		t.Fatal(err)
	}
	before()
	out, err := run(t, gitProgram, root, args...)
	if ran(mark) {
		t.Errorf("git %v started the folder's program", args)
	}
	return out, err
}

func TestAFilterOfTheFolderDoesNotRun(t *testing.T) {
	t.Parallel()
	for _, kind := range []string{"clean", "process"} {
		t.Run(kind, func(t *testing.T) {
			root := repository(t)
			program, mark := planted(t)
			git(t, root, "config", "filter.x."+kind, program)
			out, err := quiet(t, "git", root, mark, func() { touched(t, filepath.Join(root, "a.txt")) }, "status", "--porcelain")
			if err != nil || out != "" {
				t.Errorf("a touched file: %q, %v", out, err)
			}
			write(t, filepath.Join(root, "a.txt"), "other\n")
			if out, err := run(t, "git", root, "status", "--porcelain"); err != nil || out != " M a.txt\n" || ran(mark) {
				t.Errorf("a changed file: %q, %v", out, err)
			}
		})
	}
}

func TestASettingBroughtFromElsewhereIsNotRead(t *testing.T) {
	t.Parallel()
	for name, set := range map[string]func(root, program string){
		"included": func(root, program string) {
			included := filepath.Join(t.TempDir(), "more")
			write(t, included, "[filter \"x\"]\n\tclean = "+program+"\n")
			git(t, root, "config", "include.path", included)
		},
		"of the worktree": func(root, program string) {
			git(t, root, "config", "extensions.worktreeConfig", "true")
			git(t, root, "config", "--worktree", "filter.x.clean", program)
		},
	} {
		t.Run(name, func(t *testing.T) {
			root := repository(t)
			program, mark := planted(t)
			set(root, program)
			if _, err := quiet(t, "git", root, mark, func() { touched(t, filepath.Join(root, "a.txt")) }, "status", "--porcelain"); err != nil {
				t.Error(err)
			}
		})
	}
}

// signed puts a commit with a signature on main.
func signed(t *testing.T, root string) {
	t.Helper()
	commit := "tree " + git(t, root, "rev-parse", "HEAD^{tree}") + "\nparent " + git(t, root, "rev-parse", "HEAD") +
		"\nauthor t <t@example.invalid> 1700000000 +0000\ncommitter t <t@example.invalid> 1700000000 +0000\n" +
		"gpgsig -----BEGIN PGP SIGNATURE-----\n \n aGVsbG8=\n -----END PGP SIGNATURE-----\n\nsigned\n"
	hash, err := plain("git", root, commit, "hash-object", "-t", "commit", "-w", "--stdin")
	if err != nil {
		t.Fatal(err)
	}
	git(t, root, "update-ref", "refs/heads/main", strings.TrimSpace(hash))
}

func TestASignatureIsNotCheckedByTheFoldersProgram(t *testing.T) {
	t.Parallel()
	root := repository(t)
	signed(t, root)
	program, mark := planted(t)
	git(t, root, "config", "log.showSignature", "true")
	git(t, root, "config", "gpg.program", program)
	out, err := quiet(t, "git", root, mark, func() {}, "log", "--format=%s")
	if err != nil || out != "signed\ntwo\none\n" {
		t.Errorf("%q, %v", out, err)
	}
}

func TestAMissingObjectIsNotFetched(t *testing.T) {
	t.Parallel()
	root := repository(t)
	program, mark := planted(t)
	git(t, root, "config", "core.repositoryformatversion", "1")
	git(t, root, "config", "extensions.partialClone", "o")
	git(t, root, "config", "remote.o.url", repository(t))
	git(t, root, "config", "remote.o.promisor", "true")
	git(t, root, "config", "remote.o.uploadpack", program)
	if _, err := quiet(t, "git", root, mark, func() {}, "cat-file", "-e", strings.Repeat("1", 40)); err == nil {
		t.Error("a missing object is found")
	}
}

// Only git 2.54 and later run a hook named in the settings, which core.hooksPath does not stop.
func TestAHookNamedInTheSettingsDoesNotRun(t *testing.T) {
	t.Parallel()
	programs := []string{"git"}
	if runtime.GOOS == "darwin" {
		if found, err := exec.Command("/usr/bin/xcrun", "--find", "git").Output(); err == nil {
			programs = append(programs, strings.TrimSpace(string(found)))
		}
	}
	root := repository(t)
	program, mark := planted(t)
	git(t, root, "config", "hook.x.command", program)
	git(t, root, "config", "hook.x.event", "reference-transaction")
	for n, gitProgram := range programs {
		ref := fmt.Sprintf("refs/heads/control-%d", n)
		_, _ = plain(gitProgram, root, "", "update-ref", ref, "HEAD")
		if !ran(mark) {
			continue
		}
		if err := os.Remove(mark); err != nil {
			t.Fatal(err)
		}
		if _, err := run(t, gitProgram, root, "update-ref", "refs/heads/made", "HEAD"); err != nil || ran(mark) {
			t.Errorf("update-ref: ran %v, %v", ran(mark), err)
		}
		return
	}
	t.Skip("no git here runs a hook of the settings: it takes 2.54 or later")
}

func TestOrdinaryFoldersAreReadAsGitReadsThem(t *testing.T) {
	t.Parallel()
	t.Run("sha256", func(t *testing.T) {
		root := repository(t, "--object-format=sha256")
		same(t, root, "log", "--format=%H %s")
		same(t, root, "status", "--porcelain")
	})
	t.Run("reftable", func(t *testing.T) {
		if _, err := plain("git", t.TempDir(), "", "init", "-q", "--ref-format=reftable"); err != nil {
			t.Skip("this git has no reftable")
		}
		root := repository(t, "--ref-format=reftable")
		same(t, root, "rev-parse", "HEAD")
		same(t, root, "for-each-ref")
		same(t, root, "symbolic-ref", "HEAD")
	})
	t.Run("linked worktree", func(t *testing.T) {
		root := repository(t)
		at := filepath.Join(t.TempDir(), "linked")
		git(t, root, "worktree", "add", "-q", "-b", "work", at)
		write(t, filepath.Join(at, "new"), "n\n")
		same(t, at, "status", "--porcelain")
		same(t, at, "symbolic-ref", "HEAD")
		same(t, at, "log", "--format=%H %s")
		found, err := Find(filepath.Join(at, "sub"))
		if err != nil || found.Git == found.Common || found.Common != filepath.Join(root, ".git") {
			t.Errorf("%+v, %v", found, err)
		}
	})
	t.Run("shallow", func(t *testing.T) {
		root := t.TempDir()
		git(t, root, "clone", "-q", "--depth=1", "file://"+repository(t), "clone")
		at := filepath.Join(root, "clone")
		same(t, at, "log", "--format=%H %s")
		same(t, at, "merge-base", "HEAD", "refs/remotes/origin/main")
	})
	t.Run("packed refs", func(t *testing.T) {
		root := repository(t)
		git(t, root, "branch", "packed")
		git(t, root, "pack-refs", "--all")
		same(t, root, "for-each-ref")
	})
	t.Run("a folder below the top", func(t *testing.T) {
		root := repository(t)
		write(t, filepath.Join(root, "sub/new"), "n\n")
		same(t, filepath.Join(root, "sub"), "status", "--porcelain", "--untracked-files=all")
		same(t, filepath.Join(root, "sub"), "ls-tree", "HEAD")
	})
	t.Run("sparse checkout", func(t *testing.T) {
		root := repository(t)
		git(t, root, "sparse-checkout", "set", "none")
		if _, err := os.Stat(filepath.Join(root, "sub/b")); err == nil {
			t.Fatal("nothing is left out")
		}
		same(t, root, "status", "--porcelain")
		same(t, root, "ls-files", "-t")
		// One present though it is left out: git looks at it where the checkout is sparse.
		write(t, filepath.Join(root, "sub/b"), "changed\n")
		same(t, root, "status", "--porcelain")
	})
	t.Run("bare", func(t *testing.T) {
		root := filepath.Join(t.TempDir(), "bare.git")
		git(t, t.TempDir(), "clone", "-q", "--bare", repository(t), root)
		same(t, root, "log", "--format=%H %s")
		same(t, root, "rev-parse", "--is-bare-repository")
		if found, err := Find(root); err != nil || found.Top != "" {
			t.Errorf("%+v, %v", found, err)
		}
	})
	t.Run("an attribute without a driver", func(t *testing.T) {
		root := repository(t)
		write(t, filepath.Join(root, ".gitattributes"), "*.txt filter=lfs diff=lfs merge=lfs -text\n")
		git(t, root, "add", "-A")
		git(t, root, "commit", "-qm", "lfs")
		touched(t, filepath.Join(root, "a.txt"))
		same(t, root, "status", "--porcelain")
	})
	t.Run("the settings that are data", func(t *testing.T) {
		root := repository(t)
		excludes := filepath.Join(t.TempDir(), "a \"quoted\"\tname")
		write(t, excludes, "left-out\n")
		git(t, root, "config", "core.excludesFile", excludes)
		git(t, root, "config", "core.ignoreCase", "true")
		write(t, filepath.Join(root, "left-out"), "x\n")
		if out := same(t, root, "status", "--porcelain"); out != "" {
			t.Errorf("status: %q", out)
		}
		same(t, root, "config", "--get", "core.ignorecase")
		same(t, root, "config", "--get", "core.excludesfile")
	})
	t.Run("a remote and a hooks tool", func(t *testing.T) {
		root := repository(t)
		git(t, root, "config", "core.sshCommand", "ssh -i key")
		git(t, root, "config", "core.hooksPath", ".husky")
		git(t, root, "config", "filter.lfs.clean", "git-lfs clean -- %f")
		same(t, root, "status", "--porcelain")
		if out, err := run(t, "git", root, "config", "--get", "core.sshCommand"); err == nil {
			t.Errorf("a setting that names a program is read: %q", out)
		}
	})
}

func TestAnUnknownFormOfRepositoryIsRefused(t *testing.T) {
	t.Parallel()
	root := repository(t)
	git(t, root, "config", "core.repositoryformatversion", "1")
	git(t, root, "config", "extensions.somethingNew", "true")
	if _, err := Open(t.Context(), "git", root); err == nil || !strings.Contains(err.Error(), "extensions.somethingnew") {
		t.Errorf("%v", err)
	}
}

// Reel reads some of git's words, and git speaks the language of the system unless it is told another.
func TestGitSpeaksEnglish(t *testing.T) {
	t.Parallel()
	folder, err := Open(t.Context(), "git", repository(t))
	if err != nil {
		t.Fatal(err)
	}
	defer folder.Close()
	if env := folder.Command(t.Context(), "version").Env; !slices.Contains(env, "LC_ALL=C") {
		t.Errorf("%q", env)
	}
}

func TestOutsideARepositoryGitSaysSo(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	if _, err := Find(dir); !errors.Is(err, ErrNoRepository) {
		t.Errorf("%v", err)
	}
	if _, err := run(t, "git", dir, "rev-parse", "HEAD"); err == nil || !strings.Contains(err.Error(), "not a git repository") {
		t.Errorf("%v", err)
	}
}

func TestWhatGitWritesStaysInTheRepository(t *testing.T) {
	t.Parallel()
	for _, had := range []string{"with a history of refs", "without one yet"} {
		t.Run(had, func(t *testing.T) {
			root := repository(t)
			if had == "without one yet" {
				if err := os.RemoveAll(filepath.Join(root, ".git/logs")); err != nil {
					t.Fatal(err)
				}
			}
			folder, err := Open(t.Context(), "git", root)
			if err != nil {
				t.Fatal(err)
			}
			if out, err := folder.Command(t.Context(), "update-ref", "-m", "made here", "refs/heads/made", "HEAD").CombinedOutput(); err != nil {
				t.Fatalf("%v: %s", err, out)
			}
			folder.Close()
			if _, err := os.Stat(folder.stand); !os.IsNotExist(err) {
				t.Errorf("the stand-in is left: %v", err)
			}
			if got := git(t, root, "rev-parse", "made"); got != git(t, root, "rev-parse", "main") {
				t.Errorf("the ref: %s", got)
			}
			if log := git(t, root, "reflog", "show", "made"); !strings.Contains(log, "made here") {
				t.Errorf("its history: %q", log)
			}
		})
	}
}

func TestAHeldProjectStartsNoGit(t *testing.T) {
	root := repository(t)
	workspace.HoldGit(root)
	t.Cleanup(func() { workspace.ReleaseGit(root) })
	if _, err := run(t, "git", root, "status"); !errors.Is(err, workspace.ErrGitHeld) {
		t.Errorf("%v", err)
	}
}
