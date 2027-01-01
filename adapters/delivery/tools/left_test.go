package tools_test

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/fapost-reel/reel/domain/journal"
	"github.com/fapost-reel/reel/domain/nodes"
)

// The agent is told what the person is: why Reel left the pull request, where it is and what can be done.
func TestWaitingNamesALeftPullRequest(t *testing.T) {
	f := newFixture(t)
	f.must(f.root, "file_tasks", two)
	f.classed("a")
	r, err := f.engine.StartManual(f.ctx, f.project, "a", "abc")
	if err != nil {
		t.Fatal(err)
	}
	const url = "https://example.invalid/pull/7"
	if err := f.store.Write(f.ctx, func(tx nodes.Tx) error {
		r.Status = nodes.RunCompleted
		if err := tx.UpdateRun(r); err != nil {
			return err
		}
		now := time.Now()
		return tx.AppendEvent(journal.Event{Scope: journal.Scope{Project: f.project, Task: "a", Run: r.ID}, Type: nodes.PullOpened,
			Actor: journal.Reel, Reason: url, Version: "t", OccurredAt: now, RecordedAt: now})
	}); err != nil {
		t.Fatal(err)
	}
	if err := f.engine.Pull(f.ctx, r.ID, false, "a check failed"); err != nil {
		t.Fatal(err)
	}
	var waiting struct {
		Count int
		Waits []struct{ Kind, Run, Reason, URL, Do string }
	}
	said := f.must(f.root, "waiting", `{}`)
	if err := json.Unmarshal([]byte(said), &waiting); err != nil || waiting.Count != 1 || len(waiting.Waits) != 1 {
		t.Fatalf("%v %s", err, said)
	}
	if i := waiting.Waits[0]; i.Kind != "left" || i.Run != r.ID || i.URL != url || !strings.HasSuffix(i.Reason, ": a check failed") || !strings.Contains(i.Do, "Check again") {
		t.Errorf("%s", said)
	}
}
