package main

// The move to main with real processes, as a switch between releases is tried in switch_test.go.

import (
	"context"
	"database/sql"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/fapost-reel/reel/adapters/builds/local"
	"github.com/fapost-reel/reel/adapters/delivery/daemon"
	"github.com/fapost-reel/reel/adapters/store/files"
	"github.com/fapost-reel/reel/adapters/store/sqlite"
	"github.com/fapost-reel/reel/adapters/tasks/jig"
	"github.com/fapost-reel/reel/domain/builds"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/process"
	"github.com/fapost-reel/reel/domain/process/processtest"
	"github.com/fapost-reel/reel/internal/putfile"
)

// mainLineOf is a line whose newer build was made of main and plays what is named.
func mainLineOf(t *testing.T, plays string) line {
	t.Helper()
	l := newLine(t, plays)
	l.ofMain(later, older, time.Date(2026, 12, 2, 0, 0, 0, 0, time.UTC))
	return l
}

// ofMain has an installed build be one of main that follows holds.
func (l line) ofMain(commit, holds string, at time.Time) {
	l.t.Helper()
	dir := l.folder().Dir(commit)
	must(l.t, os.Remove(filepath.Join(dir, "release.json")))
	must(l.t, local.Describe(dir, builds.Build{Commit: commit, At: at, GitHub: builds.Passed, Mac: builds.Unknown}))
	must(l.t, local.DescribeMain(dir, builds.Main{Holds: holds}))
}

func (l line) move(commit string) string {
	l.t.Helper()
	return l.ask("/reel/switch", map[string]any{"commit": commit, "main": true})
}

// copies are the copies made before a move to main.
func (l line) copies() []string {
	l.t.Helper()
	found, err := filepath.Glob(filepath.Join(l.data, beforeMainDir, "*", sqlite.File))
	must(l.t, err)
	return found
}

// worked is how many events of that kind the records hold.
func worked(t *testing.T, data, kind string) (n int) {
	t.Helper()
	d, err := sql.Open("sqlite", filepath.Join(data, sqlite.File)+"?_pragma=busy_timeout(5000)")
	must(t, err)
	defer d.Close()
	must(t, d.QueryRow("select count(*) from events where type = ?", kind).Scan(&n))
	return n
}

// The whole way: a release, main with its migration on the same records, another build of main, and back to releases.
func TestAMacMovesToMainAndBackToReleases(t *testing.T) {
	t.Parallel()
	l := mainLineOf(t, "newer")
	p := l.serve("")
	p.serving(t, 1)
	happened(l.data, "before.main", "person")
	if got := l.shows(); got.OnMain || got.Main == nil || got.Main.Commit != later || !got.Main.Untested || len(got.Main.Missing) != 0 || got.Offer != nil {
		t.Fatalf("%+v", got)
	}
	if why := l.ask("/reel/switch", map[string]any{"commit": later}); !strings.Contains(why, "not a release") {
		t.Fatal("main was taken without the person's word for it:", why)
	}
	if follows, err := l.folder().FollowsMain(); err != nil || follows {
		t.Fatal(follows, err)
	}
	if why := l.move(later); why != "" {
		t.Fatal(why)
	}
	p.serving(t, 2)
	got := l.shows()
	if got.Current != later || !got.OnMain || got.Main != nil || !l.migrated() || worked(t, l.data, "before.main") != 1 || len(l.copies()) != 1 {
		t.Fatalf("%+v, copies %v", got, l.copies())
	}

	// The next build of main leaves no release, so nothing is copied; a release waits unseen meanwhile.
	third, release := "ccccccc", "ddddddd"
	l.install(third, "newer", time.Date(2026, 12, 3, 0, 0, 0, 0, time.UTC))
	l.ofMain(third, later, time.Date(2026, 12, 3, 0, 0, 0, 0, time.UTC))
	l.install(release, "newer", time.Date(2026, 12, 4, 0, 0, 0, 0, time.UTC))
	if got := l.shows(); got.Offer != nil || got.Main == nil || got.Main.Commit != third {
		t.Fatalf("%+v", got)
	}
	if why := l.move(third); why != "" {
		t.Fatal(why)
	}
	p.serving(t, 3)
	if len(l.copies()) != 1 || l.state().Current != third {
		t.Fatal(l.copies(), l.state())
	}
	if why := l.ask("/reel/releases", map[string]any{}); why != "" {
		t.Fatal(why)
	}
	if got := l.shows(); got.OnMain || got.Current != third || got.Offer == nil || got.Offer.Commit != release {
		t.Fatalf("%+v", got)
	}
	l.press(release)
	p.serving(t, 4)
	if l.state().Current != release || worked(t, l.data, "before.main") != 1 {
		t.Fatal(l.state())
	}
}

// A build of main that does not start leaves the release that ran, its records, and the next release on offer.
func TestABuildOfMainThatDoesNotStartLeavesTheRelease(t *testing.T) {
	t.Parallel()
	for plays, says := range map[string]string{"exits": "it broke", "breaks-its-migration": "the migration broke", "migrates-and-is-unfit": "the sandbox does not work"} {
		t.Run(plays, func(t *testing.T) {
			t.Parallel()
			l := mainLineOf(t, plays)
			p := l.serve("")
			p.serving(t, 1)
			happened(l.data, "before.main", "person")
			if why := l.move(later); why != "" {
				t.Fatal(why)
			}
			p.serving(t, 2)
			s := l.state()
			if s.Current != older || s.Failed == nil || !strings.Contains(s.Failed.Why, says) || l.migrated() || worked(t, l.data, "before.main") != 1 {
				t.Fatalf("%+v %+v: %s", s, s.Failed, p.out.String())
			}
			l.install("ddddddd", "good", time.Date(2026, 12, 4, 0, 0, 0, 0, time.UTC))
			if got := l.shows(); got.OnMain || got.Offer == nil || got.Offer.Commit != "ddddddd" {
				t.Errorf("%+v", got)
			}
		})
	}
}

func TestKilledAtEachStepOfTheMoveToMain(t *testing.T) {
	t.Parallel()
	for step, c := range map[string]struct{ plays, current string }{
		"trying": {"newer", older}, "started": {"newer", older}, "ready": {"newer", older}, "migrating": {"kills-its-parent", older}, "confirmed": {"newer", later},
	} {
		t.Run(step, func(t *testing.T) {
			t.Parallel()
			l := mainLineOf(t, c.plays)
			p := l.serve(step)
			p.serving(t, 1)
			if why := l.move(later); why != "" {
				t.Fatal(why)
			}
			p.ended(t)
			eventually(t, "the build ended", func() bool { return daemon.Free(l.data) == nil })
			again := l.serve("")
			again.serving(t, 1)
			if s := l.state(); s.Current != c.current || s.Trying != nil || l.migrated() != (c.current == later) || len(l.copies()) != 1 {
				t.Fatalf("%+v, copies %v: %s", s, l.copies(), again.out.String())
			}
		})
	}
}

// Without the copy of Reel as it is nothing is switched, nothing is chosen, and work begins as before. A file in the place of the
// folder stands for a disk that takes no copy.
func TestWithoutACopyThereIsNoMoveToMain(t *testing.T) {
	t.Parallel()
	l := mainLineOf(t, "newer")
	p := l.serve("")
	p.serving(t, 1)
	must(t, os.WriteFile(filepath.Join(l.data, beforeMainDir), nil, 0o600))
	if why := l.move(later); why != "" {
		t.Fatal(why)
	}
	eventually(t, "said", func() bool { return strings.Contains(l.shows().Problem, "Nothing was switched") })
	follows, err := l.folder().FollowsMain()
	if got := l.shows(); got.Phase != "" || got.Current != older || l.state().Trying != nil || follows || err != nil {
		t.Fatalf("%+v %v %v", got, follows, err)
	}
	must(t, os.Remove(filepath.Join(l.data, beforeMainDir)))
	if why := l.move(later); why != "" {
		t.Fatal(why)
	}
	p.serving(t, 2)
}

// without is a PATH with what the script needs but for one program.
func without(t *testing.T, left string) string {
	t.Helper()
	dir := t.TempDir()
	for _, name := range []string{"sh", "env", "perl", "cat", "mktemp", "cp", "mkdir", "mv", "rmdir", "grep", "sync"} {
		if name == left {
			continue
		}
		at, err := exec.LookPath(name)
		must(t, err)
		must(t, os.Symlink(at, filepath.Join(dir, name)))
	}
	return dir
}

// The command the page shows before the move brings back the release and its records with no Reel that works, and refuses while one runs.
func TestTheCommandBringsTheReleaseBackWithoutReel(t *testing.T) {
	t.Parallel()
	l := mainLineOf(t, "newer")
	// As "Application Support" has one.
	spaced := filepath.Join(l.data, "the data")
	must(t, os.MkdirAll(spaced, 0o700))
	for _, name := range []string{sqlite.File, "builds.json", "builds"} {
		must(t, os.Rename(filepath.Join(l.data, name), filepath.Join(spaced, name)))
	}
	l.data = spaced
	p := l.serve("")
	p.serving(t, 1)
	happened(l.data, "before.main", "person")
	tree := func(name string) string { return filepath.Join("trees", name, "file") }
	write := func(name string) {
		path := filepath.Join(l.data, name)
		must(t, os.MkdirAll(filepath.Dir(path), 0o700))
		must(t, os.WriteFile(path, nil, 0o600))
	}
	write(tree("before"))
	command := l.shows().GoBack
	if command != "sh '"+filepath.Join(l.data, beforeMainDir, goBackName)+"'" {
		t.Fatal(command)
	}
	if why := l.move(later); why != "" {
		t.Fatal(why)
	}
	p.serving(t, 2)
	happened(l.data, "on.main", "person")
	if l.shows().GoBack != command {
		t.Error(l.shows().GoBack)
	}
	write(tree("since"))
	// The release is no longer among the builds, as after some builds of main.
	must(t, os.RemoveAll(l.folder().Dir(older)))
	out, err := exec.Command("sh", "-c", command).CombinedOutput()
	_, rest, _ := strings.Cut(string(out), "    '")
	stops, _, ok := strings.Cut(rest, "' login stop")
	if err == nil || !ok || l.state().Current != later {
		t.Fatal(err, string(out), l.state())
	}
	if _, err := os.Stat(stops); err != nil {
		t.Error("the program it names:", err)
	}
	p.stop()
	eventually(t, "the build ended", func() bool { return daemon.Free(l.data) == nil })
	// What a build of main that broke may leave: no build that starts, and the note of a migration that was cut off.
	copied, err := sqlite.Keep(t.Context(), l.data)
	must(t, err)
	must(t, os.WriteFile(filepath.Join(l.data, "migrating.json"), []byte(`{"copy":"`+copied+`","failed":"reel-failed-x.db"}`), 0o600))
	// Where perl does not work nothing is known, and nothing is moved.
	none := exec.Command("/bin/sh", "-c", command)
	none.Env = []string{"PATH=" + without(t, "perl")}
	if out, err := none.CombinedOutput(); err == nil || !strings.Contains(string(out), "cannot be told") || !l.migrated() {
		t.Fatal(err, string(out))
	}
	program, err := l.folder().Program(later)
	must(t, err)
	must(t, os.WriteFile(program, []byte("#!/bin/sh\nexit 1\n"), 0o700))

	back := l.start("", "sh", "-c", "exec "+command+` "$@"`, "sh")
	back.serving(t, 1)
	if s := l.state(); s.Current != older || l.migrated() || worked(t, l.data, "before.main") != 1 || worked(t, l.data, "on.main") != 0 {
		t.Fatalf("%+v: %s", s, back.out.String())
	}
	if got := l.shows(); got.OnMain || got.Main == nil {
		t.Errorf("%+v", got)
	}
	aside, err := filepath.Glob(filepath.Join(l.data, "set-aside-*", sqlite.File))
	if err != nil || len(aside) != 1 {
		t.Fatal(aside, err)
	}
	if worked(t, filepath.Dir(aside[0]), "on.main") != 1 {
		t.Error("what was written on main is not kept")
	}
	for _, path := range []string{filepath.Join(l.data, tree("before")), filepath.Join(filepath.Dir(aside[0]), tree("since"))} {
		if _, err := os.Stat(path); err != nil {
			t.Error(err)
		}
	}
}

// Wherever the script is cut off, no Reel starts on what it left, a second run finishes, and nothing of what was there is gone.
func TestTheWayBackCutOffAtAnyMoveIsFinishedByASecondRun(t *testing.T) {
	t.Parallel()
	// A test has one line, so each cut has a copy of its folder.
	l, moves := mainLineOf(t, "good"), 0
	whole := l.data
	for cut := 0; ; cut++ {
		l.data = filepath.Join(t.TempDir(), "the data")
		must(t, os.CopyFS(l.data, os.DirFS(whole)))
		b, err := l.folder().Read(older)
		must(t, err)
		dir, err := keepBeforeMain(t.Context(), l.folder(), b, time.Now(), plainEngine)
		must(t, err)
		must(t, l.folder().Save(builds.State{Current: later, Previous: older}))
		must(t, l.folder().FollowMain(true, time.Now()))
		// What is there by now, each with a content of its own.
		was := map[string]string{"reel.db": "records", "reel.db-wal": "the last records", "migrating.json": "{}", "trees/since/file": "work", "state/since/file": "state", "talks/since/file": "talk"}
		for name, content := range was {
			path := filepath.Join(l.data, name)
			must(t, os.MkdirAll(filepath.Dir(path), 0o700))
			must(t, os.WriteFile(path, []byte(content), 0o600))
		}
		content, err := os.ReadFile(filepath.Join(dir, goBackName))
		must(t, err)
		script, _, ok := strings.Cut(string(content), "\nexec '")
		if !ok {
			t.Fatal("the script starts nothing")
		}
		run := func(before string) ([]byte, error) {
			return exec.Command("sh", "-c", strings.Replace(script, "set -e\n", "set -e\n"+before, 1)).CombinedOutput()
		}
		out, err := run("n=0\nmv() { if [ $n = " + strconv.Itoa(cut) + " ]; then exit 9; fi; n=$((n+1)); command mv \"$@\"; }\n")
		if err == nil {
			moves = cut
			break
		}
		if s, _, err := l.folder().Load(); cut == 0 && (err != nil || s.Current != later) || cut > 0 && err == nil {
			t.Fatalf("cut off before move %d: %+v %v: %s", cut, s, err, out)
		}
		if out, err := run(""); err != nil {
			t.Fatalf("after move %d: %v: %s", cut, err, out)
		}
		if s, _, err := l.folder().Load(); err != nil || s.Current != older || worked(t, l.data, "none") != 0 {
			t.Fatalf("after move %d: %+v %v", cut, s, err)
		}
		for name, content := range was {
			found, _ := filepath.Glob(filepath.Join(l.data, "set-aside-*", name))
			if !slices.ContainsFunc(found, func(path string) bool { got, _ := os.ReadFile(path); return string(got) == content }) {
				t.Errorf("after move %d %s is gone", cut, name)
			}
		}
	}
	if moves < 10 {
		t.Error("only", moves, "moves were cut")
	}
}

var plainEngine = &nodes.Engine{Version: "reel-test", Now: time.Now}

// A run that stood between two stages at the move comes back paused and its project waits for a yes, since main may have finished that run, and
// other tasks, meanwhile. On main all goes on.
func TestNothingGoesOnByItselfFromTheCopy(t *testing.T) {
	t.Parallel()
	l, ctx := mainLineOf(t, "good"), context.Background()
	store, err := sqlite.Open(ctx, l.data)
	must(t, err)
	e := &nodes.Engine{Version: "reel-test", Store: store, Content: files.New(l.data), Tasks: jig.Tasks{Now: time.Now}, Source: processtest.New(), Now: time.Now}
	repo := newRepository(t)
	project, err := e.AddProject(ctx, repo.path)
	must(t, err)
	must(t, e.SetTrust(ctx, project.ID, "", true))
	must(t, e.SetAutopilot(ctx, project.ID, nodes.Free))
	must(t, e.CreateTask(ctx, project.ID, nodes.NewTask{ID: "a", Title: "A change", Goal: "It changes.", Class: process.T1}))
	r, err := e.StartManual(ctx, project.ID, "a", strings.TrimSpace(gitOut(t, repo.path, nil, "rev-parse", "HEAD")))
	must(t, err)
	b, err := l.folder().Read(older)
	must(t, err)
	dir, err := keepBeforeMain(ctx, l.folder(), b, time.Now(), e)
	must(t, err)
	must(t, store.Close())
	// As the script does: the one file, and nothing SQLite keeps beside it.
	alone := t.TempDir()
	must(t, putfile.Copy(filepath.Join(dir, sqlite.File), filepath.Join(alone, sqlite.File)))
	for data, want := range map[string]nodes.RunStatus{l.data: nodes.RunRunning, alone: nodes.RunWaiting} {
		store, err := sqlite.Open(ctx, data)
		must(t, err)
		var got nodes.Run
		var p nodes.Project
		must(t, store.Read(ctx, func(tx nodes.Tx) (err error) {
			if p, err = tx.Project(project.ID); err == nil {
				got, err = tx.Run(r.ID)
			}
			return err
		}))
		must(t, store.Close())
		if got.Status != want || want == nodes.RunWaiting && got.Need != nodes.NeedPaused {
			t.Errorf("%s: %s %s", data, got.Status, got.Need)
		}
		if held := want == nodes.RunWaiting; (p.Autopilot == nodes.Off) != held || (p.Trust == nodes.TrustNo) != held {
			t.Errorf("%s: the autopilot is %s, the trust %s", data, p.Autopilot, p.Trust)
		}
	}
}

// A choice that cannot be read is said, offers releases as before, and a press writes it anew.
func TestAnUnreadableChoiceIsNoChoice(t *testing.T) {
	t.Parallel()
	l := mainLineOf(t, "good")
	p := l.serve("")
	p.serving(t, 1)
	must(t, os.WriteFile(l.folder().Choice(), []byte("{"), 0o600))
	if got := l.shows(); got.OnMain || !strings.Contains(got.Problem, "main.json") || got.Main == nil {
		t.Fatalf("%+v", got)
	}
	if why := l.move(later); why != "" {
		t.Fatal(why)
	}
	p.serving(t, 2)
	if got := l.shows(); !got.OnMain || got.Problem != "" {
		t.Errorf("%+v", got)
	}
}

// A copy that was cut off has no name of a copy, and leaves nothing.
func TestACopyThatFailsLeavesNothing(t *testing.T) {
	l := mainLineOf(t, "good")
	b, err := l.folder().Read(older)
	must(t, err)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if dir, err := keepBeforeMain(ctx, l.folder(), b, time.Now(), plainEngine); err == nil {
		t.Fatal("made", dir)
	}
	entries, err := os.ReadDir(filepath.Join(l.data, beforeMainDir))
	if err != nil || len(entries) != 0 {
		t.Error(entries, err)
	}
}
