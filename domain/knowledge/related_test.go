package knowledge_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/fapost-reel/reel/domain/knowledge"
)

// The four decisions the knowledge stage of REEL-47 took globs out of, with their front matter as it
// stood: the change was of one Vue component, and a person had to put them back by hand.
var rebound = []struct{ path, before, after string }{
	{"adr/20261221-an-executor-is-runtime-provider-and-model.md", `id: adr-20261221-an-executor-is-runtime-provider-and-model
type: adr
status: accepted
date: 2026-12-21
domains: []
paths:
  - "domain/executors/**"
  - "adapters/runtime/**"
  - "adapters/provider/**"
summary: Executor = runtime x provider x model with budget and attempt limit; Claude Code, Codex CLI and OpenCode required; no Jig instructions for stage agents; limits pause and switch; drift guarded.
`, `id: adr-20261221-an-executor-is-runtime-provider-and-model
type: adr
status: accepted
date: 2026-12-21
domains: []
paths:
  - "domain/executors/**"
  - "adapters/runtime/**"
summary: Executor = runtime x provider x model with budget and attempt limit; Claude Code, Codex CLI and OpenCode required; no Jig instructions for stage agents; limits pause and switch; drift guarded.
reviewed_at: 2026-12-31
`},
	{"adr/20261221-success-is-a-checker-and-numbers-stay-apart.md", `id: adr-20261221-success-is-a-checker-and-numbers-stay-apart
type: adr
status: accepted
date: 2026-12-21
domains: []
paths:
  - "domain/evaluation/**"
  - "domain/journal/**"
summary: Success only from a checker outside the agent's tree; tokens, time, money and limits kept apart with availability; never zero for missing data.
`, `id: adr-20261221-success-is-a-checker-and-numbers-stay-apart
type: adr
status: accepted
date: 2026-12-21
domains: []
paths:
  - "domain/journal/**"
summary: Success only from a checker outside the agent's tree; tokens, time, money and limits kept apart with availability; never zero for missing data.
reviewed_at: 2026-12-31
`},
	{"adr/20261222-process-variants-are-routes-and-only-a-person-applies-a-change.md", `id: adr-20261222-process-variants-are-routes-and-only-a-person-applies-a-change
type: adr
status: accepted
date: 2026-12-22
domains: []
paths:
  - "domain/process/**"
  - "domain/evaluation/**"
  - "adapters/delivery/**"
summary: A process variant is a different route, baselines come from runs inside Reel, and the evaluation engine only proposes changes that a person applies.
`, `id: adr-20261222-process-variants-are-routes-and-only-a-person-applies-a-change
type: adr
status: accepted
date: 2026-12-22
domains: []
paths:
  - "domain/process/**"
  - "adapters/delivery/**"
summary: A process variant is a different route, baselines come from runs inside Reel, and the evaluation engine only proposes changes that a person applies.
reviewed_at: 2026-12-31
`},
	{"adr/20261222-what-reel-borrows-from-ecc.md", `id: adr-20261222-what-reel-borrows-from-ecc
type: adr
status: accepted
date: 2026-12-22
domains: []
paths:
  - "domain/evaluation/**"
summary: From ECC, Reel borrows review by dimension, budgets, risk scoring, merge readiness and the eval registry shape, not free-text messages or transcript costs.
`, `id: adr-20261222-what-reel-borrows-from-ecc
type: adr
status: accepted
date: 2026-12-22
domains: []
paths: []
summary: From ECC, Reel borrows review by dimension, budgets, risk scoring, merge readiness and the eval registry shape, not free-text messages or transcript costs.
reviewed_at: 2026-12-31
`},
}

func TestTheDocumentsOfTheTrialAreUnrelatedToItsChange(t *testing.T) {
	t.Parallel()
	before, after := files{}, files{}
	var want []string
	for _, d := range rebound {
		before[d.path], after[d.path] = d.before, d.after
		want = append(want, dir+d.path)
	}
	changed := []string{"adapters/delivery/laravel/resources/js/boardsetup.test.ts", "adapters/delivery/laravel/resources/js/components/BoardSetup.vue"}
	if got := knowledge.Unrelated(base(project(before)), base(project(after)), slices.Concat(changed, want)); !slices.Equal(got, want) {
		t.Errorf("unrelated %q, want %q", got, want)
	}
}

func TestOnlyABindingThatTheChangeDidNotAskForIsUnrelated(t *testing.T) {
	t.Parallel()
	const at = dir + "features/pay.md"
	doc := func(paths, rest, body string) string {
		return "---\nid: feature-pay\ntype: feature\nstatus: active\n" + paths + rest + "---\n" + body
	}
	const was = "paths:\n  - \"src/pay/**\"\n"
	code := []string{"src/cart/total.go"}
	for name, c := range map[string]struct {
		before, after string
		changed       []string
		marked        bool
	}{
		"a glob of something else added":      {doc(was, "", "Text.\n"), doc(was+"  - \"src/tax/**\"\n", "", "Text.\n"), code, true},
		"written in brackets":                 {doc(was, "", "Text.\n"), doc("paths: [\"src/tax/**\"]\n", "", "Text.\n"), code, true},
		"items without an indent":             {doc(was, "", "Text.\n"), doc("paths:\n- src/tax/**\n", "", "Text.\n"), code, true},
		"Windows line ends":                   {strings.ReplaceAll(doc(was, "", "Text.\n"), "\n", "\r\n"), strings.ReplaceAll(doc("paths: []\n", "", "Text.\n"), "\n", "\r\n"), code, true},
		"a glob of the change added":          {doc(was, "", "Text.\n"), doc(was+"  - \"src/cart/**\"\n", "", "Text.\n"), code, false},
		"a glob of a file it took away":       {doc(was, "", "Text.\n"), doc("paths: []\n", "", "Text.\n"), []string{"src/pay/old.go"}, false},
		"the text changed too":                {doc(was, "", "Text.\n"), doc("paths: []\n", "", "Other text.\n"), code, false},
		"another field changed too":           {doc(was, "", "Text.\n"), doc("paths: []\n", "domains: [pay]\n", "Text.\n"), code, false},
		"a line that only looks like a field": {doc(was, "", "paths: a\n"), doc(was, "", "paths: b\n"), code, false},
		"only the day of the review":          {doc(was, "reviewed_at: 2026-12-01\n", "Text.\n"), doc(was, "reviewed_at: 2026-12-31\n", "Text.\n"), code, false},
		"the same globs in another order":     {doc("paths: [a, b]\n", "", "Text.\n"), doc("paths: [b, a]\n", "", "Text.\n"), code, false},
		"a new document":                      {"", doc(was, "", "Text.\n"), code, false},
		"a document taken away":               {doc(was, "", "Text.\n"), "", code, false},
		"a change of documents alone":         {doc(was, "", "Text.\n"), doc("paths: []\n", "", "Text.\n"), nil, false},
	} {
		before, after := with(globals, files{at: c.before}), with(globals, files{at: c.after})
		var want []string
		if c.marked {
			want = []string{at}
		}
		if got := knowledge.Unrelated(base(before), base(after), slices.Concat(c.changed, []string{at})); !slices.Equal(got, want) {
			t.Errorf("%s: unrelated %q, want %q", name, got, want)
		}
	}
}
