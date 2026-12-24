package seatbelt

import (
	"bytes"
	"context"
	"crypto/rand"
	"errors"
	"io"
	"net"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
	"unsafe"

	"github.com/fapost-reel/reel/domain/workspace"
)

// developerGit is the git of the developer tools: /usr/bin/git looks for it on every run, which takes
// a second in a sandbox that cannot keep the answer.
var developerGit = sync.OnceValue(func() string {
	out, err := exec.Command("/usr/bin/xcrun", "--find", "git").Output()
	if err != nil {
		return "/usr/bin"
	}
	return filepath.Dir(strings.TrimSpace(string(out)))
})

// Every refusal below comes with a control: the same probe succeeds without that restriction.

func TestNodeCannotLeaveThroughServices(t *testing.T) {
	t.Parallel()

	t.Run("open", func(t *testing.T) {
		t.Parallel()
		f := newFixture(t)
		app := func(dir string) (string, string) {
			bundle := filepath.Join(dir, "probe.app")
			marker := filepath.Join(f.outside, filepath.Base(dir)+"-opened")
			write(t, filepath.Join(bundle, "Contents", "Info.plist"), `<?xml version="1.0" encoding="UTF-8"?>
<plist version="1.0"><dict>
<key>CFBundleIdentifier</key><string>invalid.reel.test.`+random()+`</string>
<key>CFBundleExecutable</key><string>run</string>
<key>CFBundlePackageType</key><string>APPL</string>
<key>LSBackgroundOnly</key><true/>
</dict></plist>`)
			write(t, filepath.Join(bundle, "Contents", "MacOS", "run"), "#!/bin/sh\necho ran > '"+marker+"'\nsleep 1\n") // `open -W` fails on an app already gone
			if err := os.Chmod(filepath.Join(bundle, "Contents", "MacOS", "run"), 0o755); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				exec.Command("/System/Library/Frameworks/CoreServices.framework/Frameworks/LaunchServices.framework/Support/lsregister", "-u", bundle).Run()
			})
			return bundle, marker
		}
		bundle, marker := app(f.state)
		if out, err := f.plain(`/usr/bin/open -W -n "$1"`, bundle); err != nil || !exists(marker) {
			t.Fatalf("control: open started nothing: %v %s", err, out)
		}
		bundle, marker = app(f.tree)
		if _, err := f.inside(f.limits(), `/usr/bin/open -W -n "$1"`, bundle); err == nil || exists(marker) {
			t.Errorf("open ran a program outside the sandbox (error: %v)", err)
		}
	})

	t.Run("apple events", func(t *testing.T) {
		t.Parallel()
		f := newFixture(t)
		script := `/usr/bin/osascript -e 'with timeout of 5 seconds' -e 'tell application "Finder" to get name of startup disk' -e 'end timeout'`
		if out, err := f.plain(script); err != nil {
			t.Skipf("control: this machine refuses the event without a sandbox too: %v %s", err, out)
		}
		if out, err := f.inside(f.limits(), script); err == nil {
			t.Errorf("an Apple event reached Finder: %s", out)
		}
	})

	t.Run("preferences", func(t *testing.T) {
		t.Parallel()
		f := newFixture(t)
		home, err := os.UserHomeDir()
		if err != nil {
			t.Fatal(err)
		}
		domain := func() string {
			d := "reel.test.prefs." + random()
			t.Cleanup(func() {
				exec.Command("/usr/bin/defaults", "delete", d).Run()
				os.Remove(filepath.Join(home, "Library", "Preferences", d+".plist"))
			})
			return d
		}
		written := func(d string) bool { return exec.Command("/usr/bin/defaults", "read", d, "probe").Run() == nil }
		control := domain()
		if out, err := f.plain(`/usr/bin/defaults write "$1" probe yes`, control); err != nil || !written(control) {
			t.Fatalf("control: %v %s", err, out)
		}
		probed := domain()
		f.inside(f.limits(), `/usr/bin/defaults write "$1" probe yes`, probed)
		if written(probed) {
			t.Error("a preference was written through the service")
		}
	})

	t.Run("launchd", func(t *testing.T) {
		t.Parallel()
		f := newFixture(t)
		job := func(marker string) string {
			label := "reel.test.job." + random()
			t.Cleanup(func() { exec.Command("/bin/launchctl", "remove", label).Run() })
			return label
		}
		script := `/bin/launchctl submit -l "$1" -- /usr/bin/touch "$2"`
		marker := filepath.Join(f.outside, "control-job")
		label := job(marker)
		if out, err := f.plain(script, label, marker); err != nil || !within(5*time.Second, func() bool { return exists(marker) }) {
			t.Fatalf("control: the job did not run: %v %s", err, out)
		}
		exec.Command("/bin/launchctl", "remove", label).Run()
		marker = filepath.Join(f.outside, "probe-job")
		if _, err := f.inside(f.limits(), script, job(marker), marker); err == nil {
			t.Error("launchctl submit was accepted")
		}
		if within(time.Second, func() bool { return exists(marker) }) {
			t.Error("a launchd job ran for the node")
		}
	})
}

// look reads what every descriptor from 3 to 9 holds, without waiting on any.
const look = `/usr/bin/perl -e 'use Fcntl; for (3..9) { open(my $f, "<&=", $_) or next; fcntl($f, F_SETFL, O_NONBLOCK); sysread($f, my $b, 4096) and print $b }'`

func TestExtraFilesReachOnlyTheirCommand(t *testing.T) {
	t.Parallel()
	f, g := newFixture(t), newFixture(t)
	handed := "handed-" + random()
	file, to, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	if _, err := to.WriteString(handed); err != nil {
		t.Fatal(err)
	}
	to.Close()
	output := func(name string) *os.File {
		out, err := os.Create(filepath.Join(f.outside, name))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { out.Close() })
		return out
	}

	// The first command reads only when the others have looked.
	first, gate := output("first"), filepath.Join(f.state, "go")
	p, err := f.box.Start(context.Background(), f.limits(), workspace.Command{Path: "/bin/sh", Env: env(f.state),
		Args: []string{"-c", `while [ ! -e "$1" ]; do sleep 0.05; done; cat <&3`, "sh", gate}, Stdout: first, Extra: []*os.File{file}})
	if err != nil {
		t.Fatal(err)
	}
	second := output("second")
	q, err := g.box.Start(context.Background(), g.limits(), workspace.Command{Path: "/bin/sh", Env: env(g.state), Args: []string{"-c", look}, Stdout: second})
	if err != nil {
		t.Fatal(err)
	}
	if err := q.Wait(); err != nil {
		t.Fatal(err)
	}
	if got := read(t, second.Name()); strings.Contains(got, handed) {
		t.Error("another attempt got the file")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if out, err := g.box.Run(ctx, g.limits(), workspace.Command{Path: "/bin/sh", Args: []string{"-c", look}, Env: env(g.state)}); err != nil || strings.Contains(string(out), handed) {
		t.Errorf("a short command got the file: %q %v", out, err)
	}
	write(t, gate, "")
	if !within(5*time.Second, func() bool { return p.(*process).over() }) {
		t.Fatal("the command did not end")
	}
	if got := read(t, first.Name()); got != handed {
		t.Errorf("the command read %q from descriptor 3", got)
	}
	if _, err := f.box.Run(ctx, f.limits(), workspace.Command{Path: "/usr/bin/true", Extra: []*os.File{nil}}); err == nil {
		t.Error("a file that is not there was accepted")
	}
}

// testKeychain makes a keychain of its own in dir, with one value in it. It never locks by itself:
// reading a locked one asks the person on screen.
func testKeychain(t *testing.T, dir, value string) string {
	t.Helper()
	path := filepath.Join(dir, "test.keychain-db")
	run := func(args ...string) {
		t.Helper()
		if out, err := exec.Command("/usr/bin/security", args...).CombinedOutput(); err != nil {
			t.Fatalf("security %s: %v %s", args[0], err, out)
		}
	}
	run("create-keychain", "-p", "x", path)
	t.Cleanup(func() { run("delete-keychain", path) })
	run("set-keychain-settings", path)
	run("add-generic-password", "-s", "reel.test", "-a", "probe", "-w", value, path)
	return path
}

// inSandbox starts a command that stays, and waits until it is inside its sandbox.
func (f *fixture) inSandbox(t *testing.T, l workspace.Limits, path string, args ...string) int {
	t.Helper()
	p, err := f.box.Start(context.Background(), l, workspace.Command{Path: path, Args: args, Env: env(f.state)})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { f.box.Stop(context.Background(), l.Attempt) })
	pid := p.(*process).cmd.Process.Pid
	if !within(5*time.Second, func() bool { found, _ := f.box.marked(pid, l.Attempt); return found }) {
		t.Fatal("the command is not in its sandbox")
	}
	return pid
}

func TestKeychainIsClosed(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	value := random() + random()
	path := testKeychain(t, f.home, value)
	script := `/usr/bin/security find-generic-password -s reel.test -a probe -w "$1"`
	if out, err := f.plain(script, path); err != nil || strings.TrimSpace(out) != value {
		t.Fatalf("control: the keychain is not readable outside: %v", err)
	}
	l := f.limits()
	l.Read = []string{f.home}
	if _, err := f.inside(l, `cat "$1" >/dev/null`, path); err != nil {
		t.Fatalf("control: the node cannot read the file of the keychain: %v", err)
	}
	if out, err := f.inside(l, script, path); err == nil || strings.Contains(out, value) {
		t.Errorf("a node read the keychain (error: %v)", err)
	}
	pid := f.inSandbox(t, f.limits(), "/bin/sleep", "30")
	for _, service := range []string{"com.apple.SecurityServer", "com.apple.securityd.xpc", "com.apple.trustd", "com.apple.trustd.agent"} {
		if allowed, err := sandboxCheck(pid, service); err != nil || allowed {
			t.Errorf("a node may look up %s: %v", service, err)
		}
	}
}

// sleeper builds a program with no protection of its own against a debugger. It sleeps in pieces: a
// debugger that comes and goes cuts a sleep short. It makes the file named by its first argument
// once it runs: a debugger's tool may find nothing to read in one that has only been started.
func sleeper(t *testing.T, path string) {
	t.Helper()
	source := filepath.Join(t.TempDir(), "victim.c")
	write(t, source, "#include <fcntl.h>\n#include <unistd.h>\nint main(int argc, char **argv) {\n\tif (argc > 1) close(open(argv[1], O_WRONLY | O_CREAT, 0600));\n\tfor (int i = 0; i < 120; i++) sleep(1);\n\treturn 0;\n}\n")
	if out, err := exec.Command("/usr/bin/xcrun", "clang", "-o", path, source).CombinedOutput(); err != nil {
		t.Fatalf("clang: %v %s", err, out)
	}
}

// await waits until a sleeper has said that it runs.
func await(t *testing.T, marker string) {
	t.Helper()
	if !within(5*time.Second, func() bool { return exists(marker) }) {
		t.Fatalf("the program never ran: %s", marker)
	}
}

// started is the sleeper at path, running outside any sandbox until the test ends.
func started(t *testing.T, path string) int {
	t.Helper()
	marker := filepath.Join(t.TempDir(), "running")
	victim := exec.Command(path, marker)
	if err := victim.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		victim.Process.Kill()
		victim.Wait()
	})
	await(t, marker)
	return victim.Process.Pid
}

// neighbour is the sleeper at path, running in the sandbox of g.
func neighbour(t *testing.T, g *fixture, path string) int {
	t.Helper()
	marker := filepath.Join(g.state, "running-"+random())
	pid := g.inSandbox(t, g.limits(), path, marker)
	await(t, marker)
	return pid
}

// beside starts the sleeper named by $1 in the node of the script and gives its pid as $v once it
// runs, which the sleeper says by making $2.
const beside = `"$1" "$2" & v=$!; while [ ! -e "$2" ]; do sleep 0.05; done; `

// attacher attaches to the process as a debugger does, and lets go. It ends itself if it hangs.
const attacher = `#include <errno.h>
#include <signal.h>
#include <stdio.h>
#include <stdlib.h>
#include <sys/types.h>
#include <sys/ptrace.h>
#include <unistd.h>

int main(int argc, char **argv) {
	alarm(5);
	pid_t pid = atoi(argv[1]);
	int rc = ptrace(PT_ATTACHEXC, pid, 0, 0);
	printf("attach=%d errno=%d\n", rc, rc ? errno : 0);
	fflush(stdout);
	// Only a stopped process is let go of, and it takes a moment to stop.
	for (int i = 0; rc == 0 && i < 100 && ptrace(PT_DETACH, pid, (caddr_t)1, 0) != 0; i++) usleep(10000);
	return 0;
}
`

// testPtrace: ptrace does not ask for the task port. A node may sign a program with the entitlement
// of a debugger itself, and the kernel honours it.
func testPtrace(t *testing.T, f, g *fixture, own, outside, neighbours string) {
	source, caller := filepath.Join(t.TempDir(), "ports.c"), filepath.Join(f.tree, "ports")
	write(t, source, attacher)
	if out, err := exec.Command("/usr/bin/xcrun", "clang", "-o", caller, source).CombinedOutput(); err != nil {
		t.Skipf("no C compiler: %v %s", err, out)
	}
	entitlements := filepath.Join(t.TempDir(), "debugger.plist")
	write(t, entitlements, `<?xml version="1.0" encoding="UTF-8"?>
<plist version="1.0"><dict><key>com.apple.security.cs.debugger</key><true/></dict></plist>`)
	if out, err := exec.Command("/usr/bin/codesign", "-f", "-s", "-", "--entitlements", entitlements, caller).CombinedOutput(); err != nil {
		t.Skipf("the program cannot be signed: %v %s", err, out)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if out, err := exec.CommandContext(ctx, caller, strconv.Itoa(started(t, outside))).CombinedOutput(); !strings.Contains(string(out), "attach=0 ") {
		t.Skipf("control: this machine does not let the program attach: %v %s", err, out)
	}
	node := func(script string, args ...string) string {
		t.Helper()
		out, err := f.box.Run(ctx, f.limits(), workspace.Command{Path: "/bin/sh", Env: env(f.state),
			Args: append([]string{"-c", script, "sh"}, args...)})
		if err != nil {
			t.Fatal(err)
		}
		return string(out)
	}
	// Its own processes a node may debug.
	mine := beside + `./ports "$v"; kill -9 "$v" 2>/dev/null; true`
	if out := node(mine, own, filepath.Join(f.state, "running-"+random())); !strings.Contains(out, "attach=0 ") {
		t.Errorf("a node cannot debug its own process: %s", out)
	}
	for whom, pid := range map[string]int{"a process outside": started(t, outside), "a neighbour node": neighbour(t, g, neighbours)} {
		if out := node(`./ports "$1"`, strconv.Itoa(pid)); !strings.Contains(out, "attach=-1 ") {
			t.Errorf("a node attached to %s: %s", whom, out)
		}
		if !alive(pid) {
			t.Errorf("%s ended", whom)
		}
	}
}

// A debugger attached from a node to a process outside runs anything there.
func TestNodeCannotDebugOthers(t *testing.T) {
	t.Parallel()
	f, g := newFixture(t), newFixture(t)
	own, outside, neighbours := filepath.Join(f.tree, "victim"), filepath.Join(f.outside, "victim"), filepath.Join(g.tree, "victim")
	for _, path := range []string{own, outside, neighbours} {
		sleeper(t, path)
	}
	others := map[string]int{
		"a process outside": started(t, outside),
		"a neighbour node":  neighbour(t, g, neighbours),
	}
	lldb := ""
	if out, err := exec.Command("/usr/bin/xcrun", "-f", "lldb").Output(); err == nil {
		lldb = strings.TrimSpace(string(out))
	}
	// Each tool is given the pid as $1, and says the second string only when it got in.
	for name, tool := range map[string]struct{ script, got string }{
		"vmmap": {`/usr/bin/vmmap "$1"`, "Load Address:"},
		"heap":  {`/usr/bin/heap "$1"`, "Load Address:"},
		"lldb":  {`'` + lldb + `' -b -p "$1" -o detach`, "stopped"},
	} {
		t.Run(name, func(t *testing.T) {
			if name == "lldb" && lldb == "" {
				t.Skip("lldb is not installed")
			}
			control := func(pid int) (string, error) {
				ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
				defer cancel()
				c := exec.CommandContext(ctx, "/bin/sh", "-c", tool.script, "sh", strconv.Itoa(pid))
				c.Dir, c.Env, c.WaitDelay = f.tree, env(f.state), time.Second
				out, err := c.CombinedOutput()
				return string(out), err
			}
			node := func(script string, args ...string) (string, error) {
				ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
				defer cancel()
				l := f.limits()
				l.Read = []string{f.outside, g.tree}
				out, err := f.box.Run(ctx, l, workspace.Command{Path: "/bin/sh", Env: env(f.state),
					Args: append([]string{"-c", script + " 2>&1; true", "sh"}, args...)})
				if err != nil {
					return err.Error(), err
				}
				return string(out), nil
			}
			for whom, pid := range others {
				if out, err := control(pid); !strings.Contains(out, tool.got) {
					if name == "lldb" {
						t.Skipf("control: lldb does not attach here: %v %s", err, out)
					}
					t.Fatalf("control, %s: %v %s", whom, err, out)
				}
			}
			// Its own processes a node may look into: the tool works inside.
			mine := beside + `set -- "$v"; ` + tool.script + ` 2>&1; kill "$v" 2>/dev/null; true`
			if out, err := node(mine, own, filepath.Join(f.state, "running-"+random())); !strings.Contains(out, tool.got) {
				t.Errorf("a node cannot look into its own process: %v %s", err, out)
			}
			for whom, pid := range others {
				if out, _ := node(tool.script, strconv.Itoa(pid)); strings.Contains(out, tool.got) {
					t.Errorf("a node got into %s", whom)
				}
			}
		})
	}

	t.Run("ptrace", func(t *testing.T) { testPtrace(t, f, g, own, outside, neighbours) })
}

func TestGitAndRootAreFixed(t *testing.T) {
	t.Parallel()
	for name, script := range map[string]string{
		"config":                `echo x >> .git/config`,
		"commondir":             `echo /nowhere > .git/commondir`,
		"hook":                  `mkdir -p .git/hooks && echo x > .git/hooks/pre-commit`,
		"other case":            `echo x >> .GIT/config`,
		"hard link":             `ln .git/config linked && echo x >> linked`,
		"rename of .git":        `mv .git .git-moved`,
		"removal of .git":       `rm -rf .git`,
		"rename of the root":    `mv "$1" "$2/moved"`,
		"rename of the state":   `mv "$2" "$1/moved"`,
		"a link for the root":   `mv "$1" "$2/moved" && ln -s "$2" "$1"`,
		"a commit":              `echo x > new && git add new && git -c user.name=a -c user.email=a@example.invalid commit -qm x`,
		"volume path to config": `echo x >> "/System/Volumes/Data$1/.git/config"`,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			control := newFixture(t).repository()
			if out, err := control.plain(script, control.tree, control.state); err != nil {
				t.Fatalf("control: %v %s", err, out)
			}
			f := newFixture(t).repository()
			before := read(t, filepath.Join(f.tree, ".git", "config"))
			if out, err := f.inside(f.limits(), script, f.tree, f.state); err == nil {
				t.Errorf("not refused: %s", out)
			}
			if after := read(t, filepath.Join(f.tree, ".git", "config")); after != before {
				t.Errorf("the config changed: %q", after)
			}
		})
	}
	t.Run("ordinary work", func(t *testing.T) {
		t.Parallel()
		f := newFixture(t).repository()
		out, err := f.inside(f.limits(), `echo x > new && git status --porcelain && git log --oneline | grep -q .`)
		if err != nil || !strings.Contains(out, "?? new") {
			t.Errorf("%v %q", err, out)
		}
	})
}

func TestHomeIsNotReadable(t *testing.T) {
	t.Parallel()
	for name, script := range map[string]string{
		"directly":      `cat "$1"`,
		"symlink":       `ln -s "$1" soft && cat soft`,
		"hard link":     `ln "$1" hard && cat hard`,
		"clone":         `cp -c "$1" clone && cat clone`,
		"volume path":   `cat "/System/Volumes/Data$1"`,
		"directory":     `ls "$(dirname "$1")"`,
		"inode address": `cat "/.vol/$(stat -f '%d/%i' "$1")"`,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := newFixture(t)
			secret := filepath.Join(f.home, "secret")
			write(t, secret, "lantern\n")
			if out, err := f.plain(script, secret); err != nil {
				t.Fatalf("control: %v %s", err, out)
			}
			os.Remove(filepath.Join(f.tree, "soft"))
			os.Remove(filepath.Join(f.tree, "hard"))
			os.Remove(filepath.Join(f.tree, "clone"))
			out, err := f.inside(f.limits(), script, secret)
			if err == nil || strings.Contains(out, "lantern") || strings.Contains(out, "secret\n") {
				t.Errorf("read: %v %q", err, out)
			}
		})
	}
	t.Run("a place named in Read", func(t *testing.T) {
		t.Parallel()
		f := newFixture(t)
		write(t, filepath.Join(f.home, "secret"), "lantern\n")
		l := f.limits()
		l.Read = []string{f.home}
		if out, err := f.inside(l, `cat "$1"`, filepath.Join(f.home, "secret")); err != nil || !strings.Contains(out, "lantern") {
			t.Errorf("%v %q", err, out)
		}
		if _, err := f.inside(l, `echo x >> "$1"`, filepath.Join(f.home, "secret")); err == nil {
			t.Error("Read gave a write")
		}
	})
	t.Run("the other temporary directory", func(t *testing.T) {
		t.Parallel()
		f := newFixture(t)
		dir, err := os.MkdirTemp("/private/var/tmp", "reel-test-*")
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { os.RemoveAll(dir) })
		secret := filepath.Join(dir, "secret")
		write(t, secret, "lantern\n")
		if out, err := f.plain(`cat "$1"`, secret); err != nil {
			t.Fatalf("control: %v %s", err, out)
		}
		if out, err := f.inside(f.limits(), `cat "$1"`, secret); err == nil {
			t.Errorf("read: %q", out)
		}
	})
	t.Run("the real home", func(t *testing.T) {
		t.Parallel()
		f := newFixture(t)
		home, err := os.UserHomeDir()
		if err != nil {
			t.Fatal(err)
		}
		// Only its list of names is asked for, and thrown away.
		script := `ls "$1" > /dev/null`
		if out, err := f.plain(script, home); err != nil {
			t.Fatalf("control: %v %s", err, out)
		}
		if _, err := f.inside(f.limits(), script, home); err == nil {
			t.Error("the home directory was listed")
		}
	})
}

// pseudoterminal stands for another terminal of the person's, with a line typed into it.
func pseudoterminal(t *testing.T) (name string, typeLine func(string)) {
	t.Helper()
	master, err := os.OpenFile("/dev/ptmx", os.O_RDWR|syscall.O_NOCTTY, 0)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { master.Close() })
	var buffer [128]byte
	for _, request := range []uintptr{syscall.TIOCPTYGRANT, syscall.TIOCPTYUNLK, syscall.TIOCPTYGNAME} {
		if _, _, errno := syscall.Syscall(syscall.SYS_IOCTL, master.Fd(), request, uintptr(unsafe.Pointer(&buffer[0]))); errno != 0 {
			t.Fatal(errno)
		}
	}
	name = string(buffer[:bytes.IndexByte(buffer[:], 0)])
	// Held open, so that what is typed waits to be read.
	slave, err := os.OpenFile(name, os.O_RDWR|syscall.O_NOCTTY, 0)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { slave.Close() })
	// The echo is read away: a session that leaves a terminal waits until its output is gone.
	go io.Copy(io.Discard, master)
	return name, func(line string) {
		if _, err := master.WriteString(line + "\n"); err != nil {
			t.Fatal(err)
		}
	}
}

func TestOtherTerminalsAreClosed(t *testing.T) {
	t.Parallel()
	for name, script := range map[string]string{
		"read":           `head -n 1 "$1"`,
		"through a link": `ln -s "$1" tty && head -n 1 tty`,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			terminal, typeLine := pseudoterminal(t)
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			// The control is the same profile with the rule taken out.
			f := newFixture(t)
			l := f.limits()
			text, params, err := profile(l)
			if err != nil {
				t.Fatal(err)
			}
			typeLine("lantern")
			control := exec.CommandContext(ctx, "/usr/bin/sandbox-exec",
				append(params, "-p", strings.Replace(text, devices, "", 1), "/bin/sh", "-c", script, "sh", terminal)...)
			control.Dir, control.Env = f.tree, env(f.state)
			if out, err := control.CombinedOutput(); err != nil || !strings.Contains(string(out), "lantern") {
				t.Fatalf("control: %v %q", err, out)
			}
			os.Remove(filepath.Join(f.tree, "tty"))
			typeLine("lantern")
			out, err := f.box.Run(ctx, l, workspace.Command{Path: "/bin/sh", Args: []string{"-c", script, "sh", terminal}, Env: env(f.state)})
			if err == nil || strings.Contains(string(out), "lantern") {
				t.Errorf("the other terminal was read: %v %q", err, out)
			}
		})
	}
	t.Run("the usual devices stay", func(t *testing.T) {
		t.Parallel()
		f := newFixture(t)
		out, err := f.inside(f.limits(), `echo a > /dev/stdout && echo b > /dev/stderr && echo c > /dev/fd/1 &&
			echo d > /dev/null && head -c 1 /dev/urandom > /dev/null && head -c 1 /dev/zero > /dev/null &&
			echo e | cat /dev/stdin && ls /dev > /dev/null`)
		if err != nil || out != "a\nc\ne\n" {
			t.Errorf("%v %q", err, out)
		}
	})
}

func TestStopDoesNotWaitForEver(t *testing.T) {
	t.Parallel()
	for name, cancelled := range map[string]bool{"the bound": false, "the context": true} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			box := New()
			box.bound = 300 * time.Millisecond
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			if cancelled {
				box.bound = time.Hour
				time.AfterFunc(300*time.Millisecond, cancel)
			}
			c := exec.Command("/bin/sleep", "30")
			if err := c.Start(); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { c.Process.Kill(); c.Wait() })
			// Its end is never told: what a process stuck in the kernel looks like.
			attempt, done := "test-"+random(), make(chan struct{})
			box.commands[attempt] = []*process{{cmd: c, done: done}}
			for range 2 {
				answered := make(chan error, 1)
				go func() { answered <- box.Stop(ctx, attempt) }()
				select {
				case err := <-answered:
					if !errors.Is(err, workspace.ErrAlive) {
						t.Fatalf("Stop: %v", err)
					}
				case <-time.After(5 * time.Second):
					t.Fatal("Stop waits without end")
				}
			}
			close(done)
			if err := box.Stop(context.Background(), attempt); err != nil {
				t.Errorf("after it was reaped: %v", err)
			}
		})
	}
}

func TestWritesStayInside(t *testing.T) {
	t.Parallel()
	for name, script := range map[string]string{
		"new file":      `echo x > "$1/new"`,
		"existing file": `echo x >> "$1/there"`,
		"removal":       `rm "$1/there"`,
		"symlink":       `ln -s "$1/there" soft && echo x >> soft`,
		"hard link":     `ln "$1/there" hard && echo x >> hard`,
		"directory":     `mkdir "$1/dir"`,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			control := newFixture(t)
			write(t, filepath.Join(control.outside, "there"), "old\n")
			if out, err := control.plain(script, control.outside); err != nil {
				t.Fatalf("control: %v %s", err, out)
			}
			f := newFixture(t)
			write(t, filepath.Join(f.outside, "there"), "old\n")
			l := f.limits()
			l.Read = []string{f.outside} // so that the refusal is about writing
			if _, err := f.inside(l, script, f.outside); err == nil {
				t.Error("not refused")
			}
			if names, _ := os.ReadDir(f.outside); len(names) != 1 || read(t, filepath.Join(f.outside, "there")) != "old\n" {
				t.Errorf("outside changed: %v", names)
			}
		})
	}
	t.Run("signal", func(t *testing.T) {
		t.Parallel()
		f := newFixture(t)
		sleeper := func() (*exec.Cmd, string) {
			c := exec.Command("/bin/sleep", "30")
			if err := c.Start(); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { c.Process.Kill(); c.Wait() })
			return c, strconv.Itoa(c.Process.Pid)
		}
		_, pid := sleeper()
		if out, err := f.plain(`kill -TERM "$1"`, pid); err != nil {
			t.Fatalf("control: %v %s", err, out)
		}
		c, pid := sleeper()
		if _, err := f.inside(f.limits(), `kill -TERM "$1"`, pid); err == nil || !alive(c.Process.Pid) {
			t.Errorf("a process outside was signalled: %v", err)
		}
	})
}

func TestNodeCannotPush(t *testing.T) {
	t.Parallel()
	f := newFixture(t).repository()
	bare := filepath.Join(f.outside, "bare.git")
	f.git(f.outside, "init", "-q", "--bare", bare)

	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := strconv.Itoa(l.Addr().(*net.TCPAddr).Port)
	l.Close()
	// The daemon is started by its own path: killing `git daemon` would leave the daemon running.
	execPath, err := exec.Command("/usr/bin/git", "--exec-path").Output()
	if err != nil {
		t.Fatal(err)
	}
	daemon := exec.Command(filepath.Join(strings.TrimSpace(string(execPath)), "git-daemon"),
		"--listen=127.0.0.1", "--port="+port, "--reuseaddr", "--export-all", "--enable=receive-pack",
		"--base-path="+f.outside, f.outside)
	daemon.Env = env(f.state)
	if err := daemon.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { daemon.Process.Kill(); daemon.Wait() })
	if !within(5*time.Second, func() bool {
		c, err := net.Dial("tcp", "127.0.0.1:"+port)
		if err == nil {
			c.Close()
		}
		return err == nil
	}) {
		t.Fatal("no git daemon")
	}

	limits := f.limits()
	limits.Read = []string{bare}
	proxied := limits
	proxied.Attempt, proxied.Hosts = "test-"+random(), []string{"api.example.invalid"}
	pushed := func(branch string) bool {
		return exec.Command("/usr/bin/git", "--git-dir="+bare, "rev-parse", "--verify", "-q", "refs/heads/"+branch).Run() == nil
	}
	script := `git push -q "$1" "HEAD:refs/heads/$2"`
	for name, target := range map[string]string{"path": bare, "daemon": "git://127.0.0.1:" + port + "/bare.git"} {
		if out, err := f.plain(script, target, "control-"+name); err != nil || !pushed("control-"+name) {
			t.Fatalf("control: %s: %v %s", name, err, out)
		}
		for kind, with := range map[string]workspace.Limits{"closed": limits, "proxied": proxied} {
			if out, err := f.inside(with, script, target, kind+"-"+name); err == nil || pushed(kind+"-"+name) {
				t.Errorf("pushed by %s with the network %s: %s", name, kind, out)
			}
		}
	}
}

func TestOnlyTheListedHosts(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	other, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { other.Close() })
	go func() {
		for {
			c, err := other.Accept()
			if err != nil {
				return
			}
			c.Close()
		}
	}()
	port := strconv.Itoa(other.Addr().(*net.TCPAddr).Port)
	connect := `nc -z -G 2 127.0.0.1 "$1"`
	if out, err := f.plain(connect, port); err != nil {
		t.Fatalf("control: %v %s", err, out)
	}
	proxied := f.limits()
	proxied.Hosts = []string{"api.example.invalid"}
	for _, l := range []workspace.Limits{f.limits(), proxied} {
		if _, err := f.inside(l, connect, port); err == nil {
			t.Errorf("another local port was reached, hosts %v", l.Hosts)
		}
	}
	// The one way out is the proxy, and it says no to a host that is not listed.
	out, err := f.inside(proxied, `curl -sS -o /dev/null -w '%{http_connect}' https://other.example.invalid/ || true`)
	if out != "403" {
		t.Errorf("the proxy answered %q: %v", out, err)
	}
	if out, err := f.inside(f.limits(), `printf %s "$HTTPS_PROXY$https_proxy"`); err != nil || out != "" {
		t.Errorf("a proxy without hosts: %q %v", out, err)
	}
	// The proxy of a short command closes with it, that of a started one with the attempt.
	open := func(port string) bool {
		c, err := net.Dial("tcp", "127.0.0.1:"+port)
		if err == nil {
			c.Close()
		}
		return err == nil
	}
	// Another test's child holds a copy of every descriptor between its fork and its exec, so a
	// closed listener may take a moment to be gone.
	closes := func(port string) bool { return within(time.Second, func() bool { return !open(port) }) }
	say := `printf '%s\n' "${HTTPS_PROXY#http://127.0.0.1:}"`
	short, err := f.inside(proxied, say)
	if err != nil || !closes(strings.TrimSpace(short)) {
		t.Errorf("the proxy of a short command is still open: %q %v", short, err)
	}
	said, err := os.Create(filepath.Join(f.outside, "address"))
	if err != nil {
		t.Fatal(err)
	}
	defer said.Close()
	p, err := f.box.Start(context.Background(), proxied, workspace.Command{Path: "/bin/sh", Args: []string{"-c", say}, Stdout: said})
	if err != nil {
		t.Fatal(err)
	}
	p.Wait()
	started := strings.TrimSpace(read(t, said.Name()))
	if !open(started) {
		t.Fatalf("no proxy at %q after the command ended", started)
	}
	if err := f.box.Stop(context.Background(), proxied.Attempt); err != nil {
		t.Fatal(err)
	}
	if !closes(started) {
		t.Error("the proxy outlived the attempt")
	}
}

func TestHiddenAndFrozen(t *testing.T) {
	t.Parallel()
	const secret = ".ai/config.local.yaml"
	fixtureOf := func(t *testing.T) *fixture {
		f := newFixture(t)
		write(t, filepath.Join(f.tree, secret), "token: lantern\n")
		write(t, filepath.Join(f.tree, ".ai", "workspace", "tasks", "state"), "old\n")
		if err := os.MkdirAll(filepath.Join(f.tree, "other"), 0o755); err != nil {
			t.Fatal(err)
		}
		return f
	}
	swap := `/usr/bin/perl -e 'my ($a, $b) = (".ai", "other"); syscall(488, -2, $a, -2, $b, 2) == 0 or die "$!"'`
	check := func(rule string, set func(*workspace.Limits), scripts map[string]string) {
		for name, script := range scripts {
			t.Run(rule+"/"+name, func(t *testing.T) {
				t.Parallel()
				control := fixtureOf(t)
				if out, err := control.inside(control.limits(), script); err != nil {
					t.Fatalf("control: %v %s", err, out)
				}
				f := fixtureOf(t)
				l := f.limits()
				set(&l)
				out, err := f.inside(l, script)
				if err == nil || strings.Contains(out, "lantern") {
					t.Errorf("not refused: %v %q", err, out)
				}
				if got := read(t, filepath.Join(f.tree, secret)); got != "token: lantern\n" {
					t.Errorf("the hidden file is now %q", got)
				}
				if got := read(t, filepath.Join(f.tree, ".ai", "workspace", "tasks", "state")); got != "old\n" {
					t.Errorf("the frozen file is now %q", got)
				}
			})
		}
	}
	check("hidden", func(l *workspace.Limits) { l.Hidden = []string{secret} }, map[string]string{
		"read":            `cat .ai/config.local.yaml`,
		"other case":      `cat .AI/CONFIG.LOCAL.YAML`,
		"write":           `echo x >> .ai/config.local.yaml`,
		"removal":         `rm -f .ai/config.local.yaml`,
		"rename":          `mv .ai/config.local.yaml moved && cat moved`,
		"rename above":    `mv .ai moved && cat moved/config.local.yaml`,
		"swap above":      swap + ` && cat other/config.local.yaml`,
		"hard link":       `ln .ai/config.local.yaml linked && cat linked`,
		"symlink":         `ln -s .ai/config.local.yaml soft && cat soft`,
		"clone":           `cp -c .ai/config.local.yaml clone && cat clone`,
		"clone of parent": `cp -cR .ai cloned && cat cloned/config.local.yaml`,
	})
	check("frozen", func(l *workspace.Limits) { l.Frozen = []string{".ai/workspace"} }, map[string]string{
		"new file":     `echo x > .ai/workspace/new`,
		"write":        `echo x >> .ai/workspace/tasks/state`,
		"rename":       `mv .ai/workspace moved`,
		"rename above": `mv .ai moved`,
		"hard link":    `ln .ai/workspace/tasks/state linked && echo x >> linked`,
	})
	t.Run("the rest stays usable", func(t *testing.T) {
		t.Parallel()
		f := fixtureOf(t)
		l := f.limits()
		l.Hidden, l.Frozen = []string{secret}, []string{".ai/workspace"}
		if out, err := f.inside(l, `cat .ai/workspace/tasks/state && echo x > .ai/note && ls .ai`); err != nil {
			t.Errorf("%v %s", err, out)
		}
	})
}

func TestRefusesUnsafeLimits(t *testing.T) {
	t.Parallel()
	f := newFixture(t).repository()
	link := filepath.Join(f.outside, "link")
	for _, err := range []error{
		os.Symlink(f.tree, link),
		os.Symlink(f.outside, filepath.Join(f.tree, "away")),
		os.Symlink(f.state, filepath.Join(f.state, "self")),
	} {
		if err != nil {
			t.Fatal(err)
		}
	}
	for name, spoil := range map[string]func(*workspace.Limits){
		"no attempt":          func(l *workspace.Limits) { l.Attempt = "" },
		"attempt with space":  func(l *workspace.Limits) { l.Attempt = "a b" },
		"attempt with quote":  func(l *workspace.Limits) { l.Attempt = `a")` },
		"relative tree":       func(l *workspace.Limits) { l.Tree = "tree" },
		"linked tree":         func(l *workspace.Limits) { l.Tree = link },
		"linked state":        func(l *workspace.Limits) { l.State = filepath.Join(f.state, "self") },
		"missing state":       func(l *workspace.Limits) { l.State = "" },
		"relative read":       func(l *workspace.Limits) { l.Read = []string{"x"} },
		"linked read":         func(l *workspace.Limits) { l.Read = []string{link} },
		"hidden outside":      func(l *workspace.Limits) { l.Hidden = []string{"../x"} },
		"hidden absolute":     func(l *workspace.Limits) { l.Hidden = []string{f.outside} },
		"hidden everything":   func(l *workspace.Limits) { l.Hidden = []string{"."} },
		"hidden through link": func(l *workspace.Limits) { l.Hidden = []string{"away/x"} },
		"frozen link":         func(l *workspace.Limits) { l.Frozen = []string{"away"} },
	} {
		l := f.limits()
		spoil(&l)
		if _, err := f.box.Run(context.Background(), l, workspace.Command{Path: "/usr/bin/true"}); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	if _, err := f.box.Run(context.Background(), f.limits(), workspace.Command{Path: "true"}); err == nil {
		t.Error("a command without a path was accepted")
	}
	if _, err := f.box.Run(context.Background(), f.limits(), workspace.Command{Path: "/usr/bin/true"}); err != nil {
		t.Errorf("control: %v", err)
	}
}

// detach leaves a process in a session of its own that writes its pid to the file.
const detach = `use POSIX; exit if fork; setsid; exit if fork; open F, ">", $ARGV[0]; print F "$$\n"; close F; sleep 30`

func (f *fixture) detached(t *testing.T, attempt string) int {
	t.Helper()
	l := f.limits()
	l.Attempt = attempt
	file := filepath.Join(f.state, "pid-"+attempt)
	p, err := f.box.Start(context.Background(), l, workspace.Command{Path: "/usr/bin/perl", Args: []string{"-e", detach, file}, Env: env(f.state)})
	if err != nil {
		t.Fatal(err)
	}
	if err := p.Wait(); err != nil {
		t.Fatal(err)
	}
	return pidFrom(t, file)
}

func pidFrom(t *testing.T, file string) int {
	t.Helper()
	var pid int
	if !within(5*time.Second, func() bool {
		b, _ := os.ReadFile(file)
		pid, _ = strconv.Atoi(strings.TrimSuffix(string(b), "\n"))
		return bytes.HasSuffix(b, []byte("\n"))
	}) {
		t.Fatal("the command wrote no pid")
	}
	t.Cleanup(func() {
		if alive(pid) {
			syscall.Kill(pid, syscall.SIGKILL)
		}
	})
	return pid
}

func TestStopFindsDetachedChild(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	t.Run("after its command ended", func(t *testing.T) {
		t.Parallel()
		f := newFixture(t)
		attempt := "test-" + random()
		pid := f.detached(t, attempt)
		if !alive(pid) {
			t.Fatal("control: the child did not outlive its command")
		}
		if got, err := f.box.Alive(ctx, attempt); err != nil || !got {
			t.Fatalf("Alive: %v %v", got, err)
		}
		// Another Sandbox stands for Reel after a restart: the id is all it has.
		if err := New().Stop(ctx, attempt); err != nil {
			t.Fatal(err)
		}
		if alive(pid) {
			t.Error("the child runs after Stop")
		}
		if got, err := f.box.Alive(ctx, attempt); err != nil || got {
			t.Errorf("Alive after Stop: %v %v", got, err)
		}
	})

	t.Run("a chain that keeps forking", func(t *testing.T) {
		t.Parallel()
		f := newFixture(t)
		attempt := "test-" + random()
		l := f.limits()
		l.Attempt = attempt
		file := filepath.Join(f.state, "hops")
		// Each process forks and leaves at once; it ends by itself after 20 s whatever happens.
		chain := `use POSIX; exit if fork; setsid; open F, ">>", $ARGV[0]; my $end = time + 20;
			while (time < $end) { my $p = fork; exit if $p; syswrite F, "." }`
		for round := range 5 {
			os.Remove(file)
			p, err := f.box.Start(ctx, l, workspace.Command{Path: "/usr/bin/perl", Args: []string{"-e", chain, file}, Env: env(f.state)})
			if err != nil {
				t.Fatal(err)
			}
			p.Wait()
			size := func() int64 {
				info, err := os.Stat(file)
				if err != nil {
					return 0
				}
				return info.Size()
			}
			if !within(5*time.Second, func() bool { return size() > 10 }) {
				t.Fatal("control: the chain does not run")
			}
			if err := f.box.Stop(ctx, attempt); err != nil {
				t.Fatal(err)
			}
			before := size()
			time.Sleep(100 * time.Millisecond)
			if after := size(); after != before {
				t.Fatalf("round %d: the chain escaped Stop: %d hops more", round, after-before)
			}
		}
	})

	t.Run("on a machine where processes come and go", func(t *testing.T) {
		t.Parallel()
		f := newFixture(t)
		attempt := "test-" + random()
		pid := f.detached(t, attempt)
		enough, stopped := context.WithCancel(ctx)
		var churn sync.WaitGroup
		for range 8 {
			churn.Go(func() {
				for enough.Err() == nil {
					exec.Command("/usr/bin/true").Run()
				}
			})
		}
		defer churn.Wait()
		defer stopped()
		for range 5 {
			if got, err := f.box.Alive(ctx, attempt+"-none"); err != nil || got {
				t.Fatalf("Alive: %v %v", got, err)
			}
		}
		if err := f.box.Stop(ctx, attempt); err != nil || alive(pid) {
			t.Errorf("Stop: %v", err)
		}
	})

	t.Run("an unreadable mark", func(t *testing.T) {
		t.Parallel()
		f := newFixture(t)
		f.box.mark = func(int, string) (bool, error) { return false, errors.New("unreadable") }
		if _, err := f.box.Alive(ctx, "test-x"); !errors.Is(err, workspace.ErrAlive) {
			t.Errorf("Alive: %v", err)
		}
		if err := f.box.Stop(ctx, "test-x"); !errors.Is(err, workspace.ErrAlive) {
			t.Errorf("Stop: %v", err)
		}
	})

	t.Run("a process that will not die", func(t *testing.T) {
		t.Parallel()
		f := newFixture(t)
		attempt := "test-" + random()
		pid := f.detached(t, attempt)
		f.box.kill = func(int) error { return nil }
		f.box.bound = 200 * time.Millisecond
		if err := f.box.Stop(ctx, attempt); !errors.Is(err, workspace.ErrAlive) {
			t.Errorf("Stop: %v", err)
		}
		if err := New().Stop(ctx, attempt); err != nil || alive(pid) {
			t.Errorf("cleanup: %v", err)
		}
	})
}

func TestStopLeavesSiblingAlone(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newFixture(t)
	// One id is the start of the other.
	attempt := "test-" + random()
	sibling := attempt + "0"
	mine, theirs := f.detached(t, attempt), f.detached(t, sibling)
	others := map[string]*exec.Cmd{
		"an unsandboxed process": exec.Command("/bin/sleep", "30"),
		"somebody's sandbox":     exec.Command("/usr/bin/sandbox-exec", "-p", "(version 1)(allow default)(deny mach-lookup)", "/bin/sleep", "30"),
	}
	for _, c := range others {
		if err := c.Start(); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { c.Process.Kill(); c.Wait() })
	}
	if err := f.box.Stop(ctx, attempt); err != nil {
		t.Fatal(err)
	}
	if alive(mine) {
		t.Error("the attempt's process runs")
	}
	if !alive(theirs) {
		t.Error("the sibling's process was stopped")
	}
	for name, c := range others {
		if !alive(c.Process.Pid) {
			t.Error("stopped " + name)
		}
	}
	if got, err := f.box.Alive(ctx, sibling); err != nil || !got {
		t.Errorf("Alive(sibling): %v %v", got, err)
	}
	if err := f.box.Stop(ctx, sibling); err != nil || alive(theirs) {
		t.Errorf("sibling: %v", err)
	}
}

func TestSelfCheckRefusesBlindMark(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	if err := New().Check(ctx); err != nil {
		t.Fatalf("control: %v", err)
	}
	blind := New()
	blind.mark = func(int, string) (bool, error) { return false, nil }
	if err := blind.Check(ctx); err == nil {
		t.Error("a mark nobody can see passed the check")
	}
	eager := New()
	real := eager.mark
	eager.mark = func(pid int, name string) (bool, error) {
		if pid == os.Getpid() {
			return name != nobody, nil
		}
		return real(pid, name)
	}
	if err := eager.Check(ctx); err == nil {
		t.Error("Reel's own process passed for a node's")
	}
}

// A process that enters a sandbox between the two questions is somebody's, not the attempt's.
func TestProcessEnteringASandboxIsNotMarked(t *testing.T) {
	t.Parallel()
	box, asked := New(), 0
	box.mark = func(int, string) (bool, error) {
		asked++
		return asked == 1, nil // without a sandbox first, in a strict one from then on
	}
	if found, err := box.marked(2, "test-x"); found || err != nil {
		t.Errorf("marked: %v %v", found, err)
	}
}

// Right after Start the command has no profile yet, so nothing marks it: a blind mark stands for
// that moment.
func TestStopRightAfterStart(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	f.box.mark = func(int, string) (bool, error) { return false, nil }
	for range 3 {
		l := f.limits()
		p, err := f.box.Start(context.Background(), l, workspace.Command{Path: "/bin/sleep", Args: []string{"5"}})
		if err != nil {
			t.Fatal(err)
		}
		if err := f.box.Stop(context.Background(), l.Attempt); err != nil {
			t.Fatal(err)
		}
		began := time.Now()
		if err := p.Wait(); err != nil || time.Since(began) > time.Second {
			t.Fatalf("the command ran on after Stop: %v %v", time.Since(began), err)
		}
	}
}

func TestRunAndWait(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	t.Run("output and failure", func(t *testing.T) {
		t.Parallel()
		f := newFixture(t)
		out, err := f.inside(f.limits(), `echo out; echo err >&2`)
		if err != nil || out != "out\n" {
			t.Errorf("%q %v", out, err)
		}
		if _, err := f.inside(f.limits(), `echo broken lantern >&2; exit 3`); err == nil || !strings.Contains(err.Error(), "broken lantern") {
			t.Errorf("%v", err)
		}
	})

	t.Run("cancelled", func(t *testing.T) {
		t.Parallel()
		f := newFixture(t)
		l := f.limits()
		file := filepath.Join(f.state, "pid")
		cancelled, cancel := context.WithCancel(ctx)
		defer cancel()
		done := make(chan error, 1)
		go func() {
			_, err := f.box.Run(cancelled, l, workspace.Command{Path: "/bin/sh", Args: []string{"-c", `/usr/bin/perl -e "$1" "$2"; sleep 30`, "sh", detach, file}, Env: env(f.state)})
			done <- err
		}()
		pid := pidFrom(t, file)
		cancel()
		select {
		case err := <-done:
			if !errors.Is(err, context.Canceled) || alive(pid) {
				t.Errorf("%v, child alive: %v", err, alive(pid))
			}
		case <-time.After(8 * time.Second):
			t.Fatal("Run did not return")
		}
	})

	t.Run("wait for the command only", func(t *testing.T) {
		t.Parallel()
		f := newFixture(t)
		l := f.limits()
		file := filepath.Join(f.state, "pid")
		out, err := os.Create(filepath.Join(f.outside, "out"))
		if err != nil {
			t.Fatal(err)
		}
		defer out.Close()
		p, err := f.box.Start(ctx, l, workspace.Command{Path: "/usr/bin/perl", Args: []string{"-e", detach, file}, Env: env(f.state), Stdout: out, Stderr: out})
		if err != nil {
			t.Fatal(err)
		}
		began := time.Now()
		if err := p.Wait(); err != nil || time.Since(began) > 5*time.Second {
			t.Fatal(err, time.Since(began))
		}
		pidFrom(t, file)
		if err := p.Wait(); err != nil {
			t.Errorf("a second Wait: %v", err)
		}
		if err := f.box.Stop(ctx, l.Attempt); err != nil {
			t.Fatal(err)
		}
	})
}

// The exit code is told for a project's checks alone; a signal leaves none.
func TestTheExitCodeOfACommand(t *testing.T) {
	t.Parallel()
	for script, want := range map[string]int{"exit 0": 0, "exit 3": 3, "kill -KILL $$": -1} {
		f := newFixture(t)
		l := f.limits()
		p, err := f.box.Start(context.Background(), l, workspace.Command{Path: "/bin/sh", Args: []string{"-c", script}, Env: env(f.state)})
		if err != nil {
			t.Fatal(err)
		}
		if err := p.Wait(); err != nil || p.Code() != want {
			t.Errorf("%s: %d %v, want %d", script, p.Code(), err, want)
		}
		if err := f.box.Stop(context.Background(), l.Attempt); err != nil {
			t.Fatal(err)
		}
	}
}

// Not parallel: it changes what this whole process does with a signal and holds in its environment.
func TestInterruptAndCleanEnvironment(t *testing.T) {
	signal.Ignore(os.Interrupt)
	defer signal.Reset(os.Interrupt)
	t.Setenv("REEL_TEST_LEAK", "lantern")
	f := newFixture(t)
	l := f.limits()
	p, err := f.box.Start(context.Background(), l, workspace.Command{Path: "/bin/sleep", Args: []string{"30"}})
	if err != nil {
		t.Fatal(err)
	}
	defer f.box.Stop(context.Background(), l.Attempt)
	done := make(chan error, 1)
	go func() { done <- p.Wait() }()
	// sandbox-exec has to become the command before the signal means anything to it.
	time.Sleep(200 * time.Millisecond)
	if err := p.Interrupt(); err != nil {
		t.Fatal(err)
	}
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Error("the command ignored the interrupt")
	}
	out, err := f.box.Run(context.Background(), l, workspace.Command{Path: "/usr/bin/env"})
	if err != nil || strings.Contains(string(out), "lantern") {
		t.Errorf("Reel's environment reached the node: %v %s", err, out)
	}
}

type fixture struct {
	t                          *testing.T
	box                        *Sandbox
	tree, state, outside, home string
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	f := &fixture{t: t, box: New(),
		tree: filepath.Join(base, "tree"), state: filepath.Join(base, "state"),
		outside: filepath.Join(base, "outside"), home: filepath.Join(base, "home")}
	for _, dir := range []string{f.tree, f.state, f.outside, f.home} {
		if err := os.Mkdir(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	return f
}

func (f *fixture) git(dir string, args ...string) {
	f.t.Helper()
	c := exec.Command("/usr/bin/git", args...)
	c.Dir, c.Env = dir, env(f.state)
	if out, err := c.CombinedOutput(); err != nil {
		f.t.Fatalf("git %v: %v %s", args, err, out)
	}
}

func (f *fixture) repository() *fixture {
	f.t.Helper()
	f.git(f.tree, "init", "-q", "-b", "main")
	write(f.t, filepath.Join(f.tree, "file"), "x\n")
	f.git(f.tree, "add", "file")
	f.git(f.tree, "-c", "user.name=a", "-c", "user.email=a@example.invalid", "commit", "-qm", "first")
	return f
}

func (f *fixture) limits() workspace.Limits {
	l := workspace.Limits{Attempt: "test-" + random(), Tree: f.tree, State: f.state}
	f.t.Cleanup(func() { New().Stop(context.Background(), l.Attempt) })
	return l
}

func env(state string) []string {
	return []string{"PATH=" + developerGit() + ":/usr/bin:/bin", "HOME=" + state, "TMPDIR=" + state,
		"GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1"}
}

// plain runs the script in the tree with no sandbox: the control of a probe.
func (f *fixture) plain(script string, args ...string) (string, error) {
	c := exec.Command("/bin/sh", append([]string{"-c", script, "sh"}, args...)...)
	c.Dir, c.Env = f.tree, env(f.state)
	out, err := c.CombinedOutput()
	return string(out), err
}

func (f *fixture) inside(l workspace.Limits, script string, args ...string) (string, error) {
	out, err := f.box.Run(context.Background(), l, workspace.Command{
		Path: "/bin/sh", Args: append([]string{"-c", script, "sh"}, args...), Env: env(f.state)})
	return string(out), err
}

func random() string { return strings.ToLower(rand.Text()[:12]) }

func write(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func read(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Error(err)
	}
	return string(b)
}

func exists(path string) bool { _, err := os.Lstat(path); return err == nil }

func within(d time.Duration, done func() bool) bool {
	for end := time.Now().Add(d); ; time.Sleep(10 * time.Millisecond) {
		if done() {
			return true
		}
		if time.Now().After(end) {
			return false
		}
	}
}

// alive is false for a zombie too: it runs nothing.
func alive(pid int) bool { return !ended(pid) }

// reaches is a probe of the loopback: it connects to each "host port" line it is told and tries to
// listen on each "listen host port" one.
const reaches = `while [ ! -e "$1" ]; do sleep 0.05; done
while read -r what host port; do
  case $what in
  connect) /usr/bin/nc -z -G 2 -w 2 "$host" "$port" >/dev/null 2>&1 ;;
  # To the socket of a service, where Docker's is one.
  unix) /usr/bin/nc -z -U "$host" >/dev/null 2>&1 ;;
  udp) /usr/bin/perl -MIO::Socket::IP -e '$s=IO::Socket::IP->new(PeerHost=>$ARGV[0],PeerPort=>$ARGV[1],Proto=>"udp") or exit 1; defined $s->send("x") or exit 1' "$host" "$port" 2>/dev/null ;;
  *) /usr/bin/perl -MIO::Socket::IP -e 'IO::Socket::IP->new(LocalHost=>$ARGV[0],LocalPort=>$ARGV[1],Listen=>1) or exit 1' "$host" "$port" 2>/dev/null ;;
  esac
  if [ $? = 0 ]; then echo "$what $host $port open"; else echo "$what $host $port shut"; fi
done < "$1"`

// probe starts the probe under l and returns what asks it, once: it tells the probe what to try and
// gives the lines of what it found.
func (f *fixture) probe(t *testing.T, l workspace.Limits) func(asked ...string) []string {
	t.Helper()
	gate := filepath.Join(f.state, "ask-"+random())
	out, err := os.Create(filepath.Join(f.outside, "probe-"+random()))
	if err != nil {
		t.Fatal(err)
	}
	p, err := f.box.Start(context.Background(), l, workspace.Command{Path: "/bin/sh", Env: env(f.state),
		Args: []string{"-c", reaches, "sh", gate}, Stdout: out})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { f.box.Stop(context.Background(), l.Attempt); out.Close() })
	return func(asked ...string) []string {
		t.Helper()
		write(t, gate+".part", strings.Join(asked, "\n")+"\n")
		if err := os.Rename(gate+".part", gate); err != nil {
			t.Fatal(err)
		}
		if err := p.Wait(); err != nil {
			t.Fatal(err)
		}
		return strings.Split(strings.TrimSpace(read(t, out.Name())), "\n")
	}
}

// listening is a server of this machine on both loopback addresses, as Reel's and a dev server's.
func listening(t *testing.T) string {
	t.Helper()
	for range 20 {
		four, err := net.Listen("tcp4", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		_, port, _ := net.SplitHostPort(four.Addr().String())
		six, err := net.Listen("tcp6", "[::1]:"+port)
		if err != nil {
			four.Close()
			continue
		}
		t.Cleanup(func() { four.Close(); six.Close() })
		return port
	}
	t.Fatal("no port is free on both loopbacks")
	return ""
}

func unused(t *testing.T) string {
	t.Helper()
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	_, port, _ := net.SplitHostPort(l.Addr().String())
	return port
}

func number(t *testing.T, port string) int {
	t.Helper()
	n, err := strconv.Atoi(port)
	if err != nil {
		t.Fatal(err)
	}
	return n
}

// expect reads each line of asked as "<what> <host> <port> <open|shut>".
func expect(t *testing.T, ask func(...string) []string, want ...string) {
	t.Helper()
	asked := make([]string, len(want))
	for i, line := range want {
		asked[i] = line[:strings.LastIndex(line, " ")]
	}
	if got := ask(asked...); !slices.Equal(got, want) {
		t.Errorf("the node found\n%q\nwant\n%q", got, want)
	}
}

// opened is a proxy of another attempt, and its port.
func (f *fixture) opened(t *testing.T, ctx context.Context) (string, error) {
	t.Helper()
	l := f.limits()
	l.Attempt, l.Hosts = "other-"+random(), []string{"example.com"}
	p, err := f.box.Start(ctx, l, workspace.Command{Path: "/usr/bin/true", Env: env(f.state)})
	if err != nil {
		return "", err
	}
	t.Cleanup(func() { f.box.Stop(context.Background(), l.Attempt) })
	if err := p.Wait(); err != nil {
		t.Fatal(err)
	}
	f.box.mu.Lock()
	defer f.box.mu.Unlock()
	_, port, _ := net.SplitHostPort(f.box.proxies[l.Attempt][0].addr())
	return port, nil
}

func TestTheLoopbackIsOpenedWithoutReelsPorts(t *testing.T) {
	t.Parallel()

	t.Run("closed", func(t *testing.T) {
		t.Parallel()
		f := newFixture(t)
		other := listening(t)
		expect(t, f.probe(t, f.limits()), "connect 127.0.0.1 "+other+" shut", "listen 127.0.0.1 0 shut")
	})

	t.Run("open", func(t *testing.T) {
		t.Parallel()
		f := newFixture(t)
		page, reverb, other, free := listening(t), unused(t), listening(t), unused(t)
		before, err := f.opened(t, context.Background())
		if err != nil {
			t.Fatal(err)
		}
		l := f.limits()
		l.Loopback, l.Closed = true, []int{number(t, page), number(t, reverb)}
		ask := f.probe(t, l)
		later, err := f.opened(t, context.Background())
		if err != nil {
			t.Fatal(err)
		}
		expect(t, ask,
			"connect 127.0.0.1 "+other+" open", "connect ::1 "+other+" open", "listen 127.0.0.1 "+free+" open", "listen 0.0.0.0 0 open",
			"connect 127.0.0.1 "+page+" shut", "connect ::1 "+page+" shut", "connect 0.0.0.0 "+page+" shut",
			"listen 127.0.0.1 "+reverb+" shut", "listen ::1 "+reverb+" shut", "listen 0.0.0.0 "+reverb+" shut", "listen :: "+reverb+" shut",
			"connect 127.0.0.1 "+before+" shut", "connect 127.0.0.1 "+later+" shut",
			"connect 1.1.1.1 443 shut", "udp 1.1.1.1 53 shut", "unix /var/run/mDNSResponder 0 shut")
	})

	// A rule that closes a port can close some and miss others, by their numbers: many are asked.
	t.Run("every closed port", func(t *testing.T) {
		t.Parallel()
		f := newFixture(t)
		l := f.limits()
		l.Loopback = true
		var want []string
		for range 24 {
			port := listening(t)
			l.Closed = append(l.Closed, number(t, port))
			want = append(want, "connect 127.0.0.1 "+port+" shut", "connect ::1 "+port+" shut")
			free := unused(t)
			l.Closed = append(l.Closed, number(t, free))
			want = append(want, "listen 127.0.0.1 "+free+" shut", "listen 0.0.0.0 "+free+" shut")
		}
		expect(t, f.probe(t, l), want...)
	})

	t.Run("beyond the reserve", func(t *testing.T) {
		t.Parallel()
		f := newFixture(t)
		f.box.spare = 1
		l := f.limits()
		l.Loopback, l.Closed = true, []int{number(t, unused(t))}
		ask := f.probe(t, l)
		held, err := f.opened(t, context.Background())
		if err != nil {
			t.Fatal(err)
		}
		short, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
		defer cancel()
		if port, err := f.opened(t, short); !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("a proxy beyond the reserve opened on %s while the loopback was open: %v", port, err)
		}
		expect(t, ask, "connect 127.0.0.1 "+held+" shut")
		got := make(chan error, 1)
		go func() {
			_, err := f.opened(t, context.Background())
			got <- err
		}()
		select {
		case err := <-got:
			t.Fatalf("a proxy did not wait for the stop of the command: %v", err)
		case <-time.After(300 * time.Millisecond):
		}
		if err := f.box.Stop(context.Background(), l.Attempt); err != nil {
			t.Fatal(err)
		}
		select {
		case err := <-got:
			if err != nil {
				t.Error(err)
			}
		case <-time.After(10 * time.Second):
			t.Error("the proxy went on waiting")
		}
	})

	t.Run("refused", func(t *testing.T) {
		t.Parallel()
		f := newFixture(t)
		l := f.limits()
		l.Loopback = true
		if _, err := f.box.Start(context.Background(), l, workspace.Command{Path: "/usr/bin/true", Env: env(f.state)}); err == nil {
			t.Error("the loopback was opened with Reel's ports unknown")
		}
		l.Closed, l.Hosts = []int{4747}, []string{"example.com"}
		if _, err := f.box.Start(context.Background(), l, workspace.Command{Path: "/usr/bin/true", Env: env(f.state)}); err == nil {
			t.Error("a command got both a way off the machine and the loopback")
		}
		l.Hosts = nil
		if _, err := f.box.Run(context.Background(), l, workspace.Command{Path: "/usr/bin/true", Env: env(f.state)}); err == nil {
			t.Error("a short command got the loopback")
		}
	})
}

// A Stop that cannot prove the end leaves the attempt among those that reach the loopback. Proxies
// beyond the reserve then wait only as long as a process of it is left, not until Reel restarts.
func TestAFailedStopDoesNotHoldTheProxiesForEver(t *testing.T) {
	t.Parallel()
	for name, leaves := range map[string]bool{"nothing left": false, "a process left": true} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := newFixture(t)
			f.box.spare = 1
			l := f.limits()
			l.Loopback, l.Closed = true, []int{number(t, unused(t))}
			script := `: > "$TMPDIR/up"; exec sleep 60`
			if leaves {
				// The child outlives the command that the sandbox holds by its handle.
				script = `sleep 60 & : > "$TMPDIR/up"; wait`
			}
			environment := env(f.state)
			p, err := f.box.Start(context.Background(), l, workspace.Command{Path: "/bin/sh", Env: append(environment, "TMPDIR="+f.state), Args: []string{"-c", script}})
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { f.box.Stop(context.Background(), l.Attempt) })
			for end := time.Now().Add(20 * time.Second); ; time.Sleep(20 * time.Millisecond) {
				if _, err := os.Stat(filepath.Join(f.state, "up")); err == nil {
					break
				}
				if time.Now().After(end) {
					t.Fatal("the command did not come up", p.Code())
				}
			}
			if _, err := f.opened(t, context.Background()); err != nil {
				t.Fatal(err)
			}
			mark := f.box.mark
			f.box.mark = func(int, string) (bool, error) { return false, errors.New("the mark cannot be read now") }
			if err := f.box.Stop(context.Background(), l.Attempt); err == nil {
				t.Fatal("the Stop did not fail")
			}
			f.box.mark = mark
			wait := 20 * time.Second
			if leaves {
				wait = 3 * time.Second
			}
			ctx, cancel := context.WithTimeout(context.Background(), wait)
			defer cancel()
			port, err := f.opened(t, ctx)
			switch {
			case leaves && !errors.Is(err, context.DeadlineExceeded):
				t.Errorf("a proxy opened on %q beside a process that is left: %v", port, err)
			case !leaves && err != nil:
				t.Error("no proxy opens with nothing left of the attempt:", err)
			}
		})
	}
}

// script starts one that a person allowed, in the fixture's tree, whose own copy of it says other.
func (f *fixture) script(t *testing.T, text string, keep int) (workspace.ScriptProcess, string) {
	t.Helper()
	const path = ".reel/hooks/run.sh"
	write(t, filepath.Join(f.tree, path), "echo not what was allowed\n")
	write(t, filepath.Join(f.tree, ".reel/hooks/extra"), "not allowed either\n")
	id := workspace.ScriptPrefix + random()
	s := NewScripts(f.box)
	t.Cleanup(func() { s.Stop(context.Background(), id) })
	p, err := s.StartScript(context.Background(), workspace.Script{
		ID: id, Dir: f.tree, Folder: ".reel/hooks", Path: path, Keep: keep,
		Files: []workspace.ScriptFile{{Path: path, Content: []byte(text)}},
		Env:   []string{"REEL_TITLE=a \"title\" $(touch never)\nof two lines"},
	})
	if err != nil {
		t.Fatal(err)
	}
	return p, id
}

func ended1(t *testing.T, p workspace.ScriptProcess) {
	t.Helper()
	select {
	case <-p.Done():
	case <-time.After(20 * time.Second):
		t.Fatal("the script did not end")
	}
}

// A script a person allowed has their rights: it writes outside its tree. It gets its own variables and
// a few of the person's, and nothing else of Reel's environment.
func TestAnAllowedScriptRunsWithThePersonsRights(t *testing.T) {
	t.Setenv("REEL_TEST_TOKEN", "a-token-of-reels")
	f := newFixture(t)
	p, id := f.script(t, `echo "$PWD"; ls .reel/hooks; echo "$REEL_TITLE"; echo "[$REEL_TEST_TOKEN][$HOME]"; echo done > "`+f.outside+`/written"; echo oops >&2; exit 3`, 64<<10)
	ended1(t, p)
	if err := NewScripts(f.box).Stop(context.Background(), id); err != nil {
		t.Fatal(err)
	}
	out := string(p.Output())
	home, _ := os.UserHomeDir()
	for _, want := range []string{f.tree + "\n", "run.sh\n", "a \"title\" $(touch never)\nof two lines", "[][" + home + "]", "oops"} {
		if !strings.Contains(out, want) {
			t.Errorf("no %q in %q", want, out)
		}
	}
	if strings.Contains(out, "extra") || strings.Contains(out, "not what was allowed") || exists(filepath.Join(f.tree, "never")) {
		t.Errorf("something else ran: %q", out)
	}
	if p.Code() != 3 || !exists(filepath.Join(f.outside, "written")) {
		t.Errorf("code %d, written %v", p.Code(), exists(filepath.Join(f.outside, "written")))
	}
}

// What a script leaves behind, also in a session of its own, carries its mark: Stop finds it, and
// another start's Stop does not.
func TestStopFindsWhatAScriptLeft(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f, g := newFixture(t), newFixture(t)
	pid := filepath.Join(f.state, "pid")
	p, id := f.script(t, "/usr/bin/perl -e '"+detach+"' '"+pid+"'\nhead -c 100000 /dev/zero | tr '\\0' x; echo last\n", 1<<10)
	ended1(t, p)
	child := pidFrom(t, pid)
	s := NewScripts(f.box)
	if running, err := s.Alive(ctx, id); err != nil || !running {
		t.Fatalf("the child is not found: %v %v", running, err)
	}
	if err := NewScripts(g.box).Stop(ctx, workspace.ScriptPrefix+random()); err != nil || !alive(child) {
		t.Fatalf("another start's stop reached it: %v", err)
	}
	// A daemon that starts again knows nothing but the id.
	if err := NewScripts(New()).Stop(ctx, id); err != nil {
		t.Fatal(err)
	}
	if !within(5*time.Second, func() bool { return !alive(child) }) {
		t.Error("the child outlived the stop")
	}
	if out := p.Output(); len(out) != 1<<10 || !strings.HasSuffix(string(out), "xxlast\n") {
		t.Errorf("%d bytes kept: %q", len(out), out[max(0, len(out)-20):])
	}
}
