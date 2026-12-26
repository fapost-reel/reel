package main

import (
	"log/slog"
	"testing"

	claudecode "github.com/fapost-reel/reel/adapters/runtime/claude-code"
	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/nodes"
)

// The leader asks the runtime that starts the checks: it knows where they find their programs.
func TestTheLeaderIsGivenWhoFindsPrograms(t *testing.T) {
	t.Parallel()
	claude := &claudecode.Runtime{}
	s := newStarter(&nodes.Engine{}, t.TempDir(), &machine{runtimes: map[string]executors.Runtime{"claude-code": claude}}, slog.Default())
	if s.leader.Programs != claude {
		t.Errorf("programs are asked of %T", s.leader.Programs)
	}
}
