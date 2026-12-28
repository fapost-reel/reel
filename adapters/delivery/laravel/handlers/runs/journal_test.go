package runs_test

import (
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/external"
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

// A record of a message to the team is shown as a sentence: its draft and the ids of people stay out of the journal
// of the page.
func TestTheJournalSaysWhatWasToldTheTeam(t *testing.T) {
	c := newChannelled(t)
	c.asks("The secret plan of the draft")
	c.say(external.MessageSending, external.MessageRecord{Moment: external.MomentOpened, Text: "The secret plan of the draft"})
	c.say(external.MessageUnknown, external.MessageRecord{Moment: external.MomentOpened, Why: "Slack did not answer", Looked: true})
	c.say(external.ChannelHeard, external.MessageRecord{Heard: &external.Heard{Reactions: []external.Reaction{{Name: "eyes", Count: 2}}, Replies: 3}})
	c.say(external.ChannelUnread, external.MessageRecord{Why: "you are not in this channel"})
	var j toldJournal
	c.Get(c.at).Prop(t, "journal", &j)
	said := map[string]string{}
	for _, e := range j.Events {
		if strings.HasPrefix(e.Type, external.ChannelEvents) {
			said[e.Type] += e.Reason + "|"
		}
	}
	want := map[string]string{
		external.MessageAsks:    "review request to #backend|",
		external.MessageSending: "review request to #backend|",
		external.MessageUnknown: "review request to #backend, not found in the channel: Slack did not answer|",
		external.ChannelHeard:   "replies: 3, reactions: 2|",
		external.ChannelUnread:  "you are not in this channel|",
	}
	if !maps.Equal(said, want) {
		t.Errorf("%q", said)
	}
}
