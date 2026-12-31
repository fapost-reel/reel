package runs_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/fapost-reel/reel/adapters/delivery/laravel/handlers/runs"
	"github.com/fapost-reel/reel/adapters/delivery/laravel/reeltest"
	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/process"
)

// A stop for what could not be proven tells the page what, and the journal that it is not proven.
func TestTheStopSaysWhatIsNotProven(t *testing.T) {
	e, r := routed(t, process.T2, process.Lean)
	namedSpec(e, r)
	changed(e, r.ID, 1)
	for e.Node(r.ID).Stage != "verify" {
		reviewed(e, r.ID, nil)
	}
	e.Finish(e.Claim(r.ID).ID, artifacts.Verification, []byte("---\nresult: unproven\njudged: 1\n---\n\n## Judged\n\n- unproven | the page | no browser here\n"))
	e.Serve(e.Deps())

	var waiting runs.Waiting
	var j toldJournal
	e.Get(path(e, r)).Prop(t, "waiting", &waiting)
	e.Get(path(e, r)).Prop(t, "journal", &j)
	if want := []runs.Unproven{{What: "the page", Why: "no browser here"}}; !slices.Equal(waiting.Unproven, want) || waiting.Ports {
		t.Errorf("%+v", waiting)
	}
	results := []string{}
	for _, event := range j.Events {
		if event.Result != "" {
			results = append(results, event.Result)
		}
	}
	if !slices.Equal(results, []string{"unproven"}) {
		t.Errorf("the journal says %q", results)
	}
}

// A criterion is accepted by a press of its own, and the page then says so.
func TestACriterionIsAcceptedByAPress(t *testing.T) {
	e, r := routed(t, process.T2, process.Lean)
	namedSpec(e, r)
	changed(e, r.ID, 1)
	for e.Node(r.ID).Stage != "verify" {
		reviewed(e, r.ID, nil)
	}
	e.Finish(e.Claim(r.ID).ID, artifacts.Verification, []byte("---\nresult: unproven\njudged: 2\n---\n\n## Judged\n\n- unproven | AC-01 | no browser here\n- unproven | AC-02 | no port here\n"))
	e.Serve(e.Deps())

	var waiting runs.Waiting
	e.Get(path(e, r)).Prop(t, "waiting", &waiting)
	accept := func(what, remark string) string {
		return refusal(e, e.Post(path(e, r), path(e, r)+"/criterion", body(map[string]any{
			"node": waiting.Node, "stop": waiting.Stop, "what": what, "remark": remark,
		})), "action")
	}
	if said := accept("AC-01", strings.Repeat("x", 1001)); !strings.Contains(said, "1000 characters") {
		t.Errorf("too long: %q", said)
	}
	if said := accept("AC-01", ""); said != "" || decisions(e, r.ID, "criterion") != 1 {
		t.Fatalf("%q", said)
	}
	e.Get(path(e, r)).Prop(t, "waiting", &waiting)
	want := []runs.Unproven{
		{What: "AC-01", Why: "no browser here", Accepted: true, Words: "Proven well enough for me, I accept it."},
		{What: "AC-02", Why: "no port here"},
	}
	if !slices.Equal(waiting.Unproven, want) {
		t.Errorf("%+v", waiting.Unproven)
	}
}

// The page lists what was accepted beside the draft, ticked where its text names it, and what the person
// sends back is what is taken back: a confirmation that says nothing of it is refused.
func TestTheDraftListsWhatWasAcceptedAndThePersonDecides(t *testing.T) {
	type listed struct {
		What, Words string
		Named       bool
	}
	type draft struct {
		Draft *struct {
			Digest   string
			Accepted []listed
		}
	}
	const words = "Proven well enough for me, I accept it."
	for name, c := range map[string]struct {
		takeBack []string
		records  int
	}{"all kept": {[]string{}, 2}, "one taken back": {[]string{"AC-01"}, 3}} {
		t.Run(name, func(t *testing.T) {
			e, r := routed(t, process.T2, process.Lean)
			e.Engine.Talking = func(string) bool { return false }
			namedSpec(e, r)
			changed(e, r.ID, 1)
			for e.Node(r.ID).Stage != "verify" {
				reviewed(e, r.ID, nil)
			}
			e.Finish(e.Claim(r.ID).ID, artifacts.Verification, []byte("---\nresult: unproven\njudged: 3\n---\n\n## Judged\n\n- unproven | the page | no browser here\n- unproven | AC-01 | no browser here\n- unproven | AC-02 | no port here\n"))
			serveTalks(e, &machine{e: e}, &talked{})
			at, verify := path(e, r), e.Node(r.ID).ID
			shown := func() (got draft) {
				e.Get(at).Prop(e, "talk", &got)
				if got.Draft == nil {
					t.Fatal("no draft waits")
				}
				return got
			}

			talk(e, r.ID, verify, "talk-one", nodes.TalkDrafted, "Look again.")
			none := shown().Draft
			if none.Accepted == nil || len(none.Accepted) != 0 {
				t.Errorf("with nothing accepted: %#v", none.Accepted)
			}
			if said := refusal(e, e.Post(at, at+"/talk/drop", body(map[string]any{"draft": none.Digest})), "action"); said != "" {
				t.Fatal(said)
			}
			for _, what := range []string{"AC-01", "AC-02"} {
				var waiting runs.Waiting
				e.Get(at).Prop(t, "waiting", &waiting)
				if said := refusal(e, e.Post(at, at+"/criterion", body(map[string]any{
					"node": waiting.Node, "stop": waiting.Stop, "what": what,
				})), "action"); said != "" {
					t.Fatal(said)
				}
			}
			const text = "AC-02 is not needed, so withdraw it."
			talk(e, r.ID, verify, "talk-two", nodes.TalkDrafted, text)
			got := shown().Draft
			want := []listed{{"AC-01", words, false}, {"AC-02", words, true}}
			if !slices.Equal(got.Accepted, want) {
				t.Errorf("listed %+v", got.Accepted)
			}
			sent := map[string]any{"draft": got.Digest, "text": text}
			if said := refusal(e, e.Post(at, at+"/talk/confirm", body(sent)), "action"); !strings.Contains(said, "load the page again") {
				t.Errorf("without a list: %q", said)
			}
			sent["take_back"] = c.takeBack
			if said := refusal(e, e.Post(at, at+"/talk/confirm", body(sent)), "action"); said != "" {
				t.Fatal(said)
			}
			if got := decisions(e, r.ID, "criterion"); got != c.records {
				t.Errorf("%d records", got)
			}
		})
	}
}

// namedSpec writes a specification that names what the verification of these tests leaves open.
func namedSpec(e *reeltest.Env, r nodes.Run) {
	e.Finish(e.Claim(r.ID).ID, artifacts.Specification, []byte("# Spec\n\n## Acceptance criteria\n\n- the page\n- AC-01: the list\n- AC-02: the sum\n"))
}
