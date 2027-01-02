package main

// What the parent does on a Mac that follows main when a build falls over or does not start, and
// "reel back", a person's own way back where there is no page.

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"syscall"
	"time"

	"github.com/fapost-reel/reel/adapters/delivery/daemon"
	"github.com/fapost-reel/reel/adapters/store/sqlite"
	"github.com/fapost-reel/reel/domain/builds"
)

// fellError is a build that worked and ended by itself.
type fellError struct {
	commit, why string
	code        int
}

func (e fellError) Error() string {
	return fmt.Sprintf("the build %s ended with status %d", short(e.commit), e.code)
}

// ofMain says that the build is one of main and no release.
func (p *parent) ofMain(commit string) bool {
	b, err := p.folder.Read(commit)
	return err == nil && b.Main != nil && b.Release == nil
}

// onMain says that this Mac follows main, where the parent does not leave over a build that fell. Asked at each fall: the build
// that runs writes the choice.
func (p *parent) onMain() bool {
	follows, _ := p.folder.FollowsMain()
	return follows || p.ofMain(p.state.Current)
}

// fell answers the end of the current build, which lived that long; how says whether it fell over or did not start: it is started again at once the first time, then the build
// before is tried where that may be done by itself, and else it is started again after a pause.
func (p *parent) fell(ctx context.Context, commit, how, why string, lived time.Duration) {
	p.quiet = true
	fmt.Fprintf(p.stderr, "reel: the build %s %s: %s\n", short(commit), how, why)
	if p.falls.Fell(lived) {
		return
	}
	current, err := p.folder.Read(commit)
	list, listed := p.folder.List()
	if err = errors.Join(err, listed); err == nil {
		if previous, ok := builds.FallBack(p.state, current, list); ok {
			var next builds.State
			if next, err = p.state.Try(previous, true); err == nil {
				err = p.folder.Save(next)
			}
			// A way back that is not written down is not taken.
			if err == nil {
				p.state = next
				p.fallen = &builds.Failure{Commit: commit, Why: "it " + how + ", and it was started twice: " + why, At: time.Now().UTC(), Fell: true}
				fmt.Fprintf(p.stderr, "reel: going back to %s\n", short(previous))
				return
			}
		}
	}
	p.report(err)
	p.pause(ctx, commit, why)
}

// keep runs the builds. Where this Mac follows main, what the parent cannot do, as writing on a full disk, is done again after a
// pause: a parent that left would leave the person without Reel.
func (p *parent) keep(ctx context.Context, err error) error {
	for {
		if err == nil {
			err = p.run(ctx)
		}
		if err == nil || ctx.Err() != nil || !p.onMain() {
			return err
		}
		p.fallen, p.marks = nil, nil
		if p.state.Trying != nil {
			// The disk broke this switch off, and not the power.
			p.state.Trying.Stopped = true
		}
		p.pause(ctx, p.state.Current, err.Error())
		if ctx.Err() != nil {
			return nil
		}
		err = p.left(ctx)
	}
}

// pause says what can be done and waits before the next start. No build runs meanwhile.
func (p *parent) pause(ctx context.Context, commit, why string) {
	wait := p.falls.Pause()
	fmt.Fprintf(p.stderr, "reel: the build %s does not work: %s\nreel: Reel starts %s again in %s, at %s.\n",
		short(commit), why, short(commit), wait, time.Now().Add(wait).Format(time.TimeOnly))
	if _, err := p.mayGoBack(ctx); err != nil {
		fmt.Fprintf(p.stderr, "`reel back` cannot help: %v\n", err)
	} else {
		fmt.Fprintf(p.stderr, "To go back to the build before yourself, stop Reel with Ctrl+C or `reel login stop`, then:\n    %s\n",
			backCommand(p.o.data, p.o.port))
	}
	fmt.Fprint(p.stderr, p.leftRelease())
	timer := time.NewTimer(wait)
	defer timer.Stop()
	for {
		select {
		case <-timer.C:
			return
		case <-ctx.Done():
			return
		case s := <-p.signals:
			if s == syscall.SIGHUP {
				p.hangUp()
			}
		}
	}
}

// backCommand is what a person types to go back to the build before. It names the copy that each press for main makes of the
// build that works, and that nothing removes: the line is kept outside Reel, and the builds are pruned.
func backCommand(data string, port int) string {
	out := quoted(lastGood(data)) + " back --data " + quoted(data)
	if port != defaultPort {
		out += fmt.Sprintf(" --port %d", port)
	}
	return out
}

// mayGoBack is the build to go back to by a person's word, and why there is none. It reads the records, so no build may run.
func (p *parent) mayGoBack(ctx context.Context) (previous string, err error) {
	// A switch that is not done is given up before anybody goes back.
	state := p.state
	state.Trying = nil
	var last int64
	if state.Back.Copy != "" {
		if err = p.free(ctx); err == nil {
			last, err = sqlite.LastWork(ctx, p.o.data)
		}
	}
	if err == nil {
		_, err = builds.GoBack(state, last)
	}
	if err == nil {
		_, err = p.folder.Program(p.state.Previous)
	}
	return p.state.Previous, err
}

// leftRelease says the way back to the release this Mac left for main, "" where there is none.
func (p *parent) leftRelease() string {
	if _, err := os.Stat(filepath.Join(p.o.data, beforeMainDir, goBackName)); err != nil {
		return ""
	}
	return fmt.Sprintf("To go back to the release this Mac left for main, stop Reel, then:\n    %s\nWhat Reel wrote since it left that release is set aside and lost to it.\n",
		goBackCommand(p.o.data))
}

// goBack begins the switch to the build before, as a press does. It is tried by the same loop.
func (p *parent) goBack(ctx context.Context) error {
	if err := p.free(ctx); err != nil {
		return err
	}
	previous, err := p.mayGoBack(ctx)
	if err != nil {
		return fmt.Errorf("Reel cannot go back: %w\n%s", err, p.leftRelease())
	}
	next, err := p.state.Try(previous, true)
	if err == nil {
		err = p.folder.Save(next)
	}
	if err != nil {
		return err
	}
	p.state = next
	if _, err = p.prepare(ctx); err == nil && p.state.Trying == nil {
		err = fmt.Errorf("Reel cannot go back: %s\n%s", p.state.Failed.Why, p.leftRelease())
	}
	if err == nil {
		fmt.Fprintf(p.stdout, "Reel goes back to %s.\n", short(previous))
	}
	return err
}

// backBeside asks the build that another parent runs to go back.
func (p *parent) backBeside(ctx context.Context) error {
	const stop = "stop it with Ctrl+C where it runs, or with `reel login stop`, and run `reel back` again"
	err := daemon.Connect(p.o.data).Back(ctx)
	switch {
	case err == nil:
		fmt.Fprintln(p.stdout, "Reel goes back to the build before. Its page says how that goes.")
	case errors.Is(err, daemon.ErrNoBack):
		return errors.New("the build that runs does not know `reel back`: press “Go back” on its page, or " + stop)
	case errors.Is(err, daemon.ErrNotRunning):
		return fmt.Errorf("a Reel runs %s and does not answer: %s", p.o.data, stop)
	}
	return err
}

// stopped writes that the parent leaves a switch as it was asked to, and was not cut off.
func (p *parent) stopped() {
	if p.state.Trying != nil && !p.state.Trying.Stopped {
		p.state.Trying.Stopped = true
		p.save()
	}
}

// cut counts a start of a new build that was cut off: by the power or a kill, which the second time is taken to be the build's doing.
func (p *parent) cut(commit string) {
	n, err := p.folder.Cut(commit)
	if err == nil && n >= 2 {
		err = p.folder.Mark(builds.Unfit{Commit: commit, Why: "Reel was cut off twice while this build was starting", At: time.Now().UTC()})
	}
	p.report(err)
}

// mark writes the builds that failed as unfit, now that another one, which is ready, shows that it was them.
func (p *parent) mark(ready string) {
	for _, u := range p.marks {
		if u.Commit != ready {
			u.At = time.Now().UTC()
			p.report(p.folder.Mark(u))
		}
	}
	p.marks = nil
}

// report says what could not be written, and goes on.
func (p *parent) report(err error) {
	if err != nil {
		fmt.Fprintf(p.stderr, "reel: %v\n", err)
	}
}
