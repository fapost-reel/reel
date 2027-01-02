package runs_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/forge"
	"github.com/fapost-reel/reel/domain/journal"
	"github.com/fapost-reel/reel/domain/knowledge"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/process/processtest"
	"github.com/fapost-reel/reel/domain/reach"
	"github.com/fapost-reel/reel/domain/settings"
)

const note = ".ai/knowledge/features/a.md"

// putsBack is the keeper of a tree whose one document is note.
type putsBack struct{ nodes.KnowledgeKeeper }

func (putsBack) LeaveOut(_ context.Context, _, _ string, _, written artifacts.ChangeContent, documents []string, judge func(knowledge.Base) error) (artifacts.ChangeContent, error) {
	if len(documents) != 1 || documents[0] != note {
		return written, fmt.Errorf("%w: %q is not among what is sent", nodes.ErrRefused, documents)
	}
	written.Patch = "without it"
	return written, judge(knowledge.Base{})
}

// What is sent is shown line by line, and a document is offered to be left out only where it can be.
func TestTheLinesAreShownAndWhatMayBeLeftOut(t *testing.T) {
	t.Parallel()
	e, m := shipping(t, reach.Ask)
	r := toShip(e, "a")
	hold(e, r.ID)
	address := "/projects/" + e.Project.ID + "/runs/" + r.ID
	m.preview = forge.Preview{Title: "t", Digest: yes, Changes: []forge.FileChange{
		{Path: "a.go", Added: 1, Removed: 2, Lines: "@@ -1 +1 @@\n-<b>\n"},
		{Path: note, Unshown: "It is too long.", AfterChecks: true, Unrelated: true},
	}}
	type change struct {
		Path                string
		Added, Removed      int
		Lines, Unshown      string
		Leavable, Unrelated bool
	}
	ask := func() (shown struct {
		Error   string
		Release bool
		Changes []change
	}) {
		t.Helper()
		page := e.Get(address + "/preview")
		if err := json.Unmarshal([]byte(page.HTML), &shown); err != nil || shown.Changes == nil {
			t.Fatalf("%d %v %s", page.Status, err, page.HTML)
		}
		return shown
	}
	offered := func(want bool) {
		t.Helper()
		got := ask().Changes
		if len(got) != 2 || got[0] != (change{Path: "a.go", Added: 1, Removed: 2, Lines: "@@ -1 +1 @@\n-<b>\n"}) ||
			got[1] != (change{Path: note, Unshown: "It is too long.", Leavable: want, Unrelated: true}) {
			t.Errorf("want offered %v: %+v", want, got)
		}
	}
	offered(false)
	e.Engine.Keeper = putsBack{}
	offered(true)
	source := e.Engine.Source.(*processtest.Source)
	source.Settings = settings.Team{HooksConsolidate: []string{"note.sh"}}
	offered(false)
	source.Settings = settings.Team{}
	offered(true)
	m.noPreview = errors.New("the network is down")
	if got := ask(); got.Error == "" || len(got.Changes) != 0 {
		t.Errorf("%+v", got)
	}
	m.noPreview = nil
	// A release is changed through its notes, so neither way back is offered for it.
	e.Must(e.Engine.Cancel(e.Ctx, r.ID, "no"))
	e.Must(e.Store.Write(e.Ctx, func(tx nodes.Tx) error {
		release, err := tx.Run(r.ID)
		if err != nil {
			return err
		}
		release.ID, release.Release, release.Status, release.Need = "release", true, nodes.RunWaiting, nodes.NeedSend
		return tx.InsertRun(release)
	}))
	address = "/projects/" + e.Project.ID + "/runs/release"
	if !ask().Release {
		t.Error("the page is not told that it is a release")
	}
	offered(false)
}

// Both words are a person's, on the stop their page showed and in the checkout the run began in.
func TestThePersonChangesWhatTheyWereShown(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		path, kind string
		say        map[string]any
		wrong      map[string]any
		// then is where the run stands after it.
		stage  string
		status nodes.RunStatus
	}{
		"leave out": {"/leave-out", "leave_out", map[string]any{"documents": []string{note}}, map[string]any{"documents": []string{"a.go"}}, "ship", nodes.RunWaiting},
		"the change": {"/send-back", "rework", map[string]any{"kind": "change", "words": "The sum is wrong.", "cause": "wrong_result"},
			map[string]any{"kind": "change", "words": " ", "cause": "wrong_result"}, "implement", nodes.RunRunning},
		"the knowledge": {"/send-back", "rework", map[string]any{"kind": "knowledge", "words": "Say less.", "cause": "other"},
			map[string]any{"kind": "verification", "words": "Say less.", "cause": "other"}, "consolidate", nodes.RunRunning},
		"why is not said": {"/send-back", "rework", map[string]any{"kind": "knowledge", "words": "Say less.", "cause": "other"},
			map[string]any{"kind": "knowledge", "words": "Say less."}, "consolidate", nodes.RunRunning},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			e, m := shipping(t, reach.Ask)
			e.Engine.Keeper = putsBack{}
			r := toShip(e, "a")
			hold(e, r.ID)
			address := "/projects/" + e.Project.ID + "/runs/" + r.ID
			waiting := shownWaiting(e, e.Get(address))
			press := func(say map[string]any, more map[string]any) string {
				t.Helper()
				fields := map[string]any{}
				for _, from := range []map[string]any{say, more} {
					for k, v := range from {
						fields[k] = v
					}
				}
				return refusal(e, e.Post(address, address+c.path, body(fields)), "action")
			}
			here := map[string]any{"node": waiting.Node, "stop": waiting.Stop}
			still := func(why, said string) {
				t.Helper()
				if said == "" || decisions(e, r.ID, c.kind) != 0 || e.Node(r.ID).ID != waiting.Node {
					t.Errorf("%s was taken: %q", why, said)
				}
			}
			still("a word with no stop", press(c.say, nil))
			still("a word on another stop", press(c.say, map[string]any{"node": waiting.Node, "stop": waiting.Stop - 1}))
			still("a wrong word", press(c.wrong, here))
			m.noStand = fmt.Errorf("%w: the project folder stands on 9c1e04d", nodes.ErrRefused)
			if said := press(c.say, here); !strings.Contains(said, "9c1e04d") {
				t.Errorf("said %q", said)
			} else {
				still("a word in another checkout", said)
			}
			m.noStand = nil
			if said := press(c.say, here); said != "" {
				t.Fatalf("refused: %s", said)
			}
			e.Must(e.Store.Read(e.Ctx, func(tx nodes.Tx) error {
				list, err := tx.Decisions(r.ID)
				for _, d := range list {
					if d.Kind == c.kind && d.By != journal.Person {
						t.Errorf("decided by %s", d.By)
					}
				}
				r, err = tx.Run(r.ID)
				return err
			}))
			if n := e.Node(r.ID); decisions(e, r.ID, c.kind) != 1 || n.Stage != c.stage || n.ID == waiting.Node || r.Status != c.status {
				t.Errorf("the run is %s at %+v after %d decisions", r.Status, n, decisions(e, r.ID, c.kind))
			}
			// The page that pressed once shows a stop that is gone.
			if said := press(c.say, here); said == "" || decisions(e, r.ID, c.kind) != 1 {
				t.Errorf("a second press: %q", said)
			}
		})
	}
}
