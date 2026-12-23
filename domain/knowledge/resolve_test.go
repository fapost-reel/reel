package knowledge_test

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/fapost-reel/reel/domain/knowledge"
)

// rows is a context in a line per row, paths below the knowledge folder.
func rows(c knowledge.Context) (required, catalog []string) {
	short := func(p string) string { return strings.TrimPrefix(p, dir) }
	for _, r := range c.Required {
		required = append(required, short(r.Path)+" ("+r.Reason+")")
	}
	for _, e := range c.Catalog {
		catalog = append(catalog, short(e.Path)+" ["+e.ID+"] "+e.Summary)
	}
	return required, catalog
}

type choice struct {
	docs              files
	more              files
	links             []string
	s                 knowledge.Selectors
	required, catalog []string
	// refused is the whole message.
	refused string
}

func choose(t *testing.T, cases map[string]choice) {
	t.Helper()
	for name, c := range cases {
		got, err := knowledge.Resolve(base(project(c.docs, c.more), c.links...), c.s)
		if c.refused != "" {
			if !errors.Is(err, knowledge.ErrInvalid) || err.Error() != c.refused {
				t.Errorf("%s: %v, want %q", name, err, c.refused)
			}
			continue
		}
		required, catalog := rows(got)
		if err != nil || !slices.Equal(required, c.required) || !slices.Equal(catalog, c.catalog) {
			t.Errorf("%s: %v\nrequired %q\nwant     %q\ncatalog %q\nwant    %q", name, err, required, c.required, catalog, c.catalog)
		}
	}
}

func touching(f ...string) knowledge.Selectors { return knowledge.Selectors{Files: f} }

func TestALoadPolicyDecidesWhatIsRequired(t *testing.T) {
	docs := files{
		"a.md": feature("a", "load: always"),
		"d.md": feature("d", "load: domain", "domains: [pay]", "paths: [src/pay/**]"),
		"m.md": feature("m", "domains: [pay]", "paths: [src/m/**]", "topics: [tx]"),
	}
	choose(t, map[string]choice{
		"no selector": {docs: docs, required: []string{"a.md (load: always)"}},
		"a domain": {docs: docs, s: knowledge.Selectors{Domains: []string{"pay"}},
			required: []string{"a.md (load: always)", "d.md (domains: pay)"}, catalog: []string{"m.md [m] (no summary)"}},
		"a file of a domain document": {docs: docs, s: touching("src/pay/a.php"), required: []string{"a.md (load: always)", "d.md (paths: src/pay/**)"}},
		"a topic":                     {docs: docs, s: knowledge.Selectors{Topics: []string{"tx", "other"}}, required: []string{"a.md (load: always)", "m.md (topics: tx)"}},
		"load domain names no file": {docs: files{"d.md": feature("d", "load: domain", "domains: [pay]")}, s: touching("src/Payments/a"),
			catalog: nil},
	})
}

func TestAStageChoosesItsOwnDocuments(t *testing.T) {
	docs := files{
		"only.md": feature("only", "load: stage", "stages: [implement]", "paths: [x]", "topics: [money]", "domains: [pay]"),
		"sd.md":   feature("sd", "stages: [review]", "domains: [pay]", "requires: [dep]"),
		"dep.md":  feature("dep", "load: stage", "stages: [consolidate]"),
		"p.md":    feature("p", "paths: [bound.txt]", "stages: [verify]"),
	}
	at := func(stage string, f ...string) knowledge.Selectors {
		return knowledge.Selectors{Stage: stage, Files: f, Domains: []string{"pay"}, Topics: []string{"money"}}
	}
	choose(t, map[string]choice{
		"its stage": {docs: docs, s: at("implement"), required: []string{"only.md (load: stage; stage: implement)"},
			catalog: []string{"sd.md [sd] (no summary)"}},
		"another stage, whatever its paths": {docs: docs, s: at("design", "x", "bound.txt"), required: []string{"p.md (paths: bound.txt)"},
			catalog: []string{"sd.md [sd] (no summary)"}},
		"stage and domain, with its closure": {docs: docs, s: at("review"),
			required: []string{"dep.md (requires: sd)", "sd.md (stage: review; domain: pay)"}},
		"a stage of no domain": {docs: docs, s: knowledge.Selectors{Stage: "review"}},
		"no stage":             {docs: docs},
		"by its id at any stage": {docs: docs, s: knowledge.Selectors{Stage: "design", IDs: []string{"dep"}},
			required: []string{"dep.md (id: dep)"}},
		"a stage the project added": {docs: files{"s.md": feature("s", "load: stage", "stages: [deploy]")}, s: knowledge.Selectors{Stage: "deploy"},
			required: []string{"s.md (load: stage; stage: deploy)"}},
	})
}

func TestARequirementIsClosedOrRefused(t *testing.T) {
	chain := files{
		"a.md": feature("a", "paths: [x]", "requires: [b]"),
		"b.md": feature("b", "requires: [c]"),
		"c.md": feature("c", "requires: [a]"), // a cycle ends
	}
	with := func(path, front string) files {
		out := files{"a.md": chain["a.md"], "c.md": chain["c.md"]}
		if path != "" {
			out[path] = front
		}
		return out
	}
	gone := "context: " + dir + "a.md requires unknown or inactive document: b; run: jig knowledge check"
	choose(t, map[string]choice{
		"transitively": {docs: chain, s: touching("x"), required: []string{"a.md (paths: x)", "b.md (requires: a)", "c.md (requires: b)"}},
		"an id":        {docs: chain, s: knowledge.Selectors{IDs: []string{"c"}}, required: []string{"a.md (requires: c)", "b.md (requires: a)", "c.md (id: c)"}},
		"an id nobody has": {docs: chain, s: knowledge.Selectors{IDs: []string{"nope"}},
			refused: "context: no active document with id: nope"},
		"a missing one":    {docs: with("", ""), s: touching("x"), refused: gone},
		"a proposed one":   {docs: with("b.md", "id: b\nstatus: proposed\n"), s: touching("x"), refused: gone},
		"a deprecated one": {docs: with("b.md", "id: b\nstatus: deprecated\n"), s: touching("x"), refused: gone},
	})
}

func TestOnlyWhatIsInForceIsChosen(t *testing.T) {
	docs := files{}
	for _, status := range []string{"active", "accepted", "proposed", "rejected", "superseded", "deprecated", "banana", ""} {
		docs["s-"+status+".md"] = "id: s-" + status + "\nstatus: " + status + "\nload: always\n"
	}
	choose(t, map[string]choice{
		"in force": {docs: docs, required: []string{"s-accepted.md (load: always)", "s-active.md (load: always)"}},
		"all": {docs: docs, s: knowledge.Selectors{All: true}, required: []string{"s-.md (load: always)", "s-accepted.md (load: always)",
			"s-active.md (load: always)", "s-banana.md (load: always)", "s-deprecated.md (load: always)", "s-proposed.md (load: always)",
			"s-rejected.md (load: always)", "s-superseded.md (load: always)"}},
		"a proposed one by its id": {docs: docs, s: knowledge.Selectors{IDs: []string{"s-proposed"}},
			refused: "context: no active document with id: s-proposed"},
	})
}

func TestTheCatalogIsOfTheDomainsAndOfTheWholeProject(t *testing.T) {
	docs := files{
		"pay.md":   feature("pay", "domains: [payments]", "summary: pays"),
		"wide.md":  "id: wide\ntype: adr\nstatus: accepted\n",
		"paths.md": feature("pt", "paths: [q]"),
		"other.md": feature("o", "domains: [shipping]"),
		"draft.md": "id: draft\nstatus: proposed\n",
	}
	choose(t, map[string]choice{
		"no domain": {docs: docs, catalog: []string{"wide.md [wide] (no summary)"}},
		"a domain": {docs: docs, s: knowledge.Selectors{Domains: []string{"payments"}},
			catalog: []string{"pay.md [pay] pays", "wide.md [wide] (no summary)"}},
		"sorted by bytes": {docs: files{"b.md": feature("b"), "B.md": feature("B"), "_x.md": feature("x"), "a.md": feature("a")},
			catalog: []string{"B.md [B] (no summary)", "_x.md [x] (no summary)", "a.md [a] (no summary)", "b.md [b] (no summary)"}},
	})
}

func TestAStubGivesItsSource(t *testing.T) {
	stub := func(more ...string) files {
		return files{"sources/s.md": "id: stub-1\ntype: adr\nstatus: active\nsource: docs/adr.md\n" + strings.Join(more, "\n") + "\n"}
	}
	source := files{"docs/adr.md": "# adr\n"}
	missing := "context: " + dir + "sources/s.md is selected but its source docs/adr.md is missing; fix the link or reject the stub"
	out := func(src string) files { return files{"s.md": feature("s", "paths: [x]", "source: "+src)} }
	refused := func(src string) string {
		return "context: " + dir + "s.md is selected but its source " + src + " is missing; fix the link or reject the stub"
	}
	choose(t, map[string]choice{
		"by its paths": {docs: stub("paths: [x]"), more: source, s: touching("x"), required: []string{"docs/adr.md (paths: x; linked by stub-1)"}},
		"required by another": {docs: files{"sources/s.md": stub()["sources/s.md"], "n.md": feature("n", "load: always", "requires: [stub-1]")},
			more: source, required: []string{"n.md (load: always)", "docs/adr.md (requires: n; linked by stub-1)"}}, // sorted by the stub
		"in the catalog":              {docs: stub(), more: source, catalog: []string{"docs/adr.md [stub-1] (no summary)"}},
		"a missing source":            {docs: stub("paths: [x]"), s: touching("x"), refused: missing},
		"a missing source, by its id": {docs: stub(), s: knowledge.Selectors{IDs: []string{"stub-1"}}, refused: missing},
		"a missing source not chosen": {docs: stub(), catalog: []string{"sources/s.md [stub-1] missing source: docs/adr.md"}},
		"a proposed stub, with all": {docs: files{"sources/s.md": "id: s\nstatus: proposed\nsource: docs/adr.md\n"}, more: source,
			s: knowledge.Selectors{All: true, IDs: []string{"s"}}, required: []string{"docs/adr.md (id: s; linked by s)"}},
		"a proposed stub":                    {docs: files{"sources/s.md": "id: s\nstatus: proposed\nsource: docs/adr.md\n"}, more: source},
		"a source that is a link":            {docs: out("docs/adr.md"), more: source, links: []string{"docs/adr.md"}, s: touching("x"), refused: refused("docs/adr.md")},
		"a source under a linked folder":     {docs: out("docs/adr.md"), more: files{"real/adr.md": "a\n"}, links: []string{"docs"}, s: touching("x"), refused: refused("docs/adr.md")},
		"a source above the repository":      {docs: out("../adr.md"), s: touching("x"), refused: refused("../adr.md")},
		"a source that leaves in the middle": {docs: out("docs/../../adr.md"), s: touching("x"), refused: refused("docs/../../adr.md")},
		"a source that comes back in":        {docs: out("docs/../docs/adr.md"), more: source, s: touching("x"), refused: refused("docs/../docs/adr.md")},
		"a source above and back":            {docs: out("../docs/adr.md"), more: source, s: touching("x"), refused: refused("../docs/adr.md")},
		"an absolute source":                 {docs: out("/etc/passwd"), s: touching("x"), refused: refused("/etc/passwd")},
	})
}

func TestTheGlobalDocumentsAreGiven(t *testing.T) {
	want := []string{dir + "GLOSSARY.md", dir + "ARCHITECTURE.md", dir + "RULES.md"}
	all := project(nil)
	all[dir+"RULES.md"] = "---\nstatus: proposed\n---\n# R\n" // whatever their front matter says
	got, err := knowledge.Resolve(base(all), knowledge.Selectors{})
	if err != nil || !slices.Equal(got.Global, want) {
		t.Errorf("%q, %v", got.Global, err)
	}
	for _, one := range want {
		for only, alone := range map[string]bool{"all but": false, "only": true} {
			some := project(files{"a.md": feature("a")})
			if alone {
				some = files{one: "x\n"}
			} else {
				delete(some, one)
			}
			_, err := knowledge.Resolve(base(some), knowledge.Selectors{})
			missing := one
			if alone {
				missing = want[0]
				if one == want[0] {
					missing = want[1]
				}
			}
			message := "context: missing or unreadable mandatory global: " + missing + "; restore project knowledge"
			if err == nil || err.Error() != message {
				t.Errorf("%s %s: %v", only, one, err)
			}
		}
	}
	// A project without any knowledge is given nothing.
	got, err = knowledge.Resolve(base(files{"README.md": "x\n"}), knowledge.Selectors{Stage: "implement"})
	if err != nil || len(got.Global)+len(got.Required)+len(got.Catalog) != 0 {
		t.Errorf("%+v, %v", got, err)
	}
}

func TestAGlobMatchesAsJigMatchesIt(t *testing.T) {
	for _, c := range []struct {
		glob, file string
		want       bool
	}{
		{"src/Flow/**", "src/Flow/A.php", true}, {"src/Flow/**", "src/Flow/a/b/C.php", true},
		{"**/*.sh", "scripts/lib/x.sh", true}, {"**/*.sh", "x.sh", true},
		{"app/Trigger*", "app/TriggerService.php", true}, {"app/Trigger*", "app/Trigger/Nested.php", true},
		{"app/Trigger*", "app/Other/TriggerService.php", false},
		{"src/Dir/", "src/Dir/A.php", true}, {"docs/**/", "docs/a.md", true}, {"docs/**", "docs/a.md", true}, {"src/Dir/", "src/Other/A.php", false},
		{"a?b[c].php", "a?b[c].php", true}, {"a?b[c].php", "axbc.php", false}, {"a.b+c(d)|e^$", "a.b+c(d)|e^$", true},
		{"a.b", "axb", false}, {`a\b`, `a\b`, true}, {"x", "x\n", false},
		{"*", "", false}, {"*", "a", true},
	} {
		got, err := knowledge.Resolve(base(project(files{"a.md": feature("a", "paths:", "  - "+c.glob)})), knowledge.Selectors{Files: []string{c.file}})
		if err != nil || (len(got.Required) == 1) != c.want {
			t.Errorf("%q over %q: %+v, %v", c.glob, c.file, got.Required, err)
		}
	}
}

func TestEqualRequestsChooseAlike(t *testing.T) {
	docs := files{}
	for _, id := range []string{"a", "b", "c", "d", "e"} {
		docs[id+".md"] = feature(id, "load: always", "requires: [z]")
		docs["x"+id+".md"] = feature("x" + id)
	}
	docs["z.md"] = feature("z")
	b := base(project(docs))
	first, err := knowledge.Resolve(b, knowledge.Selectors{})
	if err != nil {
		t.Fatal(err)
	}
	want, wantCatalog := rows(first)
	for range 30 {
		got, err := knowledge.Resolve(b, knowledge.Selectors{})
		required, catalog := rows(got)
		if err != nil || !slices.Equal(required, want) || !slices.Equal(catalog, wantCatalog) {
			t.Fatalf("%q, then %q", want, required)
		}
	}
}

func TestAWarningNamesADocumentOnce(t *testing.T) {
	b := base(project(files{"a.md": feature("a"), "b.md": "id: b\nstatus: superseded\n", "c.md": feature("c")}))
	b.YAML = func(block []byte) knowledge.YAML {
		if strings.Contains(string(block), "id: c") {
			return knowledge.YAML{Scalars: map[string]string{"id": "c", "status": "active"}}
		}
		return knowledge.YAML{Refused: []knowledge.Fault{{Line: 3, Reason: "no"}, {Line: 4, Reason: "nor"}}}
	}
	b.Docs[dir+"d.md"] = []byte("---\nid: d\nstatus: active\n")
	got, err := knowledge.Resolve(b, knowledge.Selectors{})
	warn := func(path, line string) string {
		return dir + path + ": invalid frontmatter, " + line + "; a field may be missing or wrong"
	}
	want := []string{warn("a.md", "line 3: no"), warn("b.md", "line 3: no"), warn("d.md", "line 1: the frontmatter is never closed")}
	_, catalog := rows(got)
	if err != nil || !slices.Equal(got.Warnings, want) {
		t.Errorf("%q, %v", got.Warnings, err)
	}
	// What the YAML reader refuses is read line by line, and what is never closed is no document.
	if !slices.Equal(catalog, []string{"a.md [a] (no summary)", "c.md [c] (no summary)"}) {
		t.Errorf("%q", catalog)
	}
}
