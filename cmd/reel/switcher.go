package main

// The build that runs carries out a switch: it tries the other build on a copy of the records,
// shuts the gate, and asks its parent. The parent alone writes builds.json.

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/fapost-reel/reel/adapters/builds/local"
	"github.com/fapost-reel/reel/adapters/delivery/daemon"
	"github.com/fapost-reel/reel/adapters/delivery/laravel/handlers/settings"
	"github.com/fapost-reel/reel/adapters/store/sqlite"
	"github.com/fapost-reel/reel/domain/builds"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/release"
	"github.com/fapost-reel/reel/internal/putfile"
)

const (
	phaseTrying   = "trying"
	phaseWaiting  = "waiting"
	phaseStopping = "stopping"
)

// waitingPoll is how often a switch that waits looks whether nothing is under way.
var waitingPoll = 500 * time.Millisecond

var errUnderWay = errors.New("A switch is already under way.")

type switcher struct {
	data, assets string
	port         int
	folder       local.Folder
	engine       *nodes.Engine
	parent       *local.Parent
	log          *slog.Logger
	// life ends with the daemon, and a switch under way with it.
	life context.Context

	mu            sync.Mutex
	phase, target string
	problem       string
	// press counts the switches, so that one that was given up does not end the next.
	press int
	// cancel gives up the switch under way.
	cancel context.CancelFunc
	wg     sync.WaitGroup
}

var _ settings.Builds = (*switcher)(nil)

func newSwitcher(life context.Context, data, assets string, port int, engine *nodes.Engine, parent *local.Parent, log *slog.Logger) *switcher {
	return &switcher{life: life, data: data, assets: assets, port: port, folder: local.Folder{Data: data}, engine: engine, parent: parent, log: log}
}

func (s *switcher) read() (builds.State, []builds.Build, error) {
	state, ok, err := s.folder.Load()
	if err == nil && !ok {
		err = fmt.Errorf("%s is gone", s.folder.State())
	}
	if err != nil {
		return state, nil, err
	}
	list, err := s.folder.List()
	return state, list, err
}

func (s *switcher) busy(ctx context.Context) (out []nodes.Work, err error) {
	err = s.engine.Store.Read(ctx, func(tx nodes.Tx) error {
		out, err = s.engine.InTheWay(tx)
		return err
	})
	return out, err
}

func (s *switcher) Switching(ctx context.Context) settings.Switching {
	s.mu.Lock()
	out := settings.Switching{Managed: true, Phase: s.phase, Target: s.target, Problem: s.problem,
		Versions: map[string]string{}, News: []settings.Section{}}
	s.mu.Unlock()
	state, list, err := s.read()
	if err != nil {
		out.Problem = err.Error()
		return out
	}
	out.Current = state.Current
	chosen, err := s.folder.FollowsMain()
	if err != nil {
		out.Problem = err.Error()
	}
	out.OnMain = builds.OnMain(chosen, state, list)
	if _, err := s.folder.Unfit(); err != nil {
		out.Problem = err.Error()
	}
	if b, ok := builds.OfferMain(state, list); ok {
		out.Main = &settings.MainBuild{Commit: b.Commit, At: b.At, Missing: append([]string{}, builds.MissingOfMain(b)...), Untested: b.Mac != builds.Passed, Unfit: b.Unfit}
	}
	if out.Main != nil || out.OnMain {
		out.GoBack = goBackCommand(s.data)
		out.Back = backCommand(s.data, s.port)
		out.OldParent = s.parent.Version < local.BackContract
	}
	var current builds.Build
	for _, b := range list {
		if b.Release == nil {
			continue
		}
		out.Versions[b.Commit] = b.Release.Version
		if b.Commit == state.Current {
			current = b
			for _, n := range b.Release.News {
				if n.Version == b.Release.Version {
					out.News = append(out.News, settings.Section(n))
				}
			}
		}
	}
	if b, ok := builds.Unreleased(state, list); ok {
		out.Unreleased = &settings.UnreleasedBuild{Commit: b.Commit, At: b.At}
	}
	if in, err := s.busy(ctx); err == nil {
		out.Busy = len(in) > 0
		for _, w := range in {
			if out.Phase == phaseWaiting && w.Kind == nodes.WorkRun {
				out.WaitsFor = append(out.WaitsFor, settings.WaitedFor{Project: w.Project, Run: w.Run, Task: w.Task})
			}
		}
	}
	if b, ok := builds.Offer(state, list); ok && !out.OnMain {
		out.Offer = &settings.OfferedBuild{Commit: b.Commit, At: b.At, Missing: append([]string{}, builds.Missing(b)...),
			Version: builds.Number(b), News: sections(builds.News(current, b))}
	}
	if state.Previous != "" {
		out.Previous = &settings.PreviousBuild{Commit: state.Previous}
		last, err := sqlite.LastWork(ctx, s.data)
		if err == nil {
			_, err = builds.GoBack(state, last)
		}
		if err != nil {
			out.Previous.Why = err.Error()
		}
	}
	if f := state.Failed; f != nil && !f.Dismissed {
		out.Failed = &settings.FailedBuild{Commit: f.Commit, Why: f.Why, At: f.At, Fell: f.Fell}
	}
	return out
}

func (s *switcher) Switch(ctx context.Context, commit string, wait bool) error {
	state, list, err := s.read()
	if err != nil {
		return err
	}
	if _, err := builds.MaySwitch(state, list, commit); err != nil {
		return err
	}
	return s.begin(ctx, commit, false, "", wait, nil)
}

// MoveToMain switches to a build of main. The press is the person's word that this Mac follows main, written down right before the
// switch; where no build of main runs yet, the one that does and the records are copied first, and without the copy nothing is switched.
func (s *switcher) MoveToMain(ctx context.Context, commit string, wait bool) error {
	state, list, err := s.read()
	if err != nil {
		return err
	}
	if _, err := builds.MayMoveToMain(state, list, commit); err != nil {
		return err
	}
	return s.begin(ctx, commit, false, "", wait, func(ctx context.Context) error {
		current, err := s.folder.Read(state.Current)
		if err == nil && (current.Main == nil || current.Release != nil) {
			_, err = keepBeforeMain(ctx, s.folder, current, time.Now(), s.engine)
		}
		if program, missing := s.folder.Program(state.Current); err == nil {
			// For "reel back", which the page tells the person to keep.
			err = errors.Join(missing, keepLastGood(s.data, program))
		}
		if err != nil {
			return fmt.Errorf("the copy of Reel as it is cannot be made: %w", err)
		}
		return s.folder.FollowMain(true, time.Now().UTC())
	})
}

// Releases takes this Mac off main: the build that runs goes on, and the next release that is past it is offered again.
func (s *switcher) Releases() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.phase != "" {
		return errUnderWay
	}
	return s.folder.FollowMain(false, time.Now().UTC())
}

func (s *switcher) Back(ctx context.Context, wait bool) error {
	state, _, err := s.read()
	if err != nil {
		return err
	}
	last, err := sqlite.LastWork(ctx, s.data)
	if err != nil {
		return err
	}
	returns, err := builds.GoBack(state, last)
	if err != nil {
		return err
	}
	copied := ""
	if returns {
		copied = state.Back.Copy
	}
	return s.begin(ctx, state.Previous, true, copied, wait, nil)
}

// begin starts a switch, which goes on past the request that asked for it. first, where given, is done once nothing is under way, and
// its failure leaves everything as it was.
func (s *switcher) begin(ctx context.Context, commit string, back bool, copied string, wait bool, first func(context.Context) error) error {
	program, err := s.folder.Program(commit)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.phase != "" {
		return errUnderWay
	}
	if !wait {
		in, err := s.busy(ctx)
		if err != nil {
			return err
		}
		if len(in) > 0 {
			return errors.New(inTheWay(in))
		}
	}
	under, cancel := context.WithCancel(s.life)
	s.press++
	s.phase, s.target, s.problem, s.cancel = phaseTrying, commit, "", cancel
	press := s.press
	s.wg.Go(func() {
		defer cancel()
		s.carry(under, press, program, commit, back, copied, wait, first)
	})
	return nil
}

// inTheWay names what a switch would cut off.
func inTheWay(in []nodes.Work) string {
	return "Nothing was switched: under way are " + strings.Join(named(in), ", ") + "."
}

// named says each thing that is under way.
func named(in []nodes.Work) []string {
	var names []string
	for _, w := range in {
		name := string(w.Kind)
		switch {
		case w.Task != "":
			name += " of " + w.Task
		case w.What != "":
			name += " of " + w.What
		}
		if w.Stage != "" {
			name += " at " + w.Stage
		}
		names = append(names, name)
	}
	return names
}

// end gives up the switch of that press, with why it came to nothing. One that was given up already
// opens the gate again, should it have shut it since, unless another switch is under way.
func (s *switcher) end(press int, why string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	switch {
	case press == s.press:
		s.phase, s.target, s.problem = "", "", why
	case s.phase != "":
		return
	}
	s.engine.Reopen()
}

func (s *switcher) carry(ctx context.Context, press int, program, commit string, back bool, copied string, wait bool, first func(context.Context) error) {
	err := s.try(ctx, program, commit, copied)
	switch {
	case ctx.Err() != nil:
		s.end(press, "")
		return
	case err != nil:
		s.send(local.Message{Say: local.SayFailed, Commit: commit, Why: err.Error()})
		s.end(press, "The build "+s.called(commit)+" did not start on a copy of your records: "+err.Error())
		return
	}
	why := "Reel is switching to the build " + s.called(commit) + ", so nothing new begins. Try again once it has."
	if wait {
		why = "Reel waits to switch to the build " + s.called(commit) + ", so nothing new begins. Press “Do not switch” to go on as before."
		s.engine.Drain(why)
		if !s.phaseTo(ctx, phaseWaiting) {
			s.end(press, "")
			return
		}
	}
	for {
		// Closed first and looked at second.
		in, err := s.engine.CloseIfIdle(ctx, why)
		switch {
		case ctx.Err() != nil:
			s.end(press, "")
			return
		case err != nil:
			s.end(press, "Whether anything is under way cannot be told: "+err.Error())
			return
		case len(in) == 0:
		case wait:
			select {
			case <-ctx.Done():
				s.end(press, "")
				return
			case <-time.After(waitingPoll):
			}
			continue
		default:
			s.end(press, inTheWay(in))
			return
		}
		break
	}
	// Work may have been done while the switch waited, which going back would lose.
	if copied != "" {
		state, _, err := s.read()
		if err == nil {
			var last int64
			if last, err = sqlite.LastWork(ctx, s.data); err == nil {
				_, err = builds.GoBack(state, last)
			}
		}
		if err != nil {
			s.end(press, err.Error())
			return
		}
	}
	if first != nil {
		if err := first(ctx); err != nil {
			if ctx.Err() == nil {
				s.end(press, "Nothing was switched: "+err.Error())
			} else {
				s.end(press, "")
			}
			return
		}
	}
	// From here there is no "Do not switch".
	if !s.phaseTo(ctx, phaseStopping) {
		s.end(press, "")
		return
	}
	s.send(local.Message{Say: local.SaySwitch, Commit: commit, Back: back})
}

// sections are release notes as the page is sent them.
func sections(notes []release.Section) []settings.Section {
	out := []settings.Section{}
	for _, n := range notes {
		out = append(out, settings.Section(n))
	}
	return out
}

// called is how a build is named to a person: by its release number, else by its commit.
func (s *switcher) called(commit string) string {
	if b, err := s.folder.Read(commit); err == nil && b.Release != nil {
		return b.Release.Version
	}
	return short(commit)
}

// phaseTo moves the switch on, unless it was given up meanwhile.
func (s *switcher) phaseTo(ctx context.Context, phase string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if ctx.Err() != nil {
		return false
	}
	s.phase = phase
	return true
}

func (s *switcher) send(m local.Message) {
	if err := s.parent.Send(m); err != nil {
		s.log.Error("the parent cannot be told", "error", err)
	}
}

// refused is the parent's "no" to a switch.
func (s *switcher) refused(why string) {
	s.mu.Lock()
	press := s.press
	s.mu.Unlock()
	s.end(press, "The switch was not recorded: "+why)
}

func (s *switcher) Cancel() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	switch s.phase {
	case "":
		return nil
	case phaseStopping:
		return errors.New("Reel is stopping for the switch already.")
	}
	s.cancel()
	// The gate opens with the press, not when the switch has noticed.
	s.engine.Reopen()
	s.press++
	s.phase, s.target = "", ""
	return nil
}

// Dismiss closes what is said of a press that came to nothing, here and in builds.json.
func (s *switcher) Dismiss() error {
	s.mu.Lock()
	s.problem = ""
	s.mu.Unlock()
	return s.parent.Send(local.Message{Say: local.SayDismiss})
}

// try starts the build on a copy of the records, in a folder that carries the mark of a demo, so
// that no run is started there and no secret is asked for. copied, when given, is the copy a return
// would put back, and the build is tried on that.
func (s *switcher) try(ctx context.Context, program, commit, copied string) error {
	dir, err := trialDir()
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	if copied == "" {
		err = sqlite.CopyTo(ctx, s.data, dir)
	} else {
		err = putfile.Copy(filepath.Join(sqlite.BackupsDir(s.data), copied), filepath.Join(dir, sqlite.File))
	}
	if err == nil {
		err = os.WriteFile(filepath.Join(dir, daemon.DemoMark), nil, 0o600)
	}
	if err != nil {
		return fmt.Errorf("the records cannot be copied: %w", err)
	}
	log := s.folder.Log(commit)
	return local.Try(ctx, program, dir, s.assets, log, readyWithin, stopGrace)
}

// trialDir is an empty folder for a trial, short enough for the socket of a daemon.
func trialDir() (string, error) {
	dir, err := os.MkdirTemp("", "reel-trial")
	if err == nil && len(dir) > 80 {
		_ = os.Remove(dir)
		dir, err = os.MkdirTemp("/tmp", "reel-trial")
	}
	return dir, err
}

var _ io.Closer = (*switcher)(nil)

// Close waits for a switch under way, whose context ends with the daemon.
func (s *switcher) Close() error {
	s.wg.Wait()
	return nil
}
