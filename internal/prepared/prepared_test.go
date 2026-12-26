package prepared

import (
	"bytes"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func git(t *testing.T, dir string, args ...string) {
	t.Helper()
	gitEnv(t, dir, nil, args...)
}

func gitEnv(t *testing.T, dir string, env []string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-c", "user.name=t", "-c", "user.email=t@example.invalid"}, args...)...)
	cmd.Dir = dir
	cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "HOME=" + dir, "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1", "GIT_OPTIONAL_LOCKS=0"}
	cmd.Env = append(cmd.Env, env...)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v: %s", args, err, out)
	}
}

func read(t *testing.T, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func quiet(t *testing.T, gitDir string) {
	t.Helper()
	if err := Quiet(gitDir); err != nil {
		t.Fatal(err)
	}
}

// built is a checkout with what a copy has to keep: a file that only reads, one that runs, an old
// time, a link and two names of one file, as a local clone leaves.
func built(t *testing.T) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "built")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for name, mode := range map[string]fs.FileMode{"plain.txt": 0o644, "object": 0o444, "run.sh": 0o755} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(name+"\n"), mode); err != nil {
			t.Fatal(err)
		}
	}
	old := time.Date(2001, 2, 3, 4, 5, 6, 0, time.UTC)
	for _, err := range []error{
		os.Chtimes(filepath.Join(dir, "plain.txt"), old, old),
		os.Symlink("plain.txt", filepath.Join(dir, "link")),
		os.Link(filepath.Join(dir, "plain.txt"), filepath.Join(dir, "twin.txt")),
	} {
		if err != nil {
			t.Fatal(err)
		}
	}
	git(t, dir, "init", "-q", "--template=")
	quiet(t, filepath.Join(dir, ".git"))
	git(t, dir, "add", "-A")
	git(t, dir, "commit", "-qm", "first")
	return dir
}

func TestACopyKeepsModesAndTimesAndSharesNothing(t *testing.T) {
	from := built(t)
	one, two := filepath.Join(t.TempDir(), "one"), filepath.Join(t.TempDir(), "two")
	for _, to := range []string{one, two} {
		if err := Copy(from, to); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"plain.txt", "object", "run.sh", "twin.txt", ".git/HEAD"} {
		want, err := os.Lstat(filepath.Join(from, name))
		if err != nil {
			t.Fatal(err)
		}
		got, err := os.Lstat(filepath.Join(one, name))
		if err != nil {
			t.Fatal(err)
		}
		if got.Mode() != want.Mode() || !got.ModTime().Equal(want.ModTime()) || os.SameFile(got, want) {
			t.Errorf("%s: %s %s, want %s %s", name, got.Mode(), got.ModTime(), want.Mode(), want.ModTime())
		}
	}
	if to, err := os.Readlink(filepath.Join(one, "link")); err != nil || to != "plain.txt" {
		t.Errorf("the link leads to %q, %v", to, err)
	}
	if err := os.WriteFile(filepath.Join(one, "plain.txt"), []byte("changed\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, dir := range []string{from, two} {
		if got := read(t, filepath.Join(dir, "plain.txt")); string(got) != "plain.txt\n" {
			t.Errorf("a write to one copy reached %s: %q", dir, got)
		}
	}
}

func TestACopiedCheckoutLooksUnchangedToGit(t *testing.T) {
	to := filepath.Join(t.TempDir(), "copy")
	if err := Copy(built(t), to); err != nil {
		t.Fatal(err)
	}
	if err := Refresh(to); err != nil {
		t.Fatal(err)
	}
	// diff-files goes by the index alone, where status would mend what it finds.
	git(t, to, "diff-files", "--quiet")
	index := read(t, filepath.Join(to, ".git", "index"))
	cmd := exec.Command("git", "status", "--porcelain")
	cmd.Dir = to
	cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "HOME=" + to, "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1"}
	if out, err := cmd.CombinedOutput(); err != nil || len(out) != 0 {
		t.Fatalf("%q, %v", out, err)
	}
	if !bytes.Equal(index, read(t, filepath.Join(to, ".git", "index"))) {
		t.Error("git rewrote the index of an untouched copy")
	}
}

// A trace names every program git starts before it starts it, so this needs no race to fail.
func TestAQuietRepositoryStartsNoMaintenance(t *testing.T) {
	from := built(t)
	bare := filepath.Join(t.TempDir(), "bare.git")
	git(t, filepath.Dir(bare), "init", "-q", "--template=", "--bare", bare)
	quiet(t, bare)
	for _, c := range []struct {
		ran  string
		args []string
	}{
		{"built-in: git commit", []string{"commit", "-q", "--allow-empty", "-m", "second"}},
		{"built-in: git receive-pack", []string{"push", "-q", bare, "HEAD"}},
	} {
		trace := filepath.Join(t.TempDir(), "trace")
		gitEnv(t, from, []string{"GIT_TRACE=" + trace}, c.args...)
		got := string(read(t, trace))
		if !strings.Contains(got, c.ran) {
			t.Errorf("%q is not in the trace of git %v:\n%s", c.ran, c.args, got)
		}
		for _, line := range strings.Split(got, "\n") {
			if strings.Contains(line, "maintenance run") || strings.Contains(line, "gc --auto") {
				t.Errorf("git %s started maintenance: %s", c.args[0], line)
			}
		}
	}
}

func TestRewritePutsOnePathForAnother(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config")
	if err := os.WriteFile(path, []byte("url = /old/person\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := Rewrite(path, "/old/", "/new/"); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if got := read(t, path); err != nil || string(got) != "url = /new/person\n" || info.Mode().Perm() != 0o600 {
		t.Errorf("%q, %v", got, err)
	}
	// A path that is not there is a repository built otherwise than the test thinks.
	if err := Rewrite(path, "/old/", "/new/"); err == nil {
		t.Error("nothing was found, and nothing is said")
	}
}
