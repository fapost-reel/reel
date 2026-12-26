package ship

import (
	"context"
	"slices"
	"strings"
	"testing"
)

// The branch is chosen when a run starts and every try sends under it, so that a repeat finds what
// the first one left. A run that started before has none and keeps the name Reel gave then.
func TestAStartedRunKeepsItsBranch(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct{ chosen, sent string }{
		"the run's branch":  {"task/add-thing", "task/add-thing"},
		"a run from before": {"", branch},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			w := newWorld(t)
			req := w.simple()
			req.Run.Branch = c.chosen
			shown, err := w.ship.Preview(context.Background(), req)
			if err != nil || shown.Branch != c.sent {
				t.Fatalf("shown %q, %v", shown.Branch, err)
			}
			for range 2 {
				result, _ := run(t, w.ship, req)
				if pr := completed(t, result); pr.Branch != c.sent {
					t.Errorf("sent under %q", pr.Branch)
				}
			}
			heads := git(t, w.origin, "for-each-ref", "--format=%(refname)", "refs/heads/")
			if len(w.forge.opened) != 1 || w.forge.opened[0].Head != c.sent || !slices.Contains(strings.Fields(heads), "refs/heads/"+c.sent) {
				t.Errorf("%d pull requests, branches %q", len(w.forge.opened), heads)
			}
		})
	}
}

func TestTheDefaultBranchIsTheForges(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	if got, err := w.ship.DefaultBranch(context.Background(), w.person, ""); err != nil || got != "main" {
		t.Errorf("%q, %v", got, err)
	}
	w.forge.accounts = []string{"ada", "bob"}
	if _, err := w.ship.DefaultBranch(context.Background(), w.person, ""); err == nil {
		t.Error("answered with no account chosen")
	}
}

// Whether checks run is asked of the repository of origin, as the project's account and for its
// default branch.
func TestWhetherChecksRunIsAskedOfTheForge(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	got, err := w.ship.ChecksRun(context.Background(), w.person, "")
	if err != nil || !got.Seen || !slices.Contains(w.forge.outbox, "checks owner/name ada main") {
		t.Errorf("%+v %v, asked %q", got, err, w.forge.outbox)
	}
	w.forge.accounts = []string{"ada", "bob"}
	if _, err := w.ship.ChecksRun(context.Background(), w.person, ""); err == nil {
		t.Error("answered with no account chosen")
	}
}
