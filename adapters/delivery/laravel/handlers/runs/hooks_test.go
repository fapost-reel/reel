package runs_test

import (
	"strings"
	"testing"

	"github.com/fapost-reel/reel/adapters/delivery/laravel/reeltest"
	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/nodes"
)

type hooksStop struct {
	Need, Node string
	Stop       int64
	Hooks      []struct{ Gate, Path string }
}

func shownScripts(e *reeltest.Env, r nodes.Run) (w *hooksStop) {
	e.Helper()
	e.Get(path(e, r)).Prop(e, "waiting", &w)
	return w
}

// A stop at a script names what refused, and a person sets it aside from there with a reason.
func TestAScriptIsSetAsideFromThePage(t *testing.T) {
	t.Parallel()
	e, r := routed(t, "T1", "")
	done(e, r.ID, "")
	done(e, r.ID, "")
	done(e, r.ID, "result: passed")
	e.Finish(e.Claim(r.ID).ID, artifacts.Refusal, []byte("---\nresult: failed\nchecks: blocked\n---\n\n## Checks run by Reel\n\n"+
		"hooks.consolidate: a.sh: blocked (does not exist)\nhooks.consolidate: b.sh: blocked (does not exist)\n"))
	serveWith(e, &machine{e: e})
	w := shownScripts(e, r)
	if w == nil || w.Need != "hooks" || len(w.Hooks) != 2 || w.Hooks[0].Gate != "consolidate" || w.Hooks[0].Path != "a.sh" {
		t.Fatalf("%+v", w)
	}
	waive := func(script, reason string) string {
		return refusal(e, e.Post(path(e, r), path(e, r)+"/waive", body(map[string]any{
			"node": w.Node, "stop": w.Stop, "gate": "consolidate", "path": script, "reason": reason,
		})), "action")
	}
	for name, try := range map[string]struct{ path, reason, says string }{
		"blank reason":   {"a.sh", " ", "reason"},
		"too long":       {"a.sh", strings.Repeat("x", 6000), "1000 characters"},
		"another script": {"z.sh", "no", "z.sh"},
	} {
		if said := waive(try.path, try.reason); !strings.Contains(said, try.says) {
			t.Errorf("%s: %q", name, said)
		}
	}
	if said := waive("a.sh", "today"); said != "" || decisions(e, r.ID, "waive") != 1 {
		t.Fatalf("%q", said)
	}
	// The one set aside is offered no more.
	if w = shownScripts(e, r); len(w.Hooks) != 1 || w.Hooks[0].Path != "b.sh" {
		t.Errorf("%+v", w)
	}
}
