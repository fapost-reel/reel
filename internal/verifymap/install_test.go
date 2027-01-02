package verifymap

// scripts/install.sh is run as a person's Mac would run it, from stdin, in a home folder of the test's
// own. The programs that ask the machine and the network are stubs; curl's serves files of a folder by
// the last part of the address, and notes what it was asked.

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"
)

const curlStub = `#!/bin/sh
echo "$*" >>"$STUB_LOG"
out=
while [ $# -gt 0 ]; do
	case $1 in
	-o) out=$2; shift ;;
	https://*) url=$1 ;;
	esac
	shift
done
file="$STUB_SERVE/${url##*/}"
[ -f "$file" ] || exit 22
if [ -n "$out" ]; then cp "$file" "$out"; else cat "$file"; fi
`

var installStubs = map[string]string{
	"curl":         curlStub,
	"uname":        "#!/bin/sh\nif [ \"$1\" = -m ]; then echo \"$STUB_MACHINE\"; else echo \"$STUB_OS\"; fi\n",
	"sw_vers":      "#!/bin/sh\necho \"$STUB_MACOS\"\n",
	"sysctl":       "#!/bin/sh\n[ -n \"$STUB_ARM64\" ] || exit 1\necho \"$STUB_ARM64\"\n",
	"xcode-select": "#!/bin/sh\nexit 0\n",
}

// mac is a Mac the script is run on: its home, what GitHub serves it and what its programs say.
type mac struct {
	t                            *testing.T
	home, serve, tmp, stubs, log string
	env                          map[string]string
}

func newMac(t *testing.T) *mac {
	t.Helper()
	dir := t.TempDir()
	m := &mac{t: t, home: filepath.Join(dir, "home"), serve: filepath.Join(dir, "serve"), tmp: filepath.Join(dir, "tmp"),
		stubs: filepath.Join(dir, "stubs"), log: filepath.Join(dir, "curl.log"),
		env: map[string]string{"STUB_OS": "Darwin", "STUB_MACHINE": "arm64", "STUB_ARM64": "1", "STUB_MACOS": "26.4"}}
	for _, d := range []string{m.home, m.serve, m.tmp, m.stubs} {
		if err := os.Mkdir(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for name, script := range installStubs {
		m.write(filepath.Join(m.stubs, name), script, 0o755)
	}
	return m
}

// write holds syscall.ForkLock off a fork while the file is open: Linux refuses to run a program that
// a child of another test still holds open for writing.
func (m *mac) write(file, content string, mode os.FileMode) {
	m.t.Helper()
	unlock := holdForks()
	defer unlock()
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		m.t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte(content), mode); err != nil {
		m.t.Fatal(err)
	}
}

func program(says string) string { return "#!/bin/sh\necho '" + says + "'\n" }

// publish serves the release of a number whose program says it is says.
func (m *mac) publish(version, says string) {
	m.t.Helper()
	var packed bytes.Buffer
	zipped := gzip.NewWriter(&packed)
	archive := tar.NewWriter(zipped)
	content := program(says)
	if err := archive.WriteHeader(&tar.Header{Name: "reel", Mode: 0o755, Size: int64(len(content))}); err != nil {
		m.t.Fatal(err)
	}
	if _, err := archive.Write([]byte(content)); err != nil {
		m.t.Fatal(err)
	}
	if err := archive.Close(); err != nil {
		m.t.Fatal(err)
	}
	if err := zipped.Close(); err != nil {
		m.t.Fatal(err)
	}
	name := "reel-" + version + "-macos-arm64.tar.gz"
	m.write(filepath.Join(m.serve, name), packed.String(), 0o644)
	m.write(filepath.Join(m.serve, name+".sha256"), fmt.Sprintf("%x  %s\n", sha256.Sum256(packed.Bytes()), name), 0o644)
}

// releases is what GitHub's list of releases says, as it says it.
func (m *mac) releases(numbers ...string) {
	var list []string
	for _, n := range numbers {
		list = append(list, `{"tag_name": "v`+n+`", "prerelease": true, "body": "not \"tag_name\": \"v9.9.9\""}`)
	}
	m.write(filepath.Join(m.serve, "releases?per_page=100"), "["+strings.Join(list, ",")+"]\n", 0o644)
}

func (m *mac) target() string { return filepath.Join(m.home, ".local/bin/reel") }

// run gives script to sh on stdin, as "curl … | sh" does.
func (m *mac) run(script string, args ...string) (said string, err error) {
	m.t.Helper()
	ctx, cancel := context.WithTimeout(m.t.Context(), time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, "/bin/sh", append([]string{"-s", "--"}, args...)...)
	cmd.Stdin, cmd.Dir, cmd.WaitDelay = strings.NewReader(script), m.home, 5*time.Second
	cmd.Env = []string{"HOME=" + m.home, "TMPDIR=" + m.tmp, "PATH=" + m.stubs + ":/usr/bin:/bin", "STUB_LOG=" + m.log, "STUB_SERVE=" + m.serve}
	for _, key := range slices.Sorted(maps.Keys(m.env)) {
		cmd.Env = append(cmd.Env, key+"="+m.env[key])
	}
	out, err := cmd.CombinedOutput()
	return string(out), err
}

// tree is everything under a folder, each file with its mode and content.
func (m *mac) tree(dir string) map[string]string {
	m.t.Helper()
	out := map[string]string{}
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || path == dir {
			return err
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		what := info.Mode().String()
		switch {
		case info.Mode()&fs.ModeSymlink != 0:
			to, err := os.Readlink(path)
			if err != nil {
				return err
			}
			what += " -> " + to
		case info.Mode().IsRegular():
			content, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			what += "\n" + string(content)
		}
		out[strings.TrimPrefix(path, dir+"/")] = what
		return nil
	})
	if err != nil {
		m.t.Fatal(err)
	}
	return out
}

func (m *mac) asked() string {
	said, _ := os.ReadFile(m.log)
	return string(said)
}

func installScript(t *testing.T) string {
	t.Helper()
	// Read here and not by sh, so that Go does not keep a pass over a changed script.
	script, err := os.ReadFile(filepath.Join(root, "scripts/install.sh"))
	if err != nil {
		t.Fatal(err)
	}
	return string(script)
}

// records are what a Reel that has worked keeps, and what an installation leaves alone.
func (m *mac) records() {
	dir := filepath.Join(m.home, "Library/Application Support/Reel")
	m.write(filepath.Join(dir, "reel.db"), "the records", 0o600)
	m.write(filepath.Join(dir, "artifacts/one"), "an artifact", 0o600)
}

func TestInstall(t *testing.T) {
	script := installScript(t)
	for name, c := range map[string]struct {
		set       func(*mac)
		args      []string
		installed string // the number that is to be there afterwards
		says      []string
	}{
		"a first install": {installed: "0.6.0",
			says: []string{"0.6.0 is installed", "Missing: claude", ".local/bin is not on your PATH", "/.local/bin/reel serve"}},
		"over an older one": {installed: "0.6.0", set: func(m *mac) {
			m.records()
			m.write(m.target(), program("0.5.0+abc1234"), 0o755)
		}, says: []string{"in place of 0.5.0"}},
		"the same number again":  {installed: "0.6.0", set: func(m *mac) { m.write(m.target(), program("0.6.0+abc1234"), 0o755) }},
		"a number that is given": {installed: "0.2.0", args: []string{"0.2.0"}, set: func(m *mac) { m.publish("0.2.0", "0.2.0+abc1234") }},
		"the highest number, not the last as text": {installed: "0.10.0", set: func(m *mac) {
			m.publish("0.10.0", "0.10.0+abc1234")
			m.releases("0.9.0", "0.10.0", "0.6.0")
		}},
		"Apple Silicon under Rosetta": {installed: "0.6.0", set: func(m *mac) { m.env["STUB_MACHINE"] = "x86_64" }},

		"a wrong checksum": {says: []string{"does not match"}, set: func(m *mac) {
			m.write(filepath.Join(m.serve, "reel-0.6.0-macos-arm64.tar.gz.sha256"), strings.Repeat("0", 64)+"  x\n", 0o644)
		}},
		"a checksum that is none": {says: []string{"holds no checksum"}, set: func(m *mac) {
			m.write(filepath.Join(m.serve, "reel-0.6.0-macos-arm64.tar.gz.sha256"), "Not Found\n", 0o644)
		}},
		"no checksum": {says: []string{"cannot be downloaded"}, set: func(m *mac) {
			mustRemove(m.t, filepath.Join(m.serve, "reel-0.6.0-macos-arm64.tar.gz.sha256"))
		}},
		"a download that fails": {says: []string{"cannot be downloaded"}, set: func(m *mac) {
			m.write(m.target(), program("0.5.0+abc1234"), 0o755)
			mustRemove(m.t, filepath.Join(m.serve, "reel-0.6.0-macos-arm64.tar.gz"))
		}},
		"a program of another number": {says: []string{"is not Reel 0.6.0"}, set: func(m *mac) {
			m.write(m.target(), program("0.5.0+abc1234"), 0o755)
			m.publish("0.6.0", "0.7.0+abc1234")
		}},
		"a newer one is there": {says: []string{"newer than 0.6.0"}, set: func(m *mac) { m.write(m.target(), program("0.10.0+abc1234"), 0o755) }},
		"a Mac with builds": {says: []string{"make stable"}, set: func(m *mac) {
			m.records()
			m.write(filepath.Join(m.home, "Library/Application Support/Reel/builds.json"), "{}", 0o600)
		}},
		"a link where it goes": {says: []string{"is a link"}, set: func(m *mac) {
			m.write(filepath.Join(m.home, "mine"), program("0.5.0+abc1234"), 0o755)
			m.write(filepath.Join(m.home, ".local/bin/other"), "", 0o644)
			if err := os.Symlink(filepath.Join(m.home, "mine"), m.target()); err != nil {
				m.t.Fatal(err)
			}
		}},
		"a folder where it goes":        {says: []string{"is no file"}, set: func(m *mac) { m.write(filepath.Join(m.target(), "x"), "", 0o644) }},
		"another program where it goes": {says: []string{"does not say which Reel"}, set: func(m *mac) { m.write(m.target(), program("reel, a tool of film"), 0o755) }},
		"an Intel Mac":                  {says: []string{"no program for Intel"}, set: func(m *mac) { m.env["STUB_MACHINE"], m.env["STUB_ARM64"] = "x86_64", "" }},
		"an old macOS":                  {says: []string{"needs macOS 26"}, set: func(m *mac) { m.env["STUB_MACOS"] = "15.7.1" }},
		"not a Mac":                     {says: []string{"macOS alone"}, set: func(m *mac) { m.env["STUB_OS"] = "Linux" }},
		"no number":                     {says: []string{"is no number"}, args: []string{"latest"}},
		"half a number":                 {says: []string{"is no number"}, args: []string{"0.6"}},
		"no release":                    {says: []string{"no trial program is published yet"}, set: func(m *mac) { m.releases() }},
		"a list that cannot be read": {says: []string{"cannot be read from GitHub"}, set: func(m *mac) {
			mustRemove(m.t, filepath.Join(m.serve, "releases?per_page=100"))
		}},
	} {
		t.Run(name, func(t *testing.T) {
			m := newMac(t)
			m.publish("0.6.0", "0.6.0+abc1234")
			m.releases("0.5.0", "0.6.0")
			if c.set != nil {
				c.set(m)
			}
			before := m.tree(m.home)
			said, err := m.run(script, c.args...)
			after := m.tree(m.home)
			if left := m.tree(m.tmp); len(left) != 0 {
				t.Error("left in the temporary folder:", slices.Sorted(maps.Keys(left)))
			}
			for _, want := range c.says {
				if !strings.Contains(said, want) {
					t.Errorf("it does not say %q:\n%s", want, said)
				}
			}
			if c.installed == "" {
				if err == nil || !strings.Contains(said, "install: ") || !maps.Equal(before, after) {
					t.Errorf("a refusal that is none, or that changed the home (%v):\n%s", err, said)
				}
				return
			}
			if err != nil {
				t.Fatalf("%v:\n%s", err, said)
			}
			if got := after[".local/bin/reel"]; got != "-rwxr-xr-x\n"+program(c.installed+"+abc1234") {
				t.Errorf("installed: %q\n%s", got, said)
			}
			// Nothing but the program and its folders is new or changed.
			maps.DeleteFunc(after, func(path, what string) bool {
				return slices.Contains([]string{".local", ".local/bin", ".local/bin/reel"}, path) || before[path] == what
			})
			if len(after) != 0 {
				t.Error("also changed:", slices.Sorted(maps.Keys(after)))
			}
			for line := range strings.Lines(m.asked()) {
				if strings.Contains(line, "-o ") && !strings.Contains(line, "-o "+m.tmp+"/") {
					t.Error("downloaded outside the temporary folder:", line)
				}
			}
		})
	}
}

// A script that was cut off in the download does nothing at all: it asks nobody and writes nothing.
func TestInstallCutOff(t *testing.T) {
	script := installScript(t)
	lines := strings.SplitAfter(script, "\n")
	var cuts []string
	for n := 10; n < len(lines)-1; n += 10 {
		cuts = append(cuts, strings.Join(lines[:n], ""))
	}
	// And at every byte of the last line, which is the call.
	whole := strings.TrimSuffix(script, "\n")
	for n := strings.LastIndex(whole, "\n") + 1; n < len(whole); n++ {
		cuts = append(cuts, whole[:n])
	}
	m := newMac(t)
	m.publish("0.6.0", "0.6.0+abc1234")
	m.releases("0.6.0")
	for _, cut := range cuts {
		// A cut script may end without a failure: that it did nothing is what counts.
		said, _ := m.run(cut, "0.6.0")
		if done := m.tree(m.home); len(done) != 0 || m.asked() != "" {
			t.Fatalf("cut after %q, it went on (%q, %q):\n%s", cut[max(0, len(cut)-60):], slices.Collect(maps.Keys(done)), m.asked(), said)
		}
	}
}

func holdForks() (release func()) {
	syscall.ForkLock.RLock()
	return syscall.ForkLock.RUnlock
}

func mustRemove(t *testing.T, path string) {
	t.Helper()
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
}
