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

	"github.com/fapost-reel/reel/adapters/delivery/acts"
	"github.com/fapost-reel/reel/adapters/delivery/daemon"
	"github.com/fapost-reel/reel/adapters/delivery/laravel"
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

// serve runs the daemon until ctx ends. o.assets replaces the page built into the program.
func serve(ctx context.Context, o options, stdout, stderr io.Writer) error {
	log := slog.New(slog.NewTextHandler(stderr, nil))
	var assets fs.FS
	if o.assets != "" {
		assets = os.DirFS(o.assets)
	}
	var opening sync.WaitGroup
	defer opening.Wait()
	// The tools of an agent stand beside the page, on a socket of their own, with the same actions.
	var forTools http.Handler
	return daemon.Serve(ctx, daemon.Options{
		Dir: o.data, Port: o.port, Log: log,
		Tools: func() http.Handler { return forTools },
		// The database is opened here, where the daemon holds its lock.
		Build: func(ctx context.Context, origin string) (http.Handler, func() error, error) {
			store, err := sqlite.Open(ctx, o.data)
			if err != nil {
				return nil, nil, err
			}
			content := files.New(o.data)
			made := &nodes.Engine{
				Version: buildinfo.Version(), Store: store, Content: content,
				Tasks: jig.Tasks{Now: time.Now}, Source: git.Source{Copies: copies(o.data)}, Now: time.Now,
			}
			// A path that begins with "~/" is the person's own.
			home, _ := os.UserHomeDir()
			deps := laravel.Deps{Store: store, Engine: made, Content: content, Assets: assets, Log: log, Home: home,
				Folders:    folders,
				Repository: git.Source{Copies: copies(o.data)}, Data: o.data}
			var carry *machine
			if _, err := os.Stat(filepath.Join(o.data, daemon.DemoMark)); err == nil {
				deps.NoRuns = "This data directory shows a demo, so no run is started here."
			} else {
				carry, deps.NoRuns = newMachine(o.data)
			}
			if carry != nil && carry.now != nil {
				made.Now = carry.now
			}
			var leading *starter
			if carry != nil {
				leading = newStarter(made, o.data, carry, log)
				// Where a press on a notification leads.
				leading.leader.Page = origin
				deps.Messages = leading.leader
				deps.Machine, deps.Changes, deps.Decisions = leading, leading, leading
				deps.Specs = leading
				deps.Scripts = leading.leader
				deps.Talk, deps.Talks = leading.Talk, leading.leader
				deps.Tokens, deps.DefaultBranch, deps.Words = carry.secrets, leading.leader.Outbox.DefaultBranch, leading.leader.Outbox.Words
			}
			var issues issueReader
			if carry != nil && carry.issues != nil {
				issues, deps.Issues = carry.issues, carry.issues
			}
			// Without a machine to carry runs out, no Keychain is asked either.
			deps.NoTokens, deps.NoChanges, deps.NoDecisions = deps.NoRuns, deps.NoRuns, deps.NoRuns
			deps.NoSpecs = deps.NoRuns
			// Told before any run is led: an open project's checks close these.
			if carry != nil && carry.ports != nil {
				carry.ports.serving(origin)
				deps.Inner = carry.ports.inner
			}
			// One instance for both ways in, or a button and a tool would not see each other.
			deps.Acts = acts.New(made, deps.Machine, deps.NoRuns)
			agents := &tools.Handler{Acts: deps.Acts, Origin: origin, Log: log, CommonDir: git.CommonDir}
			if deps.Specs != nil {
				agents.Specs = deps.Specs.ReadSpecs
			}
			forTools = agents.HTTP()
			handler, closer, err := laravel.Build(ctx, deps, origin)
			if err != nil {
				return nil, nil, errors.Join(err, store.Close())
			}
			// What an earlier Reel's reading left is stopped beside the page, which does not wait for it.
			swept := make(chan struct{})
			go func() {
				defer close(swept)
				if issues == nil {
					return
				}
				if err := issues.SweepIssues(ctx); err != nil {
					log.Warn("what an earlier reading of an issue left is not removed", "error", err)
				}
			}()
			led := make(chan struct{})
			go func() {
				defer close(led)
				if leading != nil {
					leading.run(ctx)
				}
			}()
			// The context ends before this is called. The stages that run are stopped and their
			// results written, which takes as long as they need within the leader's own limits, and
			// only then are the interface and the database closed.
			return handler, func() error {
				<-led
				if issues != nil {
					issues.CloseIssues()
				}
				<-swept
				return errors.Join(closer(), store.Close())
			}, nil
		},
		Ready: func(origin string) {
			fmt.Fprintf(stdout, "Reel serves %s\n", origin)
			if o.noOpen {
				fmt.Fprintln(stdout, "Run `reel serve` again to open it.")
				return
			}
			// Asked over the socket, as a second serve asks. Beside the daemon, which goes on.
			opening.Go(func() {
				link, err := daemon.Connect(o.data).Open(ctx)
				if err == nil {
					err = openPage(link, stdout)
				}
				if err != nil {
					fmt.Fprintf(stderr, "reel: %v\n", err)
				}
			})
		},
	})
}
