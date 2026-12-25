package claudecode

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"golang.org/x/sys/unix"

	"github.com/fapost-reel/reel/domain/workspace"
)

// built is the build cache of goCache, and who fills it.
var built struct {
	sync.Once
	filled bool
}

// goCache is a build cache that holds the packages of Go itself the projects of these tests import. The
// first test to ask fills it from nothing, by a check of a small module in the real sandbox, as the first
// check of a run does; that check has to pass. It holds no result of a test, as no cache of a check does.
func goCache(t *testing.T) string {
	t.Helper()
	cache := filepath.Join(builtDir, "gocache")
	built.Do(func() {
		f := checkingCold(t, "go", goModule(t, "\t_ \"embed\"\n\t_ \"net\"\n\t_ \"os/exec\"\n", ""), "")
		f.runtime.Sandbox = &copying{Sandbox: f.runtime.Sandbox, to: cache}
		verdict(t, f, "go: tests (go test): pass", "passed")
		built.filled = true
	})
	if !built.filled {
		t.Fatal("a check of a Go module with an empty build cache did not pass")
	}
	return cache
}

// copying is the real sandbox that takes a copy of the build cache after each command, before the
// attempt removes its own.
type copying struct {
	workspace.Sandbox
	to, from string
}

func (k *copying) Start(ctx context.Context, l workspace.Limits, c workspace.Command) (workspace.Process, error) {
	k.from = filepath.Join(l.State, "gocache")
	return k.Sandbox.Start(ctx, l, c)
}

func (k *copying) Stop(ctx context.Context, attempt string) error {
	err := k.Sandbox.Stop(ctx, attempt)
	if _, gone := os.Lstat(k.from); err != nil || gone != nil {
		return err
	}
	return errors.Join(os.RemoveAll(k.to), unix.Clonefile(k.from, k.to, 0))
}

// warmed is the real sandbox where the first check of an attempt finds goCache's copy in place of an
// empty build cache: what these tests are about is not how Go builds its own packages.
type warmed struct {
	workspace.Sandbox
	cache string
}

func (w warmed) Start(ctx context.Context, l workspace.Limits, c workspace.Command) (workspace.Process, error) {
	cache := filepath.Join(l.State, "gocache")
	if _, err := os.Lstat(cache); errors.Is(err, fs.ErrNotExist) && c.Path == "/bin/zsh" {
		if err := unix.Clonefile(w.cache, cache, 0); err != nil {
			return nil, fmt.Errorf("a warm build cache: %w", err)
		}
	}
	return w.Sandbox.Start(ctx, l, c)
}
