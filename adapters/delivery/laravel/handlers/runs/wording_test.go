package runs_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/fapost-reel/reel/domain/forge"
	"github.com/fapost-reel/reel/domain/reach"
)

// A person's words are kept for the stop the page showed and answered with what would be sent now.
// They are no yes.
func TestThePersonsWords(t *testing.T) {
	t.Parallel()
	e, m := shipping(t, reach.Ask)
	r := toShip(e, "a")
	hold(e, r.ID)
	address := "/projects/" + e.Project.ID + "/runs/" + r.ID
	m.preview = forge.Preview{Title: "Mine", Body: "body", Digest: yes, Own: strings.Repeat("c", 64), Reworded: true,
		Words: forge.PullText{Title: "Mine", Text: "Mine."}}
	waiting := shownWaiting(e, e.Get(address))
	write := func(fields map[string]any) map[string]any {
		t.Helper()
		page := e.Post(address, address+"/wording", body(fields))
		var shown map[string]any
		if err := json.Unmarshal([]byte(page.HTML), &shown); err != nil {
			t.Fatalf("%d %s", page.Status, page.HTML)
		}
		return shown
	}
	said := func(title string) map[string]any {
		return map[string]any{"node": waiting.Node, "stop": waiting.Stop, "title": title, "text": "Mine.", "over": strings.Repeat("c", 64)}
	}
	for name, fields := range map[string]map[string]any{
		"no stop":      {"title": "Mine", "over": strings.Repeat("c", 64)},
		"another stop": {"node": waiting.Node, "stop": waiting.Stop - 1, "title": "Mine", "over": strings.Repeat("c", 64)},
		"no title":     said(" "),
	} {
		if got := write(fields); got["error"] == "" || decisions(e, r.ID, "wording") != 0 {
			t.Errorf("%s was taken: %v", name, got)
		}
	}
	got := write(said("Mine"))
	words, _ := got["words"].(map[string]any)
	if got["error"] != "" || got["digest"] != yes || got["reworded"] != true || got["own"] != strings.Repeat("c", 64) || words["title"] != "Mine" || words["text"] != "Mine." {
		t.Errorf("%v", got)
	}
	if kept, err := e.Engine.WordingOf(e.Ctx, r.ID); err != nil || kept == nil || kept.Title != "Mine" {
		t.Errorf("%+v %v", kept, err)
	}
	if got := write(map[string]any{"node": waiting.Node, "stop": waiting.Stop, "own": true}); got["error"] != "" {
		t.Errorf("%v", got)
	}
	if kept, err := e.Engine.WordingOf(e.Ctx, r.ID); err != nil || kept != nil {
		t.Errorf("still %+v %v", kept, err)
	}
	if decisions(e, r.ID, "send") != 0 {
		t.Error("taken for a yes")
	}
}
