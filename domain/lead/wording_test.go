package lead_test

import (
	"reflect"
	"slices"
	"strings"
	"testing"
	"testing/synctest"

	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/reach"
)

// What a person wrote is told to the preview, to the ship, to its repeat and to the look at a
// sending that was lost: each makes the same commit from it.
func TestShipIsToldAPersonsWords(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t)
		w.reach(reach.Ask)
		w.agent.do = func(req executors.Request) turn {
			if req.Stage == "ship" && len(w.shipped()) == 1 {
				return turn{result: &executors.Result{Status: executors.Failed, Failure: executors.Failure{Kind: executors.Network, Message: "no"}}}
			}
			return turn{}
		}
		r := w.manual("a")
		stop := w.daemon(w.store)
		defer stop()
		settle()
		words := &executors.Wording{Title: "Mine", Text: "Mine.", Over: other}
		e := w.engine(w.store)
		w.must(e.Reword(w.ctx, r.ID, words))
		_, err := w.leader(w.store).Preview(w.ctx, r.ID)
		w.must(err)
		if got := w.outbox.previews[len(w.outbox.previews)-1].Run.Wording; !reflect.DeepEqual(got, words) {
			t.Errorf("the preview is told %+v", got)
		}
		w.send(r.ID, digest)
		settle()
		w.must(e.Repeat(w.ctx, r.ID))
		settle()
		sent := w.shipped()
		if len(sent) != 2 || !reflect.DeepEqual(sent[0].Run.Wording, words) || !reflect.DeepEqual(sent[1].Run.Wording, words) {
			t.Fatalf("%s %+v", w.state(r.ID), sent)
		}
		// The stages of an agent are told nothing of it.
		for _, req := range w.agent.requests() {
			if req.Stage != "ship" && req.Run.Wording != nil {
				t.Errorf("%s is told", req.Stage)
			}
		}
	})
}

// A commit made from a person's words is the run's only where a pull request was opened then and
// would be now: under a level without one nobody recorded which text the commit holds.
func TestALostSendingWithAPersonsWords(t *testing.T) {
	for name, c := range map[string]struct {
		words bool
		level reach.Level
		asked string
	}{
		"words, a pull request still": {true, reach.PullRequest, strings.Repeat("0", 40)},
		"words, a branch now":         {true, reach.Branch, ""},
		"no words, a branch now":      {false, reach.Branch, strings.Repeat("0", 40)},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				w := newWorld(t)
				w.reach(reach.Ask)
				w.agent.do = lostAt("ship")
				r := w.manual("a")
				l := w.leader(w.store)
				t.Cleanup(run(w, l))
				settle()
				if c.words {
					w.must(w.engine(w.store).Reword(w.ctx, r.ID, &executors.Wording{Title: "Mine", Over: other}))
				}
				w.send(r.ID, digest)
				settle()
				w.reach(c.level)
				look(t, w, l, r.ID)
				if !slices.Equal(w.outbox.sentFor, []string{c.asked}) {
					t.Errorf("asked for %q", w.outbox.sentFor)
				}
			})
		})
	}
}
