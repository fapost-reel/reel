// Command reel runs Reel: the daemon that serves the interface.
// This file is the one place that wires the adapters together.
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"sync"
	"syscall"
	"time"

	"github.com/fapost-reel/reel/adapters/builds/local"
	"github.com/fapost-reel/reel/adapters/delivery/acts"
	"github.com/fapost-reel/reel/adapters/delivery/daemon"
	"github.com/fapost-reel/reel/adapters/delivery/laravel"
	"github.com/fapost-reel/reel/adapters/delivery/laravel/handlers/settings"
	"github.com/fapost-reel/reel/adapters/delivery/tools"
	"github.com/fapost-reel/reel/adapters/project/git"
	"github.com/fapost-reel/reel/adapters/store/files"
	"github.com/fapost-reel/reel/adapters/store/sqlite"
	jig "github.com/fapost-reel/reel/adapters/tasks/jig"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/internal/buildinfo"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	// The first signal stops the daemon cleanly, a second one ends the process.
	context.AfterFunc(ctx, stop)
	os.Exit(run(ctx, os.Args[1:], os.Stdout, os.Stderr))
}

// wired is told the engine of a daemon; a test shuts its gate.
var wired = func(*nodes.Engine) {}

// openRecords is the database as the program opens it; a test of a switch adds a migration.
var openRecords = sqlite.Open

// startingGate is why nothing begins in a build its parent has not told to work.
const startingGate = "Reel is starting this build. Try again in a moment."

// stoppingGate is why nothing begins in a next that its follower stops.
const stoppingGate = "Reel is restarting with a newer build. Try again in a moment."

// serve runs the daemon until ctx ends. o.assets replaces the page built into the program.
//
// Run by a follower, it takes the follower's token, stops when asked and nothing is under way, and
// ends with the follower.
//
// Started by a parent, it takes the parent's key as the token of the page, says "ready" once it has
// migrated, serves and was checked, and until the parent answers "work" it touches nothing but the
// database: the page answers that Reel is starting, the gate is closed and no leader runs.
func serve(ctx context.Context, o options, stdout, stderr io.Writer) error {
	log := slog.New(slog.NewTextHandler(stderr, nil))
	// work is closed once this build may begin, which without a parent is at once.
	work := make(chan struct{})
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	// said is what the parent says, besides a stop.
	said := make(chan local.Message, 16)
	if o.parent == nil {
		close(work)
	} else {
		go heed(ctx, cancel, o.parent, said)
	}
	if o.follower != nil {
		go func() {
			<-o.follower.Gone
			endSoon(cancel)
		}()
	}
	if o.parent != nil || o.follower != nil {
		// Once the other end is gone nobody reads what is written, and that is no reason to die half done.
		pipes := make(chan os.Signal, 1)
		signal.Notify(pipes, syscall.SIGPIPE)
		defer signal.Stop(pipes)
	}
	var switching *switcher
	// What is looked at before "ready".
	var records *sqlite.Store
	var carried *machine
	// compare looks at what an earlier check in a container changed, before the page and the runs.
	compare := func() {}
	var assets fs.FS
	if o.assets != "" {
		assets = os.DirFS(o.assets)
	}
	// What the other line is told over the socket; Build sets it before the socket listens.
	var about func(context.Context) (daemon.About, error)
	var opening sync.WaitGroup
	defer opening.Wait()
	// The tools of an agent stand beside the page, on a socket of their own, with the same actions.
	var forTools http.Handler
	// What a follower's question does; Build sets it before the socket listens.
	var stopIfIdle func(context.Context) ([]string, error)
	var token string
	var stopping func(context.Context) ([]string, error)
	if o.follower != nil {
		token = o.follower.Token
		stopping = func(ctx context.Context) ([]string, error) { return stopIfIdle(ctx) }
	}
	// What "reel back" does, where a parent started this build: a press of "Go back".
	var goBack func(context.Context) error
	// Empty for a trial and under an older parent, and then the daemon makes its own.
	if o.parent != nil {
		token = o.parent.Key
		goBack = func(ctx context.Context) error {
			select {
			case <-work:
				return switching.Back(ctx, false)
			default:
				return errors.New("Reel is starting: try again in a moment")
			}
		}
	}
	return daemon.Serve(ctx, daemon.Options{
		Dir: o.data, Port: o.port, Log: log, Token: token, Stop: stopping, Back: goBack,
		Tools: func() http.Handler { return forTools },
		About: func(ctx context.Context) (daemon.About, error) { return about(ctx) },
		// The database is opened here, where the daemon holds its lock.
		Build: func(ctx context.Context, origin string) (http.Handler, func() error, error) {
			var options []sqlite.Option
			if o.parent != nil && o.parent.Switching {
				options = append(options, sqlite.Holding())
			}
			store, err := openRecords(ctx, o.data, options...)
			if err != nil {
				if o.parent != nil {
					return nil, nil, err
				}
				return nil, nil, withLastGood(o, err)
			}
			content := files.New(o.data)
			made := &nodes.Engine{
				Version: buildinfo.Version(), Store: store, Content: content,
				Tasks: jig.Tasks{Now: time.Now}, Source: git.Source{Copies: copies(o.data)}, Files: git.Source{Copies: copies(o.data)}, Now: time.Now,
			}
			// Made before the engine is copied: the question of a follower shuts it.
			if o.follower != nil {
				made.Way = &nodes.WorkGate{}
				stopIfIdle = func(ctx context.Context) ([]string, error) { return stopWhenIdle(ctx, made, cancel) }
			}
			// Next asks stable whenever it takes a project up, stable asks next when it adds one.
			made.MayAdd = keptByTheOther(o)
			if o.line == daemon.Next {
				made.MayDrive = made.MayAdd
			}
			wired(made)
			// A path that begins with "~/" is the person's own.
			home, _ := os.UserHomeDir()
			deps := laravel.Deps{Store: store, Engine: made, Content: content, Assets: assets, Log: log, Home: home, OS: osName(), User: userName(),
				Folders:    folders,
				Repository: git.Source{Copies: copies(o.data)}, Data: o.data,
				Backups: sqlite.BackupsDir(o.data), LastCopy: func() (settings.Copy, bool, error) {
					c, ok, err := sqlite.LastCopy(o.data)
					return settings.Copy{At: c.At, Size: c.Size}, ok, err
				}}
			said := daemon.About{Line: o.line, Address: origin, Version: buildinfo.Version()}
			if built, ok := buildinfo.Current(); ok {
				deps.Build, said.Build = &built, built.Commit
			}
			mine := &ownPorts{}
			mine.serving(origin)
			about = func(ctx context.Context) (daemon.About, error) {
				out := said
				// Read at each question: "make stable" writes it beside a build that already runs.
				out.Release, _ = local.ReleaseBeside(o.program)
				out.Ports = mine.list()
				return out, store.Read(ctx, func(tx nodes.Tx) error {
					projects, err := tx.Projects()
					for _, p := range projects {
						out.Projects = append(out.Projects, p.Path)
					}
					return err
				})
			}
			// Next is not started at login.
			if o.line == daemon.Stable {
				deps.Login = loginPage(o, origin)
			}
			if o.line == daemon.Next {
				deps.Next, deps.NoMessages, deps.ChecksClosed = true, noMessagesNext, closedNext
				deps.Stable = func(ctx context.Context) settings.Stable {
					stable, ok := askBeside(ctx, o)
					if !ok {
						return settings.Stable{}
					}
					return stableOf(stable)
				}
			}
			var carry *machine
			if _, err := os.Stat(filepath.Join(o.data, daemon.DemoMark)); err == nil {
				deps.NoRuns = "This data directory shows a demo, so no run is started here."
			} else {
				carry, deps.NoRuns = newMachine(o.data)
			}
			if carry != nil && carry.now != nil {
				made.Now = carry.now
			}
			records, carried = store, carry
			if o.parent != nil {
				made.Way = &nodes.WorkGate{}
				made.Shut(startingGate)
				switching = newSwitcher(ctx, o.data, o.assets, o.port, made, o.parent, log)
				deps.Builds = switching
			}
			var leading *starter
			if carry != nil {
				if o.line == daemon.Next {
					mute(carry)
				}
				leading = newStarter(made, o.data, carry, log)
				leading.leader.ChecksClosed = o.line == daemon.Next
				// Where a press on a notification leads.
				leading.leader.Page = origin
				if o.line == daemon.Stable {
					deps.Messages, deps.Team = leading.leader, leading.leader
				}
				deps.Machine, deps.Changes, deps.Decisions = leading, leading, leading
				deps.Specs = leading
				deps.Releases = leading
				deps.Scripts, deps.Places, deps.HomeTools = leading.leader, leading.leader, leading.leader
				deps.Boards = boards{leading.leader}
				deps.Programs, deps.Missing = leading.leader.Programs, notOnPath
				deps.Talk, deps.Talks = leading.Talk, leading.leader
				deps.Conversations = leading.leader
				deps.Tokens, deps.DefaultBranch, deps.Words = carry.secrets, leading.leader.Outbox.DefaultBranch, leading.leader.Outbox.Words
			}
			// Before the page and the runs, which start git: what a check changed and nobody looked at, one of
			// an attempt Reel died in too, holds git off its project.
			if err := made.HoldStored(ctx); err != nil {
				return nil, nil, errors.Join(err, store.Close())
			}
			if leading != nil {
				compare = func() { leading.leader.CompareGuards(ctx) }
			}
			// The comparison ends a record that lies outside the database, so a build that its parent may
			// still take back leaves it until it is told to work.
			if o.parent == nil {
				compare()
			}
			var issues issueReader
			if carry != nil && carry.issues != nil {
				issues, deps.Issues = carry.issues, carry.issues
			}
			// Without a machine to carry runs out, no Keychain is asked either.
			deps.NoTokens, deps.NoChanges, deps.NoDecisions = deps.NoRuns, deps.NoRuns, deps.NoRuns
			deps.NoSpecs, deps.NoReleases = deps.NoRuns, deps.NoRuns
			// Told before any run is led: an open project's checks close these.
			deps.Inner = mine.inner
			if carry != nil && carry.ports != nil {
				carry.ports.serving(origin)
				deps.Inner = func(port int) {
					mine.inner(port)
					carry.ports.inner(port)
				}
				if o.line == daemon.Stable {
					// Asked as a check starts: next may have been started since.
					carry.ports.beside = func() ([]int, bool) { return portsBeside(o) }
				}
			}
			// One instance for both ways in, or a button and a tool would not see each other.
			deps.Acts = acts.New(made, deps.Machine, deps.NoRuns)
			folder, err := newConnectFolder(o.data)
			if err != nil {
				return nil, nil, errors.Join(err, store.Close())
			}
			deps.Acts.Folder = folder
			if leading != nil {
				deps.Acts.Specs = leading.leader
				leading.leader.Folder, leading.leader.Connector = folder, leading.shipping
				deps.Acts.Sender, deps.Acts.Places = leading, leading
			}
			agents := &tools.Handler{Acts: deps.Acts, Origin: origin, Log: log, CommonDir: git.CommonDir}
			if deps.Specs != nil {
				agents.Specs = deps.Specs.ReadSpecs
			}
			if leading != nil {
				// A conversation on the page reaches the same tools through a socket of its own.
				program, err := os.Executable()
				if err != nil {
					log.Warn("no conversation about a project can be held", "error", err)
				}
				leading.leader.Sockets, leading.leader.Program = newSockets(o.data, agents), program
			}
			// Shut like the page until this build may begin: a tool acts on the same records.
			forTools = starting(agents.HTTP(), work)
			handler, closer, err := laravel.Build(ctx, deps, origin)
			if err != nil {
				return nil, nil, errors.Join(err, store.Close())
			}
			// What an earlier Reel's reading left is stopped beside the page, which does not wait for it.
			swept := make(chan struct{})
			go func() {
				defer close(swept)
				if issues == nil || !begun(ctx, work) {
					return
				}
				if err := issues.SweepIssues(ctx); err != nil {
					log.Warn("what an earlier reading of an issue left is not removed", "error", err)
				}
			}()
			led := make(chan struct{})
			go func() {
				defer close(led)
				if leading != nil && begun(ctx, work) {
					leading.run(ctx)
				}
			}()
			// The context ends before this is called. The stages that run are stopped and their
			// results written, which takes as long as they need within the leader's own limits, and
			// only then are the interface and the database closed.
			return starting(handler, work), func() error {
				if switching != nil {
					_ = switching.Close()
				}
				<-led
				if issues != nil {
					issues.CloseIssues()
				}
				<-swept
				return errors.Join(closer(), store.Close())
			}, nil
		},
		Ready: func(origin string) {
			if o.parent != nil {
				opening.Go(func() { underParent(ctx, o, said, switching, records, carried, compare, work, origin, stdout, stderr) })
				return
			}
			fmt.Fprintf(stdout, "Reel serves %s\n", origin)
			// A build that got this far opened the records. Beside the daemon, which goes on.
			if o.program != "" {
				opening.Go(func() {
					if err := keepLastGood(o.data, o.program); err != nil {
						log.Warn("no copy of this program is kept", "error", err)
					}
				})
			}
			opening.Go(func() { openOwn(ctx, o, stdout, stderr) })
		},
	})
}

// openOwn opens the page of the daemon this process is, unless the browser is to be left alone. It is
// asked over the socket, as a second serve asks.
func openOwn(ctx context.Context, o options, stdout, stderr io.Writer) {
	if o.noOpen {
		fmt.Fprintln(stdout, "Run `reel serve` again to open it.")
		return
	}
	link, err := daemon.Connect(o.data).Open(ctx)
	if err == nil {
		err = openPage(link, stdout)
	}
	if err != nil {
		fmt.Fprintf(stderr, "reel: %v\n", err)
	}
}

// begun waits for the word to begin; false when the daemon stops first.
func begun(ctx context.Context, work <-chan struct{}) bool {
	select {
	case <-work:
		return ctx.Err() == nil
	case <-ctx.Done():
		return false
	}
}

// starting answers every request with "starting" until the build may begin, so that a page that
// reconnects does nothing before the switch is confirmed.
func starting(next http.Handler, work <-chan struct{}) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-work:
			next.ServeHTTP(w, r)
		default:
			http.Error(w, "Reel is starting. Load the page again in a moment.", http.StatusServiceUnavailable)
		}
	})
}

// heed reads the parent from the first moment on. Its end, whenever it comes, ends this build: by
// itself, or by force where that takes too long.
func heed(ctx context.Context, cancel context.CancelFunc, parent *local.Parent, said chan<- local.Message) {
	for m := range parent.Said {
		if m.Say == local.SayStop {
			cancel()
			continue
		}
		select {
		case said <- m:
		case <-ctx.Done():
		}
	}
	endSoon(cancel)
}

// endSoon ends this build once who started it is gone: by itself, or by force where that takes too
// long.
func endSoon(cancel context.CancelFunc) {
	time.AfterFunc(stopGrace, func() { os.Exit(1) })
	cancel()
}

// stopWhenIdle answers a follower: what is under way, with the gate left as it was, else the gate
// stays shut and the daemon ends.
func stopWhenIdle(ctx context.Context, engine *nodes.Engine, cancel context.CancelFunc) ([]string, error) {
	// A follower that hangs up must not leave next shut and running.
	in, err := engine.CloseIfIdle(context.WithoutCancel(ctx), stoppingGate)
	if err != nil {
		engine.Reopen()
		return nil, err
	}
	if len(in) > 0 {
		return named(in), nil
	}
	cancel()
	return nil, nil
}

// underParent says that the build is ready and then does what the parent says until the daemon ends.
func underParent(ctx context.Context, o options, said <-chan local.Message, switching *switcher,
	records *sqlite.Store, carry *machine, compare func(), work chan struct{}, origin string, stdout, stderr io.Writer) {
	ready := local.Message{Say: local.SayReady}
	if err := records.Read(ctx, func(tx nodes.Tx) (err error) { ready.Event, err = tx.LastEvent(); return err }); err != nil {
		ready.Unfit = "its journal cannot be read: " + err.Error()
	}
	if carry != nil {
		if err := carry.sandbox.Check(ctx); err != nil {
			ready.Unfit = "the sandbox does not work: " + err.Error()
		}
	}
	// Taken before "work", so nothing of the person's is in it. Without it the parent only does not go back by itself.
	if o.parent.Switching {
		var err error
		if ready.Settled, err = sqlite.Settled(ctx, o.data); err != nil {
			fmt.Fprintf(stderr, "reel: the records cannot be compared later, so Reel does not put them back by itself: %v\n", err)
		}
	}
	if err := o.parent.Send(ready); err != nil {
		fmt.Fprintf(stderr, "reel: the parent cannot be told: %v\n", err)
	}
	worked := false
	var opened sync.WaitGroup
	defer opened.Wait()
	for {
		select {
		case m := <-said:
			switch {
			case m.Say == local.SayWork && !worked:
				worked = true
				compare()
				switching.engine.Reopen()
				close(work)
				fmt.Fprintf(stdout, "Reel serves %s\n", origin)
				opened.Go(func() { openOwn(ctx, o, stdout, stderr) })
			case m.Say == local.SayNo:
				switching.refused(m.Why)
			}
		case <-ctx.Done():
			return
		}
	}
}

// stableOf is what next's page says of the stable that answered.
func stableOf(about daemon.About) settings.Stable {
	return settings.Stable{Runs: true, Build: about.Build, Version: about.Version, Release: about.Release, Address: about.Address}
}
