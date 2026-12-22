package knowledge_test

import (
	"strings"
	"testing"

	"github.com/fapost-reel/reel/domain/knowledge"
)

func TestOnlyAcceptedKnowledgeReachesAStage(t *testing.T) {
	doc := func(front, body string) []byte { return []byte("---\n" + front + "---\n\n" + body) }
	files := knowledge.Files{
		".ai/knowledge/RULES.md":                []byte("# Rules\n\nNever guess.\n"),
		".ai/knowledge/ARCHITECTURE.md":         []byte("# Architecture\n\nOne core.\n"),
		".ai/knowledge/GLOSSARY.md":             []byte("# Glossary\r\n\r\nRun.\r\n"),
		".ai/knowledge/adr/b.md":                doc("type: adr\nstatus: accepted\nsummary: \"Why b: so.\"\npaths:\n  - \"src/**\"\n  - go.mod\n", "BODY-B\n"),
		".ai/knowledge/conventions/a.md":        doc("type: convention\nstatus: active\nsummary: How a.\npaths: []\n", "BODY-A\n"),
		".ai/knowledge/domains/pay/RULES.md":    doc("type: rule\nstatus: active\nsummary: Payment rules.\npaths: [pay/**]\n", "BODY-PAY\n"),
		".ai/knowledge/conventions/proposed.md": doc("type: convention\nstatus: proposed\nsummary: SECRET-PROPOSED\n", "x\n"),
		".ai/knowledge/adr/old.md":              doc("type: adr\nstatus: superseded\nsummary: SECRET-OLD\n", "x\n"),
		".ai/knowledge/features/no.md":          doc("type: feature\nstatus: rejected\nsummary: SECRET-REJECTED\n", "x\n"),
		".ai/knowledge/features/bare.md":        []byte("# SECRET-BARE\n"),
		".ai/knowledge/features/blank.md":       doc("type: feature\nsummary: SECRET-NO-STATUS\n", "x\n"),
		".ai/knowledge/notes.txt":               []byte("SECRET-TEXT\n"),
	}
	got := string(knowledge.Build(files))
	for _, want := range []string{
		"Never guess.", "One core.", "Run.",
		"- `.ai/knowledge/adr/b.md` (adr): Why b: so. Paths: `src/**`, `go.mod`",
		"- `.ai/knowledge/conventions/a.md` (convention): How a.\n",
		"- `.ai/knowledge/domains/pay/RULES.md` (rule): Payment rules. Paths: `pay/**`",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("lacks %q:\n%s", want, got)
		}
	}
	for _, not := range []string{"SECRET", "BODY", "\r"} {
		if strings.Contains(got, not) {
			t.Errorf("has %q:\n%s", not, got)
		}
	}
	at := func(s string) int { return strings.Index(got, s) }
	if !(at("Never guess.") < at("One core.") && at("One core.") < at("Run.") && at("adr/b.md") < at("conventions/a.md")) {
		t.Errorf("order:\n%s", got)
	}
	for range 20 {
		if string(knowledge.Build(files)) != got {
			t.Fatal("the order is not fixed")
		}
	}
	files[".ai/knowledge/RULES.md"] = doc("type: rule\nstatus: proposed\n", "SECRET-RULE\n")
	if strings.Contains(string(knowledge.Build(files)), "SECRET") {
		t.Error("proposed rules reach a stage")
	}
	if got := knowledge.Build(nil); len(got) != 0 {
		t.Errorf("nothing there gives %q", got)
	}
}
