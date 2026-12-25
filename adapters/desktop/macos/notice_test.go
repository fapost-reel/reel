package macos

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/fapost-reel/reel/domain/notices"
)

// stubbed is a Notices whose programs are scripts of the test: no real notification is shown. open
// writes what it is told into the answer file of its fourth argument.
func stubbed(t *testing.T, open string) (*Notices, string) {
	t.Helper()
	dir := t.TempDir()
	script := func(name, body string) string {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte("#!/bin/sh\n"+body+"\n"), 0o700); err != nil {
			t.Fatal(err)
		}
		return path
	}
	log := filepath.Join(dir, "log")
	return &Notices{
		Dir:   filepath.Join(dir, "Application Support", "Reel", "notices"),
		files: built("one"),
		sign:  script("codesign", `echo "sign $*" >> '`+log+`'`),
		open:  script("open", `echo "open $1 $2 $3 $5 $6" >> '`+log+`'; echo "$7" > '`+filepath.Join(dir, "asked")+`'; `+open),
		bound: 5 * time.Second,
	}, dir
}

func built(program string) fstest.MapFS {
	return fstest.MapFS{"program/Info.plist": {Data: []byte("plist")}, "built/Reel": {Data: []byte(program)}, "built/Reel.icns": {Data: []byte("icon")}}
}

func contents(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// The program is installed and signed once, again only when what is shipped changed, and what is shown
// goes in one argument that cannot be read as an option.
func TestTheProgramIsInstalledOnceAndToldInOneArgument(t *testing.T) {
	n, dir := stubbed(t, `echo shown > "$4"`)
	alert := notices.Alert{Title: "-n --args", Body: "line \"one\"\n$(rm -rf x)", URL: "http://reel.localhost:4000/projects/p/runs/r"}
	for range 2 {
		if got := n.Show(context.Background(), alert); got != (notices.Ended{Outcome: notices.Sent}) {
			t.Fatalf("%+v", got)
		}
	}
	app := filepath.Join(n.Dir, "Reel.app", "Contents")
	for path, want := range map[string]string{"Info.plist": "plist", "MacOS/Reel": "one", "Resources/Reel.icns": "icon"} {
		if got := contents(t, filepath.Join(app, path)); got != want {
			t.Errorf("%s: %q", path, got)
		}
	}
	if info, err := os.Stat(filepath.Join(app, "MacOS", "Reel")); err != nil || info.Mode().Perm()&0o100 == 0 {
		t.Errorf("cannot be run: %v", err)
	}
	log := contents(t, filepath.Join(dir, "log"))
	if strings.Count(log, "sign --force --sign - ") != 1 || strings.Count(log, "open -n -W --stdout "+filepath.Join(n.Dir, "Reel.app")+" --args") != 2 {
		t.Errorf("%s", log)
	}
	raw, err := base64.StdEncoding.DecodeString(strings.TrimSpace(contents(t, filepath.Join(dir, "asked"))))
	var told struct{ Title, Body, URL string }
	if err != nil || json.Unmarshal(raw, &told) != nil || told.Title != alert.Title || told.Body != alert.Body || told.URL != alert.URL {
		t.Errorf("%s, %v", raw, err)
	}
	if left, _ := filepath.Glob(filepath.Join(n.Dir, "answer*")); len(left) != 0 {
		t.Errorf("answers are left: %v", left)
	}

	n.files = built("two")
	n.Show(context.Background(), alert)
	if got := contents(t, filepath.Join(app, "MacOS", "Reel")); got != "two" || strings.Count(contents(t, filepath.Join(dir, "log")), "sign --force") != 2 {
		t.Errorf("not updated: %q", got)
	}

	// An address that is not this machine's is not given to the program at all.
	for _, address := range []string{"https://example.com", "http://example.com", "file:///etc/passwd", "http://localhost.example.com", "http://a@localhost/x", "http://127.0.0.1.example.com"} {
		alert.URL = address
		n.Show(context.Background(), alert)
		raw, _ := base64.StdEncoding.DecodeString(strings.TrimSpace(contents(t, filepath.Join(dir, "asked"))))
		if strings.Contains(string(raw), "example") || strings.Contains(string(raw), "passwd") {
			t.Errorf("%s: %s", address, raw)
		}
	}
}

// A no of macOS is not named a show, and what cannot be told is unknown.
func TestWhatTheProgramAnswers(t *testing.T) {
	for name, c := range map[string]struct {
		open    string
		outcome notices.Outcome
		why     string
	}{
		"denied":        {`echo denied > "$4"`, notices.Failed, "allow them in System Settings, Notifications"},
		"failed":        {`echo "failed: no such /Users/ada thing" > "$4"`, notices.Failed, "macOS did not show it: no such"},
		"says nothing":  {`true`, notices.Unknown, "did not say"},
		"says nonsense": {`echo hello > "$4"`, notices.Unknown, "did not say"},
		"cannot start":  {`exit 1`, notices.Failed, "could not start"},
		"hangs":         {`exec sleep 30`, notices.Unknown, "did not say"},
		// The program stays, so that the question of macOS stays on the screen; Reel does not wait for it.
		"asks":            {`echo asks > "$4"; exec sleep 30`, notices.Unknown, "macOS asks whether Reel may show notifications"},
		"asks and is let": {`printf 'asks\nshown\n' > "$4"`, notices.Sent, ""},
	} {
		n, _ := stubbed(t, c.open)
		n.bound = time.Second
		start := time.Now()
		got := n.Show(context.Background(), notices.Alert{Title: "t"})
		if got.Outcome != c.outcome || !strings.Contains(got.Why, c.why) || strings.Contains(got.Why, "/Users") || time.Since(start) > 10*time.Second {
			t.Errorf("%s: %+v after %v", name, got, time.Since(start))
		}
	}

	n, _ := stubbed(t, `echo shown > "$4"`)
	n.files = fstest.MapFS{"program/Info.plist": {Data: []byte("plist")}, "built/.gitkeep": {}}
	if got := n.Show(context.Background(), notices.Alert{}); got.Outcome != notices.Failed || !strings.Contains(got.Why, "make build") {
		t.Errorf("with no program: %+v", got)
	}
	n, _ = stubbed(t, `echo shown > "$4"`)
	stopped, cancel := context.WithCancel(context.Background())
	cancel()
	if got := n.Show(stopped, notices.Alert{}); got.Outcome != notices.Failed {
		t.Errorf("stopped: %+v", got)
	}
}

// The program itself opens no address but one of this machine. Compiled here and never launched as an
// application.
func TestTheProgramOpensOnlyThisMachine(t *testing.T) {
	compiler, err := exec.LookPath("swiftc")
	if runtime.GOOS != "darwin" || err != nil {
		t.Skip("no swiftc")
	}
	dir := t.TempDir()
	main := filepath.Join(dir, "main.swift")
	if err := os.WriteFile(main, []byte("for a in CommandLine.arguments.dropFirst() { print(local(a) == nil ? \"no\" : \"yes\") }\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command(compiler, "-module-cache-path", filepath.Join(dir, "cache"), "-o", filepath.Join(dir, "check"), "program/address.swift", main).CombinedOutput()
	if err != nil && strings.Contains(string(out), "Operation not permitted") {
		t.Skip("swiftc cannot run here")
	}
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	got, err := exec.Command(filepath.Join(dir, "check"), "http://reel.localhost:4000/a", "http://localhost/b", "http://127.0.0.1:1",
		"https://localhost", "http://example.com", "file:///etc/passwd", "http://localhost.example.com", "http://a@localhost", "x-apple:go").Output()
	if err != nil || strings.Join(strings.Fields(string(got)), " ") != "yes yes yes no no no no no no" {
		t.Errorf("%s, %v", got, err)
	}
}
