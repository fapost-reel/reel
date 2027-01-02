package main

// A build that falls over or does not start, with real processes, as switches are tried in switch_test.go.

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/fapost-reel/reel/adapters/builds/local"
	"github.com/fapost-reel/reel/adapters/delivery/daemon"
	"github.com/fapost-reel/reel/adapters/store/files"
	"github.com/fapost-reel/reel/adapters/store/sqlite"
	"github.com/fapost-reel/reel/adapters/tasks/jig"
	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/builds"
	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/forge"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/process"
	"github.com/fapost-reel/reel/domain/process/processtest"
	"github.com/fapost-reel/reel/domain/reach"
	"github.com/fapost-reel/reel/domain/workspace"
)

// longPause in killVar has the parent wait an hour before it starts a build that keeps falling, instead of a kill.
const longPause = "long-pause"

// noRoom in killVar has the data folder take no file for a while, from the moment the build before is ready, as a full disk does.
const noRoom = "no-room"

// runOut has the data folder take no file for a while.
var runOut = sync.OnceFunc(func() {
	data := os.Getenv(dataVar)
	_ = os.Chmod(data, 0o500)
	time.AfterFunc(700*time.Millisecond, func() { _ = os.Chmod(data, 0o700) })
})

// fallingTrees end the build when the leader asks after them, which its recovery does once the build may work. With noted the
// build writes an event first, as work done before the fall.
type fallingTrees struct {
	loggedTrees
	noted bool
	// when says whether this start is the one that falls.
	when func() bool
}

func (f fallingTrees) List(context.Context) ([]workspace.Tree, error) {
	if f.when != nil && !f.when() {
		return nil, nil
	}
	if f.noted {
		happened(os.Getenv(dataVar), "before.fall", "person")
	}
	fmt.Fprintln(os.Stderr, "reel: it fell")
	os.Exit(1)
	return nil, nil
}

// The files beside touchedVar's that count what left the machine and which agents began, across processes.
func sentFile() string   { return os.Getenv(touchedVar) + ".sent" }
func agentsFile() string { return os.Getenv(touchedVar) + ".agents" }

func appendLine(path, line string) {
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err == nil {
		fmt.Fprintln(f, line)
		_ = f.Close()
	}
}

// dieSoon ends this build while what it started is under way.
func dieSoon() {
	go func() {
		time.Sleep(300 * time.Millisecond)
		fmt.Fprintln(os.Stderr, "reel: it fell")
		os.Exit(1)
	}()
}

// sendingStandIn is the stage that sends: it counts what went out, and with dies the build ends before anything is known.
type sendingStandIn struct {
	*fakeAgent
	dies bool
}

func (s sendingStandIn) Start(context.Context, executors.Request) (executors.Execution, error) {
	appendLine(sentFile(), "sent")
	if s.dies {
		dieSoon()
	}
	return &held{events: make(chan executors.Event), stopped: make(chan struct{})}, nil
}

// mergingStandIn is a forge whose one pull request is merged once the file says so. With dies the build ends after the merge and
// before it hears of it; without, it ends the first time it has written the merge down.
type mergingStandIn struct {
	*fakeForge
	dies bool
}

// theCommit is what the run of the merge tests sent.
const theCommit = "1111111111111111111111111111111111111111"

func mergedFile() string { return os.Getenv(touchedVar) + ".merged" }

func (mergingStandIn) State(context.Context, forge.Repository, string, int, []string) (forge.State, error) {
	_, err := os.Stat(mergedFile())
	return forge.State{Head: theCommit, Passed: 1, Merged: err == nil}, nil
}

func (mergingStandIn) Ending(context.Context, forge.Repository, string, int, string) (forge.Ending, error) {
	_, err := os.Stat(mergedFile())
	return forge.Ending{Open: err != nil, Merged: err == nil, At: time.Now(), Base: "main", Holds: err == nil}, nil
}

func (mergingStandIn) Reviews(context.Context, forge.Repository, string, int) (forge.Reviews, error) {
	return forge.Reviews{Author: "author"}, nil
}

func (f mergingStandIn) Merge(context.Context, forge.Repository, string, int, string, []string) error {
	appendLine(mergedFile(), "merged")
	if f.dies {
		fmt.Fprintln(os.Stderr, "reel: it fell")
		os.Exit(1)
	}
	return nil
}

// agentStandIn is an agent that is a real process in a group of its own, which outlives a build that ends.
type agentStandIn struct {
	*fakeAgent
	dies bool
}

func (a agentStandIn) Start(_ context.Context, req executors.Request) (executors.Execution, error) {
	// Said with each start: whether an agent that began before still lives.
	old := "none-alive"
	b, _ := os.ReadFile(agentsFile())
	for _, f := range strings.Fields(string(b)) {
		_, pid, _ := strings.Cut(f, ":")
		pid, _, _ = strings.Cut(pid, ":")
		if n, err := strconv.Atoi(pid); err == nil && syscall.Kill(n, 0) == nil {
			old = "old-alive"
		}
	}
	c := exec.Command("sleep", "60")
	c.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := c.Start(); err != nil {
		return nil, err
	}
	go func() { _ = c.Wait() }()
	appendLine(agentsFile(), fmt.Sprintf("%s:%d:%s", req.Attempt, c.Process.Pid, old))
	if a.dies {
		dieSoon()
	}
	return &held{events: make(chan executors.Event), stopped: make(chan struct{})}, nil
}

// killingSandbox stops the processes of an attempt, as the real one finds them by its mark.
type killingSandbox struct{ openSandbox }

func (killingSandbox) Stop(_ context.Context, attempt string) error {
	b, _ := os.ReadFile(agentsFile())
	for _, f := range strings.Fields(string(b)) {
		if id, rest, _ := strings.Cut(f, ":"); id == attempt {
			pid, _, _ := strings.Cut(rest, ":")
			n, err := strconv.Atoi(pid)
			if err != nil {
				return err
			}
			_ = syscall.Kill(-n, syscall.SIGKILL)
			for syscall.Kill(n, 0) == nil {
				time.Sleep(10 * time.Millisecond)
			}
		}
	}
	return nil
}

// playFallen is what play does for the parents and builds of these tests.
func playFallen(as string) {
	if as == "parent" {
		builds.Pauses = []time.Duration{100 * time.Millisecond, 200 * time.Millisecond, 300 * time.Millisecond}
		if os.Getenv(killVar) == longPause {
			builds.Pauses = []time.Duration{time.Hour}
		}
		return
	}
	machineWith := func(trees workspace.Trees, agents, send executors.Runtime) {
		newMachine = func(string) (*machine, string) {
			runtimes := map[string]executors.Runtime{"claude-code": agents}
			if send != nil {
				runtimes[executors.Reel] = send
			}
			return &machine{sandbox: killingSandbox{}, trees: trees, desktop: loggedDesktop{}, runtimes: runtimes, poll: 20 * time.Millisecond}, ""
		}
	}
	switching := os.Getenv(local.SwitchVar) == "1"
	name, newer := strings.CutPrefix(as, "newer-")
	if newer {
		openRecords = func(ctx context.Context, dir string, options ...sqlite.Option) (*sqlite.Store, error) {
			return sqlite.Open(ctx, dir, append(options, added(func() error { return nil }))...)
		}
	}
	switch name {
	case "dies-migrating":
		openRecords = func(ctx context.Context, dir string, options ...sqlite.Option) (*sqlite.Store, error) {
			return sqlite.Open(ctx, dir, append(options, added(func() error {
				if switching {
					_ = syscall.Kill(os.Getpid(), syscall.SIGKILL)
					time.Sleep(time.Minute)
				}
				return nil
			}))...)
		}
	case "merges", "dies-merging":
		newMachine = func(string) (*machine, string) {
			return &machine{sandbox: killingSandbox{}, trees: loggedTrees{}, desktop: loggedDesktop{}, runtimes: map[string]executors.Runtime{"claude-code": holding{}},
				forge: mergingStandIn{fakeForge: &fakeForge{}, dies: name == "dies-merging"}, poll: 20 * time.Millisecond, mergePoll: 20 * time.Millisecond}, ""
		}
	case "falls-merging":
		// As dies-merging, and each start after the merge falls before its leader looks at the forge.
		newMachine = func(string) (*machine, string) {
			merged := func() bool { _, err := os.Stat(mergedFile()); return err == nil }
			return &machine{sandbox: killingSandbox{}, trees: fallingTrees{when: merged}, desktop: loggedDesktop{}, runtimes: map[string]executors.Runtime{"claude-code": holding{}},
				forge: mergingStandIn{fakeForge: &fakeForge{}, dies: true}, poll: 20 * time.Millisecond, mergePoll: 20 * time.Millisecond}, ""
		}
	case "falls", "falls-quietly":
		machineWith(fallingTrees{noted: name == "falls"}, holding{}, nil)
	case "counts", "dies-sending", "dies-working":
		// The second fall is from another place than the first: the recovery of the start after it.
		again := func() bool {
			under := sentFile()
			if name == "dies-working" {
				under = agentsFile()
			}
			begun, _ := os.ReadFile(under)
			_, err := os.Stat(os.Getenv(touchedVar) + ".again")
			if name == "counts" || len(begun) == 0 {
				return false
			}
			appendLine(os.Getenv(touchedVar)+".again", "again")
			return errors.Is(err, os.ErrNotExist)
		}
		machineWith(fallingTrees{when: again}, agentStandIn{dies: name == "dies-working"}, sendingStandIn{dies: name == "dies-sending"})
	}
}

// fell makes a line whose current build, of main and made after the older one, plays what is named, and whose Mac follows main.
func fellLine(t *testing.T, before, plays string) line {
	t.Helper()
	l := mainLineOf(t, plays)
	l.install(older, before, time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC))
	must(t, l.folder().Save(builds.State{Current: later, Previous: older}))
	must(t, l.folder().FollowMain(true, time.Now()))
	return l
}

// unfit are the commits Reel takes no longer by itself.
func (l line) unfit() (out []string) {
	l.t.Helper()
	list, err := l.folder().Unfit()
	must(l.t, err)
	for _, u := range list {
		out = append(out, u.Commit)
	}
	return out
}

// back waits until the parent has gone back to the older build.
func (l line) back(p *served) builds.State {
	l.t.Helper()
	eventually(l.t, "gone back: "+p.out.String(), func() bool {
		s := l.state()
		return s.Current == older && s.Trying == nil
	})
	return l.state()
}

// said waits until the process has said the words n times.
func (p *served) said(t *testing.T, words string, n int) {
	t.Helper()
	eventually(t, "said "+words+": "+p.out.String(), func() bool { return strings.Count(p.out.String(), words) >= n })
}

// Test 1.
func TestAFallenBuildOfMainGivesWayToTheOneBefore(t *testing.T) {
	t.Parallel()
	l := fellLine(t, "good", "falls")
	p := l.serve("")
	s := l.back(p)
	p.serving(t, 3)
	if s.Failed == nil || !s.Failed.Fell || s.Failed.Commit != later || !strings.Contains(s.Failed.Why, "it fell") || s.Previous != "" {
		t.Fatalf("%+v %+v: %s", s, s.Failed, p.out.String())
	}
	// What each start of the fallen build wrote is there.
	if n := worked(t, l.data, "before.fall"); n != 2 {
		t.Error(n)
	}
	if got := l.unfit(); !slices.Equal(got, []string{later}) {
		t.Error(got)
	}
	got := l.shows()
	if got.Failed == nil || !got.Failed.Fell || got.Main == nil || got.Main.Commit != later || !strings.Contains(got.Main.Unfit, "it fell") ||
		got.OldParent || !strings.Contains(got.Back, " back --data ") {
		t.Errorf("%+v %+v %+v", got, got.Failed, got.Main)
	}
}

// Test 2.
func TestAFallAfterAMigrationIsLeftToThePerson(t *testing.T) {
	t.Parallel()
	l := mainLineOf(t, "newer-falls")
	p := l.serve("")
	p.serving(t, 1)
	happened(l.data, "before.main", "person")
	if why := l.move(later); why != "" {
		t.Fatal(why)
	}
	p.said(t, "starts "+later+" again in", 3)
	s := l.state()
	if s.Current != later || s.Trying != nil || s.Failed != nil || s.Back.Copy == "" || !l.migrated() || worked(t, l.data, "before.main") != 1 {
		t.Fatalf("%+v %v: %s", s, l.migrated(), p.out.String())
	}
	out := p.out.String()
	for _, want := range []string{"again in 100ms", "again in 200ms", "`reel back` cannot help", "has worked since", goBackCommand(l.data), "lost"} {
		if !strings.Contains(out, want) {
			t.Errorf("no %q in %s", want, out)
		}
	}
	if got := l.unfit(); len(got) != 0 {
		t.Error(got)
	}
}

// Test 3.
func TestWhereNoBuildWorksThePausesGrow(t *testing.T) {
	t.Parallel()
	l := fellLine(t, "fails-its-trial", "fails-its-trial")
	p := l.serve("")
	p.said(t, "again in 300ms", 2)
	select {
	case <-p.done:
		t.Fatal("the parent ended: " + p.out.String())
	default:
	}
	if got := l.unfit(); len(got) != 0 {
		t.Error(got)
	}
	l.install(later, "good", time.Date(2026, 12, 2, 0, 0, 0, 0, time.UTC))
	l.ofMain(later, older, time.Date(2026, 12, 2, 0, 0, 0, 0, time.UTC))
	p.serving(t, 1)
	if s := l.state(); s.Current != later || s.Trying != nil || len(l.unfit()) != 0 {
		t.Errorf("%+v %v", s, l.unfit())
	}
}

// Test 4.
func TestKilledAtEachStepOfGoingBackByItself(t *testing.T) {
	t.Parallel()
	for _, step := range []string{"started", "ready", "confirmed"} {
		t.Run(step, func(t *testing.T) {
			t.Parallel()
			l := fellLine(t, "good", "falls")
			p := l.serve(step)
			p.ended(t)
			eventually(t, "the build ended", func() bool { return daemon.Free(l.data) == nil })
			again := l.serve("")
			s := l.back(again)
			again.serving(t, 1)
			if s.Failed == nil || !s.Failed.Fell {
				t.Errorf("%+v %+v", s, s.Failed)
			}
		})
	}
}

// Test 5.
func TestOnlyTwoCutOffStartsMakeABuildUnfit(t *testing.T) {
	t.Parallel()
	t.Run("cut off", func(t *testing.T) {
		t.Parallel()
		l := mainLineOf(t, "good")
		for i := range 2 {
			// The copy made at a move is named by its second.
			time.Sleep(time.Second)
			p := l.serve("started")
			p.serving(t, 1)
			if got := l.unfit(); len(got) != 0 {
				t.Fatal("unfit after", i, got)
			}
			if why := l.move(later); why != "" {
				t.Fatal(why)
			}
			p.ended(t)
			eventually(t, "the build ended", func() bool { return daemon.Free(l.data) == nil })
		}
		again := l.serve("")
		again.serving(t, 1)
		if got := l.unfit(); !slices.Equal(got, []string{later}) {
			t.Error(got)
		}
	})
	t.Run("stopped", func(t *testing.T) {
		t.Parallel()
		l := mainLineOf(t, "hangs")
		for range 2 {
			p := l.serve("")
			p.serving(t, 1)
			if why := l.move(later); why != "" {
				t.Fatal(why)
			}
			eventually(t, "trying", func() bool { return l.state().Trying != nil })
			time.Sleep(time.Second)
			must(t, p.cmd.Process.Signal(os.Interrupt))
			p.ended(t)
			eventually(t, "the build ended", func() bool { return daemon.Free(l.data) == nil })
		}
		again := l.serve("")
		again.serving(t, 1)
		if got := l.unfit(); len(got) != 0 || l.state().Trying != nil {
			t.Error(got)
		}
	})
	t.Run("killed at work", func(t *testing.T) {
		t.Parallel()
		l := fellLine(t, "good", "good")
		for range 2 {
			p := l.serve("")
			p.serving(t, 1)
			must(t, p.cmd.Process.Kill())
			p.ended(t)
			eventually(t, "the build ended", func() bool { return daemon.Free(l.data) == nil })
		}
		again := l.serve("")
		again.serving(t, 1)
		if got := l.unfit(); len(got) != 0 || l.state().Current != later {
			t.Error(got)
		}
	})
}

// Test 6.
func TestAnUnfitBuildAPersonTakesIsFitUntilItFalls(t *testing.T) {
	t.Parallel()
	l := mainLineOf(t, "good")
	must(t, l.folder().Mark(builds.Unfit{Commit: later, Why: "it broke", At: time.Now()}))
	p := l.serve("")
	p.serving(t, 1)
	if got := l.shows(); got.Main == nil || got.Main.Commit != later || got.Main.Unfit != "it broke" {
		t.Fatalf("%+v %+v", got, got.Main)
	}
	if why := l.move(later); why != "" {
		t.Fatal(why)
	}
	p.serving(t, 2)
	eventually(t, "fit", func() bool { return len(l.unfit()) == 0 })
	// It falls from now on, and the one that runs is ended.
	l.install(later, "falls", time.Date(2026, 12, 2, 0, 0, 0, 0, time.UTC))
	l.ofMain(later, older, time.Date(2026, 12, 2, 0, 0, 0, 0, time.UTC))
	pids := lines(t, l.pids)
	n, err := strconv.Atoi(pids[len(pids)-1])
	must(t, err)
	must(t, syscall.Kill(n, syscall.SIGKILL))
	s := l.back(p)
	if s.Failed == nil || !s.Failed.Fell || !slices.Equal(l.unfit(), []string{later}) {
		t.Errorf("%+v %+v %v: %s", s, s.Failed, l.unfit(), p.out.String())
	}
}

// Test 7.
func TestAParentThatPausesIsStopped(t *testing.T) {
	t.Parallel()
	for name, s := range map[string]syscall.Signal{"hung up": syscall.SIGHUP, "terminated": syscall.SIGTERM} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			l := fellLine(t, "good", "fails-its-trial")
			must(t, l.folder().Mark(builds.Unfit{Commit: older, Why: "it broke"}))
			p := l.serve(longPause)
			p.said(t, "again in 1h0m0s", 1)
			must(t, p.cmd.Process.Signal(s))
			p.ended(t)
			unlock, err := l.folder().LockParent()
			must(t, err)
			unlock()
			if p.cmd.ProcessState.ExitCode() != 0 {
				t.Error(p.cmd.ProcessState, p.out.String())
			}
		})
	}
}

// Test 8.
func TestWithNoBuildBeforeOnTheDiskTheParentPauses(t *testing.T) {
	t.Parallel()
	l := fellLine(t, "good", "fails-its-trial")
	must(t, os.RemoveAll(l.folder().Dir(older)))
	p := l.serve("")
	p.said(t, "again in 300ms", 1)
	out := p.out.String()
	if !strings.Contains(out, "`reel back` cannot help") || !strings.Contains(out, "missing") || l.state().Current != later || l.state().Trying != nil {
		t.Fatal(out)
	}
}

// Test 9.
func TestAReleaseThatFallsEndsTheParentAsBefore(t *testing.T) {
	t.Parallel()
	l := newLine(t, "falls")
	must(t, l.folder().Save(builds.State{Current: later, Previous: older}))
	p := l.serve("")
	p.ended(t)
	out := p.out.String()
	if p.cmd.ProcessState.ExitCode() != 1 || !strings.Contains(out, "the build "+later+" ended with status 1") || strings.Contains(out, "again in") ||
		l.state().Current != later || len(l.unfit()) != 0 {
		t.Fatalf("%d %+v: %s", p.cmd.ProcessState.ExitCode(), l.state(), out)
	}
}

// Test 10.
func TestReelBack(t *testing.T) {
	t.Parallel()
	reelBack := func(l line) *served {
		self, err := os.Executable()
		must(l.t, err)
		return l.start("", self, "back", "--data", l.data)
	}
	t.Run("nothing runs", func(t *testing.T) {
		t.Parallel()
		// The one that is left works, so nothing but the command goes back from it.
		l := fellLine(t, "good", "good")
		p := reelBack(l)
		s := l.back(p)
		p.serving(t, 1)
		if strings.Contains(p.out.String(), "fell over") || s.Previous != "" || !slices.Equal(l.unfit(), []string{later}) {
			t.Errorf("%+v %v", s, l.unfit())
		}
	})
	t.Run("a build runs", func(t *testing.T) {
		t.Parallel()
		l := fellLine(t, "good", "good")
		p := l.serve("")
		p.serving(t, 1)
		code, out, errs := reel("back", "--data", l.data, "--no-open")
		if code != 0 || !strings.Contains(out, "goes back") {
			t.Fatal(code, out, errs)
		}
		l.back(p)
	})
	t.Run("the parent pauses", func(t *testing.T) {
		t.Parallel()
		l := fellLine(t, "good", "fails-its-trial")
		must(t, l.folder().Mark(builds.Unfit{Commit: older, Why: "it broke"}))
		p := l.serve(longPause)
		p.said(t, "again in 1h0m0s", 1)
		code, out, errs := reel("back", "--data", l.data, "--no-open")
		if code != 1 || !strings.Contains(errs, "reel login stop") || l.state().Current != later {
			t.Fatal(code, out, errs)
		}
	})
	for plays, returns := range map[string]bool{"newer-falls": false, "newer-falls-quietly": true} {
		t.Run(plays, func(t *testing.T) {
			t.Parallel()
			l := mainLineOf(t, plays)
			p := l.serve("")
			p.serving(t, 1)
			happened(l.data, "before.main", "person")
			// So that only the command goes back.
			must(t, l.folder().Mark(builds.Unfit{Commit: older, Why: "it broke"}))
			if why := l.move(later); why != "" {
				t.Fatal(why)
			}
			p.said(t, "starts "+later+" again in", 1)
			p.stop()
			p.ended(t)
			eventually(t, "the build ended", func() bool { return daemon.Free(l.data) == nil })
			back := reelBack(l)
			if !returns {
				back.ended(t)
				out := back.out.String()
				if back.cmd.ProcessState.ExitCode() != 1 || !strings.Contains(out, "has worked since") || !strings.Contains(out, goBackCommand(l.data)) ||
					l.state().Current != later || l.state().Trying != nil || !l.migrated() {
					t.Fatalf("%+v: %s", l.state(), out)
				}
				return
			}
			l.back(back)
			back.serving(t, 1)
			if l.migrated() || worked(t, l.data, "before.main") != 1 {
				t.Error("the records are not those of the build before: " + back.out.String())
			}
		})
	}
}

// startedRun is a run of the autopilot with stops, with ship before its stage that sends: the stages before it are finished here.
func (l line) startedRun(ship bool) (nodes.Run, repository) { return l.startedAs(nodes.Stops, ship) }

func (l line) startedAs(mode nodes.Switch, ship bool, open ...sqlite.Option) (nodes.Run, repository) {
	l.t.Helper()
	t, ctx := l.t, context.Background()
	store, err := sqlite.Open(ctx, l.data, open...)
	must(t, err)
	defer store.Close()
	source := processtest.New()
	source.Proc.Routes[process.T1] = processtest.Shipping(process.T1)
	e := &nodes.Engine{Version: "reel-test", Store: store, Content: files.New(l.data), Tasks: jig.Tasks{Now: time.Now}, Source: source, Now: time.Now}
	repo := newRepository(t)
	project, err := e.AddProject(ctx, repo.path)
	must(t, err)
	must(t, e.SetTrust(ctx, project.ID, "", true))
	must(t, e.SetReach(ctx, project.ID, reach.Merge))
	must(t, e.SetAutopilot(ctx, project.ID, mode))
	must(t, e.CreateTask(ctx, project.ID, nodes.NewTask{ID: "a", Title: "A change", Goal: "It changes.", Class: process.T1}))
	head := strings.TrimSpace(gitOut(t, repo.path, nil, "rev-parse", "HEAD"))
	tree, err := (plainTrees{t}).Create(ctx, "a", repo.path, "", head, nil)
	must(t, err)
	// The tree stays for the builds, which are other processes.
	r, err := e.StartAutopilot(ctx, project.ID, "a", head, tree.Path)
	must(t, err)
	if !ship {
		return r, repo
	}
	agent := newAgent(t, repo)
	for range 4 {
		var n nodes.Node
		must(t, store.Read(ctx, func(tx nodes.Tx) error {
			list, err := tx.Nodes(r.ID)
			for _, x := range list {
				if x.Status != nodes.NodeCompleted {
					n = x
					break
				}
			}
			return err
		}))
		a, err := e.Claim(ctx, n.ID)
		must(t, err)
		must(t, e.Started(ctx, a.ID))
		var output string
		for _, s := range r.Route.Stages {
			if s.Name == n.Stage {
				output = string(s.Output)
			}
		}
		done, err := agent.Start(ctx, executors.Request{Stage: n.Stage, Output: artifacts.Kind(output), Tree: tree.Path, BaseCommit: head})
		must(t, err)
		res, err := done.Result(ctx)
		must(t, err)
		must(t, e.Finish(ctx, a.ID, res))
	}
	return r, repo
}

// run reads the run from the records while a build works on them.
func (l line) run(id string) (r nodes.Run) {
	l.t.Helper()
	ctx := context.Background()
	store, err := sqlite.Open(ctx, l.data)
	must(l.t, err)
	defer store.Close()
	must(l.t, store.Read(ctx, func(tx nodes.Tx) (err error) {
		r, err = tx.Run(id)
		return err
	}))
	return r
}

// Test 11, the send: a build that falls while the work is on its way, started again at once and then gone back from, sends nothing
// a second time.
func TestAFallWhileSendingSendsNothingTwice(t *testing.T) {
	t.Parallel()
	l := fellLine(t, "counts", "dies-sending")
	// Without stops nobody would be asked before a repeat.
	r, _ := l.startedAs(nodes.Free, true)
	p := l.serve("")
	l.back(p)
	eventually(t, "it waits: "+p.out.String(), func() bool { return l.run(r.ID).Status == nodes.RunWaiting })
	// Long enough for the leader to look many times.
	time.Sleep(time.Second)
	if got := l.run(r.ID); got.Status != nodes.RunWaiting || got.Need != nodes.NeedUnknown {
		t.Errorf("%s %s %s", got.Status, got.Need, got.Reason)
	}
	if sent := lines(t, l.touched+".sent"); len(sent) != 1 {
		t.Fatalf("sent %d times: %s", len(sent), p.out.String())
	}
	if !strings.Contains(p.out.String(), "fell over") || len(lines(t, l.touched+".again")) == 0 {
		t.Error("it did not fall twice: " + p.out.String())
	}
	// Only the person's word sends again, and then the count sees it.
	ctx := context.Background()
	store, err := sqlite.Open(ctx, l.data)
	must(t, err)
	defer store.Close()
	e := &nodes.Engine{Version: "reel-test", Store: store, Content: files.New(l.data), Tasks: jig.Tasks{Now: time.Now}, Source: processtest.New(), Now: time.Now}
	must(t, e.Repeat(ctx, r.ID))
	eventually(t, "sent by the person's word: "+p.out.String(), func() bool { return len(lines(t, l.touched+".sent")) == 2 })
}

// Test 11, the agent: one that a fallen build left is stopped at the start after, no other begins, also after going back, and its
// outcome waits for the person.
func TestAFallWhileAnAgentWorksStopsIt(t *testing.T) {
	t.Parallel()
	l := fellLine(t, "counts", "dies-working")
	r, _ := l.startedRun(false)
	t.Cleanup(func() {
		for _, f := range lines(t, l.touched+".agents") {
			if n, err := strconv.Atoi(strings.Split(f, ":")[1]); err == nil {
				_ = syscall.Kill(-n, syscall.SIGKILL)
			}
		}
	})
	p := l.serve("")
	l.back(p)
	eventually(t, "it waits: "+p.out.String(), func() bool { return l.run(r.ID).Status == nodes.RunWaiting })
	time.Sleep(time.Second)
	if len(lines(t, l.touched+".again")) == 0 {
		t.Error("it did not fall twice: " + p.out.String())
	}
	got := lines(t, l.touched+".agents")
	if len(got) != 1 || l.run(r.ID).Need != nodes.NeedUnknown {
		t.Fatal(got, l.run(r.ID).Need, p.out.String())
	}
	n, err := strconv.Atoi(strings.Split(got[0], ":")[1])
	must(t, err)
	if syscall.Kill(n, 0) == nil {
		t.Error("the agent of the fallen build still lives")
	}
	// The person has the stage run again: the next agent begins with the old one gone.
	ctx := context.Background()
	store, err := sqlite.Open(ctx, l.data)
	must(t, err)
	defer store.Close()
	e := &nodes.Engine{Version: "reel-test", Store: store, Content: files.New(l.data), Tasks: jig.Tasks{Now: time.Now}, Source: processtest.New(), Now: time.Now}
	must(t, e.Repeat(ctx, r.ID))
	eventually(t, "a second agent: "+p.out.String(), func() bool { return len(lines(t, l.touched+".agents")) == 2 })
	if second := lines(t, l.touched+".agents")[1]; !strings.HasSuffix(second, ":none-alive") {
		t.Error("an old agent still lives as a new one begins: " + second)
	}
}

// Test 11, the merge: one that was carried out as the build fell, unheard or written down, is not asked for a second time, and the
// records end with it.
func TestAFallWhileMergingMergesNothingTwice(t *testing.T) {
	t.Parallel()
	l := fellLine(t, "merges", "dies-merging")
	r, _ := l.startedAs(nodes.Free, true)
	l.shipped(r)
	p := l.serve("")
	eventually(t, "merged: "+p.out.String(), func() bool { return len(lines(t, l.touched+".merged")) > 0 })
	ended := func() bool { return worked(t, l.data, nodes.PullMerged) == 1 }
	eventually(t, "written down: "+p.out.String(), ended)
	// The build before takes the records over, as it would after a second fall.
	if why := l.ask("/reel/back", map[string]any{"wait": true}); why != "" {
		t.Fatal(why)
	}
	l.back(p)
	p.serving(t, 3)
	time.Sleep(time.Second)
	if got := lines(t, l.touched+".merged"); len(got) != 1 || !ended() {
		t.Errorf("merged %d times: %s", len(got), p.out.String())
	}
	if !strings.Contains(p.out.String(), "fell over: it ended with exit status 1: it fell") {
		t.Error("it did not fall: " + p.out.String())
	}
}

// shipped ends the stage that sends with a pull request, which the project lets Reel merge.
func (l line) shipped(r nodes.Run) {
	l.t.Helper()
	ctx := context.Background()
	store, err := sqlite.Open(ctx, l.data)
	must(l.t, err)
	defer store.Close()
	e := &nodes.Engine{Version: "reel-test", Store: store, Content: files.New(l.data), Tasks: jig.Tasks{Now: time.Now}, Source: processtest.New(), Now: time.Now}
	var n nodes.Node
	must(l.t, store.Read(ctx, func(tx nodes.Tx) error {
		list, err := tx.Nodes(r.ID)
		n = list[len(list)-1]
		return err
	}))
	a, err := e.Claim(ctx, n.ID)
	must(l.t, err)
	must(l.t, e.Started(ctx, a.ID))
	content, err := artifacts.EncodePullRequest(artifacts.PullRequestContent{URL: "https://github.com/owner/name/pull/1", Number: 1, Branch: "b",
		Commit: theCommit, Version: artifacts.VersionChange{Known: true}})
	must(l.t, err)
	must(l.t, e.Finish(ctx, a.ID, executors.Result{Status: executors.Completed, Kind: artifacts.PullRequest, Artifact: content}))
}

// A disk that takes nothing as the way back is written down ends no parent: it pauses, and goes back once there is room. What was
// written before the fall is there, and a full disk is no fault of the build before.
func TestAFullDiskOnTheWayBackEndsNothing(t *testing.T) {
	t.Parallel()
	l := fellLine(t, "good", "falls")
	t.Cleanup(func() { _ = os.Chmod(l.data, 0o700) })
	p := l.serve(noRoom)
	p.said(t, "cannot be recorded", 1)
	s := l.back(p)
	p.serving(t, 3)
	if s.Failed == nil || !s.Failed.Fell || worked(t, l.data, "before.fall") < 2 || slices.Contains(l.unfit(), older) {
		t.Errorf("%+v %+v %v: %s", s, s.Failed, l.unfit(), p.out.String())
	}
}

// A new build that dies in the middle of its migration leaves the records and the build before, and is not taken again by itself.
func TestABuildThatDiesWhileItMigratesIsUnfit(t *testing.T) {
	t.Parallel()
	l := mainLineOf(t, "dies-migrating")
	p := l.serve("")
	p.serving(t, 1)
	happened(l.data, "before.main", "person")
	if why := l.move(later); why != "" {
		t.Fatal(why)
	}
	p.serving(t, 2)
	s := l.state()
	if s.Current != older || s.Trying != nil || s.Failed == nil || s.Failed.Fell || l.migrated() || worked(t, l.data, "before.main") != 1 {
		t.Fatalf("%+v %+v: %s", s, s.Failed, p.out.String())
	}
	if got := l.unfit(); !slices.Equal(got, []string{later}) {
		t.Error(got)
	}
	if got := l.shows(); got.Main == nil || got.Main.Unfit == "" || got.OldParent {
		t.Errorf("%+v", got.Main)
	}
}

// A release of before the key of the page is gone back to as well.
func TestAFallGoesBackToABuildOfTheFirstContract(t *testing.T) {
	t.Parallel()
	l := fellLine(t, "first-contract", "falls")
	p := l.serve("")
	l.back(p)
	p.said(t, "Reel serves nothing", 1)
}

// A start at login goes back as one in a terminal does, and where no build works it pauses: launchd sees one start that goes on,
// and not one after another.
func TestAStartAtLoginGoesBackAndPauses(t *testing.T) {
	for name, c := range map[string]struct{ before, runs string }{"goes back": {"good", "falls"}, "pauses": {"fails-its-trial", "fails-its-trial"}} {
		t.Run(name, func(t *testing.T) {
			m, l := newLoginMac(t), fellLine(t, c.before, c.runs)
			m.turnedOn(l.data)
			p := m.start(l)
			if name == "goes back" {
				l.back(p)
			} else {
				eventually(t, "pausing: "+m.log(), func() bool { return strings.Count(m.log(), "again in 300ms") > 1 })
			}
			select {
			case <-p.done:
				t.Fatal("it ended: " + m.log())
			default:
			}
			if !strings.Contains(m.log(), "fell over") && !strings.Contains(m.log(), "did not start") || m.starts() != 1 || len(lines(t, m.seen)) != 0 {
				t.Errorf("%d starts, opened %v: %s", m.starts(), lines(t, m.seen), m.log())
			}
			p.stop()
			if code := p.code(t); code != 0 {
				t.Error(code)
			}
		})
	}
}

// The line the page has a person keep names a program that is there after the press and stays when the builds are pruned.
func TestTheCommandThatGoesBackOutlivesTheBuilds(t *testing.T) {
	t.Parallel()
	l := mainLineOf(t, "good")
	p := l.serve("")
	p.serving(t, 1)
	before, err := l.folder().Program(older)
	must(t, err)
	want, err := os.ReadFile(before)
	must(t, err)
	if why := l.move(later); why != "" {
		t.Fatal(why)
	}
	p.serving(t, 2)
	if got := l.shows().Back; !strings.HasPrefix(got, quoted(lastGood(l.data))+" back --data "+quoted(l.data)) {
		t.Fatal(got)
	}
	got, err := os.ReadFile(lastGood(l.data))
	if err != nil || string(got) != string(want) {
		t.Fatal(err, string(got))
	}
	if got := backCommand("/a b", 4848); got != "'/a b/last-good/reel' back --data '/a b' --port 4848" {
		t.Error(got)
	}
}

// Where the build before does not start either, neither is named unfit, also once the one before works again.
func TestAFaultOfBothBuildsIsNobodys(t *testing.T) {
	t.Parallel()
	l := mainLineOf(t, "exits")
	p := l.serve("")
	p.serving(t, 1)
	l.install(older, "fails-its-trial", time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC))
	if why := l.move(later); why != "" {
		t.Fatal(why)
	}
	p.said(t, "starts "+older+" again in", 1)
	l.install(older, "good", time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC))
	p.serving(t, 2)
	if got := l.unfit(); len(got) != 0 {
		t.Error(got)
	}
}

// "reel back" after a power cut in the first start of a new build goes back from that one alone.
func TestReelBackAfterACutGoesNoFurther(t *testing.T) {
	t.Parallel()
	l := mainLineOf(t, "good")
	l.install("ccccccc", "good", time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC))
	must(t, l.folder().Save(builds.State{Current: older, Previous: "ccccccc"}))
	p := l.serve("started")
	p.serving(t, 1)
	if why := l.move(later); why != "" {
		t.Fatal(why)
	}
	p.ended(t)
	eventually(t, "the build ended", func() bool { return daemon.Free(l.data) == nil })
	self, err := os.Executable()
	must(t, err)
	again := l.start("", self, "back", "--data", l.data)
	again.serving(t, 1)
	if s := l.state(); s.Current != older || s.Previous != "ccccccc" || len(l.unfit()) != 0 || !strings.Contains(again.out.String(), "Reel is back at "+older) {
		t.Errorf("%+v %v: %s", s, l.unfit(), again.out.String())
	}
}

// A way back that could not be made says why in the terminal, and starts nothing that the person went back from.
func TestReelBackSaysWhyItCannot(t *testing.T) {
	t.Parallel()
	l := mainLineOf(t, "newer-good")
	p := l.serve("")
	p.serving(t, 1)
	if why := l.move(later); why != "" {
		t.Fatal(why)
	}
	p.serving(t, 2)
	p.stop()
	must(t, os.Remove(filepath.Join(sqlite.BackupsDir(l.data), l.state().Back.Copy)))
	self, err := os.Executable()
	must(t, err)
	back := l.start("", self, "back", "--data", l.data)
	back.ended(t)
	out := back.out.String()
	if s := l.state(); s.Current != later || s.Trying != nil || strings.Contains(out, "goes back to") || !strings.Contains(out, "the copy to put back") || !strings.Contains(out, goBackCommand(l.data)) {
		t.Errorf("%+v: %s", s, out)
	}
}

// pausing is a serve beside another parent that says the other one may be pausing: it ends in seconds, not after waitSwitch.
func pausing(t *testing.T, p *served) {
	t.Helper()
	select {
	case <-p.done:
	case <-time.After(30 * time.Second):
		t.Fatal("it says nothing: " + p.out.String())
	}
	out := p.out.String()
	if p.cmd.ProcessState.ExitCode() != 1 || !strings.Contains(out, "run `reel serve` again in a moment") || !strings.Contains(out, "may wait") || !strings.Contains(out, "a build that does not work") ||
		!strings.Contains(out, "reel login stop") || !strings.Contains(out, " back --data ") {
		t.Fatalf("%d: %s", p.cmd.ProcessState.ExitCode(), out)
	}
}

// A serve beside a parent that pauses says so. It waits pausedAfter.
func TestAServeBesideAPauseSaysSo(t *testing.T) {
	t.Parallel()
	l := fellLine(t, "good", "fails-its-trial")
	must(t, l.folder().Mark(builds.Unfit{Commit: older, Why: "it broke"}))
	l.serve(longPause).said(t, "again in 1h0m0s", 1)
	pausing(t, l.serve(""))
}

// A build that is slow to answer holds the data directory, and that is no pause. The test stands for the parent and for its
// build: it waits twice pausedAfter for the serve to say nothing, and then pausedAfter for it to speak.
func TestAServeBesideASlowBuildSaysNoPause(t *testing.T) {
	t.Parallel()
	l := fellLine(t, "good", "good")
	unlock, err := l.folder().LockParent()
	must(t, err)
	defer unlock()
	build, err := os.OpenFile(filepath.Join(l.data, "reel.lock"), os.O_CREATE|os.O_RDWR, 0o600)
	must(t, err)
	defer build.Close()
	must(t, syscall.Flock(int(build.Fd()), syscall.LOCK_EX|syscall.LOCK_NB))
	p := l.serve("")
	select {
	case <-p.done:
		t.Fatal("it ended beside a build that holds the directory: " + p.out.String())
	case <-time.After(6 * time.Second):
	}
	must(t, build.Close())
	pausing(t, p)
}

// A build that took the data directory after the last look at it is no pause either: the words go by a look of that moment.
func TestAServeBesideABuildThatJustStartedSaysNoPause(t *testing.T) {
	t.Parallel()
	l := fellLine(t, "good", "good")
	unlock, err := l.folder().LockParent()
	must(t, err)
	defer unlock()
	build, err := os.OpenFile(filepath.Join(l.data, "reel.lock"), os.O_CREATE|os.O_RDWR, 0o600)
	must(t, err)
	defer build.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 2*pausedAfter)
	defer cancel()
	said := make(chan error, 1)
	go func() {
		p := &parent{o: options{data: l.data}, folder: l.folder(), stdout: io.Discard, stderr: io.Discard}
		_, err := p.beside(ctx)
		said <- err
	}()
	// Between the looks of the third second and of the fourth.
	time.Sleep(pausedAfter - 500*time.Millisecond)
	must(t, syscall.Flock(int(build.Fd()), syscall.LOCK_EX))
	if err := <-said; !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("it took a build that starts for a pause: %v", err)
	}
}

// A start at login has nobody to tell: an end in seconds would use up what launchd starts again, so it waits on.
func TestAStartAtLoginBesideAPauseWaitsOn(t *testing.T) {
	t.Parallel()
	l := fellLine(t, "good", "good")
	unlock, err := l.folder().LockParent()
	must(t, err)
	defer unlock()
	ctx, cancel := context.WithTimeout(context.Background(), 2*pausedAfter)
	defer cancel()
	p := &parent{o: options{data: l.data, atLogin: "1"}, folder: l.folder(), stdout: io.Discard, stderr: io.Discard}
	if _, err := p.beside(ctx); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("it did not wait on: %v", err)
	}
}

// movedAndFalls is a line that went over a migration to a build of main which worked, and whose current build plays then from the next
// start on.
func movedAndFalls(t *testing.T, then string) line {
	t.Helper()
	l := mainLineOf(t, "newer-good")
	p := l.serve("")
	p.serving(t, 1)
	happened(l.data, "before.main", "person")
	if why := l.move(later); why != "" {
		t.Fatal(why)
	}
	p.serving(t, 2)
	p.stop()
	p.ended(t)
	eventually(t, "the build ended", func() bool { return daemon.Free(l.data) == nil })
	l.install(later, then, time.Date(2026, 12, 2, 0, 0, 0, 0, time.UTC))
	l.ofMain(later, older, time.Date(2026, 12, 2, 0, 0, 0, 0, time.UTC))
	return l
}

// returnedWhole checks that the build before works on the records as they were, with what was written before the move there once.
func (l line) returnedWhole(p *served, serves int) {
	t := l.t
	t.Helper()
	s := l.back(p)
	p.serving(t, serves)
	if s.Previous != "" || l.migrated() || worked(t, l.data, "before.main") != 1 {
		t.Errorf("%+v %v: %s", s, l.migrated(), p.out.String())
	}
}

func TestAFallAfterAMigrationGoesBackWhereNothingWasDone(t *testing.T) {
	t.Parallel()
	gone := func(t *testing.T, l line, p *served, serves int, how string) {
		l.returnedWhole(p, serves)
		s := l.state()
		if s.Failed == nil || !s.Failed.Fell || s.Failed.Commit != later || !strings.Contains(s.Failed.Why, how) ||
			!strings.Contains(s.Failed.Why, "records are as they were before") || !slices.Equal(l.unfit(), []string{later}) {
			t.Errorf("%+v %v: %s", s.Failed, l.unfit(), p.out.String())
		}
		if got := l.shows(); got.Failed == nil || !got.Failed.Fell || got.Main == nil || got.Main.Unfit == "" {
			t.Errorf("%+v", got)
		}
	}
	t.Run("fell over", func(t *testing.T) {
		t.Parallel()
		l := mainLineOf(t, "newer-falls-quietly")
		p := l.serve("")
		p.serving(t, 1)
		happened(l.data, "before.main", "person")
		if why := l.move(later); why != "" {
			t.Fatal(why)
		}
		// The build before, the new one twice, and the build before again.
		gone(t, l, p, 4, "fell over")
	})
	t.Run("did not start", func(t *testing.T) {
		t.Parallel()
		l := movedAndFalls(t, "fails-its-trial")
		gone(t, l, l.serve(""), 1, "did not start")
	})
}

// Where something was done, or that cannot be told, the parent pauses and touches neither the records nor builds.json.
func TestAfterAMigrationNothingGoesBackInDoubt(t *testing.T) {
	t.Parallel()
	written := func(l line, statement string) {
		d, err := sql.Open("sqlite", filepath.Join(l.data, sqlite.File)+"?_pragma=busy_timeout(5000)")
		must(l.t, err)
		_, err = d.Exec(statement)
		must(l.t, errors.Join(err, d.Close()))
	}
	for name, c := range map[string]struct {
		change func(l line)
		says   string
	}{
		"no copy": {func(l line) {
			must(l.t, os.Remove(filepath.Join(sqlite.BackupsDir(l.data), l.state().Back.Copy)))
		}, "the copy to put back"},
		"no program before": {func(l line) {
			program, err := l.folder().Program(older)
			must(l.t, err)
			must(l.t, os.Remove(program))
		}, ""},
		"unfit before": {func(l line) { must(l.t, l.folder().Mark(builds.Unfit{Commit: older, Why: "it broke"})) }, ""},
		"no fingerprint": {func(l line) {
			s := l.state()
			s.Back.Settled = ""
			must(l.t, l.folder().Save(s))
		}, "not known whether something was done"},
		"a folder connected": {func(l line) {
			written(l, `insert into connections (path, account, at) values ('/p', 'me', '2026-12-25T00:00:00Z')`)
		}, "changed since"},
		"a message claimed": {func(l line) {
			written(l, `insert into notices (event_seq, channel, project_id, task_id, run_id, kind, state, note, at, updated_at)
				values (1, 'telegram', '', '', '', 'k', 'sending', '', '2026-12-25T00:00:00Z', '2026-12-25T00:00:00Z')`)
		}, "changed since"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			l := movedAndFalls(t, "newer-falls-quietly")
			c.change(l)
			was := l.state()
			p := l.serve("")
			p.said(t, "starts "+later+" again in", 2)
			s := l.state()
			if s.Current != later || s.Previous != older || s.Trying != nil || s.Failed != nil || s.Back != was.Back || !l.migrated() || worked(t, l.data, "before.main") != 1 {
				t.Errorf("%+v %v: %s", s, l.migrated(), p.out.String())
			}
			out := p.out.String()
			if strings.Contains(out, "reel: going back to") || !strings.Contains(out, c.says) || slices.Contains(l.unfit(), later) {
				t.Errorf("no %q, or it went back: %s", c.says, out)
			}
		})
	}
}

// An answer that arrives as the way back is written down is asked about once more, and ends it.
func TestAnAnswerOnTheWayBackEndsIt(t *testing.T) {
	t.Parallel()
	l := movedAndFalls(t, "newer-falls-quietly")
	p := l.serve(lateEvent)
	p.said(t, "starts "+later+" again in", 2)
	s := l.state()
	if s.Current != later || s.Trying != nil || s.Failed != nil || !l.migrated() || worked(t, l.data, "answered.late") != 1 ||
		!strings.Contains(p.out.String(), "does not go back by itself") || strings.Contains(p.out.String(), "reel: going back to") {
		t.Errorf("%+v: %s", s, p.out.String())
	}
}

func TestKilledAtEachStepOfGoingBackOverAMigration(t *testing.T) {
	t.Parallel()
	for _, step := range []string{"trying", "kept", "rewound", "started", "ready", "confirmed", "returned"} {
		t.Run(step, func(t *testing.T) {
			t.Parallel()
			l := movedAndFalls(t, "newer-falls-quietly")
			before := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
			// Only a build before that does not start has its switch given up.
			if step == "returned" {
				l.install(older, "fails-its-trial", before)
			}
			p := l.serve(step)
			p.ended(t)
			eventually(t, "the build ended", func() bool { return daemon.Free(l.data) == nil })
			if step == "returned" {
				l.install(older, "good", before)
			}
			l.returnedWhole(l.serve(""), 1)
		})
	}
}

// Where the build before does not start on its records, those of the new build are back, and it is not tried so again.
func TestABuildBeforeThatDoesNotStartIsNotReturnedToTwice(t *testing.T) {
	t.Parallel()
	l := movedAndFalls(t, "newer-falls-quietly")
	l.install(older, "fails-its-trial", time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC))
	p := l.serve("")
	p.said(t, "starts "+later+" again in", 3)
	out := p.out.String()
	if s := l.state(); s.Current != later || s.Trying != nil || !l.migrated() || worked(t, l.data, "before.main") != 1 {
		t.Errorf("%+v %v: %s", s, l.migrated(), out)
	}
	if strings.Count(out, "reel: going back to") != 1 || !strings.Contains(out, "did not start on the copy") || !strings.Contains(out, "with no folder connected since") || strings.Contains(out, "records are as they were") {
		t.Error(out)
	}
}

// What kept the build before from starting may be gone once the newer one has lived long enough for its falls to be counted anew.
func TestACopyThatWasTriedIsTriedAgainAfterALongLife(t *testing.T) {
	t.Parallel()
	for lived, left := range map[time.Duration]string{builds.Steady - time.Second: "a copy", builds.Steady: ""} {
		p := &parent{stderr: io.Discard, tried: "a copy"}
		if err := p.fell(context.Background(), later, "fell over", "it broke", lived); err != nil || p.tried != left {
			t.Errorf("after %s: %q %v", lived, p.tried, err)
		}
	}
}

// As TestAFullDiskOnTheWayBackEndsNothing, over a migration.
func TestAFullDiskOnTheWayBackOverAMigrationEndsNothing(t *testing.T) {
	t.Parallel()
	l := movedAndFalls(t, "newer-falls-quietly")
	t.Cleanup(func() { _ = os.Chmod(l.data, 0o700) })
	p := l.serve(noRoom)
	p.said(t, "cannot be recorded", 1)
	l.returnedWhole(p, 1)
}

// A merge that went out as the build fell, twice before it was written down, leaves nothing that says so: the build before is back on
// its records, sees on the forge that it is merged, writes that down once and merges nothing.
func TestAFallWhileMergingAfterAMigrationMergesNothingTwice(t *testing.T) {
	t.Parallel()
	l := mainLineOf(t, "newer-falls-merging")
	r, _ := l.startedAs(nodes.Free, true)
	l.shipped(r)
	happened(l.data, nodes.PullsWatched, "reel")
	// What an earlier look wrote already: that nothing was checked here is said once for a commit, before its merge.
	store, err := sqlite.Open(context.Background(), l.data)
	must(t, err)
	must(t, (&nodes.Engine{Version: "reel-test", Store: store, Now: time.Now}).RecordUnchecked(context.Background(), r.ID, theCommit))
	must(t, store.Close())
	p := l.serve("")
	p.serving(t, 1)
	happened(l.data, "before.main", "person")
	// The one that runs has no forge; the next start of it has.
	l.install(older, "merges", time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC))
	if why := l.move(later); why != "" {
		t.Fatal(why)
	}
	l.returnedWhole(p, 4)
	eventually(t, "written down: "+p.out.String(), func() bool { return worked(t, l.data, nodes.PullMerged) == 1 })
	time.Sleep(time.Second)
	if got := lines(t, l.touched+".merged"); len(got) != 1 || worked(t, l.data, nodes.PullMerged) != 1 {
		t.Errorf("merged %d times: %s", len(got), p.out.String())
	}
}

// A send that went out before the fall, which the journal says, keeps the records, and nothing is sent again.
func TestAFallWhileSendingAfterAMigrationSendsNothingTwice(t *testing.T) {
	t.Parallel()
	l := movedAndFalls(t, "newer-dies-sending")
	l.startedAs(nodes.Free, true, added(func() error { return nil }))
	p := l.serve("")
	p.said(t, "starts "+later+" again in", 1)
	// The start after the pause, which lives: long enough for its leader to look many times.
	p.serving(t, 3)
	time.Sleep(time.Second)
	if sent := lines(t, l.touched+".sent"); len(sent) != 1 {
		t.Fatalf("sent %d times: %s", len(sent), p.out.String())
	}
	if s := l.state(); s.Current != later || s.Trying != nil || !l.migrated() || strings.Contains(p.out.String(), "reel: going back to") {
		t.Errorf("%+v: %s", s, p.out.String())
	}
}
