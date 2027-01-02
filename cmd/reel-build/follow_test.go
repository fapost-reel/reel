package main

// The follower on a real origin and real processes. "make build" is answered for: it puts a script
// there that plays a small next, the test binary with daemon.Serve. Nothing here touches another
// data folder or port than the test's own.

import (
	"bytes"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/signal"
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
)

// nextVar holds the commit of the build the test binary plays, modeVar how it behaves.
const (
	nextVar = "REEL_TEST_NEXT"
	modeVar = "REEL_TEST_NEXT_MODE"
)

func TestMain(m *testing.M) {
	if commit := os.Getenv(nextVar); commit != "" {
		os.Exit(playNext(commit, os.Getenv(modeVar)))
	}
	os.Exit(m.Run())
}

// playNext is a next as far as a follower knows one. A file "busy" in its data folder stands for a
// dialog that is open, a file "broken" keeps every build from starting.
func playNext(commit, mode string) int {
	flags := flag.NewFlagSet("serve", flag.ContinueOnError)
	var data, beside string
	var port int
	var next, noOpen bool
	flags.StringVar(&data, "data", "", "")
	flags.StringVar(&beside, "beside", "", "")
	flags.IntVar(&port, "port", 0, "")
	flags.BoolVar(&next, "next", false, "")
	flags.BoolVar(&noOpen, "no-open", false, "")
	if err := flags.Parse(os.Args[2:]); err != nil || !next {
		return 2
	}
	follower, ok, err := local.FromFollower()
	if !ok || err != nil {
		return 3
	}
	if _, err := os.Stat(filepath.Join(data, "broken")); err == nil || mode == "exits" {
		fmt.Fprintln(os.Stderr, "reel: these records are newer than this build")
		return 1
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	go func() {
		<-follower.Gone
		cancel()
	}()
	var address string
	options := daemon.Options{Dir: data, Port: port, Token: follower.Token,
		Build: func(_ context.Context, origin string) (http.Handler, func() error, error) {
			address = origin
			return http.NotFoundHandler(), nil, nil
		},
		About: func(context.Context) (daemon.About, error) {
			return daemon.About{Line: daemon.Next, Build: commit, Address: address}, nil
		},
		Ready: func(string) {
			f, err := os.OpenFile(filepath.Join(data, "starts"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
			if err == nil {
				fmt.Fprintf(f, "%s %d %t %s\n", commit, os.Getpid(), noOpen, follower.Token)
				_ = f.Close()
			}
		}}
	if mode != "deaf" {
		options.Stop = func(context.Context) ([]string, error) {
			if _, err := os.Stat(filepath.Join(data, "busy")); err == nil {
				return []string{"dialog"}, nil
			}
			cancel()
			return nil, nil
		}
	}
	if err := daemon.Serve(ctx, options); err != nil {
		fmt.Fprintln(os.Stderr, "reel:", err)
		return 1
	}
	return 0
}

type locked struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (l *locked) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

func (l *locked) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.String()
}

// followed is a follower of an origin of the test.
type followed struct {
	*origin
	data, work string
	port       int
	out        *locked
	stop       func()
}

// fakeBuild answers "make build" by what the file "next" of the commit says; git is git.
func fakeBuild(ctx context.Context, dir string, out io.Writer, name string, args ...string) ([]byte, error) {
	line := strings.Join(append([]string{name}, args...), " ")
	if !strings.HasSuffix(line, " make build") {
		return command(ctx, dir, out, name, args...)
	}
	mode, _ := os.ReadFile(filepath.Join(dir, "next"))
	if strings.TrimSpace(string(mode)) == "unbuildable" {
		fmt.Fprintln(out, "the compiler says no")
		return nil, errors.New("exit status 2")
	}
	commit, err := command(ctx, dir, nil, "git", "rev-parse", "HEAD")
	if err != nil {
		return nil, err
	}
	self, err := os.Executable()
	if err != nil {
		return nil, err
	}
	script := fmt.Sprintf("#!/bin/sh\nexport %s=%s %s=%s\nexec '%s' \"$@\"\n", nextVar, commit[:7], modeVar, strings.TrimSpace(string(mode)), self)
	if err := os.MkdirAll(filepath.Join(dir, "bin"), 0o700); err != nil {
		return nil, err
	}
	syscall.ForkLock.RLock()
	defer syscall.ForkLock.RUnlock()
	return nil, os.WriteFile(filepath.Join(dir, "bin", "reel"), []byte(script), 0o700)
}

// shortDir holds a data folder whose socket's path fits.
func shortDir(t *testing.T) string {
	t.Helper()
	d, err := os.MkdirTemp("", "reel")
	if err == nil && len(d) > 70 {
		_ = os.Remove(d)
		d, err = os.MkdirTemp("/tmp", "reel")
	}
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(d) })
	return d
}

func newFollowed(t *testing.T) *followed {
	t.Helper()
	dir := shortDir(t)
	return &followed{origin: newOrigin(t), data: filepath.Join(dir, "data"), work: filepath.Join(dir, "work"), out: &locked{}}
}

func (f *followed) follower() *follower {
	f.t.Helper()
	made, err := newFollower([]string{"--data", f.data, "--beside", filepath.Join(filepath.Dir(f.data), "stable"), "--work", f.work, "--port", strconv.Itoa(f.port)},
		maker{repo: f.repo, run: fakeBuild, out: f.out})
	if err != nil {
		f.t.Fatal(err)
	}
	made.timings = timings{look: 50 * time.Millisecond, ask: 20 * time.Millisecond, again: time.Hour,
		serves: 20 * time.Second, lived: time.Hour, grace: 20 * time.Second, step: 10 * time.Millisecond}
	return made
}

// follow starts the follower; it is stopped when the test ends.
func (f *followed) follow(with func(*timings)) {
	f.t.Helper()
	made := f.follower()
	if with != nil {
		with(&made.timings)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- made.follow(ctx) }()
	f.stop = sync.OnceFunc(func() {
		cancel()
		select {
		case err := <-done:
			if err != nil {
				f.t.Error(err)
			}
		case <-time.After(time.Minute):
			f.t.Error("the follower does not stop")
		}
	})
	f.t.Cleanup(f.stop)
}

// push commits to main what the next built from it does.
func (f *followed) push(mode string) string {
	f.t.Helper()
	f.when++
	return f.commit(mode+" "+strconv.Itoa(f.when), map[string]string{"next": mode + "\n"})[:7]
}

func (f *followed) until(what string, ok func() bool) {
	f.t.Helper()
	for deadline := time.Now().Add(time.Minute); !ok(); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			f.t.Fatalf("never %s:\n%s", what, f.out)
		}
	}
}

// serving is the build of the next that answers, "" where none does.
func (f *followed) serving() string {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	about, err := daemon.Connect(f.data).About(ctx)
	if err != nil {
		return ""
	}
	return about.Build
}

func (f *followed) runs(commit string) {
	f.t.Helper()
	f.until("next runs "+commit, func() bool { return strings.Contains(f.out.String(), "next runs "+commit) && f.serving() == commit })
}

func (f *followed) says(text string) {
	f.t.Helper()
	f.until("said "+text, func() bool { return strings.Contains(f.out.String(), text) })
}

// starts are the lines the played builds wrote: commit, pid, no-open and token.
func (f *followed) starts() (out [][]string) {
	said, _ := os.ReadFile(filepath.Join(f.data, "starts"))
	for line := range strings.Lines(string(said)) {
		out = append(out, strings.Fields(line))
	}
	return out
}

func (f *followed) touch(name string) {
	f.t.Helper()
	if err := os.WriteFile(filepath.Join(f.data, name), nil, 0o600); err != nil {
		f.t.Fatal(err)
	}
}

func (f *followed) remove(name string) {
	f.t.Helper()
	if err := os.Remove(filepath.Join(f.data, name)); err != nil {
		f.t.Fatal(err)
	}
}

// kept are the builds in the work folder, shortened.
func (f *followed) kept() string {
	entries, err := os.ReadDir(f.work)
	if err != nil {
		f.t.Fatal(err)
	}
	var out []string
	for _, e := range entries {
		if e.IsDir() && !strings.HasPrefix(e.Name(), ".") {
			out = append(out, short(e.Name()))
		}
	}
	return strings.Join(out, " ")
}

// keeps waits until exactly these builds are kept: the old ones are removed after next serves already.
func (f *followed) keeps(commits ...string) {
	f.t.Helper()
	f.until(fmt.Sprintf("kept %q alone", commits), func() bool {
		kept := strings.Fields(f.kept())
		return len(kept) == len(commits) && !slices.ContainsFunc(commits, func(c string) bool { return !slices.Contains(kept, c) })
	})
}

// next is started from main and again when main moves; one that is busy is waited for, a newer
// build taking the place of the one that waits, never of the one that runs. Only the first build
// opens the browser, all get one token, and the follower's end is next's.
func TestFollowRunsWhatMainMovesTo(t *testing.T) {
	f := newFollowed(t)
	one := f.push("good")
	f.follow(nil)
	f.runs(one)
	f.touch("busy")
	two := f.push("good")
	f.says(two + " is built; next goes on with " + one + " until this has ended: dialog")
	f.keeps(one, two)
	three := f.push("good")
	f.says(three + " is built; next goes on with " + one)
	f.keeps(one, three)
	if got := f.serving(); got != one {
		t.Fatal("a busy next was stopped:", got)
	}
	f.remove("busy")
	f.runs(three)
	f.keeps(one, three)
	four := f.push("good")
	f.runs(four)
	f.keeps(three, four)

	starts := f.starts()
	if len(starts) != 3 || starts[0][2] != "false" || starts[1][2] != "true" || starts[2][2] != "true" {
		t.Error(starts)
	}
	if token := starts[0][3]; starts[1][3] != token || starts[2][3] != token || strings.Contains(f.out.String(), token) {
		t.Error("the token:", starts)
	}
	f.stop()
	if err := daemon.Free(f.data); err != nil || f.serving() != "" {
		t.Error("next goes on:", err)
	}
}

// A commit that cannot be built is said, with the end of the output, and next runs on; it is tried
// again later, and the next commit is built.
func TestFollowKeepsNextWhenABuildFails(t *testing.T) {
	f := newFollowed(t)
	one := f.push("good")
	f.follow(func(t *timings) { t.again = 300 * time.Millisecond })
	f.runs(one)
	two := f.push("unbuildable")
	f.says(two + " cannot be built, next goes on with " + one)
	f.says("the compiler says no")
	f.says(filepath.Join(f.work, "build.log"))
	f.until("tried again", func() bool { return strings.Count(f.out.String(), "building "+two) > 1 })
	if got, starts := f.serving(), f.starts(); got != one || len(starts) != 1 {
		t.Error(got, starts)
	}
	f.runs(f.push("good"))
}

// A build that does not run gives its place back to the one before; where that one does not run
// either, the follower goes on and takes the next commit.
func TestFollowStartsTheBuildBeforeAgain(t *testing.T) {
	f := newFollowed(t)
	one := f.push("good")
	f.follow(nil)
	f.runs(one)
	two := f.push("exits")
	f.says(two + " does not run: it ended with exit status 1: these records are newer")
	f.says("starting " + one + " again")
	f.until(one+" runs again", func() bool { return f.serving() == one })

	f.touch("busy")
	three := f.push("good")
	f.says(three + " is built")
	f.touch("broken")
	f.remove("busy")
	f.says(three + " does not run")
	f.says("no next runs until main moves on")
	time.Sleep(200 * time.Millisecond)
	if got := strings.Count(f.out.String(), "does not run"); got != 3 {
		t.Errorf("%d starts failed:\n%s", got, f.out)
	}
	f.remove("broken")
	f.runs(f.push("good"))
}

// A next somebody else started is left alone: at the start the follower ends, later it waits for the
// folder, and the build it could not start is not taken for a broken one.
func TestFollowLeavesSomebodyElsesNextAlone(t *testing.T) {
	f := newFollowed(t)
	one := f.push("good")
	// hold takes the data folder as a daemon does.
	hold := func(how int) func() {
		t.Helper()
		if err := os.MkdirAll(f.data, 0o700); err != nil {
			t.Fatal(err)
		}
		file, err := os.OpenFile(filepath.Join(f.data, "reel.lock"), os.O_CREATE|os.O_RDWR, 0o600)
		if err != nil {
			t.Fatal(err)
		}
		if err := syscall.Flock(int(file.Fd()), how); err != nil {
			t.Fatal(err)
		}
		return func() { _ = file.Close() }
	}
	free := hold(syscall.LOCK_EX)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if err := f.follower().follow(ctx); err == nil || !strings.Contains(err.Error(), "stop it first") {
		t.Fatal(err)
	}
	free()

	f.follow(nil)
	f.runs(one)
	f.touch("busy")
	two := f.push("good")
	f.says(two + " is built")
	// Waits for the folder, so it is the first to have it once next ends.
	taken := make(chan func(), 1)
	go func() { taken <- hold(syscall.LOCK_EX) }()
	time.Sleep(100 * time.Millisecond)
	f.remove("busy")
	select {
	case free = <-taken:
	case <-time.After(time.Minute):
		t.Fatal("next did not end")
	}
	f.says(two + " waits to start: ")
	free()
	f.runs(two)
	if strings.Contains(f.out.String(), "does not run") {
		t.Error(f.out)
	}
}

// A next that ran a while and ends by itself is started again; main moved back to what runs takes the
// place of the build that waits.
func TestFollowStartsNextAgainAndForgetsABuildMainTookBack(t *testing.T) {
	f := newFollowed(t)
	one := f.push("good")
	head := f.git("rev-parse", "HEAD")
	f.follow(func(t *timings) { t.lived = 100 * time.Millisecond })
	f.runs(one)
	time.Sleep(200 * time.Millisecond)
	pid, err := strconv.Atoi(f.starts()[0][1])
	if err != nil || pid <= 1 {
		t.Fatal(pid, err)
	}
	if err := syscall.Kill(pid, syscall.SIGKILL); err != nil {
		t.Fatal(err)
	}
	f.says("It is started again")
	f.until("started again", func() bool { return len(f.starts()) == 2 && f.serving() == one })

	f.touch("busy")
	two := f.push("good")
	f.says(two + " is built")
	f.git("reset", "--quiet", "--hard", head)
	f.git("push", "--quiet", "--force", "origin", "main")
	f.says("main is back at " + one)
	f.remove("busy")
	time.Sleep(200 * time.Millisecond)
	if starts := f.starts(); len(starts) != 2 || f.serving() != one {
		t.Error(starts, f.out)
	}
}

// A build that serves and ends at once is no better than one that does not start.
func TestFollowTakesBackABuildThatEndsAtOnce(t *testing.T) {
	f := newFollowed(t)
	one := f.push("good")
	f.follow(nil)
	f.runs(one)
	two := f.push("good")
	f.runs(two)
	pid, err := strconv.Atoi(f.starts()[1][1])
	if err != nil || pid <= 1 {
		t.Fatal(pid, err)
	}
	if err := syscall.Kill(pid, syscall.SIGKILL); err != nil {
		t.Fatal(err)
	}
	f.says(two + " does not run: soon after it started it ended")
	f.until(one+" runs again", func() bool { return f.serving() == one })
}

// A port somebody else has says nothing of the build either.
func TestFollowWaitsForThePort(t *testing.T) {
	f := newFollowed(t)
	one := f.push("good")
	other, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	f.port = other.Addr().(*net.TCPAddr).Port
	f.follow(nil)
	f.says("the port " + strconv.Itoa(f.port) + " is busy")
	if err := other.Close(); err != nil {
		t.Fatal(err)
	}
	f.runs(one)
	if strings.Contains(f.out.String(), "does not run") {
		t.Error(f.out)
	}
}

func TestOneFollower(t *testing.T) {
	f := newFollowed(t)
	one := f.push("good")
	f.follow(nil)
	f.runs(one)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if err := f.follower().follow(ctx); err == nil || !strings.Contains(err.Error(), "another follower") {
		t.Error(err)
	}
	if f.serving() != one {
		t.Error("next was touched")
	}
}

// A next that does not know the question is left running.
func TestFollowDoesNotKillANextThatCannotBeAsked(t *testing.T) {
	f := newFollowed(t)
	one := f.push("deaf")
	f.follow(nil)
	f.runs(one)
	f.push("good")
	f.says("does not answer to stop")
	time.Sleep(200 * time.Millisecond)
	if f.serving() != one || strings.Count(f.out.String(), "does not answer to stop") != 1 {
		t.Error(f.serving(), f.out)
	}
}

// Stopping a build stops what it started: npm and go, not make alone.
func TestStoppingABuildStopsWhatItStarted(t *testing.T) {
	dir := t.TempDir()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() {
		_, err := command(ctx, dir, &locked{}, "/bin/sh", "-c", "sleep 60 & echo $! > pid; wait")
		done <- err
	}()
	var pid int
	for deadline := time.Now().Add(time.Minute); pid == 0; time.Sleep(10 * time.Millisecond) {
		said, _ := os.ReadFile(filepath.Join(dir, "pid"))
		pid, _ = strconv.Atoi(strings.TrimSpace(string(said)))
		if time.Now().After(deadline) {
			t.Fatal("it did not start")
		}
	}
	t.Cleanup(func() { _ = syscall.Kill(pid, syscall.SIGKILL) })
	cancel()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("it is waited for")
	}
	for deadline := time.Now().Add(5 * time.Second); syscall.Kill(pid, 0) == nil; time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("what it started goes on")
		}
	}
}
