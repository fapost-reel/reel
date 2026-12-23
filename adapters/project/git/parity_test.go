package git

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/fapost-reel/reel/domain/knowledge"
)

var stages = []string{"analyze", "discover", "specify", "alternatives", "design", "plan",
	"implement", "review", "architecture-review", "verify", "consolidate"}

type parityCall struct {
	sample string
	s      knowledge.Selectors
}

// ourLines is Reel's answer in the lines jig context resolve prints.
func ourLines(b knowledge.Base, s knowledge.Selectors) (out string, warned []string) {
	c, err := knowledge.Resolve(b, s)
	if err != nil {
		return "refused: " + err.Error() + "\n", nil
	}
	var w strings.Builder
	for _, path := range c.Global {
		fmt.Fprintf(&w, "global:    %s\n", path)
	}
	for _, r := range c.Required {
		fmt.Fprintf(&w, "required:  %s  (%s)\n", r.Path, r.Reason)
	}
	for _, e := range c.Catalog {
		fmt.Fprintf(&w, "catalog:   %s  [%s] %s\n", e.Path, e.ID, e.Summary)
	}
	for _, text := range c.Warnings {
		warned = append(warned, warnedDoc(text))
	}
	return w.String(), warned
}

var warning = regexp.MustCompile(`(\S+): invalid frontmatter`)

func warnedDoc(line string) string {
	if m := warning.FindStringSubmatch(line); m != nil {
		return m[1]
	}
	return line
}

func jigArgs(s knowledge.Selectors) []string {
	args := []string{"context", "resolve", "--no-task", "--files", "-", "--catalog"}
	if s.Stage != "" {
		args = append(args, "--stage", s.Stage)
	}
	for _, f := range []struct {
		flag   string
		values []string
	}{{"--domains", s.Domains}, {"--topics", s.Topics}, {"--ids", s.IDs}} {
		if len(f.values) > 0 {
			args = append(args, f.flag, strings.Join(f.values, ","))
		}
	}
	if s.All {
		args = append(args, "--all")
	}
	return args
}

func TestResolveGivesWhatJigGives(t *testing.T) {
	t.Parallel()
	jig := runJig(t)

	corpus := under(t, "../../../domain/jigformat/testdata/corpus/jig/knowledge", ".ai/knowledge/")
	corpus[".ai/knowledge/GLOSSARY.md"] = "# Glossary\n"
	corpus[".ai/knowledge/ARCHITECTURE.md"] = "# Architecture\n"
	samples := map[string]struct {
		files   map[string]string
		touched []string
		domains []string
		extra   []knowledge.Selectors
	}{
		"corpus": {files: corpus, domains: []string{"knowledge", "install"},
			touched: []string{"next/ts/src/core/context/resolve.ts", ".ai/scripts/jig", "docs/a.md", "install.sh"}},
		"this repository": {files: under(t, "../../../.ai/knowledge", ".ai/knowledge/"), domains: []string{"knowledge"},
			touched: []string{"domain/nodes/engine.go", "adapters/project/git/git.go", "cmd/reel/main.go", "README.md"}},
		"every selector": {files: everySelector(), domains: []string{"pay", "ship"},
			touched: []string{"src/pay/a.go", "src/dir/b.go", "a?b[c].txt", "docs/x.md", "Zed.go"},
			extra: []knowledge.Selectors{
				{Stage: "implement", Topics: []string{"money", "none"}},
				{Stage: "implement", IDs: []string{"convention-catalog", "convention-only-verify"}},
				{Stage: "review", IDs: []string{"feature-none"}},
				{Stage: "review", IDs: []string{"feature-proposed"}},
				{Stage: "review", IDs: []string{"convention-draft"}},
				{Stage: "review", IDs: []string{"convention-draft"}, All: true},
				{Stage: "verify", Files: []string{"src/pay/a.go"}, Domains: []string{"pay"}, All: true},
				{Stage: "verify", Files: []string{"gone/a.go"}},
				{Stage: "verify", Files: []string{"needs/a.go"}},
				{Domains: []string{"ship"}, Files: []string{"src/flat/a.go", "gen/x", "!gen/x", "&gen/x"}},
			}},
	}

	var calls []parityCall
	projects := map[string]repo{}
	bases := map[string]knowledge.Base{}
	for name, sample := range samples {
		projects[name], bases[name] = jigProject(t, sample.files)
		for _, stage := range stages {
			for _, files := range [][]string{sample.touched, nil} {
				for _, domains := range [][]string{sample.domains, nil} {
					calls = append(calls, parityCall{name, knowledge.Selectors{Stage: stage, Files: files, Domains: domains}})
				}
			}
		}
		for _, s := range sample.extra {
			calls = append(calls, parityCall{name, s})
		}
	}

	slots := make(chan struct{}, 4)
	var wg sync.WaitGroup
	for _, call := range calls {
		slots <- struct{}{}
		wg.Go(func() {
			defer func() { <-slots }()
			stdout, stderr, failed := jig(projects[call.sample].root, strings.Join(call.s.Files, "\n"), jigArgs(call.s)...)
			var warned []string
			if failed {
				_, message, _ := strings.Cut(stderr, "jig: error: ")
				stdout = "refused: " + message
			}
			for _, line := range strings.Split(stderr, "\n") {
				if strings.HasPrefix(line, "jig: warning:") {
					warned = append(warned, warnedDoc(line))
				}
			}
			got, gotWarned := ourLines(bases[call.sample], call.s)
			if got != stdout {
				t.Errorf("%s, %+v:\nReel:\n%s\nJig:\n%s", call.sample, call.s, got, stdout)
			}
			if !failed && !slices.Equal(gotWarned, warned) {
				t.Errorf("%s, %+v: warned about %q, Jig about %q", call.sample, call.s, gotWarned, warned)
			}
		})
	}
	wg.Wait()
}

// everySelector is a project with a document for each rule of the choice.
func everySelector() map[string]string {
	files := map[string]string{
		".ai/knowledge/GLOSSARY.md": "# G\n", ".ai/knowledge/ARCHITECTURE.md": "# A\n",
		".ai/knowledge/RULES.md": "---\nstatus: proposed\n---\n# R\n",
		"docs/style.md":          "# style\n", "docs/adr/1.md": "# adr\n",
	}
	doc := func(path, front string) { files[".ai/knowledge/"+path] = "---\n" + front + "---\nbody\n" }
	head := func(id, status string) string { return "id: " + id + "\ntype: convention\nstatus: " + status + "\n" }
	plain := func(name, more string) { doc("conventions/"+name+".md", head("convention-"+name, "active")+more) }
	plain("always", "load: always\nrequires: [convention-chain-a]\n")
	plain("chain-a", "requires:\n  - convention-chain-b\npaths: [nothing/**]\n")
	plain("chain-b", "load: stage\nstages: [consolidate]\nsummary: brought in by the closure\n")
	plain("by-domain", "load: domain\ndomains: [pay]\npaths: [src/dir/]\n")
	plain("by-path", "domains: [other]\npaths:\n  - \"src/**\"\n")
	plain("literal", "paths: [\"a?b[c].txt\"]\n")
	plain("topic", "topics: [money]\npaths: [nothing/**]\n")
	plain("staged", "domains: [pay]\nstages: [implement, review]\nsummary: \"Staged: yes\"\n")
	plain("only-verify", "load: stage\nstages: [verify]\npaths: [src/**]\n")
	plain("catalog", "summary: project wide\n")
	plain("Upper", "paths: [Zed.go]\n")
	plain("needs", "paths: [needs/**]\nrequires: [convention-absent]\n")
	plain("quote", "summary: 'single quoted'\n")
	plain("block", "summary: |\n  one\n")
	plain("colon", "summary: Terms: a, b\npaths:\n  - \"src/pay/**\"\n")
	plain("duplicate", "id: convention-second\npaths: [docs/**]\n")
	plain("open", "domains: [ship]\npaths: [y, z\n")
	doc("conventions/flat.md", head("convention-flat", "active")+"paths:\n- *.md\n- src/flat/**\n")
	doc("conventions/star.md", head("convention-star", "active")+"paths: [**/x.md]\nsummary: @home\n")
	doc("conventions/tag.md", head("convention-tag", "active")+"paths:\n  - !gen/**\n")
	doc("conventions/anchor.md", head("convention-anchor", "active")+"paths: [&gen/**, b]\n")
	files[".ai/knowledge/conventions/crlf.md"] = "---\r\nid: convention-crlf\r\ntype: convention\r\nstatus: active\r\npaths:\r\n  - docs/**\r\n---\r\n"
	files[".ai/knowledge/conventions/unclosed.md"] = "---\nid: convention-unclosed\nstatus: active\npaths: [src/**]\n"
	files[".ai/knowledge/conventions/bare.md"] = "# no front matter\n"
	files[".ai/knowledge/features/пример.md"] = "---\nid: feature-example\ntype: feature\nstatus: active\n---\n"
	for _, status := range []string{"proposed", "rejected", "superseded", "deprecated", "banana"} {
		doc("features/"+status+".md", "id: feature-"+status+"\ntype: feature\nstatus: "+status+"\nload: always\n")
	}
	doc("adr/20260101-a.md", "id: adr-20260101-a\ntype: adr\nstatus: accepted\ndate: 2026-01-01\ndomains: [ship]\nsummary: shipped\n")
	doc("sources/style.md", head("convention-style", "active")+"source: docs/style.md\npaths: [docs/**]\n")
	doc("sources/draft.md", head("convention-draft", "proposed")+"source: docs/adr/1.md\npaths: [drafts/**]\n")
	doc("conventions/list.md", "- id\n- status\n")
	doc("sources/adr.md", "id: adr-linked\ntype: adr\nstatus: accepted\nsource: docs/adr/1.md\n")
	doc("sources/gone.md", head("convention-gone", "active")+"source: docs/gone.md\npaths: [gone/**]\ndomains: [pay]\n")
	doc("domains/pay/RULES.md", "id: rule-pay\ntype: rule\nstatus: active\ndomains: [pay]\nsummary: pay rules\n")
	return files
}

func TestTheSamplesAreChosenFrom(t *testing.T) {
	t.Parallel()
	// Equal empty answers would prove nothing.
	_, b := jigProject(t, everySelector())
	got, warned := ourLines(b, knowledge.Selectors{Stage: "verify", Files: []string{"docs/x.md"}, Domains: []string{"pay"}})
	for _, want := range []string{"load: always", "requires: convention-chain-a", "load: stage; stage: verify", "linked by convention-style", "catalog:"} {
		if !strings.Contains(got, want) {
			t.Errorf("lacks %q:\n%s", want, got)
		}
	}
	if !slices.Contains(warned, ".ai/knowledge/conventions/duplicate.md") {
		t.Errorf("warned about %q", warned)
	}
}
