package main

import (
	"os"
	"path/filepath"

	"github.com/fapost-reel/reel/adapters/forge/github"
	claudecode "github.com/fapost-reel/reel/adapters/runtime/claude-code"
	"github.com/fapost-reel/reel/adapters/sandbox/seatbelt"
	"github.com/fapost-reel/reel/adapters/secrets/keychain"
	"github.com/fapost-reel/reel/adapters/trees/apfs"
	"github.com/fapost-reel/reel/domain/executors"
)

// newMachine sets up what carries runs out, for the data directory at data. It returns why there is
// none, on a system that has none.
var newMachine = func(data string) (*machine, string) {
	if real, err := filepath.EvalSymlinks(data); err == nil {
		data = real
	}
	box := seatbelt.New()
	claude := &claudecode.Runtime{Sandbox: box, Secrets: keychain.Store{}, Data: data}
	// Go's modules, so that a node can build and test without the network.
	if home, err := os.UserHomeDir(); err == nil {
		modules := filepath.Join(home, "go", "pkg", "mod")
		if info, err := os.Lstat(modules); err == nil && info.IsDir() {
			claude.Read = []string{modules}
		}
	}
	return &machine{
		runtimes: map[string]executors.Runtime{"claude-code": claude},
		sandbox:  box,
		trees:    apfs.New(filepath.Join(data, "trees"), box),
		forge:    &github.Forge{},
		secrets:  keychain.Store{},
		issues:   claude,
	}, ""
}
