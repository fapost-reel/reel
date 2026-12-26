package ship

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"testing"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/forge"
)

func TestAPullRequestIsAskedOnlyWhereItIs(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	commit := "0123456789012345678901234567890123456789"
	pull := artifacts.PullRequestContent{URL: "https://github.com/owner/name/pull/3", Number: 3, Branch: branch, Commit: commit}

	for _, origin := range []string{"git@github.com:owner/name.git", "https://github.com/Owner/NAME"} {
		w := newWorld(t)
		git(t, w.person, "remote", "set-url", "origin", origin)
		w.forge.stands = forge.State{Head: commit, Passed: 2}
		before := dotGit(t, w)
		got, err := w.ship.State(ctx, w.person, "", pull, nil)
		if err != nil || !reflect.DeepEqual(got, w.forge.stands) {
			t.Errorf("%s: %+v %v", origin, got, err)
		}
		if err := w.ship.Merge(ctx, w.person, "bob", pull, nil); err != nil {
			t.Errorf("%s: %v", origin, err)
		}
		if len(w.forge.outbox) != 2 || w.forge.outbox[1][:6] != "merge " || !slices.Equal(w.forge.asked, []string{"ada", "bob"}) {
			t.Errorf("%s: %q as %q", origin, w.forge.outbox, w.forge.asked)
		}
		unchanged(t, w, before)
	}

	for name, c := range map[string]struct {
		origin string
		pull   func(*artifacts.PullRequestContent)
	}{
		"another owner":      {origin: "https://github.com/other/name"},
		"another repository": {origin: "https://github.com/owner/other"},
		"another forge":      {origin: "https://gitlab.com/owner/name"},
		"no origin":          {},
		"a branch alone": {origin: "https://github.com/owner/name", pull: func(p *artifacts.PullRequestContent) {
			p.URL, p.Number = "", 0
		}},
		"an address of another host": {origin: "https://github.com/owner/name", pull: func(p *artifacts.PullRequestContent) {
			p.URL = "https://example.com/owner/name/pull/3"
		}},
	} {
		w := newWorld(t)
		if c.origin == "" {
			git(t, w.person, "remote", "remove", "origin")
		} else {
			git(t, w.person, "remote", "set-url", "origin", c.origin)
		}
		asked := pull
		if c.pull != nil {
			c.pull(&asked)
		}
		if _, err := w.ship.State(ctx, w.person, "", asked, nil); err == nil {
			t.Errorf("%s: state", name)
		}
		if err := w.ship.Merge(ctx, w.person, "", asked, nil); err == nil || errors.Is(err, forge.ErrUnknown) {
			t.Errorf("%s: merge %v", name, err)
		}
		if len(w.forge.outbox) != 0 {
			t.Errorf("%s: asked %q", name, w.forge.outbox)
		}
	}
}
