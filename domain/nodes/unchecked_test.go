package nodes_test

import (
	"testing"

	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/process"
)

// A verification in which Reel checked nothing is held to the records as a passed one is.
func TestAnUncheckedVerificationAsksTheRecords(t *testing.T) {
	t.Parallel()
	h := newHarness(t, nodes.Stops)
	r := h.started(nodes.Stops, process.T1, "")
	h.until("implement")
	h.send(changing(1, ""))
	h.must(h.store.Write(h.ctx, func(tx nodes.Tx) error {
		f := nodes.Finding{ID: "F9", Severity: "P1", Status: nodes.FindingOpen, Where: "a.go:1", Summary: "one"}
		f.Project, f.Task, f.Run = r.Project, r.Task, r.ID
		return tx.AppendFinding(f)
	}))
	h.send(checked("none", "passed", "python: checks: skip (left to you)"))
	h.waitsUnready("F9")
}

// One the agent failed goes back to be repaired, as after checks that passed.
func TestAnUncheckedVerificationTheAgentFailedIsRepaired(t *testing.T) {
	t.Parallel()
	h := newHarness(t, nodes.Off)
	h.verifying(nodes.Off)
	h.send(checked("none", "failed", "python: checks: skip (left to you)"))
	h.goTo("implement")
}
