package main

import (
	"path/filepath"
	"testing"

	"github.com/fapost-reel/reel/adapters/sandbox/seatbelt"
	"github.com/fapost-reel/reel/adapters/trees/apfs"
	"github.com/fapost-reel/reel/domain/workspace"
)

// The same chain where Reel runs: the checkout is checked and restored by git inside Seatbelt.
func TestARunFromThePageInTheSandbox(t *testing.T) {
	t.Parallel()
	wholeChain(t, func(data string) (workspace.Sandbox, workspace.Trees) {
		box := seatbelt.New()
		return box, apfs.New(filepath.Join(data, "trees"), box)
	})
}
