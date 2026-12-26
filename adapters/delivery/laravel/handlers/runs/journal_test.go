package runs_test

import (
	"slices"
	"testing"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/process"
)

type toldJournal struct {
	Root    string `json:"root"`
	Repairs int    `json:"repairs"`
	Events  []struct {
		Type   string   `json:"type"`
		Reason string   `json:"reason"`
		Failed []string `json:"failed"`
		More   bool     `json:"more"`
		Result string   `json:"result"`
		Checks string   `json:"checks"`
	} `json:"events"`
}

// The page says what a red verification named, which no record of the journal holds: it is read
// from the verification itself, and one that cannot be read leaves the page standing.
func TestTheJournalNamesWhatFailed(t *testing.T) {
	e, r := routed(t, process.T2, process.Lean)
	done(e, r.ID, "")
	changed(e, r.ID, 1)
	for e.Node(r.ID).Stage != "verify" {
		reviewed(e, r.ID, nil)
	}
	e.Finish(e.Claim(r.ID).ID, artifacts.Verification, []byte("---\nresult: failed\nchecks: failed\njudged: 1\n---\n\n## Checks run by Reel\n\n"+
		"go: tests (go test): fail\n\nOutput of go:\n\n    [9 bytes left out]\n    FAIL\tgithub.com/x/y/pkg\t1s\n"+
		"\n## The agent's report\n\n## Judged\n\n- broken | go test | pkg fails\n"))
	run := theRun(e, r.ID)

	named := func(j toldJournal) (failed []string, more bool) {
		for _, event := range j.Events {
			if event.Type == "artifact.published" && event.Reason == "verification" {
				return event.Failed, event.More
			}
			if len(event.Failed) > 0 || event.More {
				t.Errorf("%s names %q", event.Type, event.Failed)
			}
		}
		t.Fatalf("no verification in %+v", j.Events)
		return nil, false
	}
	d := e.Deps()
	e.Serve(d)
	var j toldJournal
	e.Get(path(e, r)).Prop(t, "journal", &j)
	if failed, more := named(j); !slices.Equal(failed, []string{"github.com/x/y/pkg"}) || !more {
		t.Errorf("failed %q, more %v", failed, more)
	}
	if j.Root != run.Tree || j.Root == "" || j.Repairs != nodes.RepairLimit {
		t.Errorf("root %q of %q, repairs %d", j.Root, run.Tree, j.Repairs)
	}

	said := func(j toldJournal) string {
		for _, event := range j.Events {
			if event.Type == "artifact.published" && event.Reason == "verification" {
				return event.Result + ", " + event.Checks
			}
		}
		return ""
	}
	if got := said(j); got != "failed, failed" {
		t.Errorf("the verification says %q", got)
	}

	d.Content = lost{}
	e.Serve(d)
	// A new value: a field left out would keep the one read before.
	j = toldJournal{}
	e.Get(path(e, r)).Prop(t, "journal", &j)
	if failed, _ := named(j); len(failed) != 0 {
		t.Errorf("of a file that is gone: %q", failed)
	}
	if got := said(j); got != ", " {
		t.Errorf("a file that is gone says %q", got)
	}
}
