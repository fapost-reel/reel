// Command reel runs Reel: the daemon that serves the interface, and the commands that talk to it.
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
	"sync/atomic"
	"syscall"
	"time"

	"github.com/fapost-reel/reel/adapters/delivery/daemon"
	"github.com/fapost-reel/reel/adapters/delivery/laravel"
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

// serve runs the daemon until ctx ends. assetsDir replaces the page built into the program.
func serve(ctx context.Context, dir string, port int, assetsDir string, stdout, stderr io.Writer) error {
	log := slog.New(slog.NewTextHandler(stderr, nil))
	var assets fs.FS
	if assetsDir != "" {
		assets = os.DirFS(assetsDir)
	}
	// The engine is made under the daemon's lock, after the commands are.
	var engine atomic.Pointer[nodes.Engine]
	return daemon.Serve(ctx, daemon.Options{
		Dir: dir, Port: port, Log: log,
		Control: commands(&engine),
		// The database is opened here, where the daemon holds its lock.
		Build: func(ctx context.Context, origin string) (http.Handler, func() error, error) {
			store, err := sqlite.Open(ctx, dir)
			if err != nil {
				return nil, nil, err
			}
			content := files.New(dir)
			made := &nodes.Engine{
				Version: buildinfo.Version(), Store: store, Content: content,
				Tasks: jig.Tasks{Now: time.Now}, Source: git.Source{}, Now: time.Now,
			}
			handler, closer, err := laravel.Build(ctx, laravel.Deps{Store: store, Engine: made, Content: content, Assets: assets, Log: log}, origin)
			if err != nil {
				return nil, nil, errors.Join(err, store.Close())
			}
			engine.Store(made)
			return handler, func() error { return errors.Join(closer(), store.Close()) }, nil
		},
		Ready: func(origin string) {
			fmt.Fprintf(stdout, "Reel serves %s\nRun `reel open` to open it.\n", origin)
		},
	})
}
