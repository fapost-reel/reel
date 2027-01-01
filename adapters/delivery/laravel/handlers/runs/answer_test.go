package runs_test

import (
	"strings"
	"testing"

	"github.com/fapost-reel/reel/adapters/delivery/laravel/reeltest"
	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/nodes"
)

// An action names the stop it was shown: once the run has moved on it is refused, says so and shows
// how things stand now.
func TestAStaleAnswerIsRefused(t *testing.T) {
	t.Parallel()
	e := reeltest.New(t)
	r := e.Start("small-change")
	ask(e, r.ID)
	e.Serve(e.Deps())
	at := path(e, r)

	first := shownWaiting(e, e.Get(at))
	if first == nil || first.Node == "" || first.Stop == 0 {
		t.Fatalf("the stop is not named: %+v", first)
	}
	answer := body(map[string]any{"node": first.Node, "stop": first.Stop, "answers": []map[string]string{{"id": "q1", "choice": "long"}}})
	page := e.Post(at, at+"/answer", answer)
	if said := refusal(e, page, "action"); said != "" || decisions(e, r.ID, "answer") != 1 {
		t.Fatalf("the answer: %q, %d decisions", said, decisions(e, r.ID, "answer"))
	}

	// The same again, from a page that has not moved.
	page = e.Post(at, at+"/answer", answer)
	if said := refusal(e, page, "action"); !strings.Contains(said, "moved on") || decisions(e, r.ID, "answer") != 1 {
		t.Errorf("a second answer: %q, %d decisions", said, decisions(e, r.ID, "answer"))
	}
	if w := shownWaiting(e, page); w != nil {
		t.Errorf("the page still waits: %+v", w)
	}
	// Long answers do not cost the refusal its way back.
	e.CookiesFit()
	page = e.Post(at, at+"/answer", body(map[string]any{"node": first.Node, "stop": first.Stop,
		"answers": []map[string]string{{"id": "q1", "choice": strings.Repeat("a", 5000)}}}))
	if said := refusal(e, page, "action"); !strings.Contains(said, "moved on") {
		t.Errorf("a long second answer: %q", said)
	}
	// "Close" of the answered question must not cancel the run that works now.
	page = e.Post(at, at+"/cancel", body(map[string]any{"node": first.Node, "stop": first.Stop}))
	if said := refusal(e, page, "action"); !strings.Contains(said, "moved on") || allRuns(e)[0].Status != nodes.RunRunning {
		t.Errorf("a stale close: %q, the run is %s", said, allRuns(e)[0].Status)
	}

	// The next stop is of a new node of the stage with no other output: a later "Repeat" is told apart.
	fail(e, r.ID, executors.Configuration)
	stopped := shownWaiting(e, e.Get(at))
	repeat := body(map[string]any{"node": stopped.Node, "stop": stopped.Stop})
	if said := refusal(e, e.Post(at, at+"/repeat", repeat), "action"); said != "" {
		t.Fatalf("repeat: %q", said)
	}
	fail(e, r.ID, executors.Configuration)
	again := shownWaiting(e, e.Get(at))
	if again.Node == stopped.Node || again.Stop == stopped.Stop {
		t.Fatalf("the two stops: %+v and %+v", stopped, again)
	}
	page = e.Post(at, at+"/repeat", repeat)
	if said := refusal(e, page, "action"); !strings.Contains(said, "moved on") || decisions(e, r.ID, "retry") != 1 {
		t.Errorf("a stale repeat: %q, %d retries", said, decisions(e, r.ID, "retry"))
	}
	if w := shownWaiting(e, page); w == nil || w.Stop != again.Stop {
		t.Errorf("the page shows %+v", w)
	}
	// An action that does not fit the stop is the engine's to refuse.
	page = e.Post(at, at+"/rework", body(map[string]any{"node": again.Node, "stop": again.Stop}))
	if said := refusal(e, page, "action"); !strings.Contains(said, "why it is sent back") {
		t.Errorf("rework with no cause: %q", said)
	}
	page = e.Post(at, at+"/rework", body(map[string]any{"node": again.Node, "stop": again.Stop, "cause": "other"}))
	if said := refusal(e, page, "action"); !strings.Contains(said, "does not wait") {
		t.Errorf("rework of an access stop: %q", said)
	}
}
