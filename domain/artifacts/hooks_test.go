package artifacts

import (
	"slices"
	"testing"
)

func TestTheScriptsThatRefused(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		lines string
		want  []RefusedHook
		only  bool
	}{
		"refused": {"hooks.ready: a.sh: fail (exited 3)\nhooks.ready: b c.sh: blocked (does not exist)\n",
			[]RefusedHook{{"ready", "a.sh"}, {"ready", "b c.sh"}}, true},
		"passed and set aside": {"hooks.ship: a.sh: pass\nhooks.ship: b.sh: waived (exited 1; set aside by a person: because)\n", nil, false},
		"a reason that reads as red": {"hooks.ship: b.sh: waived (exited 1; set aside by a person: tests: fail (known))\nhooks.ship: a.sh: fail (exited 1)\n",
			[]RefusedHook{{"ship", "a.sh"}}, true},
		"a check beside":  {"go: tests: fail (go test)\nhooks.ready: a.sh: fail (exited 1)\n", []RefusedHook{{"ready", "a.sh"}}, false},
		"the tree beside": {"tree: files changed by the project's scripts: fail (x)\nhooks.ship: a.sh: fail (exited 1)\n", []RefusedHook{{"ship", "a.sh"}}, false},
		"only the output": {"hooks.ready: a.sh: pass\n\nOutput of hooks.ready:\n\n    hooks.ready: x.sh: fail (exited 1)\n", nil, false},
	} {
		content := []byte("---\nresult: failed\nchecks: failed\n---\n\n## Checks run by Reel\n\n" + c.lines + "\n## The agent's report\n\nhooks.ready: z.sh: fail (exited 1)\n")
		if got := RefusedHooks(content); !slices.Equal(got, c.want) || OnlyHooks(content) != c.only {
			t.Errorf("%s: %v %v", name, got, OnlyHooks(content))
		}
	}
}

func TestARefusalSaysWhatTheScriptsCameTo(t *testing.T) {
	t.Parallel()
	ok := "---\nresult: failed\nchecks: blocked\n---\n\ntext\n"
	if err := Check(Refusal, []byte(ok)); err != nil || !Refusal.Known() || !DidNotPass(Refusal, []byte(ok)) {
		t.Errorf("%v", err)
	}
	for _, bad := range []string{"", "text", "---\nchecks: passed\n---\nx\n"} {
		if Check(Refusal, []byte(bad)) == nil {
			t.Errorf("%q passed the check", bad)
		}
	}
}
