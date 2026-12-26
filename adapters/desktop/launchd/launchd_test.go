package launchd

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"
)

// fake stands for launchctl: it keeps "loaded" in a file, writes down what it was asked, and refuses
// what the real one refuses. A file "refuse" has bootstrap fail.
const fake = `#!/bin/sh
dir=$(dirname "$0")
echo "$@" >> "$dir/calls"
case "$1 $2" in
"print gui/501/com.fapost.reel")
	[ -f "$dir/leaving" ] && { rm "$dir/leaving" "$dir/loaded"; exit 0; }
	[ -f "$dir/loaded" ] && exit 0; echo 'Could not find service' >&2; exit 113 ;;
"bootstrap gui/501")
	[ -f "$3" ] || { echo 'Load failed: 5: Input/output error' >&2; exit 5; }
	[ -f "$dir/loaded" ] && { echo 'Load failed: 5: Input/output error' >&2; exit 5; }
	[ -f "$dir/refuse" ] && { echo 'Bootstrap failed: 5: Input/output error' >&2; echo 'a second line' >&2; exit 5; }
	# launchd goes by the file as it was now, whatever becomes of it.
	cp "$3" "$dir/loaded" ;;
"bootout gui/501/com.fapost.reel")
	[ -f "$dir/loaded" ] || { echo 'Boot-out failed: 3: No such process' >&2; exit 113; }
	# Slow: the job is there still for one look more.
	[ -f "$dir/slow" ] && { : > "$dir/leaving"; exit 0; }
	rm "$dir/loaded" ;;
*) exit 64 ;;
esac
`

type mac struct {
	t            *testing.T
	agent        Agent
	bin, program string
	data         string
}

// newMac is a temporary home with a launchctl of its own.
func newMac(t *testing.T) mac {
	t.Helper()
	root := t.TempDir()
	m := mac{t: t, bin: filepath.Join(root, "bin"), program: filepath.Join(root, "built"), data: filepath.Join(root, "R&D <data>")}
	m.write(filepath.Join(m.bin, "launchctl"), fake)
	m.write(m.program, "the program")
	m.agent = Agent{Home: filepath.Join(root, "home"), Launchctl: filepath.Join(m.bin, "launchctl"), UID: 501, Bound: 20 * time.Second}
	return m
}

func (m mac) write(path, content string) {
	m.t.Helper()
	if err := errors.Join(os.MkdirAll(filepath.Dir(path), 0o700), os.WriteFile(path, []byte(content), 0o700)); err != nil {
		m.t.Fatal(err)
	}
}

func (m mac) made() Made {
	return Made{Data: m.data, Port: 4747, Env: map[string]string{"PATH": "/usr/bin:/bin", "LANG": "en_US.UTF-8"}, Commit: "abc1234", At: time.Date(2026, 12, 26, 9, 0, 0, 0, time.UTC)}
}

func (m mac) on(made Made) bool {
	m.t.Helper()
	running, err := m.agent.On(context.Background(), made, m.program)
	if err != nil {
		m.t.Fatal(err)
	}
	return running
}

func (m mac) state() State {
	m.t.Helper()
	s, err := m.agent.State(context.Background())
	if err != nil {
		m.t.Fatal(err)
	}
	return s
}

func (m mac) calls() []string {
	b, _ := os.ReadFile(filepath.Join(m.bin, "calls"))
	return slices.DeleteFunc(strings.Split(string(b), "\n"), func(l string) bool { return l == "" })
}

// changes are the calls that change what launchd has.
func (m mac) changes() []string {
	return slices.DeleteFunc(m.calls(), func(l string) bool { return strings.HasPrefix(l, "print ") })
}

func (m mac) plist() string {
	return filepath.Join(m.agent.Home, "Library/LaunchAgents/com.fapost.reel.plist")
}
func (m mac) folder() string {
	return filepath.Join(m.agent.Home, "Library/Application Support/Reel Login")
}
func (m mac) loaded() bool {
	_, err := os.Stat(filepath.Join(m.bin, "loaded"))
	return err == nil
}

func present(path string) bool {
	_, err := os.Lstat(path)
	return err == nil
}

// stamp is what the file launchd has loaded hands to a start.
func (m mac) stamp() string {
	b, _ := os.ReadFile(filepath.Join(m.bin, "loaded"))
	_, rest, _ := strings.Cut(string(b), "<string>--at-login</string>\n<string>")
	stamp, _, _ := strings.Cut(rest, "<")
	return stamp
}

// begin is the start that launchd would make.
func (m mac) begin() *Run {
	m.t.Helper()
	r, err := m.agent.Begin(m.stamp())
	if err != nil {
		m.t.Fatal(err)
	}
	m.t.Cleanup(r.release)
	return r
}

func TestThePlistIsOneLaunchdReads(t *testing.T) {
	m := newMac(t)
	if m.on(m.made()) {
		t.Fatal("a Reel of the login is said to run")
	}
	content, err := os.ReadFile(m.plist())
	if err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(m.plist())
	if err != nil || info.Mode().Perm() != 0o644 {
		t.Fatal(err, info.Mode())
	}
	if !strings.Contains(string(content), "R&amp;D &lt;data&gt;") || strings.Contains(string(content), "--next") || strings.Contains(string(content), "--assets") {
		t.Fatalf("the plist is %s", content)
	}
	copied := filepath.Join(m.folder(), "reel")
	if b, err := os.ReadFile(copied); err != nil || string(b) != "the program" {
		t.Fatal(string(b), err)
	}
	if info, err := os.Stat(m.folder()); err != nil || info.Mode().Perm() != 0o700 {
		t.Fatal("the folder is open to others", err)
	}
	if want := []string{"bootstrap gui/501 " + m.plist()}; !slices.Equal(m.changes(), want) {
		t.Fatalf("launchctl was asked %q", m.changes())
	}
	s := m.state()
	if !s.On || s.Broken || s.Data != m.data || s.Commit != "abc1234" || s.Loaded != LoadedYes || s.Running || s.Pending {
		t.Fatalf("%+v", s)
	}

	plutil, err := exec.LookPath("plutil")
	if err != nil {
		t.Skip("no plutil to read it with")
	}
	out, err := exec.Command(plutil, "-convert", "json", "-o", "-", m.plist()).Output()
	if err != nil {
		t.Fatal(err)
	}
	var got struct {
		Label                string
		ProgramArguments     []string
		RunAtLoad            bool
		KeepAlive            map[string]bool
		ThrottleInterval     int
		ExitTimeOut          int
		ProcessType          string
		StandardErrorPath    string
		EnvironmentVariables map[string]string
	}
	if err := json.Unmarshal(out, &got); err != nil {
		t.Fatal(err)
	}
	args := []string{copied, "serve", "--at-login", "2026-12-26T09:00:00Z", "--no-open", "--data", m.data, "--port", "4747"}
	if got.Label != "com.fapost.reel" || !slices.Equal(got.ProgramArguments, args) || !got.RunAtLoad ||
		len(got.KeepAlive) != 1 || got.KeepAlive["SuccessfulExit"] || got.ThrottleInterval != 30 || got.ExitTimeOut != 60 ||
		got.ProcessType != "Interactive" || got.StandardErrorPath != filepath.Join(m.folder(), "crash.log") ||
		got.EnvironmentVariables["PATH"] != "/usr/bin:/bin" || got.EnvironmentVariables["LANG"] != "en_US.UTF-8" {
		t.Fatalf("launchd would read %+v", got)
	}
}

func TestAValueNoPlistHoldsIsRefused(t *testing.T) {
	m := newMac(t)
	made := m.made()
	made.Env["LANG"] = "en\nUS"
	if _, err := m.agent.On(context.Background(), made, m.program); err == nil || !strings.Contains(err.Error(), "LANG") {
		t.Fatal(err)
	}
	if present(m.plist()) || present(m.folder()) || len(m.changes()) != 0 {
		t.Fatal("something was written", m.changes())
	}
}

// A renewal that fails leaves nothing of the earlier turning on either, and says so.
func TestAFailedBootstrapLeavesNothing(t *testing.T) {
	m := newMac(t)
	m.write(filepath.Join(m.bin, "refuse"), "")
	_, err := m.agent.On(context.Background(), m.made(), m.program)
	if err == nil || !strings.Contains(err.Error(), "Bootstrap failed: 5: Input/output error a second line") || strings.Contains(err.Error(), "\n") {
		t.Fatal(err)
	}
	if present(m.plist()) || present(m.folder()) {
		t.Fatal("files are left")
	}

	if err := os.Remove(filepath.Join(m.bin, "refuse")); err != nil {
		t.Fatal(err)
	}
	m.on(m.made())
	m.write(filepath.Join(m.bin, "refuse"), "")
	_, err = m.agent.On(context.Background(), m.made(), m.program)
	if err == nil || !strings.Contains(err.Error(), "turned off now") {
		t.Fatal(err)
	}
	if present(m.plist()) || present(m.folder()) || m.loaded() || m.state().On {
		t.Fatal("something is left of it")
	}
}

// bootout may answer before launchd has let the job go, and a bootstrap right then is refused.
func TestARenewalWaitsUntilTheJobIsGone(t *testing.T) {
	m := newMac(t)
	m.on(m.made())
	m.write(filepath.Join(m.bin, "slow"), "")
	m.on(m.made())
	if !m.loaded() || !m.state().On {
		t.Error("the renewed job is not loaded")
	}
}

func TestOffLeavesNothingAndTwiceDoesNoHarm(t *testing.T) {
	m := newMac(t)
	m.on(m.made())
	m.on(m.made())
	for range 2 {
		running, err := m.agent.Off(context.Background())
		if err != nil || running {
			t.Fatal(running, err)
		}
		if present(m.plist()) || present(m.folder()) || m.loaded() {
			t.Fatal("something is left")
		}
	}
	if s := m.state(); s.On || s.Running || s.Loaded != LoadedNo {
		t.Fatalf("%+v", s)
	}
}

func TestOnAndOffNeverStopAReelThatWorks(t *testing.T) {
	m := newMac(t)
	m.on(m.made())
	r := m.begin()
	before := len(m.changes())
	later := m.made()
	later.Port, later.At = 5000, later.At.Add(time.Hour)
	if !m.on(later) {
		t.Fatal("it is not said that the Reel of the login runs")
	}
	if s := m.state(); !s.Running || s.PID != os.Getpid() || !s.Pending {
		t.Fatalf("the change is not told as waiting for the next login: %+v", s)
	}
	running, err := m.agent.Off(context.Background())
	if err != nil || !running {
		t.Fatal(running, err)
	}
	if len(m.changes()) != before || !m.loaded() || present(m.plist()) || !present(filepath.Join(m.folder(), "reel")) {
		t.Fatal("off reached the Reel that works", m.changes())
	}
	if s := m.state(); s.On || !s.Running {
		t.Fatalf("%+v", s)
	}
	// Turned on again before it ended: as before.
	m.on(m.made())
	if s := m.state(); !s.On || s.Pending || len(m.changes()) != before {
		t.Fatalf("%+v %q", s, m.changes())
	}
	if _, err := m.agent.Off(context.Background()); err != nil {
		t.Fatal(err)
	}
	// Its end, clean or not, clears the folder and is no failure.
	if err := r.End(errors.New("it broke")); err != nil {
		t.Fatal(err)
	}
	if present(m.folder()) {
		t.Fatal("the folder is left")
	}
}

// launchd keeps the job it has, so a crash before the next login brings back what stood before.
func TestAChangeIsPendingAfterACrashToo(t *testing.T) {
	m := newMac(t)
	m.on(m.made())
	r := m.begin()
	later := m.made()
	later.Port, later.At = 5000, later.At.Add(time.Hour)
	m.on(later)
	if err := r.End(errors.New("it broke")); err == nil {
		t.Fatal("launchd is not to start it again")
	}
	m.begin()
	if s := m.state(); !s.Running || !s.Pending {
		t.Fatalf("the change is told as in force: %+v", s)
	}
}

func TestStopAsksTheReelOfTheLoginToEnd(t *testing.T) {
	m := newMac(t)
	m.on(m.made())
	if stopped, err := m.agent.Stop(); err != nil || stopped {
		t.Fatal(stopped, err)
	}
	asked := make(chan os.Signal, 1)
	signal.Notify(asked, syscall.SIGTERM)
	defer signal.Stop(asked)
	m.begin()
	if stopped, err := m.agent.Stop(); err != nil || !stopped {
		t.Fatal(stopped, err)
	}
	select {
	case <-asked:
	case <-time.After(10 * time.Second):
		t.Fatal("no SIGTERM came")
	}
}

func TestWhatIsRefused(t *testing.T) {
	m := newMac(t)
	root := m.agent
	root.UID = 0
	if _, err := root.On(context.Background(), m.made(), m.program); err == nil || present(m.plist()) {
		t.Fatal("root turned it on", err)
	}
	m.on(m.made())
	other := m.made()
	other.Data = m.data + " other"
	if _, err := m.agent.On(context.Background(), other, m.program); err == nil || !strings.Contains(err.Error(), m.data) || m.state().Data != m.data {
		t.Fatal(err)
	}
	// Without a home or a launchctl it does nothing at all.
	for _, a := range []Agent{{}, {Home: m.agent.Home}, {Launchctl: m.agent.Launchctl}} {
		_, onErr := a.On(context.Background(), m.made(), m.program)
		_, offErr := a.Off(context.Background())
		_, stateErr := a.State(context.Background())
		_, stopErr := a.Stop()
		_, beginErr := a.Begin("")
		for _, err := range []error{onErr, offErr, stateErr, stopErr, beginErr} {
			if err == nil || !strings.Contains(err.Error(), "no home or no launchctl") {
				t.Fatalf("%+v answered %v", a, err)
			}
		}
	}
}

func TestAPlistAloneIsBroken(t *testing.T) {
	for _, gone := range []string{"made.json", "reel"} {
		m := newMac(t)
		m.on(m.made())
		if err := os.Remove(filepath.Join(m.folder(), gone)); err != nil {
			t.Fatal(err)
		}
		if s := m.state(); !s.On || !s.Broken {
			t.Fatalf("without %s: %+v", gone, s)
		}
	}
}
