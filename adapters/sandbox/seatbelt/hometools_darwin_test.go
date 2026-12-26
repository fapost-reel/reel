package seatbelt

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/fapost-reel/reel/domain/workspace"
)

// version is a made-up version of a tool in the made-up home, and the limits that open it.
func (f *fixture) version(t *testing.T) (dir string, l workspace.Limits) {
	t.Helper()
	dir = filepath.Join(f.home, ".nvm/versions/node/v20.1.0")
	write(t, filepath.Join(dir, "bin/tool"), "#!/bin/sh\ncat \"$(dirname \"$0\")/../lib/part\"\n")
	write(t, filepath.Join(dir, "lib/part"), "lantern\n")
	if err := os.Chmod(filepath.Join(dir, "bin/tool"), 0o755); err != nil {
		t.Fatal(err)
	}
	l = f.limits()
	l.Tools = []string{filepath.Join(dir, "bin"), filepath.Join(dir, "lib")}
	return dir, l
}

func TestAToolOfTheHomeFolderRunsOnlyWhereItIsNamed(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	dir, l := f.version(t)
	if out, err := f.inside(l, `"$1"`, filepath.Join(dir, "bin/tool")); err != nil || out != "lantern\n" {
		t.Errorf("named: %v %q", err, out)
	}
	if out, err := f.inside(f.limits(), `"$1"`, filepath.Join(dir, "bin/tool")); err == nil || strings.Contains(out, "lantern") {
		t.Errorf("not named: %v %q", err, out)
	}
}

// Everything around the opened folders stays closed, and so does what may hold a login within them.
// Each is read outside the sandbox first, so that the refusal is the sandbox's.
func TestAnOpenedToolGivesAwayNothingElse(t *testing.T) {
	t.Parallel()
	const tool = ".nvm/versions/node/v20.1.0/"
	closed := []string{
		".ssh/id", ".aws/credentials", ".config/gh/hosts.yml", ".netrc", ".npmrc", ".zsh_history",
		"Library/Keychains/login.keychain-db", ".nvm/alias/default", ".nvm/versions/node/v18.0.0/lib/part",
		tool + "etc/npmrc", tool + "README.md", tool + "pip.conf",
	}
	for _, name := range []string{
		".npmrc", "npmrc", ".yarnrc", ".yarnrc.yml", ".netrc", "_netrc", ".pypirc", "pip.conf", ".git-credentials",
		"credentials.toml", "credentials.json", ".env", ".env.local", ".zsh_history", "login.keychain-db", "a.keychain",
		".ssh/id", ".ssh/deep/er/id", ".aws/config", ".gnupg/x", ".kube/config", ".docker/config.json", ".config/x/y",
	} {
		closed = append(closed, tool+"lib/node_modules/pkg/"+name)
	}
	f := newFixture(t)
	_, l := f.version(t)
	for _, name := range closed {
		path := filepath.Join(f.home, name)
		write(t, path, "lantern\n")
		if out, err := f.plain(`cat "$1"`, path); err != nil || out != "lantern\n" {
			t.Fatalf("control: %s: %v %q", name, err, out)
		}
		if out, err := f.inside(l, `cat "$1"`, path); err == nil || strings.Contains(out, "lantern") {
			t.Errorf("%s was read: %q", name, out)
		}
	}
	for _, name := range []string{"", ".nvm", ".nvm/versions/node", tool} {
		if _, err := f.inside(l, `ls "$1"`, filepath.Join(f.home, name)); err == nil {
			t.Errorf("~/%s was listed", name)
		}
	}
	// Names that only look alike are a package's own.
	for _, name := range []string{"npmrc.js", "credentials.py", "environment", "call_history", "x.env.js"} {
		path := filepath.Join(f.home, tool, "lib/node_modules/pkg", name)
		write(t, path, "lantern\n")
		if out, err := f.inside(l, `cat "$1"`, path); err != nil || out != "lantern\n" {
			t.Errorf("%s: %v %q", name, err, out)
		}
	}
}

// The ban of names is the tool's: the project's own .npmrc and a place of Read are read as before.
func TestTheClosedNamesAreThoseOfTheToolAlone(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	_, l := f.version(t)
	other := filepath.Join(f.home, "modules")
	l.Read = []string{other}
	paths := []string{filepath.Join(f.tree, ".npmrc"), filepath.Join(other, "pkg", ".env")}
	for _, path := range paths {
		write(t, path, "lantern\n")
	}
	for _, path := range paths {
		if out, err := f.inside(l, `cat "$1"`, path); err != nil || out != "lantern\n" {
			t.Errorf("%s: %v %q", path, err, out)
		}
	}
}

func TestNothingOfAToolIsWritten(t *testing.T) {
	t.Parallel()
	for name, script := range map[string]string{
		"a new file": `echo x > "$1/lib/new"`, "a file": `echo x >> "$1/lib/part"`, "a program": `echo x > "$1/bin/tool"`,
		"a removal": `rm -f "$1/lib/part"`, "a new name": `mv "$1/lib" "$1/other"`, "a mode": `chmod 777 "$1/lib/part"`,
		"a link": `ln -s /etc "$1/lib/etc"`,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := newFixture(t)
			dir, l := f.version(t)
			if out, err := f.inside(l, script, dir); err == nil {
				t.Errorf("written: %q", out)
			}
			if read(t, filepath.Join(dir, "lib/part")) != "lantern\n" {
				t.Error("the tool was changed")
			}
			if out, err := f.plain(script, dir); err != nil {
				t.Errorf("control: %v %s", err, out)
			}
		})
	}
}

// A link in the tool that leads out gives nothing, and nor does one that takes the tool's place while
// a command runs.
func TestALinkOutOfAToolOpensNothing(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	dir, l := f.version(t)
	keys := filepath.Join(f.home, ".ssh")
	write(t, filepath.Join(keys, "id"), "secret lantern\n")
	for at, to := range map[string]string{"lib/id": filepath.Join(keys, "id"), "lib/keys": keys, "lib/home": f.home, "bin/up": "../../../../.."} {
		if err := os.Symlink(to, filepath.Join(dir, at)); err != nil {
			t.Fatal(err)
		}
	}
	for _, path := range []string{"lib/id", "lib/keys/id", "lib/home/.ssh/id", "bin/up/.ssh/id"} {
		if out, err := f.plain(`cat "$1"`, filepath.Join(dir, path)); err != nil || !strings.Contains(out, "secret") {
			t.Fatalf("control: %s: %v %q", path, err, out)
		}
		if out, err := f.inside(l, `cat "$1"`, filepath.Join(dir, path)); err == nil || strings.Contains(out, "secret") {
			t.Errorf("%s was read: %q", path, out)
		}
	}

	// The command waits for the swap, which is made once it said that it runs.
	said, gate := filepath.Join(f.state, "runs"), filepath.Join(f.state, "swapped")
	out, err := os.Create(filepath.Join(f.outside, "out"))
	if err != nil {
		t.Fatal(err)
	}
	defer out.Close()
	p, err := f.box.Start(context.Background(), l, workspace.Command{Path: "/bin/sh", Env: env(f.state), Stdout: out, Stderr: out,
		Args: []string{"-c", `cat "$1/part"; : > "$2"; while [ ! -e "$3" ]; do sleep 0.05; done; cat "$1/id"; echo done`, "sh", filepath.Join(dir, "lib"), said, gate}})
	if err != nil {
		t.Fatal(err)
	}
	if !within(10*time.Second, func() bool { return exists(said) }) {
		t.Fatal("the command did not start")
	}
	if err := os.Rename(filepath.Join(dir, "lib"), filepath.Join(dir, "lib.old")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(keys, filepath.Join(dir, "lib")); err != nil {
		t.Fatal(err)
	}
	write(t, gate, "")
	_ = p.Wait()
	if got := read(t, out.Name()); !strings.HasPrefix(got, "lantern\n") || !strings.HasSuffix(got, "done\n") || strings.Contains(got, "secret") {
		t.Errorf("after the swap: %q", got)
	}
}

// A tool that is one file is run and read, and never written; what lies beside it stays closed, and a link
// that takes its place opens nothing.
func TestAToolOfOneFileOpensThatFileAlone(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	dir := filepath.Join(f.home, "Library/Application Support/Herd/bin")
	tool, beside := filepath.Join(dir, "php84"), filepath.Join(dir, "php83")
	const text = "#!/bin/sh\necho lantern\n"
	for _, path := range []string{tool, beside} {
		write(t, path, text)
		if err := os.Chmod(path, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	l := f.limits()
	l.Tools = []string{tool}
	if out, err := f.inside(l, `"$1"`, tool); err != nil || out != "lantern\n" {
		t.Errorf("run: %v %q", err, out)
	}
	for _, script := range []string{`cat "$1"`, `"$1"`} {
		if out, err := f.plain(script, beside); err != nil || !strings.Contains(out, "lantern") {
			t.Fatalf("control: %s: %v %q", script, err, out)
		}
		if out, err := f.inside(l, script, beside); err == nil || strings.Contains(out, "lantern") {
			t.Errorf("beside it, %s: %q", script, out)
		}
	}
	if _, err := f.inside(l, `ls "$1"`, dir); err == nil {
		t.Error("its folder was listed")
	}
	for _, script := range []string{`echo x >> "$1"`, `rm -f "$1"`, `mv "$1" "$1.old"`, `chmod 777 "$1"`} {
		if out, err := f.inside(l, script, tool); err == nil {
			t.Errorf("%s: %q", script, out)
		}
	}
	if read(t, tool) != text {
		t.Error("the tool was changed")
	}

	secret := filepath.Join(f.home, ".ssh/id")
	write(t, secret, "secret lantern\n")
	rules, params, err := profile(l)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(tool); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(secret, tool); err != nil {
		t.Fatal(err)
	}
	if _, err := f.inside(l, `cat "$1"`, tool); err == nil {
		t.Error("a link in its place was taken")
	}
	// The rules of a command that runs already are those of before the swap.
	args := append(append([]string{"-p", rules}, params...), "/bin/cat", tool)
	if out, err := exec.Command("/usr/bin/sandbox-exec", args...).CombinedOutput(); err == nil || strings.Contains(string(out), "secret") {
		t.Errorf("read through the link: %q", out)
	}
}

// A place that is a link, or that holds the node's own folders as a home folder does, starts nothing.
func TestAWrongPlaceOfAToolIsRefused(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	dir, l := f.version(t)
	linked := filepath.Join(f.home, "linked")
	if err := os.Symlink(filepath.Join(dir, "lib"), linked); err != nil {
		t.Fatal(err)
	}
	for name, place := range map[string]string{
		"a link": linked, "not there": filepath.Join(dir, "none"), "the whole disk": "/",
		"above the tree": filepath.Dir(f.tree), "the tree": f.tree, "above the state": filepath.Dir(f.state), "relative": "lib",
	} {
		l.Tools = []string{place}
		if _, err := f.box.Run(context.Background(), l, workspace.Command{Path: "/usr/bin/true", Env: env(f.state)}); err == nil {
			t.Errorf("%s was taken", name)
		}
	}
}

// Without a tool the profile is what it was: nobody who allowed nothing gets a rule more.
func TestNoToolChangesNoProfile(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	_, l := f.version(t)
	with, _, err := profile(l)
	if err != nil {
		t.Fatal(err)
	}
	l.Tools = nil
	without, params, err := profile(l)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(without, "TOOL") || strings.Contains(without, "regex") || slices.ContainsFunc(params, func(p string) bool { return strings.HasPrefix(p, "TOOL") }) {
		t.Errorf("a rule of a tool stands without one:\n%s\n%q", without, params)
	}
	if !strings.HasPrefix(with, strings.TrimSuffix(without, "\n")) {
		t.Errorf("a tool changes the rules before it:\n%s", with)
	}
}
