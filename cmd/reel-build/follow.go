package main

// "make follow" keeps the person's next on origin's main: it builds what main has moved to and, when
// the next that runs has nothing under way, stops it and starts the new one. A build that fails
// leaves the one that runs.
//
// Reel does not build itself, so this is here and not in "reel serve" (adr-20261226-stable-takes-only-a-release). Follower and
// next may be of different commits: what they say to each other is pinned in adapters/builds/local.

import (
	"context"
	"crypto/rand"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/fapost-reel/reel/adapters/builds/local"
	"github.com/fapost-reel/reel/adapters/delivery/daemon"
	"github.com/fapost-reel/reel/adapters/store/sqlite"
)

// followedPort is next's.
const followedPort = 4749

// timings are those of a follower; a test makes them short.
type timings struct {
	// look is how often origin is asked for main, ask how often a next that is busy is asked to stop.
	look, ask time.Duration
	// again is when a commit that could not be built is tried once more.
	again time.Duration
	// serves is how long a build has to serve, lived how long one has to run to be started again when
	// it ends by itself, grace how long it has to end.
	serves, lived, grace time.Duration
	// step is how often the follower looks at its clock.
	step time.Duration
}

var usualTimings = timings{look: 30 * time.Second, ask: 5 * time.Second, again: 10 * time.Minute,
	serves: time.Minute, lived: time.Minute, grace: 45 * time.Second, step: 200 * time.Millisecond}

// What one question may take: ls-remote and the socket of next, and a clone.
const (
	askLimit   = time.Minute
	cloneLimit = 5 * time.Minute
)

// built is a program of one commit.
type built struct{ commit, program string }

// following is a next that runs.
type following struct {
	built
	child *local.Followed
	since time.Time
	// served says that it answered; until then a failure says that the build does not start.
	served bool
	// stopping says that it agreed to stop, deaf that it does not know the question.
	stopping, deaf bool
	stopBy         time.Time
	// fallback says that it was started because a newer build did not start.
	fallback bool
}

type follower struct {
	maker
	timings
	data, beside, work string
	port               int
	// noOpen leaves the browser alone: asked for, or a build has served and opened it.
	noOpen bool
	token  string

	saying sync.Mutex
	// said keeps what was last said of a thing that is looked at again and again.
	said map[string]string

	// All below is the loop's alone.

	// head is main as origin last said it, handled the one that was last built, unfit the commit
	// that was built and did not start.
	head, handled, unfit string
	lookAt, buildAt      time.Time
	// retryAt is when the commit that could not be built is tried again.
	retryAt, askAt, startAt   time.Time
	looking, building, asking bool
	running                   *following
	// ready waits for the next that runs to stop, pending for its start, before is what ran before.
	ready, pending, before *built
	fallback               bool

	wg     sync.WaitGroup
	looked chan lookedUp
	made   chan made
	asked  chan answered
	up     chan cameUp
}

type lookedUp struct {
	head string
	err  error
}

type made struct {
	built
	// cloned says that the failure is that of the build, not of reaching origin.
	cloned bool
	tail   string
	err    error
}

type answered struct {
	child    *local.Followed
	underWay []string
	err      error
}

type cameUp struct {
	child   *local.Followed
	address string
	err     error
}

// newFollower reads the options of "reel-build follow".
func newFollower(args []string, m maker) (*follower, error) {
	f := &follower{maker: m, timings: usualTimings, said: map[string]string{}, token: rand.Text(),
		looked: make(chan lookedUp, 1), made: make(chan made, 1), asked: make(chan answered, 1), up: make(chan cameUp, 1)}
	flags := flag.NewFlagSet("follow", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	flags.StringVar(&f.data, "data", "", "")
	flags.StringVar(&f.beside, "beside", "", "")
	flags.StringVar(&f.work, "work", "", "")
	flags.IntVar(&f.port, "port", followedPort, "")
	flags.BoolVar(&f.noOpen, "no-open", false, "")
	if err := flags.Parse(args); err != nil || flags.NArg() != 0 {
		return nil, errors.New(usage)
	}
	// Those of "reel serve --next".
	stable, err := sqlite.DefaultDir()
	if err != nil {
		return nil, err
	}
	cache, err := os.UserCacheDir()
	if err != nil {
		return nil, err
	}
	for _, d := range []struct {
		dir   *string
		usual string
	}{{&f.data, stable + " Next"}, {&f.beside, stable}, {&f.work, filepath.Join(cache, "reel-next")}} {
		if *d.dir == "" {
			*d.dir = d.usual
		}
		if *d.dir, err = filepath.Abs(*d.dir); err != nil {
			return nil, err
		}
	}
	// Nothing here may stop to ask at a terminal: the loop would stand.
	run := m.run
	f.run = func(ctx context.Context, dir string, out io.Writer, name string, args ...string) ([]byte, error) {
		if name == "git" {
			name, args = "env", append([]string{"GIT_TERMINAL_PROMPT=0", "git"}, args...)
		}
		return run(ctx, dir, out, name, args...)
	}
	return f, nil
}

// say writes a line with the time of the clock.
func (f *follower) say(format string, args ...any) {
	f.saying.Lock()
	defer f.saying.Unlock()
	fmt.Fprintf(f.out, "%s "+format+"\n", append([]any{time.Now().Format(time.TimeOnly)}, args...)...)
}

// once says it where it is not what was last said of the thing.
func (f *follower) once(of, format string, args ...any) {
	text := fmt.Sprintf(format, args...)
	if f.said[of] != text {
		f.said[of] = text
		f.say("%s", text)
	}
}

func short(commit string) string { return commit[:min(len(commit), 7)] }

// lock keeps the work folder for this follower. The system gives it up when the process ends.
func (f *follower) lock() (unlock func(), err error) {
	if err := os.MkdirAll(f.work, 0o700); err != nil {
		return nil, err
	}
	file, err := os.OpenFile(filepath.Join(f.work, "lock"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(file.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		_ = file.Close()
		if errors.Is(err, syscall.EWOULDBLOCK) {
			return nil, fmt.Errorf("another follower works in %s already", f.work)
		}
		return nil, fmt.Errorf("%s cannot be locked: %w", file.Name(), err)
	}
	return func() { _ = file.Close() }, nil
}

// leftover is what a follower leaves in its work folder. Nothing else there is removed.
var leftover = regexp.MustCompile(`^([0-9a-f]{40}|\.clone-.*)$`)

// tidy removes the builds and clones but those named. It does nothing while a build is under way,
// whose folder is nobody's yet; that build tidies when it is done.
func (f *follower) tidy(keep ...*built) {
	if f.building {
		return
	}
	entries, err := os.ReadDir(f.work)
	if err != nil {
		f.say("old builds are not removed: %v", err)
		return
	}
	for _, e := range entries {
		kept := slices.ContainsFunc(keep, func(b *built) bool { return b != nil && b.commit == e.Name() })
		if !leftover.MatchString(e.Name()) || kept {
			continue
		}
		if err := os.RemoveAll(filepath.Join(f.work, e.Name())); err != nil {
			f.say("old builds are not removed: %v", err)
		}
	}
}

// follow runs next from main until ctx ends.
func (f *follower) follow(ctx context.Context) error {
	unlock, err := f.lock()
	if err != nil {
		return err
	}
	defer unlock()
	// A next that was not started here is somebody's own, and is not stopped.
	if err := daemon.Free(f.data); errors.Is(err, daemon.ErrRunning) {
		return fmt.Errorf("a Reel runs on %s already: stop it first, with Ctrl+C in its terminal", f.data)
	} else if err != nil {
		return err
	}
	f.tidy()
	f.say("following origin's main; next's records are in %s", f.data)
	tick := time.NewTicker(f.step)
	defer tick.Stop()
	for ctx.Err() == nil {
		f.act(ctx)
		var ended <-chan struct{}
		if f.running != nil && f.running.served {
			ended = f.running.child.Done
		}
		select {
		case <-ctx.Done():
		case r := <-f.looked:
			f.onLooked(ctx, r)
		case r := <-f.made:
			f.onMade(ctx, r)
		case r := <-f.asked:
			f.onAsked(ctx, r)
		case r := <-f.up:
			f.onUp(ctx, r)
		case <-ended:
			f.onEnded()
		case <-tick.C:
		}
	}
	// What is asked and built ends with ctx, and next after that.
	f.wg.Wait()
	if f.running != nil {
		f.say("stopping next")
		f.running.child.Stop(f.grace)
	}
	return nil
}

// act begins what is due.
func (f *follower) act(ctx context.Context) {
	now := time.Now()
	if !f.looking && !now.Before(f.lookAt) {
		f.looking, f.lookAt = true, now.Add(f.look)
		f.wg.Go(func() { f.looked <- f.lookUp(ctx) })
	}
	if !f.retryAt.IsZero() && !now.Before(f.retryAt) {
		f.retryAt, f.handled = time.Time{}, ""
	}
	if !f.building && f.head != "" && f.head != f.handled && !now.Before(f.buildAt) {
		have := map[string]string{}
		for _, b := range f.builds() {
			if b != nil {
				have[b.commit] = b.program
			}
		}
		unfit := f.unfit
		f.building = true
		f.wg.Go(func() { f.made <- f.makeHead(ctx, unfit, have) })
	}
	if f.running == nil {
		if f.ready != nil {
			f.pending, f.ready, f.fallback = f.ready, nil, false
		}
		if f.pending != nil && !now.Before(f.startAt) {
			f.start(ctx)
		}
		return
	}
	r := f.running
	switch {
	case r.stopping:
		if now.After(r.stopBy) {
			r.child.Kill()
		}
	case r.served && !r.deaf && f.ready != nil && !f.asking && !now.Before(f.askAt):
		f.asking = true
		f.wg.Go(func() {
			ctx, cancel := context.WithTimeout(ctx, askLimit)
			defer cancel()
			underWay, err := daemon.Connect(f.data).StopIfIdle(ctx)
			f.asked <- answered{r.child, underWay, err}
		})
	}
}

// builds are those that are kept.
func (f *follower) builds() []*built {
	out := []*built{f.ready, f.pending, f.before}
	if f.running != nil {
		out = append(out, &f.running.built)
	}
	return out
}

func (f *follower) lookUp(ctx context.Context) lookedUp {
	ctx, cancel := context.WithTimeout(ctx, askLimit)
	defer cancel()
	said, err := f.git(ctx, f.repo, "ls-remote", "origin", "refs/heads/main")
	head, _, ok := strings.Cut(said, "\t")
	if err == nil && !ok {
		err = errors.New("it has no branch main")
	}
	return lookedUp{head, err}
}

func (f *follower) onLooked(ctx context.Context, r lookedUp) {
	f.looking = false
	// What was cut off by the end says nothing.
	if ctx.Err() != nil {
		return
	}
	if r.err != nil {
		f.once("look", "origin cannot be asked, and is asked again: %v", r.err)
		return
	}
	delete(f.said, "look")
	f.head = r.head
	if f.running != nil && f.ready != nil && r.head == f.running.commit {
		f.say("main is back at %s, which next runs", short(r.head))
		f.ready = nil
	}
}

// buildTail is how many lines of a build that failed are shown.
const buildTail = 20

// makeHead clones main and builds its commit, unless a build of it is there. It runs beside the
// loop and touches nothing of it.
func (f *follower) makeHead(ctx context.Context, unfit string, have map[string]string) (out made) {
	tmp, err := os.MkdirTemp(f.work, ".clone-")
	if err != nil {
		out.err = err
		return out
	}
	defer os.RemoveAll(tmp)
	cloning, cancel := context.WithTimeout(ctx, cloneLimit)
	defer cancel()
	clone, err := f.clone(cloning, tmp, false)
	if err == nil {
		// main may have moved since it was asked: the clone says what is built.
		out.commit, err = f.git(cloning, clone, "rev-parse", "HEAD")
	}
	if err != nil {
		out.err = err
		return out
	}
	out.cloned = true
	if program, ok := have[out.commit]; ok {
		out.program = program
		return out
	}
	if out.commit == unfit {
		return out
	}
	f.say("building %s", short(out.commit))
	log, err := os.OpenFile(filepath.Join(f.work, "build.log"), os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		out.err = err
		return out
	}
	defer log.Close()
	flags := os.Getenv("GOFLAGS")
	if !strings.Contains(" "+flags, " -p=") {
		flags = strings.TrimSpace(flags + " -p=4")
	}
	// At a low priority, since nobody waits for it and a person works on this Mac. What make was given
	// to follow is not for the build.
	if _, err := f.run(ctx, clone, log, "nice", "-n", "10", "env", "-u", "MAKEFLAGS", "-u", "MFLAGS", "-u", "MAKELEVEL", "GOFLAGS="+flags, "make", "build"); err != nil {
		said, _ := os.ReadFile(log.Name())
		lines := strings.Split(strings.TrimRight(string(said), "\n"), "\n")
		out.tail, out.err = strings.Join(lines[max(0, len(lines)-buildTail):], "\n"), err
		return out
	}
	dir := filepath.Join(f.work, out.commit)
	program := filepath.Join(dir, "reel")
	if out.err = errors.Join(os.RemoveAll(dir), os.MkdirAll(dir, 0o700)); out.err == nil {
		out.err = move(filepath.Join(clone, "bin", "reel"), program)
	}
	if out.err == nil {
		out.program = program
	}
	return out
}

func (f *follower) onMade(ctx context.Context, r made) {
	f.building = false
	if ctx.Err() != nil {
		return
	}
	if !r.cloned {
		f.buildAt = time.Now().Add(f.look)
		f.once("clone", "main cannot be fetched, and is tried again: %v", r.err)
		return
	}
	delete(f.said, "clone")
	// Origin may serve another commit than it named; the one named is asked for again in a while.
	f.handled, f.retryAt, f.buildAt = r.commit, time.Time{}, time.Now().Add(f.look)
	switch {
	case r.err != nil:
		f.retryAt = time.Now().Add(f.again)
		goesOn := "no next runs yet"
		if f.running != nil {
			goesOn = "next goes on with " + short(f.running.commit)
		}
		f.say("%s cannot be built, %s: %v\n%s\nAll of it is in %s", short(r.commit), goesOn, r.err, r.tail, filepath.Join(f.work, "build.log"))
	case r.program == "":
		// It did not start before.
	case f.running != nil && r.commit == f.running.commit, f.pending != nil && r.commit == f.pending.commit:
		f.ready = nil
	default:
		f.ready, f.askAt = &r.built, time.Time{}
	}
	f.tidy(f.builds()...)
}

// held says that somebody else has the data folder or the port of next, nil where both are free.
func (f *follower) held() error {
	if err := daemon.Free(f.data); err != nil {
		return err
	}
	for _, host := range []string{"127.0.0.1", "::1"} {
		l, err := net.Listen("tcp", net.JoinHostPort(host, strconv.Itoa(f.port)))
		if errors.Is(err, syscall.EADDRINUSE) {
			return fmt.Errorf("the port %d is busy", f.port)
		}
		if err == nil {
			_ = l.Close()
		}
	}
	return nil
}

// start starts what is pending, once the data folder and the port are free.
func (f *follower) start(ctx context.Context) {
	if err := f.held(); err != nil {
		f.startAt = time.Now().Add(f.ask)
		f.once("held", "%s waits to start: %v", short(f.pending.commit), err)
		return
	}
	delete(f.said, "held")
	b := *f.pending
	args := []string{"serve", "--next", "--data", f.data, "--beside", f.beside, "--port", strconv.Itoa(f.port)}
	if f.noOpen {
		args = append(args, "--no-open")
	}
	child, err := local.RunFollowed(local.StartFollowed{Program: b.program, Args: args, Token: f.token, Stdout: f.out, Stderr: f.out})
	f.pending = nil
	if err != nil {
		f.notUp(b, f.fallback, err.Error())
		return
	}
	f.running = &following{built: b, child: child, since: time.Now(), fallback: f.fallback}
	f.wg.Go(func() {
		address, err := f.answers(ctx, child, b.commit)
		f.up <- cameUp{child, address, err}
	})
}

// answers waits until the next that was started serves the commit.
func (f *follower) answers(ctx context.Context, child *local.Followed, commit string) (address string, err error) {
	within := time.After(f.serves)
	tick := time.NewTicker(f.step)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case <-child.Done:
			return "", errors.New(child.Why())
		case <-within:
			return "", fmt.Errorf("it did not answer in %s", f.serves)
		case <-tick.C:
		}
		asking, cancel := context.WithTimeout(ctx, askLimit)
		about, err := daemon.Connect(f.data).About(asking)
		cancel()
		if err == nil && about.Line == daemon.Next && about.Build != "" && strings.HasPrefix(commit, about.Build) {
			return about.Address, nil
		}
	}
}

func (f *follower) onUp(ctx context.Context, r cameUp) {
	now := f.running
	if ctx.Err() != nil || now == nil || now.child != r.child {
		return
	}
	if r.err != nil {
		now.child.Stop(f.grace)
		f.running = nil
		f.notUp(now.built, now.fallback, r.err.Error())
		return
	}
	now.served, f.noOpen = true, true
	f.say("next runs %s at %s", short(now.commit), r.address)
	f.tidy(f.builds()...)
}

// notUp takes back a build that did not start, or ended at once: the one before is started again, once.
func (f *follower) notUp(b built, fallback bool, why string) {
	// Somebody else took the folder or the port meanwhile: that says nothing of the build.
	if f.held() != nil {
		f.pending, f.fallback, f.startAt = &b, fallback, time.Now().Add(f.ask)
		return
	}
	f.unfit = b.commit
	f.say("%s does not run: %s", short(b.commit), why)
	if !fallback && f.before != nil && f.before.commit != b.commit {
		f.say("starting %s again", short(f.before.commit))
		again := *f.before
		f.pending, f.fallback = &again, true
		return
	}
	f.say("no next runs until main moves on")
}

func (f *follower) onAsked(ctx context.Context, r answered) {
	f.asking = false
	f.askAt = time.Now().Add(f.ask)
	now := f.running
	if ctx.Err() != nil || now == nil || now.child != r.child {
		return
	}
	switch {
	case errors.Is(r.err, daemon.ErrNoStop):
		now.deaf = true
		f.say("the next that runs, %s, does not answer to stop, so it is left running: to restart it, press Ctrl+C here and run `make follow` again", short(now.commit))
	case r.err != nil:
		f.once("stop", "next does not say whether it may stop, and is asked again: %v", r.err)
	case len(r.underWay) > 0:
		if f.ready != nil {
			f.once("stop", "%s is built; next goes on with %s until this has ended: %s", short(f.ready.commit), short(now.commit), strings.Join(r.underWay, ", "))
		}
	default:
		delete(f.said, "stop")
		now.stopping, now.stopBy = true, time.Now().Add(f.grace)
	}
}

// onEnded says what runs after a next that served has ended.
func (f *follower) onEnded() {
	was := f.running
	f.running = nil
	switch {
	case was.stopping || f.ready != nil:
		// While it is asked, the end is most likely the yes, read before the answer.
		if !was.stopping && !f.asking {
			f.say("next ended: %s", was.child.Why())
		}
		next := f.ready
		if next == nil {
			next = &was.built
		}
		if next.commit != was.commit {
			f.before = &was.built
		}
		f.pending, f.ready, f.fallback = next, nil, false
	case time.Since(was.since) > f.lived:
		f.say("next ended: %s. It is started again", was.child.Why())
		f.pending, f.fallback = &was.built, was.fallback
	default:
		f.notUp(was.built, was.fallback, "soon after it started "+was.child.Why())
	}
}
