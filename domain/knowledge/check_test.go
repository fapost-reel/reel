package knowledge_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/fapost-reel/reel/domain/knowledge"
)

type judged struct {
	all   files
	links []string
	want  []string
}

// checked compares the findings of each project, paths below the knowledge folder.
func checked(t *testing.T, cases map[string]judged) {
	t.Helper()
	for name, c := range cases {
		var got []string
		for _, f := range knowledge.Check(base(c.all, c.links...), true) {
			got = append(got, string(f.Level)+" "+strings.TrimPrefix(f.Path, dir)+": "+f.Message)
		}
		if !slices.Equal(got, c.want) {
			t.Errorf("%s:\n%s\nwant:\n%s", name, strings.Join(got, "\n"), strings.Join(c.want, "\n"))
		}
	}
}

// sound is a feature in force with nothing to say about it.
func sound(id string, more ...string) string {
	return feature(id, append([]string{"summary: S.", "domains: [x]"}, more...)...)
}

func adr(id, status string, more ...string) string {
	return "id: " + id + "\ntype: adr\nstatus: " + status + "\nsummary: S.\ndomains: [x]\n" + strings.Join(slices.Concat(more, []string{""}), "\n")
}

func TestASoundProjectHasNoFinding(t *testing.T) {
	checked(t, map[string]judged{
		"nothing": {all: project(nil)},
		"every form": {all: project(files{
			"a.md":                 sound("feature-a", "paths: [src/]", "load: always", "topics: [refunds, order-flow]", "requires: [b]"),
			"b.md":                 sound("b", "load: domain", "requires: [c]"),
			"c.md":                 sound("c   # a comment", "load: matched"),
			"adr/20261211-d.md":    adr("d", "accepted", "date: 2026-12-11", "supersedes: old"),
			"adr/0002-legacy.md":   adr("legacy", "proposed", "date: 2026-01-01"),
			"adr/0003-old.md":      adr("old", "superseded", "date: 2026-01-01"),
			"rejected.md":          "id: r\ntype: feature\nstatus: rejected\ndomains: [x]\n",
			"proposed.md":          "id: p\ntype: feature\nstatus: proposed\ndomains: [x]\n",
			"domains/pay/RULES.md": "id: rule-pay\ntype: rule\nstatus: active\nsummary: S.\ndomains: [pay]\n",
			"features/quoted.md":   sound("q", `summary: "Terms: a, b"`, "paths:", `  - "src/**"`),
			"features/so.md":       "id: so\ntype: feature\nstatus: active\nload: stage\nstages: [consolidate]\nsummary: S.\n",
		}, files{"src/a.txt": "x\n"})},
		"an adr file name": {all: project(files{"adr/20260100-d.md": adr("d", "accepted", "date: 2026-01-00")}),
			want: []string{"FAIL adr/20260100-d.md: ADR file name starts with an invalid date: 20260100"}},
	})
}

func TestEveryFieldIsJudged(t *testing.T) {
	const form = "ADR file name must match YYYYMMDD-<slug>.md (or a legacy NNNN-<slug>.md)"
	dated := func(name, date string) string { return adr(name, "accepted", "date: "+date) }
	checked(t, map[string]judged{
		"fields": {all: project(files{
			"a.md": "id: feature-a\ntype: bogus\nstatus: active\nsummary: S.\ndomains: [x]\n",
			"b.md": "id: feature-a\ntype: feature\nstatus: weird\nsummary: S.\ndomains: [x]\n",
			"c.md": sound("c", "supersedes: gone", "reviewed_at: yesterday", "load: sometimes"),
			"d.md": sound("d", "load: stage", "stages: []"),
			"e.md": sound("e", "topics: [Bad, -x, ok, a_b]", "stages: [nonsense, plan, consolidate]"),
			"f.md": "id: BAD ID\ntype: feature\nstatus: accepted\nsummary: S.\ndomains: [x]\n",
		}), want: []string{
			"FAIL a.md: missing or invalid type",
			"FAIL b.md: duplicate id: feature-a",
			"FAIL b.md: missing or invalid status",
			"FAIL c.md: invalid reviewed_at: yesterday (expected YYYY-MM-DD)",
			"FAIL c.md: supersedes unknown id: gone",
			"FAIL c.md: invalid load: sometimes (expected always, domain, matched or stage)",
			"FAIL d.md: load: stage without stages: the document is required at no stage",
			"FAIL e.md: invalid topic: Bad (expected [a-z0-9-], no leading or trailing '-')",
			"FAIL e.md: invalid topic: -x (expected [a-z0-9-], no leading or trailing '-')",
			"FAIL e.md: invalid topic: a_b (expected [a-z0-9-], no leading or trailing '-')",
			"FAIL e.md: invalid stage: nonsense",
			"WARN e.md: stage plan is resolved by no skill: the document is never read at it",
			"FAIL f.md: missing or invalid id",
			"FAIL f.md: missing or invalid status",
		}},
		"warnings": {all: project(files{
			"a.md": feature("a", "paths: [src/**, nothing/**, READM?.md, src/empty/]"),
			"b.md": feature("b", "summary: S."),
		}, files{"src/a.txt": "x\n", "README.md": "x\n"}), want: []string{
			"WARN a.md: paths glob matches no file: nothing/**",
			"WARN a.md: paths glob matches no file: READM?.md",
			"WARN a.md: paths glob matches no file: src/empty/",
			"WARN a.md: no summary; it reads as (no summary) in the context catalog",
			"WARN b.md: document has neither domains nor paths: listed in every catalog, never required",
		}},
		"adr names": {all: project(files{
			"adr/0001-again.md": dated("a", "2026-01-01"), "adr/0001-legacy.md": dated("b", "2026-01-01"),
			"adr/20260918-Bad_Slug.md": dated("c", "2026-09-18"), "adr/20260918-mismatch.md": dated("d", "2026-09-19"),
			"adr/20260918-nodate.md": adr("e", "accepted"), "adr/20261318-month.md": dated("f", "2026-13-18"),
			"adr/random.md": dated("g", "01/01/2026"), "adr/20260918-feat.md": sound("h", "date: 2026-09-18"),
		}), want: []string{
			"FAIL adr/0001-legacy.md: duplicate ADR number: 0001",
			"FAIL adr/20260918-Bad_Slug.md: " + form,
			"FAIL adr/20260918-feat.md: document under adr/ must have type: adr",
			"FAIL adr/20260918-mismatch.md: ADR file date 20260918 does not match date: 2026-09-19",
			"FAIL adr/20260918-nodate.md: ADR file date 20260918 does not match date: none",
			"FAIL adr/20260918-nodate.md: missing or invalid date",
			"FAIL adr/20261318-month.md: ADR file name starts with an invalid date: 20261318",
			"FAIL adr/random.md: " + form,
			"FAIL adr/random.md: missing or invalid date",
		}},
		"a nested mapping": {all: project(files{
			"a.md": sound("a", "summary: Terms: a, b"), "b.md": sound("b", "paths:", `  - "a: b"`),
		}, files{"a: b": "x\n"}), want: []string{"FAIL a.md: unquoted 'summary' reads as a nested mapping in YAML; quote it"}},
		"domain packs": {all: project(files{
			"domains/pay/RULES.md":    "id: rule-pay\ntype: rule\nstatus: active\nsummary: S.\ndomains: [other]\n",
			"domains/pay/GLOSSARY.md": "type: glossary\nstatus: active\nsummary: S.\ndomains: [pay]\n",
		}), want: []string{
			"FAIL domains/pay/GLOSSARY.md: missing or invalid id",
			"FAIL domains/pay/RULES.md: filed under domains/pay/ but does not declare domain: pay",
		}},
		"no front matter": {all: project(nil, files{dir + "plain.md": "text\n", dir + "open.md": "---\nid: x\n"}),
			want: []string{"FAIL open.md: missing frontmatter", "FAIL plain.md: missing frontmatter"}},
	})
	got := knowledge.Check(base(project(nil, files{dir + "plain.md": "text\n"})), false)
	if len(got) != 1 || got[0].Level != knowledge.Warning {
		t.Errorf("%+v", got)
	}
}

func TestTheGraphIsJudged(t *testing.T) {
	checked(t, map[string]judged{
		"requires": {all: project(files{
			"feature-a.md": sound("feature-a", "requires: [feature-b]"), "feature-b.md": sound("feature-b", "requires: [feature-a]"),
			"feature-c.md":   sound("feature-c", "requires: [feature-nope, feature-old]"),
			"feature-old.md": "id: feature-old\ntype: feature\nstatus: deprecated\ndomains: [x]\n",
		}), want: []string{
			"FAIL feature-c.md: requires unknown id: feature-nope",
			"FAIL feature-c.md: requires inactive document: feature-old (status: deprecated)",
			"FAIL feature-a.md: requires cycle through: feature-a",
			"FAIL feature-b.md: requires cycle through: feature-b",
		}},
		"superseded by nobody": {all: project(files{"old.md": "id: old\ntype: feature\nstatus: superseded\ndomains: [x]\n"}),
			want: []string{"WARN old.md: status superseded but no document names it in supersedes (jig knowledge supersede old --by <new-id>)"}},
	})
}

func TestLinksLeadSomewhere(t *testing.T) {
	body := "[ok](b.md) [anchor](b.md#top) [web](https://x.y/z) [mail](mailto:a@b) [h](#h) [abs](/etc/passwd) [bad](missing.md) " +
		"[mid](../knowledge/./x/../b.md) [dir](../knowledge/) [nodir](nodir/x.md) [root](../../README.md) [up](../../../outside.md) [src](../../src)\n"
	all := project(files{"b.md": sound("b")}, files{"README.md": "x\n", "src/a.go": "x\n",
		dir + "a.md":     "---\n" + sound("a") + "---\n" + body,
		dir + "RULES.md": "# R\n[gone](nothing.md)\n"})
	checked(t, map[string]judged{"links": {all: all, want: []string{
		"FAIL RULES.md: broken link: nothing.md",
		"FAIL a.md: broken link: missing.md",
		"FAIL a.md: broken link: nodir/x.md",
		"FAIL a.md: broken link: ../../../outside.md",
	}}})
}

func TestAStubLinksATrackedDocumentOnce(t *testing.T) {
	stub := func(name, source string, more ...string) (string, string) {
		kind, status := "convention", "active"
		if len(more) > 0 {
			kind, status = more[0], more[1]
		}
		return "sources/" + name + ".md", "id: " + name + "\ntype: " + kind + "\nstatus: " + status + "\nsource: " + source + "\nsummary: S.\ndomains: [x]\n"
	}
	docs := files{}
	add := func(path, front string) { docs[path] = front }
	add(stub("ok", "docs/a.md"))
	add(stub("twice", "docs/a.md"))
	add(stub("untracked", "docs/untracked.md"))
	add(stub("link", "docs/link.md"))
	add(stub("inside", ".ai/x.md"))
	add(stub("dots", "docs/../docs/b.md"))
	add(stub("rule", "docs/b.md", "rule", "active"))
	add(stub("rejected", "docs/gone.md", "convention", "rejected"))
	add(stub("absolute", "/etc/passwd", "convention", "rejected"))
	all := project(docs, files{"docs/a.md": "a\n", "docs/b.md": "b\n", "docs/link.md": "a.md"})
	const gone = "source is missing, a symlink, or not tracked by git with this exact case: "
	checked(t, map[string]judged{"stubs": {all: all, links: []string{"docs/link.md"}, want: []string{
		"FAIL sources/absolute.md: invalid source '/etc/passwd': must be repository-relative",
		"FAIL sources/dots.md: invalid source 'docs/../docs/b.md': must be a plain file path without dot segments",
		"FAIL sources/inside.md: invalid source '.ai/x.md': may not point inside .ai/",
		"FAIL sources/link.md: " + gone + "docs/link.md",
		"FAIL sources/rule.md: source: links adr, convention or feature documents, not: rule",
		"FAIL sources/twice.md: source already linked by ok: docs/a.md",
		"FAIL sources/untracked.md: " + gone + "docs/untracked.md",
	}}})
}
