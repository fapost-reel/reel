package git

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/fapost-reel/reel/domain/knowledge"
)

// faulty is a project with a document for each rule of the check.
func faulty() map[string]string {
	files := map[string]string{
		".ai/knowledge/GLOSSARY.md": "# G\n", ".ai/knowledge/ARCHITECTURE.md": "# A\n",
		".ai/knowledge/RULES.md": "# R\n[gone](nothing.md)\n",
		"docs/a.md":              "a\n", "docs/b.md": "b\n", "src/a.txt": "x\n", "README.md": "x\n",
	}
	doc := func(path, front string) { files[".ai/knowledge/"+path] = "---\n" + front + "---\n" }
	head := "type: feature\nstatus: active\nsummary: S.\ndomains: [x]\n"
	plain := func(name, more string) { doc("features/"+name+".md", "id: feature-"+name+"\n"+head+more) }
	plain("sound", "paths: [src/]\nrequires: [feature-chain]\n")
	plain("chain", "")
	plain("colon", "summary2: Terms: a, b\n")
	doc("features/nested.md", "id: feature-nested\ntype: feature\nstatus: active\nsummary: Terms: a, b\ndomains: [x]\n")
	doc("features/all-faults.md", "id: feature-faults\ntype: feature\nstatus: active\nsummary: Terms: a, b\ndomains: [x]\nid: second\npaths: [y, z\n")
	plain("duplicate", "id: other\n")
	plain("open", "paths: [a, b\n")
	plain("alias", "paths: [*.md, *.md]\n")
	doc("features/at.md", "id: feature-at\ntype: feature\nstatus: active\nsummary: @home\npaths: [\"*.md\"]\n")
	plain("tag", "paths: [!gen/**, b]\n")
	plain("globs", "paths: [nothing/**, READM?.md]\nreviewed_at: yesterday\nsupersedes: feature-gone\nload: sometimes\n")
	plain("lists", "topics: [Bad, -x, ok]\nstages: [nonsense, plan]\n")
	plain("stage", "load: stage\nstages: []\n")
	plain("needs", "requires: [feature-nope, feature-old, feature-loop]\n")
	plain("loop", "requires: [feature-needs]\n")
	doc("features/old.md", "id: feature-old\ntype: feature\nstatus: deprecated\ndomains: [x]\n")
	doc("features/superseded.md", "id: feature-superseded\ntype: feature\nstatus: superseded\ndomains: [x]\n")
	doc("features/bare.md", "id: BAD ID\ntype: bogus\nstatus: weird\n")
	doc("domains/pay/RULES.md", "id: rule-pay\ntype: rule\nstatus: active\nsummary: S.\ndomains: [other]\n")
	files[".ai/knowledge/features/none.md"] = "no front matter\n"
	files[".ai/knowledge/features/links.md"] = "---\nid: feature-links\n" + head + "---\n[ok](sound.md#a) [web](https://x.y/z) [abs](/etc/passwd) [bad](missing.md) [dir](../features/) [nodir](nodir/x.md)\n"
	adr := func(name, date string) {
		doc("adr/"+name+".md", "id: adr-"+strings.ToLower(strings.ReplaceAll(name, "_", "-"))+"\ntype: adr\nstatus: accepted\nsummary: S.\ndomains: [x]\n"+date)
	}
	for name, date := range map[string]string{
		"0001-again": "2026-01-01", "0001-legacy": "2026-01-01", "20260918-Bad_Slug": "2026-09-18", "20260918-mismatch": "2026-09-19",
		"20260932-day": "2026-09-32", "random": "01/01/2026", "20260100-zero": "2026-01-00",
	} {
		adr(name, "date: "+date+"\n")
	}
	adr("20260919-nodate", "")
	for name, more := range map[string]string{
		"ok": "source: docs/a.md\n", "twice": "source: docs/a.md\n", "untracked": "source: docs/none.md\n",
		"inside": "source: .ai/x.md\n", "dots": "source: docs/../docs/b.md\n",
	} {
		doc("sources/"+name+".md", "id: convention-"+name+"\ntype: convention\nstatus: active\nsummary: S.\ndomains: [x]\n"+more)
	}
	doc("sources/rule.md", "id: rule-linked\ntype: rule\nstatus: active\nsummary: S.\ndomains: [x]\nsource: docs/b.md\n")
	// A document without a status, whose requirements Jig reads in its status's place.
	doc("features/unstated.md", "id: feature-unstated\ntype: feature\nrequires: [feature-nowhere]\n")
	plain("on-unstated", "requires: [feature-unstated]\n")
	doc("features/unstated-loop.md", "id: feature-unstated-loop\ntype: feature\nrequires: [feature-back]\n")
	plain("back", "requires: [feature-unstated-loop]\n")
	doc("features/twin.md", "id: feature-sound\n"+head)
	plain("underscore", "topics: [a_b]\n")
	doc("adr/20260920-kind.md", "id: feature-kind\n"+head)
	doc("sources/rejected.md", "id: convention-rejected\ntype: convention\nstatus: rejected\nsource: /etc/passwd\n")
	files[".ai/knowledge/features/outside.md"] = "---\nid: feature-outside\n" + head + "---\n[up](../../../outside.md) [mid](../features/./x/../sound.md)\n"
	return files
}

// The words of a YAML library differ; the line and the refusal do not.
var libraryWords = regexp.MustCompile(`(invalid frontmatter, line \d+): .*?(; (quote the value|a field may be missing))`)

func ruled(line string) string { return libraryWords.ReplaceAllString(line, "$1$2") }

func TestCheckFindsWhatJigFinds(t *testing.T) {
	t.Parallel()
	jig := runJig(t)
	corpus := under(t, "../../../domain/jigformat/testdata/corpus/jig/knowledge", ".ai/knowledge/")
	for name, files := range map[string]map[string]string{
		"faults": faulty(), "every selector": everySelector(), "corpus": corpus,
		"this repository": under(t, "../../../.ai/knowledge", ".ai/knowledge/"),
	} {
		r, b := jigProject(t, files)
		stdout, stderr, _ := jig(r.root, "", "knowledge", "check")
		var theirs []string
		for _, line := range strings.Split(strings.TrimSpace(stdout), "\n") {
			theirs = append(theirs, ruled(line))
		}
		var got []string
		failures, warnings := 0, 0
		for _, f := range knowledge.Check(b, true) {
			got = append(got, ruled(string(f.Level)+" "+f.Path+": "+f.Message))
			if f.Level == knowledge.Failure {
				failures++
			} else {
				warnings++
			}
		}
		got = append(got, "knowledge check: "+strconv.Itoa(len(b.Docs))+" documents, "+strconv.Itoa(failures)+" failures, "+strconv.Itoa(warnings)+" warnings")
		if !slices.Equal(got, theirs) {
			t.Errorf("%s: %s\nReel:\n%s\nJig:\n%s", name, stderr, strings.Join(got, "\n"), strings.Join(theirs, "\n"))
		}
	}
}
