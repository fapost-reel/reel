package sqlite

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/fapost-reel/reel/domain/nodes"
)

func TestANodeGetsOneActiveAttempt(t *testing.T) {
	f := newFixture(t)
	node := f.node(f.manual("a").ID)

	// Commands arrive through several connections at once.
	var won atomic.Int32
	var wg sync.WaitGroup
	for range 4 {
		_, engine := engineOn(t, f.dir)
		for range 4 {
			wg.Go(func() {
				_, err := engine.Claim(f.ctx, node.ID)
				switch {
				case err == nil:
					won.Add(1)
				case !errors.Is(err, nodes.ErrRefused):
					t.Error(err)
				}
			})
		}
	}
	wg.Wait()
	if won.Load() != 1 {
		t.Fatalf("%d claims won", won.Load())
	}

	// The store refuses a second one even when nothing asks the rules.
	err := f.store.Write(f.ctx, func(tx nodes.Tx) error {
		return tx.InsertAttempt(nodes.Attempt{ID: "second", Node: node.ID, Number: 2, Status: nodes.AttemptRunning})
	})
	if !errors.Is(err, nodes.ErrRefused) {
		t.Errorf("a second active attempt: %v", err)
	}
}

func TestTheDatabaseIsWhereTheDataDirectorySays(t *testing.T) {
	f := newFixture(t)
	if _, err := os.Stat(filepath.Join(f.dir, "reel.db")); err != nil {
		t.Fatal(err)
	}
	var mode string
	f.must(f.store.db.QueryRowContext(f.ctx, "pragma journal_mode").Scan(&mode))
	if mode != "wal" {
		t.Errorf("journal mode %s", mode)
	}
}

func TestOneDataDirectoryForTheMachine(t *testing.T) {
	dir, err := DefaultDir()
	if err != nil {
		t.Fatal(err)
	}
	if !filepath.IsAbs(dir) || !strings.HasSuffix(filepath.ToSlash(dir), "/Library/Application Support/Reel") {
		t.Errorf("DefaultDir = %q", dir)
	}
}

func TestUnknownAttemptsAreThoseOfTheTree(t *testing.T) {
	f := newFixture(t)
	r := f.manual("a")
	lost := f.claim(r.ID)
	other, err := f.auto("b", 1)
	f.must(err)
	f.claim(other.ID)
	f.must(f.engine.Recover(f.ctx, func(nodes.Run, nodes.Attempt) nodes.Proof { return nodes.Proof{} }))
	f.read(func(tx nodes.Tx) error {
		list, err := tx.UnknownAttempts(r.Project, r.Tree)
		if err == nil && (len(list) != 1 || list[0].ID != lost.ID) {
			t.Errorf("%+v", list)
		}
		return err
	})
}
