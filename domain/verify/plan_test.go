package verify_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/fapost-reel/reel/domain/verify"
)

// Which profiles Reel runs, from the cases of Jig's verify-installed, verify-stock-modules and
// profile-generic.
func TestWhatIsRun(t *testing.T) {
	t.Parallel()
	p := &project{
		files: map[string]string{
			".ai/profiles/own/verify.sh": "", ".ai/profiles/node/profile.yaml": "name: node\n",
			".ai/profiles/layer/profile.yaml": "extends: own\n", ".ai/profiles/layer/verify.sh": "",
			".ai/profiles/linked": "../elsewhere",
		},
		links: []string{".ai/profiles/linked"},
	}
	report := p.run(t, verify.Request{Profiles: []string{"generic", "own", "node", "layer", "linked", "gone"}, FullRun: "local"})
	left := "skip (Reel does not run this profile yet; its checks are left to you)"
	want := []string{"own: verify.sh: pass", "node: checks: " + left, "layer: checks: " + left, "linked: checks: " + left,
		"gone: checks: blocked (there is no .ai/profiles/gone in the tree, and the list of profiles is the base commit's)"}
	if !slices.Equal(report.Lines(), want) || report.Verdict != verify.Blocked {
		t.Errorf("%s %q", report.Verdict, report.Lines())
	}
	if !slices.Equal(p.ran, []string{"bash " + root + "/.ai/profiles/own/verify.sh"}) {
		t.Errorf("ran %q", p.ran)
	}
	// What covers nothing leaves the agent to check.
	alone := &project{files: map[string]string{".ai/profiles/node/profile.yaml": ""}}
	if r := alone.run(t, verify.Request{Profiles: []string{"generic", "node"}}); r.Verdict != verify.Passed {
		t.Errorf("%s", r.Verdict)
	}
}

// The variables of a script, from the cases of Jig's verify-scope, verify-ci-mode and verify-map-protocol.
func TestWhatAScriptIsHanded(t *testing.T) {
	t.Parallel()
	const table = "scope: [changed, map]\nchecks: [t]\nchecks.t.full: go # all\n"
	files := func() map[string]string {
		return map[string]string{
			".ai/profiles/own/verify.sh": "", ".ai/profiles/own/profile.yaml": table,
			".ai/verify/own.map": "a/** x::\n", ".ai/scripts/lib/profile.sh": "",
			"a/f": "", "tests/t": "", "docs/d": "", "r.md": "",
		}
	}
	env := func(c verify.Command) string { return strings.Join(c.Env, " ") }
	all := func(c verify.Command) []string {
		var names []string
		for name := range c.Files {
			names = append(names, name)
		}
		slices.Sort(names)
		return names
	}

	p := &project{files: files()}
	p.run(t, verify.Request{Profiles: []string{"own"}, FullRun: "local", Changed: []string{"a/f"}})
	if got := env(p.got[0]); strings.Contains(got, "JIG_VERIFY_SCOPE") || !strings.Contains(got, "JIG_PROJECT="+root) ||
		!strings.Contains(got, "JIG_AI_DIR=.ai") || !strings.Contains(got, "JIG_LIB="+root+"/.ai/scripts/lib") {
		t.Errorf("full set: %s", got)
	}
	if got := all(p.got[0]); !slices.Equal(got, []string{"JIG_VERIFY_CHECKS"}) || string(p.got[0].Files["JIG_VERIFY_CHECKS"]) != "t\tlisted\t\nt\tfull\tgo\n" {
		t.Errorf("full set: %q %q", got, p.got[0].Files["JIG_VERIFY_CHECKS"])
	}

	p = &project{files: files()}
	report := p.run(t, verify.Request{Profiles: []string{"own"}, FullRun: "ci", Changed: []string{"a/f", "gone", ".ai/verify/own.map"}})
	c := p.got[0]
	for _, want := range []string{"JIG_VERIFY_SCOPE=changed", "JIG_VERIFY_FULL_RUN=ci", "JIG_VERIFY_BASE=" + strings.Repeat("a", 40)} {
		if !strings.Contains(env(c), want) {
			t.Errorf("narrowed: no %s in %s", want, env(c))
		}
	}
	if string(c.Files["JIG_VERIFY_FILES"]) != "a/f\ngone\n.ai/verify/own.map\n" ||
		string(c.Files["JIG_VERIFY_MAPPED"]) != "a/f\tx::\ngone\t?\n.ai/verify/own.map\t?\n" ||
		!strings.Contains(string(c.Files["JIG_VERIFY_MAPPED_ALL"]), "a/f\tx::\n") ||
		strings.Contains(string(c.Files["JIG_VERIFY_MAPPED_ALL"]), "tests/t") || strings.Contains(string(c.Files["JIG_VERIFY_MAPPED_ALL"]), "r.md") {
		t.Errorf("narrowed: %q", c.Files)
	}
	for _, want := range []string{"full set is left to CI", "decides the checks: .ai/verify/own.map"} {
		if !strings.Contains(report.Section(), want) {
			t.Errorf("the report does not say %q:\n%s", want, report.Section())
		}
	}

	// A profile that never declared a scope is told none, and nothing changed runs nothing.
	p = &project{files: map[string]string{".ai/profiles/own/verify.sh": ""}}
	p.run(t, verify.Request{Profiles: []string{"own"}, FullRun: "ci", Changed: []string{"a"}})
	if len(p.ran) != 1 || strings.Contains(env(p.got[0]), "JIG_VERIFY_SCOPE") || len(p.got[0].Files) != 0 {
		t.Errorf("no scope: %q %s", p.ran, env(p.got[0]))
	}
	p = &project{files: files()}
	r := p.run(t, verify.Request{Profiles: []string{"own"}, FullRun: "ci"})
	if len(p.ran) != 0 || !slices.Equal(r.Lines(), []string{"own: checks: skip (scope: changed, no changed files)"}) {
		t.Errorf("nothing changed: %q %q", p.ran, r.Lines())
	}
}
