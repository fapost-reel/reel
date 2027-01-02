package main

// A data directory that has builds.json is run by a parent: this process, which starts the current
// build as a child and puts the previous one back when a new one does not start, and on a Mac that
// follows main also when a build of it falls over (fallen.go). It may be of an older
// commit than the child, so it does little: lock, file, start, wait, write, answer, fall back. It
// opens no database while a build lives.

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"

	"github.com/fapost-reel/reel/adapters/builds/local"
	"github.com/fapost-reel/reel/adapters/delivery/daemon"
	"github.com/fapost-reel/reel/adapters/store/sqlite"
	"github.com/fapost-reel/reel/domain/builds"
)

var (
	// readyWithin is how long a build has to say that it is ready.
	readyWithin = 60 * time.Second
	// stopGrace is how long a build has to end before it is killed.
	stopGrace = 45 * time.Second
	// waitSwitch is how long a serve waits for a switch that another one carries out.
	waitSwitch = 2 * time.Minute
	// pausedAfter is how long a parent on main neither answers nor has a build before a serve beside it takes it to pause.
	pausedAfter = 3 * time.Second
	// parentAt is told of each step of the parent; a test ends it there, as a kill would.
	parentAt = func(string) {}
)

const notStarted = "Reel was stopped while it was starting"

type parent struct {
	o      options
	folder local.Folder
	// key is that of the page, the same for each build, and lives in memory alone.
	key            string
	state          builds.State
	stdout, stderr io.Writer
	signals        chan os.Signal
	// hangUp ends everything, for a terminal that is closed.
	hangUp context.CancelFunc
	// opening are the pages being opened after a switch.
	opening sync.WaitGroup
	// falls counts the builds that fell one after another, marks waits for another build to work
	// before a failed one is marked, and fallen is what builds.json is to say once the way back from
	// one that fell is confirmed.
	falls  builds.Falls
	marks  []builds.Unfit
	fallen *builds.Failure
	// fellWhy is why it fell, without what fallen says of the records, which a failed way back undoes. tried is a copy that the build
	// before did not start on: it is not put back by itself again until this build has lived an hour, since each try makes a copy of the records, and the one that is
	// needed would be pushed out of those kept.
	fellWhy, tried string
	// quiet opens no page for the next build that starts: it follows a fall.
	quiet bool
}

// serveParent runs the current build of the data directory, one after another as they are switched.
func serveParent(ctx context.Context, o options, stdout, stderr io.Writer) error {
	p := &parent{o: o, folder: local.Folder{Data: o.data}, key: rand.Text(), stdout: stdout, stderr: stderr}
	// A file that cannot be read says nothing to guess from, so nothing is started or opened.
	if _, _, err := p.folder.Load(); err != nil {
		return err
	}
	unlock, err := p.folder.LockParent()
	if errors.Is(err, local.ErrHeld) {
		if o.back {
			return p.backBeside(ctx)
		}
		unlock, err = p.beside(ctx)
		if unlock == nil {
			return err
		}
	}
	if err != nil {
		return err
	}
	defer unlock()
	// Registered before the context's end, so it is waited for after it.
	defer p.opening.Wait()

	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	p.hangUp = cancel
	// The build has a group of its own, so what the terminal sends comes here alone.
	p.signals = make(chan os.Signal, 4)
	signal.Notify(p.signals, os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	defer signal.Stop(p.signals)

	ok := false
	if p.state, ok, err = p.folder.Load(); err != nil || !ok {
		return errors.Join(err, errorIf(!ok && err == nil, p.folder.State()+" is gone"))
	}
	if p.state.Trying == nil && !o.back {
		// A Reel that was started without a parent may run: its page is what there is to open.
		if err := openRunning(ctx, o, stdout); !errors.Is(err, daemon.ErrNotRunning) {
			return err
		}
	}
	// A new build that was cut off is gone back from as it is given up, and no further.
	cutOff := p.state.Trying != nil && !p.state.Trying.Back
	err = p.left(ctx)
	if o.back {
		if err == nil && cutOff {
			fmt.Fprintf(stdout, "Reel is back at %s: the switch was cut off.\n", short(p.state.Current))
		} else if err == nil {
			err = p.goBack(ctx)
		}
		if err != nil {
			return err
		}
	}
	return p.keep(ctx, err)
}

func errorIf(is bool, why string) error {
	if is {
		return errors.New(why)
	}
	return nil
}

// beside waits while another parent runs the directory, and opens its page once it serves. It
// returns the lock where that parent is gone meanwhile, and this one is to take over.
func (p *parent) beside(ctx context.Context) (unlock func(), err error) {
	said := false
	// When the data directory was last asked about, and since when no build holds it.
	var asked, idle time.Time
	for deadline := time.Now().Add(waitSwitch); ; {
		pausing := false
		s, _, err := p.folder.Load()
		if err != nil {
			return nil, err
		}
		if s.Trying == nil {
			if err := openRunning(ctx, p.o, p.stdout); !errors.Is(err, daemon.ErrNotRunning) {
				return nil, err
			}
		} else if !said {
			said = true
			fmt.Fprintf(p.stdout, "Reel is switching to %s. Waiting for it.\n", short(s.Trying.Commit))
		}
		unlock, err := p.folder.LockParent()
		if !errors.Is(err, local.ErrHeld) {
			return unlock, err
		}
		if s.Trying != nil || p.o.atLogin != "" {
			// A start at login waits on: an end in seconds would use up the starts launchd gives it.
			idle = time.Time{}
		} else if time.Since(asked) >= time.Second {
			// Free takes the build's lock for a moment: a build that starts just then is refused, which counts as a fall.
			// So it is asked once a second, not at each turn.
			asked = time.Now()
			if p.state = s; !p.onMain() || daemon.Free(p.o.data) != nil {
				idle = time.Time{}
			} else if idle.IsZero() {
				idle = asked
			} else {
				// Decided by this look alone: a build may take the directory until the next one.
				pausing = time.Since(idle) >= pausedAfter
			}
		}
		// It is said and left at once: a serve that waited on would take over a stopped parent and keep `reel back` out.
		if pausing || time.Now().After(deadline) {
			if p.state = s; p.onMain() {
				return nil, fmt.Errorf("a Reel runs %s and does not answer. It may still be starting: run `reel serve` again in a moment. Or it may wait before it starts again a build that does not work: then stop it with Ctrl+C where it runs, or with `reel login stop`. "+
					"After that `reel serve` tries at once, and this goes back to the build before:\n    %s", p.o.data, backCommand(p.o.data, p.o.port))
			}
			return nil, fmt.Errorf("a Reel runs %s and does not answer: run `reel serve` again", p.o.data)
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(50 * time.Millisecond):
		}
	}
}

// tabsKept says whether open tabs stay signed in from the build that worked before to this one, by
// the versions of the contract they said: both take the key, and the address is the same.
func tabsKept(before, now, port int) bool {
	return port != 0 && before >= local.KeyContract && now >= local.KeyContract
}

// short is how a commit is said to a person.
func short(commit string) string { return commit[:min(len(commit), 7)] }

// free waits until no daemon holds the data directory: a build that lost its parent is still ending.
func (p *parent) free(ctx context.Context) error {
	for deadline := time.Now().Add(waitSwitch); ; {
		err := daemon.Free(p.o.data)
		if !errors.Is(err, daemon.ErrRunning) {
			return err
		}
		if time.Now().After(deadline) {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(50 * time.Millisecond):
		}
	}
}

// giveUp returns the records as they were before the switch that is not confirmed, and says in
// builds.json why it did not happen. Each step can be done again, and builds.json is written last.
func (p *parent) giveUp(ctx context.Context, why string) error {
	if err := sqlite.Return(p.o.data); err != nil {
		return fmt.Errorf("the records cannot be put back after the build %s did not start: %w", short(p.state.Trying.Commit), err)
	}
	parentAt("returned")
	if name := p.state.Trying.Return; name != "" {
		if err := sqlite.Rewind(ctx, p.o.data, name); err != nil {
			return fmt.Errorf("the records cannot be put back: %w", err)
		}
	}
	// Given up in memory once the file says it: a switch left there alone would put the records back over later work.
	next := p.state.GiveUp(why, time.Now().UTC())
	if err := p.folder.Save(next); err != nil {
		return err
	}
	p.state = next
	return nil
}

// left ends what an earlier parent left of a switch.
func (p *parent) left(ctx context.Context) error {
	if p.state.Trying != nil {
		// Only the holder of the lock reads a switch that was left as one that failed.
		if err := p.free(ctx); err != nil {
			return err
		}
		was := *p.state.Trying
		if err := p.giveUp(ctx, notStarted); err != nil {
			return err
		}
		// Counted after the return, so that a kill in between counts one too few, never one twice.
		if !was.Back && !was.Stopped && p.ofMain(was.Commit) {
			p.cut(was.Commit)
		}
	}
	// What a switch that was confirmed left.
	return sqlite.Confirm(p.o.data)
}

func (p *parent) run(ctx context.Context) error {
	// A parent that is asked to leave while it tries a build says so: only a start that was cut off
	// counts against one.
	defer func() {
		if ctx.Err() != nil {
			p.stopped()
		}
	}()
	// Why the build that was switched to did not start, for the case that the one before fails too.
	var failed error
	// started counts the builds that were told to work, before is the version of the last of them.
	started, before := 0, 0
	for {
		if ctx.Err() != nil {
			return nil
		}
		p.prune()
		begun := time.Now()
		commit, switching := p.state.Current, p.state.Trying != nil
		if switching {
			commit = p.state.Trying.Commit
		}
		program, err := p.folder.Program(commit)
		var child *local.Child
		var ready local.Message
		if err == nil {
			if err = p.free(ctx); err != nil {
				return err
			}
			args := local.Args(p.o.data, p.o.port, p.o.assets, p.o.noOpen || started > 0 || p.quiet)
			// Only where it was named: a build of before the flag would not start with it.
			if p.o.besideGiven {
				args = append(args, "--beside", p.o.beside)
			}
			child, err = local.Run(local.Start{Program: program, Switching: switching, Key: p.key, Log: p.folder.Log(commit),
				Args: args, Stdout: p.stdout, Stderr: p.stderr})
		}
		if err == nil {
			if switching {
				parentAt("started")
			}
			ready, err = p.await(ctx, child)
			if ctx.Err() != nil {
				// Stopped while it was starting: as a kill would leave it, the next start returns.
				p.stopped()
				child.Stop(stopGrace)
				return nil
			}
			if err == nil && switching && ready.Unfit != "" {
				err = errors.New(ready.Unfit)
			}
			if err != nil {
				child.Stop(stopGrace)
			}
		}
		if err != nil {
			err = fmt.Errorf("the build %s did not start: %w", short(commit), err)
			why := errors.Unwrap(err).Error()
			if !switching {
				if !p.onMain() {
					return errors.Join(failed, err)
				}
				// Neither works, so it may be the disk or the port: none is named unfit.
				failed, p.marks = nil, nil
				if err := p.fell(ctx, commit, "did not start", why, time.Since(begun)); err != nil {
					return err
				}
				continue
			}
			failed = err
			if !p.state.Trying.Back && p.ofMain(commit) {
				p.marks = append(p.marks, builds.Unfit{Commit: commit, Why: why})
			}
			if gave := p.giveUp(ctx, why); gave != nil {
				return errors.Join(err, gave)
			}
			fmt.Fprintf(p.stderr, "reel: %v\nreel: starting %s again\n", err, short(p.state.Current))
			// The way back by itself failed too: going on at once would go round.
			if p.fallen != nil {
				// Said of the current build is why it fell, not why the one before did not start.
				p.tried = p.state.Back.Copy
				p.pause(ctx, p.state.Current, p.fellWhy)
				p.fallen, failed = nil, nil
			}
			continue
		}
		back := switching && p.state.Trying.Back
		if back && p.ofMain(p.state.Current) {
			why := "a person went back from it"
			if p.fallen != nil {
				why = p.fallen.Why
			}
			p.marks = append(p.marks, builds.Unfit{Commit: p.state.Current, Why: why})
		}
		// This build works, so what failed before it did not fail for the disk or the port.
		p.mark(commit)
		if switching {
			parentAt("ready")
			copied, _, err := sqlite.Held(p.o.data)
			if err != nil {
				child.Stop(stopGrace)
				return err
			}
			confirmed := p.state.Confirm(copied, ready.Event, ready.Settled)
			if p.fallen != nil {
				confirmed.Failed = p.fallen
			}
			// The one write that makes the new build the current one.
			if err := p.folder.Save(confirmed); err != nil {
				child.Stop(stopGrace)
				return fmt.Errorf("the switch cannot be recorded: %w", err)
			}
			p.state, p.falls, p.fallen = confirmed, builds.Falls{}, nil
			// The person took this build, and it works.
			if !back && p.ofMain(commit) {
				p.report(p.folder.Clear(commit))
			}
			parentAt("confirmed")
			if err := sqlite.Confirm(p.o.data); err != nil {
				child.Stop(stopGrace)
				return err
			}
		}
		failed = nil
		if err := child.Send(local.Message{Say: local.SayWork}); err != nil {
			child.Stop(stopGrace)
			if !p.onMain() {
				return err
			}
			if err := p.fell(ctx, commit, "fell over", "it could not be told to work: "+err.Error(), time.Since(begun)); err != nil {
				return err
			}
			continue
		}
		child.Settled()
		// Only the first build opens a page itself. Where a switch lost the open tabs, one is opened
		// for a start at login too, but not where the person asked for none.
		kept := tabsKept(before, ready.V, p.o.port)
		before = ready.V
		if started++; started > 1 && !kept && !p.quiet && (p.o.atLogin != "" || !p.o.noOpen) {
			p.opening.Go(func() { p.reopen(ctx) })
		}
		p.quiet = false
		again, err := p.supervise(ctx, child, commit)
		var end fellError
		if errors.As(err, &end) && p.onMain() {
			// Ends the pipes of the build that is gone.
			child.Stop(stopGrace)
			if err := p.fell(ctx, commit, "fell over", end.why, time.Since(begun)); err != nil {
				return err
			}
			continue
		}
		if !again {
			return err
		}
	}
}

// await waits until the build is ready, passing on a second signal meanwhile.
func (p *parent) await(ctx context.Context, child *local.Child) (local.Message, error) {
	type answer struct {
		m   local.Message
		err error
	}
	got := make(chan answer, 1)
	go func() {
		m, err := child.Ready(ctx, readyWithin)
		got <- answer{m, err}
	}()
	asked := 0
	for {
		select {
		case a := <-got:
			return a.m, a.err
		case s := <-p.signals:
			asked = p.signalled(s, asked, child)
		}
	}
}

// signalled counts what asks to stop: the first is the context's, a second ends the build at once. A
// terminal that is closed ends the context here.
func (p *parent) signalled(s os.Signal, asked int, child *local.Child) int {
	if s == syscall.SIGHUP {
		p.hangUp()
		return asked
	}
	if asked++; asked > 1 {
		child.Kill()
	}
	return asked
}

// supervise answers the build that works until it ends. again says that another one is to be started.
func (p *parent) supervise(ctx context.Context, child *local.Child, commit string) (again bool, err error) {
	said, done := child.Said, ctx.Done()
	asked, stopping := 0, false
	stop := func() {
		if !stopping {
			stopping = true
			go child.Stop(stopGrace)
		}
	}
	for {
		select {
		case m, ok := <-said:
			if !ok {
				said = nil
				continue
			}
			switch m.Say {
			case local.SaySwitch:
				next, err := p.state.Try(m.Commit, m.Back)
				// Whatever the build says, going back goes to the previous one and nowhere else.
				if err == nil && (m.Commit == p.state.Current || m.Back && m.Commit != p.state.Previous) {
					err = fmt.Errorf("%s is no build to switch to", short(m.Commit))
				}
				if err == nil {
					_, err = p.folder.Program(m.Commit)
				}
				if err == nil {
					err = p.folder.Save(next)
				}
				if err != nil {
					_ = child.Send(local.Message{Say: local.SayNo, Why: err.Error()})
					continue
				}
				p.state = next
				parentAt("trying")
				// The build may take long to end, and a Mac that shuts down does not wait for it.
				gone := make(chan struct{})
				go func() {
					child.Stop(stopGrace)
					close(gone)
				}()
				select {
				case <-gone:
				case <-ctx.Done():
					p.stopped()
					<-gone
				}
				return p.prepare(ctx)
			case local.SayFailed:
				p.state.Failed = &builds.Failure{Commit: m.Commit, Why: m.Why, At: time.Now().UTC()}
				p.save()
			case local.SayDismiss:
				if p.state.Failed != nil {
					dismissed := *p.state.Failed
					dismissed.Dismissed = true
					p.state.Failed = &dismissed
					p.save()
				}
			}
		case <-child.Done:
			if !stopping && ctx.Err() == nil && child.Code() != 0 {
				return false, fellError{commit: commit, why: child.Why(), code: child.Code()}
			}
			return false, nil
		case <-done:
			done = nil
			stop()
		case s := <-p.signals:
			asked = p.signalled(s, asked, child)
		}
	}
}

// prepare brings the records to what the build about to be tried is to open, once the one before it
// is gone. Only going back over migrations changes them.
func (p *parent) prepare(ctx context.Context) (again bool, err error) {
	if ctx.Err() != nil {
		return false, nil
	}
	if !p.state.Trying.Back || p.state.Back.Copy == "" {
		return true, nil
	}
	if err := p.free(ctx); err != nil {
		return false, err
	}
	name, err := sqlite.Keep(ctx, p.o.data)
	if err == nil {
		// Asked again now that nobody writes: the build that ran took answers until it ended.
		var last int64
		if last, err = sqlite.LastWork(ctx, p.o.data); err == nil {
			err = p.state.MayReturn(last)
		}
	}
	if err == nil {
		// Written before the records are changed, so that a kill returns them.
		p.state.Trying.Return = name
		err = p.folder.Save(p.state)
	}
	if err == nil {
		parentAt("kept")
		err = sqlite.Rewind(ctx, p.o.data, p.state.Back.Copy)
		parentAt("rewound")
	}
	if err != nil {
		if gave := p.giveUp(ctx, err.Error()); gave != nil {
			return false, errors.Join(err, gave)
		}
	}
	return true, nil
}

// save writes what is only told: a full disk loses it and nothing else.
func (p *parent) save() { p.report(p.folder.Save(p.state)) }

// prune removes the builds that are kept no longer.
func (p *parent) prune() {
	list, err := p.folder.List()
	if err == nil {
		err = p.folder.Prune(builds.Kept(p.state, list))
	}
	if err != nil {
		fmt.Fprintf(p.stderr, "reel: old builds are not removed: %v\n", err)
	}
}
