package main

// A switch between builds, with real processes: the parent and its builds are this test binary,
// which plays the build that builds/<commit>/reel asks it to be.

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"math/rand/v2"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"go.laravel.com/db"

	"github.com/fapost-reel/reel/adapters/builds/local"
	"github.com/fapost-reel/reel/adapters/delivery/daemon"
	"github.com/fapost-reel/reel/adapters/delivery/laravel/handlers/settings"
	"github.com/fapost-reel/reel/adapters/desktop/launchd"
	"github.com/fapost-reel/reel/adapters/store/files"
	"github.com/fapost-reel/reel/adapters/store/sqlite"
	jig "github.com/fapost-reel/reel/adapters/tasks/jig"
	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/builds"
	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/notices"
	"github.com/fapost-reel/reel/domain/process"
	"github.com/fapost-reel/reel/domain/process/processtest"
	"github.com/fapost-reel/reel/domain/workspace"
	"github.com/fapost-reel/reel/internal/buildinfo"
)

// What the processes of these tests are told by their environment.
const (
	// playVar is the build the test binary plays, or "parent".
	playVar = "REEL_TEST_BUILD"
	// killVar is the step of the parent at which it kills itself.
	killVar = "REEL_TEST_KILL"
	// pidsVar is a file the builds add their processes to, touchedVar one that the machine of a
	// build writes what it did to.
	pidsVar = "REEL_TEST_PIDS"
	// dataVar is the data directory of the parent.
	dataVar    = "REEL_TEST_DATA"
	touchedVar = "REEL_TEST_TOUCHED"
	// ownVar is the time of the commit the played program says it was made from.
	ownVar = "REEL_TEST_OWN"
	// keptVar is the file the played program says it runs from.
	keptVar = "REEL_TEST_KEPT"
	// loginHomeVar and launchctlVar are the temporary home and the fake launchctl of a start at login,
	// openedVar a file the played parent writes what its browser is given.
	loginHomeVar = "REEL_TEST_LOGIN_HOME"
	launchctlVar = "REEL_TEST_LAUNCHCTL"
	openedVar    = "REEL_TEST_OPENED"
)

// lateEvent in killVar has something written into the journal while the build that runs is asked to
// stop, instead of a kill.
const lateEvent = "late-event"

func lateAnswer() { happened(os.Getenv(dataVar), "answered.late", "person") }

// happened writes an event into the journal of the data folder beside the build that runs.
func happened(data, kind, actor string) {
	d, err := sql.Open("sqlite", filepath.Join(data, sqlite.File)+"?_pragma=busy_timeout(5000)")
	if err == nil {
		_, err = d.Exec(`insert into events (project_id, task_id, run_id, node_id, attempt_id, type, actor, reason, version, occurred_at, recorded_at)
			values ('', '', '', '', '', ?, ?, '', 'v', '2026-12-25T00:00:00Z', '2026-12-25T00:00:00Z')`, kind, actor)
		err = errors.Join(err, d.Close())
	}
	if err != nil {
		panic(err)
	}
}

const addedMigration = "9999_01_01_000000_added_by_a_newer_build"

// added stands for the migration of a newer build. up runs after it.
func added(up func() error) sqlite.Option {
	return sqlite.Newer(db.Migration{Name: addedMigration, Run: func(ctx context.Context) error {
		if _, err := db.From(ctx).ExecContext(ctx, "create table added (x integer)"); err != nil {
			return err
		}
		return up()
	}})
}

// loggedTrees are trees that say when the leader asks after them, which its recovery does.
type loggedTrees struct{ plainTrees }

// A manual run works in the folder of its project, whatever is in it.
func (loggedTrees) Main(_ context.Context, run, repo, _ string) (workspace.Tree, error) {
	return workspace.Tree{Run: run, Path: repo}, nil
}
func (loggedTrees) Changes(context.Context, string) ([]string, error) { return nil, nil }

// holding is an agent that works until it is told to stop.
type holding struct{ *fakeAgent }

func (holding) Start(context.Context, executors.Request) (executors.Execution, error) {
	return &held{events: make(chan executors.Event), stopped: make(chan struct{})}, nil
}

// What an earlier check changed is compared once, and the record of it goes.
func (holding) CompareGuards(context.Context) error { touched("guards"); return nil }

func (loggedTrees) List(context.Context) ([]workspace.Tree, error) { touched("trees"); return nil, nil }

type loggedDesktop struct{}

func (loggedDesktop) Show(context.Context, notices.Alert) notices.Ended {
	touched("message")
	return notices.Ended{}
}

// idleSandbox is one that may be found not to work.
type idleSandbox struct {
	openSandbox
	unfit bool
}

func (s idleSandbox) Check(context.Context) error {
	if s.unfit {
		return errors.New("sandbox-exec is not there")
	}
	return nil
}

// ofTheFirstContract is a build of before the key of the page: it says version 1 and passes over what
// it does not know. It serves nothing, so a page its parent opens is a failure the parent tells.
func ofTheFirstContract() int {
	signal.Ignore(syscall.SIGTERM)
	fmt.Fprintln(os.NewFile(4, "to the parent"), `{"v":1,"say":"ready"}`)
	d := json.NewDecoder(os.NewFile(3, "from the parent"))
	for {
		var m struct{ Say string }
		switch err := d.Decode(&m); {
		case err != nil, m.Say == "stop":
			return 0
		case m.Say == "work":
			fmt.Println("Reel serves nothing")
		}
	}
}

func touched(what string) {
	f, err := os.OpenFile(os.Getenv(touchedVar), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err == nil {
		fmt.Fprintln(f, what)
		_ = f.Close()
	}
}

// play is the test binary as a program that a parent or a test started. A build behaves as told
// only where a switch starts it for good, so that its trial on a copy of the records passes.
func play(as string) int {
	// Nothing, unless the test gave a temporary home and a launchctl of its own.
	loginAgent = launchd.Agent{}
	if home, fake := os.Getenv(loginHomeVar), os.Getenv(launchctlVar); home != "" && fake != "" {
		loginAgent = launchd.Agent{Home: home, Launchctl: fake, UID: 501}
	}
	switching := os.Getenv(local.SwitchVar) == "1"
	if as != "parent" {
		if f, err := os.OpenFile(os.Getenv(pidsVar), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600); err == nil {
			fmt.Fprintln(f, os.Getpid())
			_ = f.Close()
		}
	}
	browser = func(string) error { return errors.New("a test opens no browser") }
	folders = noFolders{}
	running = func() (string, error) { return os.Getenv(keptVar), nil }
	if file := os.Getenv(busyVar); file != "" {
		openDialog(file)
	}
	if at, err := time.Parse(time.RFC3339, os.Getenv(ownVar)); err == nil {
		ownBuild = func() (buildinfo.Build, bool) { return buildinfo.Build{Commit: "ccccccc", At: at}, true }
	}
	unfit := as == "unfit" && switching
	newMachine = func(string) (*machine, string) {
		return &machine{sandbox: idleSandbox{unfit: unfit}, trees: loggedTrees{}, desktop: loggedDesktop{},
			runtimes: map[string]executors.Runtime{"claude-code": holding{}}, poll: 20 * time.Millisecond}, ""
	}
	newer := func(up func() error) {
		openRecords = func(ctx context.Context, dir string, options ...sqlite.Option) (*sqlite.Store, error) {
			return sqlite.Open(ctx, dir, append(options, added(up))...)
		}
	}
	nothing := func() error { return nil }
	playFallen(as)
	switch {
	case as == "parent":
		if file := os.Getenv(openedVar); file != "" {
			browser = func(link string) error {
				f, err := os.OpenFile(file, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
				if err == nil {
					_, err = fmt.Fprintln(f, link)
					err = errors.Join(err, f.Close())
				}
				return err
			}
		}
		step := os.Getenv(killVar)
		parentAt = func(at string) {
			if at == "trying" && step == lateEvent {
				lateAnswer()
				return
			}
			if step == noRoom && at == "ready" {
				runOut()
				return
			}
			if at == step {
				_ = syscall.Kill(os.Getpid(), syscall.SIGKILL)
				time.Sleep(time.Minute)
			}
		}
		readyWithin, stopGrace = 5*time.Second, time.Second
	case as == "newer":
		newer(nothing)
	case as == "kills-its-parent":
		newer(func() error {
			if switching {
				_ = syscall.Kill(os.Getppid(), syscall.SIGKILL)
				time.Sleep(500 * time.Millisecond)
			}
			return nil
		})
	case as == "breaks-its-migration":
		newer(func() error {
			if switching {
				return errors.New("the migration broke")
			}
			return nil
		})
	case as == "slow":
		time.Sleep(2 * time.Second)
	case as == "migrates-and-is-unfit":
		unfit = switching
		newMachine = func(string) (*machine, string) {
			return &machine{sandbox: idleSandbox{unfit: unfit}, trees: loggedTrees{}, runtimes: map[string]executors.Runtime{}}, ""
		}
		newer(nothing)
	case as == "first-contract":
		return ofTheFirstContract()
	case as == "fails-its-trial":
		fmt.Fprintln(os.Stderr, "reel: it cannot read the records")
		return 1
	case !switching:
	case as == "exits":
		fmt.Fprintln(os.Stderr, "reel: it broke")
		return 1
	case as == "panics":
		panic("boom")
	case as == "hangs":
		time.Sleep(time.Hour)
	case as == "deaf":
		signal.Ignore(os.Interrupt, syscall.SIGTERM)
		time.Sleep(time.Hour)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	context.AfterFunc(ctx, stop)
	return run(ctx, os.Args[1:], os.Stdout, os.Stderr)
}

// lines is what a file holds, line by line; none for a file that is not there.
func lines(t *testing.T, path string) []string {
	t.Helper()
	b, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		t.Fatal(err)
	}
	return strings.Fields(string(b))
}

func eventually(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for deadline := time.Now().Add(patience); !ok(); time.Sleep(20 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("never " + what)
		}
	}
}

// line is a data directory with builds, and what a test looks at.
type line struct {
	t             *testing.T
	data, assets  string
	pids, touched string
	// port is the one every start gets; 0 lets the system choose, and each build has another address.
	port int
	// opens leaves out --no-open.
	opens bool
}

const (
	older = "aaaaaaa"
	later = "bbbbbbb"
)

// newLine makes records of the program as it is, and two builds: the current one, older, and a
// newer one that plays what is named.
func newLine(t *testing.T, newerPlays string) line {
	t.Helper()
	l := line{t: t, data: sandbox(t), assets: page(t), pids: filepath.Join(t.TempDir(), "pids"), touched: filepath.Join(t.TempDir(), "touched")}
	store, err := sqlite.Open(context.Background(), l.data)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(l.data, 0o700); err != nil {
		t.Fatal(err)
	}
	l.install(older, "good", time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC))
	l.install(later, newerPlays, time.Date(2026, 12, 2, 0, 0, 0, 0, time.UTC))
	if err := l.folder().Save(builds.State{Current: older}); err != nil {
		t.Fatal(err)
	}
	// No process of a build is left when a test is over.
	t.Cleanup(func() {
		for _, pid := range lines(t, l.pids) {
			n, err := strconv.Atoi(pid)
			if err != nil {
				t.Fatal(err)
			}
			eventually(t, "rid of the build "+pid, func() bool { return syscall.Kill(n, 0) != nil })
		}
	})
	return l
}

func (l line) folder() local.Folder { return local.Folder{Data: l.data} }

// stub writes a program to be run at once. No other test may fork meanwhile: its child would hold the file
// open for writing, and Linux refuses to run such a file.
func stub(t *testing.T, path, script string) {
	t.Helper()
	syscall.ForkLock.RLock()
	defer syscall.ForkLock.RUnlock()
	must(t, os.WriteFile(path, []byte(script), 0o700))
}

func (l line) install(commit, plays string, at time.Time) {
	l.t.Helper()
	self, err := os.Executable()
	if err != nil {
		l.t.Fatal(err)
	}
	dir := l.folder().Dir(commit)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		l.t.Fatal(err)
	}
	script := fmt.Sprintf("#!/bin/sh\nexport %s=%s\nexec '%s' \"$@\"\n", playVar, plays, self)
	stub(l.t, filepath.Join(dir, "reel"), script)
	if err := local.Describe(dir, builds.Build{Commit: commit, At: at, GitHub: builds.Passed, Mac: builds.Passed}); err != nil {
		l.t.Fatal(err)
	}
	// Stable takes only a release: the number follows the day of the commit.
	if err := local.DescribeRelease(dir, builds.Release{Version: fmt.Sprintf("0.%d.0", at.Day())}); err != nil {
		l.t.Fatal(err)
	}
}

func (l line) state() builds.State {
	l.t.Helper()
	s, ok, err := l.folder().Load()
	if err != nil || !ok {
		l.t.Fatal(ok, err)
	}
	return s
}

// migrated reports whether the records hold the newer build's migration.
func (l line) migrated() bool {
	l.t.Helper()
	d, err := sql.Open("sqlite", filepath.Join(l.data, sqlite.File))
	if err != nil {
		l.t.Fatal(err)
	}
	defer d.Close()
	var n int
	if err := d.QueryRow("select count(*) from migrations where migration = ?", addedMigration).Scan(&n); err != nil {
		l.t.Fatal(err)
	}
	return n > 0
}

// process is a "reel serve" that runs as a process of its own.
type served struct {
	out  *output
	cmd  *exec.Cmd
	done chan struct{}
}

// serve starts the parent of the line, which kills itself at the step kill names.
func (l line) serve(kill string) *served {
	l.t.Helper()
	self, err := os.Executable()
	if err != nil {
		l.t.Fatal(err)
	}
	return l.start(kill, self, "serve", "--data", l.data)
}

// start starts a parent by the command, with what every test hands it after.
func (l line) start(kill string, command ...string) *served {
	l.t.Helper()
	p := &served{out: &output{}, done: make(chan struct{})}
	args := append(command[1:], "--port", strconv.Itoa(l.port), "--assets", l.assets)
	if !l.opens {
		args = append(args, "--no-open")
	}
	p.cmd = exec.Command(command[0], args...)
	p.cmd.Env = append(os.Environ(), playVar+"=parent", killVar+"="+kill, pidsVar+"="+l.pids, dataVar+"="+l.data, touchedVar+"="+l.touched)
	p.cmd.Stdout, p.cmd.Stderr = p.out, p.out
	p.cmd.WaitDelay = time.Second
	if err := p.cmd.Start(); err != nil {
		l.t.Fatal(err)
	}
	go func() {
		_ = p.cmd.Wait()
		close(p.done)
	}()
	l.t.Cleanup(p.stop)
	return p
}

func (p *served) stop() {
	_ = p.cmd.Process.Signal(syscall.SIGTERM)
	select {
	case <-p.done:
	case <-time.After(patience):
		_ = p.cmd.Process.Kill()
	}
}

// serving waits until the n-th build of the process serves.
func (p *served) serving(t *testing.T, n int) {
	t.Helper()
	eventually(t, "serving: "+p.out.String(), func() bool {
		select {
		case <-p.done:
			t.Fatal("it ended: " + p.out.String())
		default:
		}
		return strings.Count(p.out.String(), "Reel serves ") >= n
	})
}

func (p *served) ended(t *testing.T) {
	t.Helper()
	select {
	case <-p.done:
	case <-time.After(patience):
		t.Fatal("it goes on: " + p.out.String())
	}
}

// ask asks the daemon of the data directory for a change, as a press on the page does, and returns
// why nothing was done. The daemon may be gone before it answers.
func (l line) ask(path string, body any) string {
	l.t.Helper()
	v := visit(l.t, l.data)
	token := v.get("/").token
	b, err := json.Marshal(body)
	if err != nil {
		l.t.Fatal(err)
	}
	req, err := http.NewRequest(http.MethodPost, v.origin+path, strings.NewReader(string(b)))
	if err != nil {
		l.t.Fatal(err)
	}
	for name, value := range map[string]string{"Origin": v.origin, "Accept": "application/json", "Content-Type": "application/json", "X-CSRF-TOKEN": token} {
		req.Header.Set(name, value)
	}
	res, err := v.client.Do(req)
	if err != nil {
		l.t.Fatal(err)
	}
	defer res.Body.Close()
	said, err := io.ReadAll(res.Body)
	if err != nil || res.StatusCode != http.StatusOK {
		l.t.Fatal(res.StatusCode, string(said), err)
	}
	var told struct{ Message string }
	if err := json.Unmarshal(said, &told); err != nil {
		l.t.Fatal(string(said), err)
	}
	return told.Message
}

func (l line) press(commit string) {
	l.t.Helper()
	if why := l.ask("/reel/switch", map[string]any{"commit": commit}); why != "" {
		l.t.Fatal(why)
	}
}

// shows is what the page says of the builds.
func (l line) shows() (out settings.Switching) {
	l.t.Helper()
	v := visit(l.t, l.data)
	res, err := v.client.Get(v.origin + "/reel")
	if err != nil {
		l.t.Fatal(err)
	}
	defer res.Body.Close()
	if err := json.NewDecoder(res.Body).Decode(&out); err != nil {
		l.t.Fatal(res.StatusCode, err)
	}
	return out
}

func TestANewerBuildTakesOverAndGivesBack(t *testing.T) {
	t.Parallel()
	l := newLine(t, "newer")
	p := l.serve("")
	p.serving(t, 1)
	if got := l.shows(); !got.Managed || got.Current != older || got.Offer == nil || got.Offer.Commit != later || len(got.Offer.Missing) != 0 || got.Previous != nil {
		t.Fatalf("%+v", got)
	}
	l.press(later)
	p.serving(t, 2)
	if s := l.state(); s.Current != later || s.Previous != older || s.Trying != nil || s.Back.Copy == "" {
		t.Fatalf("%+v", s)
	}
	if !l.migrated() {
		t.Fatal("not migrated")
	}
	// It reads the reviews by itself, which takes the way back from nobody.
	happened(l.data, nodes.PullReviews, "reel")
	if got := l.shows(); got.Previous == nil || got.Previous.Commit != older || got.Previous.Why != "" || got.Offer != nil {
		t.Fatalf("%+v", got.Previous)
	}
	if why := l.ask("/reel/back", map[string]any{}); why != "" {
		t.Fatal(why)
	}
	p.serving(t, 3)
	if s := l.state(); s.Current != older || s.Previous != "" || s.Trying != nil {
		t.Fatalf("%+v", s)
	}
	if l.migrated() {
		t.Error("the copy was not put back")
	}
}

// A second press says that a switch is under way, and a second "reel serve" waits for it and
// changes nothing, in whichever gap of the switch it comes.
func TestASecondServeWaitsForASwitch(t *testing.T) {
	t.Parallel()
	l := newLine(t, "slow")
	p := l.serve("")
	p.serving(t, 1)
	l.press(later)
	// A second press, or one in another tab, while the build is still tried.
	if why := l.ask("/reel/switch", map[string]any{"commit": later}); !strings.Contains(why, "already under way") {
		t.Errorf("a second press: %q", why)
	}
	eventually(t, "trying", func() bool { return l.state().Trying != nil })
	type ran struct {
		code        int
		out, errout string
	}
	second := make(chan ran, 1)
	go func() {
		code, out, errout := reel("serve", "--data", l.data, "--no-open")
		second <- ran{code, out, errout}
	}()
	got := <-second
	if got.code != 0 || !strings.Contains(got.out, "Reel is switching to "+later) || !strings.Contains(got.out, "already runs") {
		t.Errorf("%+v", got)
	}
	if s := l.state(); s.Current != later || s.Trying != nil {
		t.Fatalf("%+v", s)
	}
	p.serving(t, 2)
}

// A press for a build of main that is no release is refused by the Reel that runs, and the page says
// that such a build is there and names the release it offers by its number.
func TestABuildThatIsNoReleaseIsNotSwitchedTo(t *testing.T) {
	t.Parallel()
	l := newLine(t, "newer")
	const main = "ddddddd"
	l.install(main, "newer", time.Date(2026, 12, 3, 0, 0, 0, 0, time.UTC))
	must(t, os.Remove(filepath.Join(l.folder().Dir(main), "release.json")))
	p := l.serve("")
	p.serving(t, 1)
	got := l.shows()
	if got.Offer == nil || got.Offer.Commit != later || got.Offer.Version != "0.2.0" || got.Versions[older] != "0.1.0" ||
		got.Unreleased == nil || got.Unreleased.Commit != main {
		t.Fatalf("%+v %+v %+v", got, got.Offer, got.Unreleased)
	}
	if why := l.ask("/reel/switch", map[string]any{"commit": main}); !strings.Contains(why, "not a release") {
		t.Error(why)
	}
	if s := l.state(); s.Current != older || s.Trying != nil {
		t.Errorf("%+v", s)
	}
}

// A build that does not start leaves the previous one working on the records as they were, and says
// why.
func TestABuildThatDoesNotStartLeavesThePreviousOne(t *testing.T) {
	t.Parallel()
	for plays, says := range map[string]string{
		"exits": "it broke", "panics": "boom", "hangs": "did not answer", "deaf": "did not answer",
		"breaks-its-migration": "the migration broke", "unfit": "the sandbox does not work",
	} {
		t.Run(plays, func(t *testing.T) {
			t.Parallel()
			l := newLine(t, plays)
			p := l.serve("")
			p.serving(t, 1)
			l.press(later)
			p.serving(t, 2)
			s := l.state()
			if s.Current != older || s.Trying != nil || s.Failed == nil || s.Failed.Commit != later || !strings.Contains(s.Failed.Why, says) {
				t.Fatalf("%+v %+v: %s", s, s.Failed, p.out.String())
			}
			if l.migrated() {
				t.Error("the records are not as they were")
			}
			if got := l.shows(); got.Failed == nil || got.Failed.Commit != later {
				t.Errorf("%+v", got)
			}
			if _, err := os.Stat(l.folder().Log(later)); err != nil {
				t.Error(err)
			}
			if why := l.ask("/reel/dismiss", map[string]any{}); why != "" {
				t.Fatal(why)
			}
			eventually(t, "closed", func() bool { return l.shows().Failed == nil })
		})
	}
}

// A build that does not start on a copy of the records is not switched to: nothing is stopped.
func TestABuildThatFailsItsTrialIsNotSwitchedTo(t *testing.T) {
	t.Parallel()
	l := newLine(t, "fails-its-trial")
	p := l.serve("")
	p.serving(t, 1)
	l.press(later)
	eventually(t, "failed", func() bool { return l.state().Failed != nil })
	if s := l.state(); s.Current != older || s.Trying != nil || !strings.Contains(s.Failed.Why, "cannot read the records") {
		t.Fatalf("%+v %+v", s, s.Failed)
	}
	eventually(t, "said", func() bool {
		got := l.shows()
		return got.Phase == "" && strings.Contains(got.Problem, "copy of your records")
	})
	// Closed, it is said no more.
	if why := l.ask("/reel/dismiss", map[string]any{}); why != "" {
		t.Fatal(why)
	}
	eventually(t, "closed", func() bool { got := l.shows(); return got.Failed == nil && got.Problem == "" })
	if n := strings.Count(p.out.String(), "Reel serves "); n != 1 {
		t.Error(n, p.out.String())
	}
}

// Where the previous build fails too, both reasons are said and nothing goes round.
func TestWhereBothBuildsFailBothAreSaid(t *testing.T) {
	t.Parallel()
	l := newLine(t, "exits")
	p := l.serve("")
	p.serving(t, 1)
	// The current program is spoiled behind the running build's back.
	l.install(older, "fails-its-trial", time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC))
	l.press(later)
	p.ended(t)
	said := p.out.String()
	if p.cmd.ProcessState.ExitCode() != 1 || !strings.Contains(said, "it broke") || !strings.Contains(said, "cannot read the records") {
		t.Errorf("%d %s", p.cmd.ProcessState.ExitCode(), said)
	}
}

// Killed at any step of a switch, the next start ends in the state the step leaves: the previous
// build on the records as they were until the new one is recorded as current, the new one after.
func TestKilledAtEachStepOfASwitch(t *testing.T) {
	t.Parallel()
	for step, c := range map[string]struct {
		plays, current string
	}{
		"trying": {"newer", older}, "started": {"newer", older}, "ready": {"newer", older},
		"confirmed": {"newer", later}, "migrating": {"kills-its-parent", older},
	} {
		t.Run(step, func(t *testing.T) {
			t.Parallel()
			l := newLine(t, c.plays)
			p := l.serve(step)
			p.serving(t, 1)
			// The recovery of the build that runs, which comes after its "Reel serves".
			eventually(t, "recovered", func() bool { return len(lines(t, l.touched)) > 0 })
			time.Sleep(200 * time.Millisecond)
			before := len(lines(t, l.touched))
			l.press(later)
			p.ended(t)
			eventually(t, "the build ended", func() bool { return daemon.Free(l.data) == nil })
			// Until its parent said "work" the new build recovered nothing and told the person nothing:
			// what was done is what the previous one had done.
			if after := len(lines(t, l.touched)); after != before {
				t.Errorf("before it was told to work, the build did %q", lines(t, l.touched)[before:])
			}
			again := l.serve("")
			again.serving(t, 1)
			s := l.state()
			if s.Current != c.current || s.Trying != nil {
				t.Fatalf("%+v: %s", s, again.out.String())
			}
			if l.migrated() != (c.current == later) {
				t.Error("migrated", l.migrated())
			}
			if c.current == older && step != "migrating" && (s.Failed == nil || !strings.Contains(s.Failed.Why, "stopped")) {
				t.Errorf("%+v", s.Failed)
			}
		})
	}
}

// Killed while going back, before or after the copy is put back, the next start runs the newer
// build on its records again.
func TestKilledWhileGoingBack(t *testing.T) {
	t.Parallel()
	for _, step := range []string{"kept", "rewound"} {
		t.Run(step, func(t *testing.T) {
			t.Parallel()
			l := newLine(t, "newer")
			p := l.serve(step)
			p.serving(t, 1)
			l.press(later)
			p.serving(t, 2)
			if why := l.ask("/reel/back", map[string]any{}); why != "" {
				t.Fatal(why)
			}
			p.ended(t)
			eventually(t, "the build ended", func() bool { return daemon.Free(l.data) == nil })
			again := l.serve("")
			again.serving(t, 1)
			if s := l.state(); s.Current != later || s.Trying != nil || !l.migrated() {
				t.Fatalf("%+v %v: %s", s, l.migrated(), again.out.String())
			}
		})
	}
}

// A Reel with no builds says nothing of them, so its pages ask nothing.
func TestAReelWithNoBuildsAsksNothingOfThem(t *testing.T) {
	t.Parallel()
	l := newLine(t, "newer")
	must(t, os.Remove(local.Folder{Data: l.data}.State()))
	p := l.serve("")
	p.serving(t, 1)
	v := visit(t, l.data)
	res, err := v.client.Get(v.origin + "/")
	must(t, err)
	defer res.Body.Close()
	page, err := io.ReadAll(res.Body)
	must(t, err)
	if strings.Contains(string(page), "reel-builds") {
		t.Error("the page asks how the builds stand")
	}
	if got := l.shows(); got.Managed {
		t.Errorf("%+v", got)
	}
}

// "Do not switch" gives up a switch that is not begun: the build that runs goes on.
func TestASwitchIsGivenUp(t *testing.T) {
	t.Parallel()
	l := newLine(t, "slow")
	p := l.serve("")
	p.serving(t, 1)
	l.press(later)
	if why := l.ask("/reel/cancel", map[string]any{}); why != "" {
		t.Fatal(why)
	}
	// The trial that was under way ends, and nothing follows from it.
	time.Sleep(3 * time.Second)
	got := l.shows()
	if s := l.state(); got.Phase != "" || got.Failed != nil || s.Current != older || s.Trying != nil || strings.Count(p.out.String(), "Reel serves ") != 1 {
		t.Fatalf("%+v %+v", got, s)
	}
	// And the next press switches.
	l.press(later)
	p.serving(t, 2)
}

// "Switch when it ends" waits for the running run, names it, and switches once it waits for the
// person or ends.
func TestASwitchWaitsForARunningRun(t *testing.T) {
	t.Parallel()
	l := newLine(t, "newer")
	ctx := context.Background()
	store, err := sqlite.Open(ctx, l.data)
	must(t, err)
	e := &nodes.Engine{Version: "reel-test", Store: store, Content: files.New(l.data), Tasks: jig.Tasks{Now: time.Now}, Source: processtest.New(), Now: time.Now}
	// The stage is given what stands at a commit, so the project is a repository.
	repo := newRepository(t)
	project, err := e.AddProject(ctx, repo.path)
	must(t, err)
	must(t, e.SetTrust(ctx, project.ID, "", true))
	must(t, e.CreateTask(ctx, project.ID, nodes.NewTask{ID: "a", Title: "A change", Goal: "It changes.", Class: process.T1}))
	r, err := e.StartManual(ctx, project.ID, "a", strings.TrimSpace(gitOut(t, repo.path, nil, "rev-parse", "HEAD")))
	must(t, err)
	must(t, store.Close())

	p := l.serve("")
	p.serving(t, 1)
	if why := l.ask("/reel/switch", map[string]any{"commit": later}); !strings.Contains(why, "run of a") {
		t.Fatalf("a switch with a run in the way: %q", why)
	}
	if why := l.ask("/reel/switch", map[string]any{"commit": later, "wait": true}); why != "" {
		t.Fatal(why)
	}
	eventually(t, "waiting", func() bool {
		got := l.shows()
		return got.Phase == "waiting" && len(got.WaitsFor) == 1 && got.WaitsFor[0].Task == "a"
	})
	if s := l.state(); s.Current != older || s.Trying != nil {
		t.Fatalf("%+v", s)
	}
	// A new run is refused at its form with the reason, and leaves no task.
	v := visit(t, l.data)
	at := "/projects/" + project.ID
	_, refused := v.submit(at+"/tasks/new", at+"/tasks", map[string]any{"id": "b", "title": "Another change", "goal": "It changes more.", "class": "T1", "priority": 2, "start": true})
	if !strings.Contains(refused["start"], "Reel waits to switch") {
		t.Errorf("a new run while the switch waits: %v", refused)
	}
	if _, err := os.Stat(filepath.Join(project.Path, ".ai", "workspace", "tasks", "b")); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("the refused task was made: %v", err)
	}
	// The run is cancelled from beside the daemon, as the page's button does, and ends.
	store, err = sqlite.Open(ctx, l.data)
	must(t, err)
	e.Store = store
	must(t, e.Cancel(ctx, r.ID, ""))
	must(t, store.Close())
	p.serving(t, 2)
	if s := l.state(); s.Current != later {
		t.Fatalf("%+v", s)
	}
}

// Ctrl+C while the new build starts leaves what a kill would: the next start returns to the
// previous one.
func TestStoppedWhileTheNewBuildStarts(t *testing.T) {
	t.Parallel()
	l := newLine(t, "hangs")
	p := l.serve("")
	p.serving(t, 1)
	l.press(later)
	eventually(t, "trying", func() bool { return l.state().Trying != nil })
	time.Sleep(time.Second)
	must(t, p.cmd.Process.Signal(os.Interrupt))
	p.ended(t)
	eventually(t, "the build ended", func() bool { return daemon.Free(l.data) == nil })
	again := l.serve("")
	again.serving(t, 1)
	if s := l.state(); s.Current != older || s.Trying != nil || s.Failed == nil {
		t.Fatalf("%+v", s)
	}
}

// A terminal that is closed while the new build starts ends Reel, too: nothing goes on with nobody
// to see it.
func TestATerminalClosedWhileTheNewBuildStarts(t *testing.T) {
	t.Parallel()
	l := newLine(t, "hangs")
	p := l.serve("")
	p.serving(t, 1)
	l.press(later)
	eventually(t, "trying", func() bool { return l.state().Trying != nil })
	time.Sleep(time.Second)
	must(t, p.cmd.Process.Signal(syscall.SIGHUP))
	p.ended(t)
	if n := strings.Count(p.out.String(), "Reel serves "); n != 1 {
		t.Fatalf("a build was started again: %s", p.out.String())
	}
}

// Killed after the records of a build that did not start were put back, the next start does it
// again and ends the same.
func TestKilledWhileReturningTheRecords(t *testing.T) {
	t.Parallel()
	l := newLine(t, "migrates-and-is-unfit")
	p := l.serve("returned")
	p.serving(t, 1)
	l.press(later)
	p.ended(t)
	eventually(t, "the build ended", func() bool { return daemon.Free(l.data) == nil })
	again := l.serve("")
	again.serving(t, 1)
	if s := l.state(); s.Current != older || s.Trying != nil || l.migrated() {
		t.Fatalf("%+v %v: %s", s, l.migrated(), again.out.String())
	}
}

// Going back to a build that no longer starts leaves the newer one on its own records.
func TestAGoingBackThatFailsKeepsTheNewerBuild(t *testing.T) {
	t.Parallel()
	l := newLine(t, "newer")
	p := l.serve("")
	p.serving(t, 1)
	l.press(later)
	p.serving(t, 2)
	// It passes its trial and then does not start.
	l.install(older, "exits", time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC))
	if why := l.ask("/reel/back", map[string]any{}); why != "" {
		t.Fatal(why)
	}
	p.serving(t, 3)
	if s := l.state(); s.Current != later || s.Trying != nil || s.Failed == nil || !l.migrated() {
		t.Fatalf("%+v %v: %s", s, l.migrated(), p.out.String())
	}
}

// What is written between the press to go back and the end of the build that runs is not lost: the
// newer build goes on, on its own records.
func TestAGoingBackDoesNotLoseWhatWasWrittenMeanwhile(t *testing.T) {
	t.Parallel()
	l := newLine(t, "newer")
	p := l.serve(lateEvent)
	p.serving(t, 1)
	l.press(later)
	p.serving(t, 2)
	if why := l.ask("/reel/back", map[string]any{}); why != "" {
		t.Fatal(why)
	}
	p.serving(t, 3)
	if s := l.state(); s.Current != later || s.Previous != older || s.Trying != nil || s.Failed == nil || !strings.Contains(s.Failed.Why, "has worked since") {
		t.Errorf("%+v %+v", s, s.Failed)
	}
	d, err := sql.Open("sqlite", filepath.Join(l.data, sqlite.File))
	must(t, err)
	defer d.Close()
	var n int
	must(t, d.QueryRow("select count(*) from events where type = 'answered.late'").Scan(&n))
	// One of the switch forward, one of the press to go back.
	if n != 2 || !l.migrated() {
		t.Errorf("%d events are left, migrated %v", n, l.migrated())
	}
}

// Runs that wait, are paused or were answered are there after a switch.
func TestWaitingPausedAndAnsweredRunsAreNotLost(t *testing.T) {
	t.Parallel()
	l := newLine(t, "newer")
	ctx := context.Background()
	store, err := sqlite.Open(ctx, l.data)
	if err != nil {
		t.Fatal(err)
	}
	e := &nodes.Engine{Version: "reel-test", Store: store, Content: files.New(l.data), Tasks: jig.Tasks{Now: time.Now}, Source: processtest.New(), Now: time.Now}
	var runs []nodes.Run
	ask := executors.Result{Status: executors.Completed, Kind: "questions", Artifact: []byte(
		`{"questions":[{"id":"q1","text":"Which?","options":["a","b"],"recommended":"a","reason":"r"}]}`)}
	for i, position := range []nodes.Switch{nodes.Off, nodes.Off, nodes.Stops} {
		p, err := e.AddProject(ctx, filepath.Join(t.TempDir(), "app"+strconv.Itoa(i)))
		must(t, err)
		must(t, e.SetTrust(ctx, p.ID, "", true))
		must(t, os.MkdirAll(p.Path, 0o700))
		must(t, e.CreateTask(ctx, p.ID, nodes.NewTask{ID: "a", Title: "A change", Goal: "It changes.", Class: process.T1}))
		var r nodes.Run
		if position == nodes.Off {
			r, err = e.StartManual(ctx, p.ID, "a", "abc")
		} else {
			must(t, e.SetAutopilot(ctx, p.ID, position))
			r, err = e.StartAutopilot(ctx, p.ID, "a", "abc", filepath.Join(t.TempDir(), "tree"))
		}
		must(t, err)
		if i == 1 {
			must(t, e.Pause(ctx, r.ID, ""))
		} else {
			var n nodes.Node
			must(t, store.Read(ctx, func(tx nodes.Tx) error { list, err := tx.Nodes(r.ID); n = list[0]; return err }))
			a, err := e.Claim(ctx, n.ID)
			must(t, err)
			must(t, e.Started(ctx, a.ID))
			must(t, e.Finish(ctx, a.ID, ask))
		}
		if position == nodes.Stops {
			must(t, e.Answer(ctx, r.ID, []artifacts.Answer{{ID: "q1", Choice: "a"}}))
			// Its autopilot is off from here, so that the build leaves the ready run alone.
			must(t, e.SetAutopilot(ctx, p.ID, nodes.Off))
		}
		runs = append(runs, r)
	}
	statuses := func(s nodes.Store) (out []nodes.RunStatus) {
		must(t, s.Read(ctx, func(tx nodes.Tx) error {
			for _, r := range runs {
				got, err := tx.Run(r.ID)
				if err != nil {
					return err
				}
				out = append(out, got.Status)
			}
			return nil
		}))
		return out
	}
	want := []nodes.RunStatus{nodes.RunWaiting, nodes.RunWaiting, nodes.RunReady}
	if got := statuses(store); !slices.Equal(got, want) {
		t.Fatal(got)
	}
	must(t, store.Close())

	p := l.serve("")
	p.serving(t, 1)
	l.press(later)
	p.serving(t, 2)
	p.stop()
	store, err = sqlite.Open(ctx, l.data, added(func() error { return nil }))
	must(t, err)
	defer store.Close()
	got := statuses(store)
	if got[0] != nodes.RunWaiting || got[1] != nodes.RunWaiting || got[2] == nodes.RunCancelled || got[2] == nodes.RunFailed {
		t.Error(got)
	}
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

// A message that does not come back holds no stop, and so no switch.
type stuckDesktop struct{ shown chan struct{} }

func (d stuckDesktop) Show(ctx context.Context, _ notices.Alert) notices.Ended {
	select {
	case d.shown <- struct{}{}:
	default:
	}
	<-ctx.Done()
	return notices.Ended{}
}

func TestAMessageOnItsWayDoesNotHoldTheStop(t *testing.T) {
	t.Parallel()
	data := sandbox(t)
	repo := newRepository(t)
	agent := newAgent(t, repo)
	d := stuckDesktop{shown: make(chan struct{}, 1)}
	machines(t, data, func(string) *machine {
		return &machine{runtimes: map[string]executors.Runtime{"claude-code": asking{agent}}, sandbox: openSandbox{},
			trees: plainTrees{t}, forge: &fakeForge{address: repo.bare}, desktop: d, poll: 20 * time.Millisecond}
	})
	s := start(t, data, "--no-open")
	v := visit(t, data)
	at := addProject(t, v, repo, "change-word")
	v.post(at, at+"/runs", map[string]string{"task": "change-word"})
	select {
	case <-d.shown:
	case <-time.After(patience):
		t.Fatal("no message")
	}
	before := time.Now()
	s.stop()
	if took := time.Since(before); took > 10*time.Second {
		t.Error("the stop waited", took)
	}
}

// The reading of an issue does not pass the leader, and is refused by the gate all the same.
func TestNoIssueIsReadThroughAShutGate(t *testing.T) {
	var made *nodes.Engine
	before := wired
	t.Cleanup(func() { wired = before })
	wired = func(e *nodes.Engine) { made = e }
	reader := &fakeIssues{}
	_, _, ask := readingDaemon(t, reader)
	made.Drain("Reel waits to switch")
	said, err := ask(context.Background())
	if err != nil || !strings.Contains(said, `"state":"refused"`) || !strings.Contains(said, "Reel waits to switch") || reader.is(&reader.asked) {
		t.Errorf("%s %v", said, err)
	}
}

// A builds.json that cannot be read, or a current program that is not there, is named, and nothing
// is guessed.
func TestAnUnreadableStateStartsNothing(t *testing.T) {
	t.Parallel()
	for name, damage := range map[string]func(line) string{
		"a broken file": func(l line) string {
			must(t, os.WriteFile(l.folder().State(), []byte("{"), 0o600))
			return l.folder().State()
		},
		"a missing program": func(l line) string {
			must(t, os.Remove(filepath.Join(l.folder().Dir(older), "reel")))
			return "the program of the build " + older + " is missing"
		},
	} {
		l := newLine(t, "good")
		says := damage(l)
		code, stdout, stderr := reel("serve", "--data", l.data, "--port", "0", "--assets", l.assets, "--no-open")
		if code != 1 || !strings.Contains(stderr, says) || strings.Contains(stdout, "Reel serves") {
			t.Errorf("%s: %d %q %q", name, code, stdout, stderr)
		}
	}
}

// asking is an agent that asks a question, so that its run waits for the person.
type asking struct{ *fakeAgent }

func (a asking) Start(context.Context, executors.Request) (executors.Execution, error) {
	return done{executors.Result{Status: executors.Completed, Kind: artifacts.Questions, Model: "fake", RuntimeVersion: "test", Artifact: []byte(
		`{"questions":[{"id":"q1","text":"Which?","options":["a","b"],"recommended":"a","reason":"r"}]}`)}}, nil
}

// freePort is a port nobody holds, below those the system hands out by itself, so that it is still
// free between two builds.
func freePort(t *testing.T) int {
	t.Helper()
	for range 100 {
		port := 20000 + rand.IntN(10000)
		four, err := net.Listen("tcp4", "127.0.0.1:"+strconv.Itoa(port))
		if err != nil {
			continue
		}
		six, err := net.Listen("tcp6", "[::1]:"+strconv.Itoa(port))
		_ = four.Close()
		if err != nil {
			continue
		}
		_ = six.Close()
		return port
	}
	t.Fatal("no free port")
	return 0
}

// answers is the status a browser gets for the page.
func answers(t *testing.T, client *http.Client, origin string) int {
	t.Helper()
	res, err := client.Get(origin + "/")
	if err != nil {
		t.Fatal(err)
	}
	_, _ = io.Copy(io.Discard, res.Body)
	_ = res.Body.Close()
	return res.StatusCode
}

// cookieOf is what the browser of an open tab holds.
func cookieOf(t *testing.T, v *visitor) string {
	t.Helper()
	u, err := url.Parse(v.origin)
	if err != nil {
		t.Fatal(err)
	}
	got := v.client.Jar.Cookies(u)
	if len(got) != 1 || got[0].Value == "" {
		t.Fatal("no cookie", len(got))
	}
	return got[0].Value
}

// writtenDown reports the files of the data folder that hold the word.
func (l line) writtenDown(word string) (in []string) {
	l.t.Helper()
	err := filepath.WalkDir(l.data, func(path string, d fs.DirEntry, err error) error {
		// The daemon runs: a file may go between the listing and the reading.
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		if err != nil || !d.Type().IsRegular() {
			return err
		}
		b, err := os.ReadFile(path)
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		if bytes.Contains(b, []byte(word)) {
			in = append(in, path)
		}
		return err
	})
	if err != nil {
		l.t.Fatal(err)
	}
	return in
}

// An open tab stays signed in through every build its parent starts, and through that parent alone.
func TestAnOpenTabStaysSignedInThroughASwitch(t *testing.T) {
	l := newLine(t, "newer")
	l.port = freePort(t)
	p := l.serve("")
	p.serving(t, 1)
	tab := visit(t, l.data)
	key := cookieOf(t, tab)
	l.press(later)
	p.serving(t, 2)
	if s := l.state(); s.Current != later {
		t.Fatalf("%+v", s)
	}
	if got := answers(t, tab.client, tab.origin); got != http.StatusOK {
		t.Fatal("after a switch the tab gets", got)
	}
	if why := l.ask("/reel/back", map[string]any{}); why != "" {
		t.Fatal(why)
	}
	p.serving(t, 3)
	if got := answers(t, tab.client, tab.origin); got != http.StatusOK {
		t.Fatal("after going back the tab gets", got)
	}
	nobody := &http.Client{Transport: tab.client.Transport, Timeout: patience}
	if got := answers(t, nobody, tab.origin); got != http.StatusUnauthorized {
		t.Error("without a cookie", got)
	}
	if in := l.writtenDown(key); len(in) != 0 {
		t.Error("the key is written into", in)
	}
	p.stop()
	p.ended(t)
	if strings.Contains(p.out.String(), key) {
		t.Error("the key is in the output")
	}

	again := l.serve("")
	again.serving(t, 1)
	if got := answers(t, tab.client, tab.origin); got != http.StatusUnauthorized {
		t.Error("the tab of the parent before gets", got)
	}
}

// The build that a failed switch returns to has the same key.
func TestAnOpenTabStaysSignedInWhereABuildDoesNotStart(t *testing.T) {
	l := newLine(t, "exits")
	l.port = freePort(t)
	p := l.serve("")
	p.serving(t, 1)
	tab := visit(t, l.data)
	l.press(later)
	p.serving(t, 2)
	if s := l.state(); s.Current != older || s.Failed == nil {
		t.Fatalf("%+v", s)
	}
	if got := answers(t, tab.client, tab.origin); got != http.StatusOK {
		t.Fatal("the tab gets", got)
	}
}
