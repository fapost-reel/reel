package main

// Starting at login, with real processes: a temporary home, a launchctl of its own and the builds of
// switch_test.go. Nothing here reaches this Mac's launchd.

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/fapost-reel/reel/adapters/delivery/daemon"
	"github.com/fapost-reel/reel/adapters/desktop/launchd"
)

// fakeLaunchctl keeps "loaded" in a file and refuses what the real one refuses.
const fakeLaunchctl = `#!/bin/sh
dir=$(dirname "$0")
echo "$@" >> "$dir/calls"
case "$1" in
print) [ -f "$dir/loaded" ] && exit 0; exit 113 ;;
bootstrap)
	[ -f "$3" ] || exit 5
	[ -f "$dir/loaded" ] && exit 5
	: > "$dir/loaded" ;;
bootout) [ -f "$dir/loaded" ] || exit 113; rm "$dir/loaded" ;;
*) exit 64 ;;
esac
`

// loginMac is the person's Mac as a test has it, for this process and those it starts. The tests
// that make one do not run beside each other: loginAgent is one.
type loginMac struct {
	t             *testing.T
	home, fake    string
	program, seen string
}

func newLoginMac(t *testing.T) loginMac {
	t.Helper()
	root := t.TempDir()
	m := loginMac{t: t, home: filepath.Join(root, "home"), fake: filepath.Join(root, "launchctl"),
		program: filepath.Join(root, "built"), seen: filepath.Join(root, "opened")}
	for path, content := range map[string]string{m.fake: fakeLaunchctl, m.program: "the program"} {
		if err := os.WriteFile(path, []byte(content), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	before, ran := loginAgent, running
	t.Cleanup(func() { loginAgent, running = before, ran })
	loginAgent = launchd.Agent{Home: m.home, Launchctl: m.fake, UID: 501, Bound: patience}
	running = func() (string, error) { return m.program, nil }
	return m
}

// turnedOn has the agent's files there, as "reel login on" leaves them.
func (m loginMac) turnedOn(data string) {
	m.t.Helper()
	if _, err := loginAgent.On(context.Background(), launchd.Made{Data: data, Port: 4747, Env: map[string]string{"PATH": "/usr/bin"}}, m.program); err != nil {
		m.t.Fatal(err)
	}
}

func (m loginMac) state() launchd.State {
	m.t.Helper()
	s, err := loginAgent.State(context.Background())
	if err != nil {
		m.t.Fatal(err)
	}
	return s
}

func (m loginMac) folder() string {
	return filepath.Join(m.home, "Library/Application Support/Reel Login")
}

func (m loginMac) log() string {
	b, _ := os.ReadFile(filepath.Join(m.folder(), "reel.log"))
	return string(b)
}

// starts are those that did not end well, or have not ended.
func (m loginMac) starts() int {
	m.t.Helper()
	var r struct{ Starts []time.Time }
	b, err := os.ReadFile(filepath.Join(m.folder(), "runs.json"))
	if err == nil {
		err = json.Unmarshal(b, &r)
	}
	if err != nil {
		m.t.Fatal(err)
	}
	return len(r.Starts)
}

// start is the process launchd would make, for the builds of a line.
func (m loginMac) start(l line) *served {
	m.t.Helper()
	self, err := os.Executable()
	if err != nil {
		m.t.Fatal(err)
	}
	p := &served{out: &output{}, done: make(chan struct{})}
	p.cmd = exec.Command(self, "serve", "--at-login", "now", "--no-open", "--data", l.data, "--port", strconv.Itoa(l.port), "--assets", l.assets)
	p.cmd.Env = append(os.Environ(), playVar+"=parent", pidsVar+"="+l.pids, dataVar+"="+l.data, touchedVar+"="+l.touched,
		loginHomeVar+"="+m.home, launchctlVar+"="+m.fake, openedVar+"="+m.seen)
	p.cmd.Stdout, p.cmd.Stderr = p.out, p.out
	p.cmd.WaitDelay = time.Second
	if err := p.cmd.Start(); err != nil {
		m.t.Fatal(err)
	}
	go func() {
		_ = p.cmd.Wait()
		close(p.done)
	}()
	m.t.Cleanup(p.stop)
	return p
}

// serves waits until the start at login has the n-th build serving, as its log says.
func (m loginMac) serves(p *served, n int) {
	m.t.Helper()
	eventually(m.t, "serving: "+m.log()+p.out.String(), func() bool {
		select {
		case <-p.done:
			m.t.Fatal("it ended: " + m.log() + p.out.String())
		default:
		}
		return strings.Count(m.log(), "Reel serves ") >= n
	})
}

func (p *served) code(t *testing.T) int {
	t.Helper()
	p.ended(t)
	return p.cmd.ProcessState.ExitCode()
}

// builds are the pids of the builds of a line that live.
func (l line) builds() (pids []int) {
	for _, pid := range lines(l.t, l.pids) {
		n, err := strconv.Atoi(pid)
		if err != nil {
			l.t.Fatal(err)
		}
		if syscall.Kill(n, 0) == nil {
			pids = append(pids, n)
		}
	}
	return pids
}

// briefly takes the waits of a start at login down to what a test can sit through.
func briefly(t *testing.T) {
	t.Helper()
	wait, poll := dataWait, dataPoll
	t.Cleanup(func() { dataWait, dataPoll = wait, poll })
	dataWait, dataPoll = 300*time.Millisecond, 20*time.Millisecond
}

func TestAMissingDataFolderIsNotMadeAnew(t *testing.T) {
	briefly(t)
	m := newLoginMac(t)
	data := filepath.Join(shortDir(t), "data")
	m.turnedOn(data)
	code, _, stderr := reel("serve", "--at-login", "now", "--data", data, "--port", "0")
	if code != 1 || !strings.Contains(m.log(), data) {
		t.Fatal(code, m.log(), stderr)
	}
	if stderr != "" {
		t.Fatal("crash.log would get what the log holds:", stderr)
	}
	if _, err := os.Stat(data); !os.IsNotExist(err) {
		t.Fatal("a data folder was made", err)
	}
	if f := m.state().Failure; f == nil || !strings.Contains(f.Why, data) {
		t.Fatalf("%+v", f)
	}

	// There, without builds: said at once, and no database is made.
	if err := os.Mkdir(data, 0o700); err != nil {
		t.Fatal(err)
	}
	dataWait = patience
	code, _, _ = reel("serve", "--at-login", "now", "--data", data, "--port", "0")
	if code != 1 || !strings.Contains(m.log(), "make stable") {
		t.Fatal(code, m.log())
	}
	if entries, err := os.ReadDir(data); err != nil || len(entries) != 0 {
		t.Fatal("something was written into the folder", entries, err)
	}
}

func TestAStopDuringAWaitEndsWell(t *testing.T) {
	briefly(t)
	dataWait = patience
	m := newLoginMac(t)
	data := filepath.Join(shortDir(t), "data")
	m.turnedOn(data)
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	var out, errs output
	if code := run(ctx, []string{"serve", "--at-login", "now", "--data", data, "--port", "0"}, &out, &errs); code != 0 {
		t.Fatal(code, m.log(), errs.String())
	}
	if m.starts() != 0 {
		t.Fatal("the start counts")
	}
}

func TestNextIsNotStartedAtLogin(t *testing.T) {
	code, _, stderr := reel("serve", "--at-login", "now", "--next")
	if code != 2 || !strings.Contains(stderr, "--at-login") {
		t.Fatal(code, stderr)
	}
}

func TestTheStartAtLoginRunsTheCurrentBuild(t *testing.T) {
	m := newLoginMac(t)
	l := newLine(t, "good")
	m.turnedOn(l.data)
	p := m.start(l)
	m.serves(p, 1)
	if got := lines(t, l.pids); len(got) != 1 {
		t.Fatal("builds started:", got)
	}
	// A build that dies is an end with an error, which launchd starts again.
	for _, pid := range l.builds() {
		if err := syscall.Kill(pid, syscall.SIGKILL); err != nil {
			t.Fatal(err)
		}
	}
	if code := p.code(t); code != 1 {
		t.Fatal(code, m.log())
	}
	if f := m.state().Failure; f == nil || !strings.Contains(f.Why, older) || m.starts() != 1 {
		t.Fatalf("%+v %d", f, m.starts())
	}
	if len(lines(t, m.seen)) != 0 {
		t.Fatal("a page was opened at a start at login")
	}
}

func TestItLeavesAReelThatRunsAlone(t *testing.T) {
	m := newLoginMac(t)
	l := newLine(t, "good")
	hand := l.serve("")
	hand.serving(t, 1)
	m.turnedOn(l.data)
	p := m.start(l)
	if code := p.code(t); code != 0 {
		t.Fatal(code, m.log())
	}
	if len(l.builds()) != 1 || m.starts() != 0 || len(lines(t, m.seen)) != 0 {
		t.Fatal("it did something to the Reel that runs", l.builds(), m.log())
	}
}

// launchd reads an error as a wish to be started again, without an end where nothing is counted.
func TestAStartThatCannotBeWrittenDownEndsWell(t *testing.T) {
	m := newLoginMac(t)
	data := sandbox(t)
	m.turnedOn(data)
	if err := os.MkdirAll(filepath.Join(m.folder(), "runs.json", "x"), 0o700); err != nil {
		t.Fatal(err)
	}
	if code, _, stderr := reel("serve", "--at-login", "now", "--data", data, "--port", "0"); code != 0 || !strings.Contains(stderr, "cannot be written down") {
		t.Errorf("%d %q", code, stderr)
	}
}

func TestReelLoginStopEndsTheReelOfTheLoginAlone(t *testing.T) {
	m := newLoginMac(t)
	other := newLine(t, "good")
	hand := other.serve("")
	hand.serving(t, 1)
	l := newLine(t, "good")
	m.turnedOn(l.data)

	code, stdout, stderr := reel("login", "stop")
	if code != 0 || !strings.Contains(stdout, "No Reel started at login runs") {
		t.Fatal(code, stdout, stderr)
	}
	p := m.start(l)
	m.serves(p, 1)
	code, stdout, stderr = reel("login", "stop")
	if code != 0 {
		t.Fatal(code, stdout, stderr)
	}
	// Status 0: launchd starts it again only after an error.
	if code := p.code(t); code != 0 || m.starts() != 0 {
		t.Fatal(code, m.starts(), m.log())
	}
	if len(other.builds()) != 1 {
		t.Fatal("a Reel started by hand was stopped")
	}
}

func TestAfterASwitchThePageIsOpenedAndTheLinkIsNotLogged(t *testing.T) {
	m := newLoginMac(t)
	l := newLine(t, "good")
	m.turnedOn(l.data)
	p := m.start(l)
	m.serves(p, 1)
	if why := l.ask("/reel/switch", map[string]any{"commit": later}); why != "" {
		t.Fatal(why)
	}
	m.serves(p, 2)
	eventually(t, "opened: "+m.log(), func() bool { return len(lines(t, m.seen)) > 0 })
	links := lines(t, m.seen)
	if len(links) != 1 || !strings.Contains(links[0], "/enter?code=") {
		t.Fatal(links)
	}
	// It lets a browser in, to the build that works.
	client, origin := enter(t, links[0])
	res, err := client.Get(origin + "/")
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	if res.StatusCode != 200 {
		t.Fatal("the page answers", res.StatusCode)
	}

	// Where the browser cannot be started, that is all that is written.
	if err := os.Remove(m.seen); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(m.seen, 0o700); err != nil {
		t.Fatal(err)
	}
	if why := l.ask("/reel/back", map[string]any{}); why != "" {
		t.Fatal(why)
	}
	m.serves(p, 3)
	eventually(t, "told of the failure: "+m.log(), func() bool { return strings.Contains(m.log(), "the page could not be opened") })
	p.stop()
	if said := m.log() + p.out.String(); strings.Contains(said, "/enter?code=") {
		t.Fatal("a link is in the log:", said)
	}
}

func TestAnOrphanedBuildIsWaitedFor(t *testing.T) {
	m := newLoginMac(t)
	// A daemon that holds the folder and answers, with no parent above it.
	l := line{t: t, data: sandbox(t), assets: page(t), pids: filepath.Join(t.TempDir(), "pids"), touched: filepath.Join(t.TempDir(), "touched")}
	orphan := start(t, l.data)
	l.install(older, "good", time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC))
	if err := os.WriteFile(l.folder().State(), []byte(`{"version":1,"current":"`+older+`"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	m.turnedOn(l.data)
	p := m.start(l)
	select {
	case <-p.done:
		t.Fatal("it gave the folder up to a build that is ending", m.log(), p.out.String())
	case <-time.After(time.Second):
	}
	orphan.stop()
	m.serves(p, 1)
}

func TestADiskThatComesLateIsWaitedFor(t *testing.T) {
	m := newLoginMac(t)
	l := newLine(t, "good")
	m.turnedOn(l.data)
	away := l.data + ".away"
	if err := os.Rename(l.data, away); err != nil {
		t.Fatal(err)
	}
	p := m.start(l)
	select {
	case <-p.done:
		t.Fatal("it did not wait", m.log(), p.out.String())
	case <-time.After(1500 * time.Millisecond):
	}
	if _, err := os.Stat(l.data); !os.IsNotExist(err) {
		t.Fatal("a data folder was made", err)
	}
	if err := os.Rename(away, l.data); err != nil {
		t.Fatal(err)
	}
	m.serves(p, 1)
}

func TestReelLoginOnRefuses(t *testing.T) {
	m := newLoginMac(t)
	folder := func(files ...string) string {
		data := filepath.Join(shortDir(t), "data")
		if err := os.Mkdir(data, 0o700); err != nil {
			t.Fatal(err)
		}
		for _, name := range files {
			if err := os.WriteFile(filepath.Join(data, name), []byte(`{"version":1,"current":"aaaaaaa"}`), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		return data
	}
	for why, data := range map[string]string{
		"make stable": folder(),
		"next":        folder("builds.json", daemon.NextMark),
		"demo":        folder("builds.json", daemon.DemoMark),
	} {
		code, _, stderr := reel("login", "on", "--data", data)
		if code != 1 || !strings.Contains(stderr, why) {
			t.Error(code, why, stderr)
		}
	}
	if m.state().On {
		t.Fatal("it was turned on")
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(m.fake), "calls")); err == nil {
		if b, _ := os.ReadFile(filepath.Join(filepath.Dir(m.fake), "calls")); strings.Contains(string(b), "boot") {
			t.Fatal("launchctl was asked to change something", string(b))
		}
	}
}

func TestReelLoginTurnsItOnAndOff(t *testing.T) {
	m := newLoginMac(t)
	t.Setenv("HTTPS_PROXY", "http://ada:hunter2@proxy:3128")
	t.Setenv("PATH", "/usr/bin:/bin")
	l := newLine(t, "good")

	code, stdout, stderr := reel("login")
	if code != 0 || !strings.Contains(stdout, "Off") {
		t.Fatal(code, stdout, stderr)
	}
	code, stdout, stderr = reel("login", "on", "--data", l.data, "--port", "5001")
	if code != 0 {
		t.Fatal(code, stderr)
	}
	for _, said := range []string{"Library/LaunchAgents", "Reel Login", "background item", "HTTPS_PROXY", "reel serve"} {
		if !strings.Contains(stdout, said) {
			t.Errorf("%q is not said: %s", said, stdout)
		}
	}
	plist, err := os.ReadFile(filepath.Join(m.home, "Library/LaunchAgents/com.fapost.reel.plist"))
	if err != nil || !strings.Contains(string(plist), "<string>5001</string>") || !strings.Contains(string(plist), l.data) || strings.Contains(string(plist), "hunter2") {
		t.Fatal(err, string(plist))
	}
	if strings.Contains(stdout+stderr, "hunter2") {
		t.Fatal("the password is said")
	}
	code, stdout, stderr = reel("login")
	if code != 0 || !strings.Contains(stdout, "On") || !strings.Contains(stdout, l.data) || !m.state().On {
		t.Fatal(code, stdout, stderr)
	}
	code, stdout, stderr = reel("login", "off")
	if code != 0 || m.state().On {
		t.Fatal(code, stdout, stderr)
	}
	for _, args := range [][]string{{"login", "sideways"}, {"login", "off", "--port", "1"}} {
		if code, _, _ := reel(args...); code != 2 {
			t.Error(args, code)
		}
	}
}

// stays looks for a while at what must not change: a page is opened within a moment of the build
// serving.
func stays(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for deadline := time.Now().Add(3 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		if !ok() {
			t.Fatal(what)
		}
	}
}

// Where the open tab stays signed in, a switch opens no second one.
func TestAfterASwitchNoPageIsOpenedWhereTheTabStays(t *testing.T) {
	m := newLoginMac(t)
	l := newLine(t, "good")
	l.port = freePort(t)
	m.turnedOn(l.data)
	p := m.start(l)
	m.serves(p, 1)
	if why := l.ask("/reel/switch", map[string]any{"commit": later}); why != "" {
		t.Fatal(why)
	}
	m.serves(p, 2)
	stays(t, "a page was opened: "+m.log(), func() bool { return len(lines(t, m.seen)) == 0 })
}

// A serve by hand opens its page at its first start alone. The played builds have no browser, so
// each page a build opens is a link it prints, and one the parent opens is a failure it tells.
func TestAServeOpensOnePageWhereTheTabStays(t *testing.T) {
	const own, parents = "Open this link yourself", "reel: the page could not be opened"
	for name, fixed := range map[string]bool{"a port of its own": true, "a port the system chose": false} {
		t.Run(name, func(t *testing.T) {
			l := newLine(t, "good")
			l.opens = true
			if fixed {
				l.port = freePort(t)
			}
			p := l.serve("")
			p.serving(t, 1)
			count := func(words string) int { return strings.Count(p.out.String(), words) }
			eventually(t, "opened: "+p.out.String(), func() bool { return count(own) == 1 })
			l.press(later)
			p.serving(t, 2)
			if fixed {
				stays(t, "another page was opened", func() bool { return count(own) == 1 && count(parents) == 0 })
				return
			}
			// The address is another one, so the tab is lost.
			eventually(t, "opened again: "+p.out.String(), func() bool { return count(parents) == 1 })
			if count(own) != 1 {
				t.Error("the build opened a page too")
			}
		})
	}
}

// A build of before the key signs the tab out, also where the address stays, so a page is opened.
func TestASwitchToABuildOfBeforeTheKeyOpensAPage(t *testing.T) {
	l := newLine(t, "first-contract")
	l.opens, l.port = true, freePort(t)
	p := l.serve("")
	p.serving(t, 1)
	l.press(later)
	p.serving(t, 2)
	eventually(t, "opened again: "+p.out.String(), func() bool {
		return strings.Contains(p.out.String(), "reel: the page could not be opened")
	})
}

// A tab stays only where both builds take the parent's key and the address stays.
func TestWhereTabsAreKept(t *testing.T) {
	for _, c := range []struct {
		before, now, port int
		kept              bool
	}{{2, 2, 4747, true}, {3, 2, 4747, true}, {1, 2, 4747, false}, {2, 1, 4747, false}, {1, 1, 4747, false}, {2, 2, 0, false}} {
		if got := tabsKept(c.before, c.now, c.port); got != c.kept {
			t.Error(c, got)
		}
	}
}
