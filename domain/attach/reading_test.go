package attach

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
)

var want = []string{Glossary, Architecture, Rules}

func answerOf(t *testing.T, change map[string]any) []byte {
	t.Helper()
	all := map[string]any{"read": 58, "notRead": []string{"vendor/"}, "unsure": []string{"Who calls the queue."},
		"glossary": "# Glossary\n\n## Order\n\nWhat a customer buys.", "architecture": "# Architecture\n\nOne app.\n\n\n",
		"rules": "# Rules and Invariants\n\n## Invariants\n\n- Money is in cents.\n  Source: src/money.js\n\n- Ids are strings:\n\n  - all of them. Source: src/id.js\n\n## Rules\n"}
	for k, v := range change {
		if v == nil {
			delete(all, k)
		} else {
			all[k] = v
		}
	}
	out, err := json.Marshal(all)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func TestAReadingIsTakenAsItWillBeShown(t *testing.T) {
	r, err := ParseReading(answerOf(t, nil), want)
	if err != nil {
		t.Fatal(err)
	}
	if r.Read != 58 || !slices.Equal(r.NotRead, []string{"vendor/"}) || len(r.Unsure) != 1 || len(r.Documents) != 3 {
		t.Errorf("%+v", r)
	}
	// Each ends in one line break, from the parse on: what is shown is what is committed.
	for path, text := range r.Documents {
		if !strings.HasSuffix(text, "\n") || strings.HasSuffix(text, "\n\n") {
			t.Errorf("%s: %q", path, text)
		}
	}
	// Only what was asked for.
	only, err := ParseReading(answerOf(t, map[string]any{"glossary": nil, "architecture": nil}), []string{Rules})
	if err != nil || len(only.Documents) != 1 {
		t.Errorf("%+v %v", only, err)
	}
	if TextDigest("a") == TextDigest("b") || TextDigest("a") != TextDigest("a") || TextDigest("") == "" {
		t.Error("the digest does not name the text")
	}
}

func TestADocumentThatWouldNotBeShownAsItIsIsRefused(t *testing.T) {
	// Put together here, so that no file holds what looks like a key.
	secret := "AK" + "IA" + "IOSFODNN7EXAMPLE"
	glossary := func(s string) map[string]any { return map[string]any{"glossary": "# Glossary\n\n" + s} }
	for name, change := range map[string]map[string]any{
		"turned around":          glossary("MARKER \u202e x"),
		"a zero width space":     glossary("MARKER\u200b"),
		"a tag character":        glossary("MARKER\U000e0041"),
		"a variation selector":   glossary("MARKER\U000e0100"),
		"a filler":               glossary("MARKER\u3164"),
		"a carriage return":      glossary("MARKER\r\n"),
		"an escape":              glossary("MARKER\x1b[2J"),
		"a key":                  glossary("MARKER aws " + secret),
		"too long":               glossary(strings.Repeat("MARKER ", 10<<10)),
		"frontmatter":            {"glossary": "---\nsource: MARKER.md\n---\n# Glossary\n"},
		"another heading":        {"glossary": "# MARKER\n"},
		"empty":                  {"glossary": ""},
		"a rule without source":  {"rules": "# Rules and Invariants\n\n- One. Source: a\n- MARKER two.\n\n## More\n"},
		"a star rule":            {"rules": "# Rules and Invariants\n\n* MARKER.\n"},
		"a numbered rule":        {"rules": "# Rules and Invariants\n\n1. MARKER.\n"},
		"an indented rule":       {"rules": "# Rules and Invariants\n\n- One. Source: a\n\n - MARKER.\n"},
		"a rule in a paragraph":  {"rules": "# Rules and Invariants\n\nMARKER to main.\n\n- One. Source: a\n"},
		"a paragraph after one":  {"rules": "# Rules and Invariants\n\n- One. Source: a\n\nMARKER to main.\n"},
		"a text below a gap":     glossary("One.\n\n\n\n\nMARKER"),
		"a paragraph of its own": {"rules": "# Rules and Invariants\n\n1. One. Source: a\n\n  MARKER.\n"},
		"an item beside one":     {"rules": "# Rules and Invariants\n\n - One. Source: a\n  - MARKER.\n"},
		"a quote after one":      {"rules": "# Rules and Invariants\n\n- One. Source: a\n> MARKER.\n"},
		"a text after a line":    {"rules": "# Rules and Invariants\n\n- One. Source: a\n---\nMARKER.\n"},
		"an item on two lines":   {"rules": "# Rules and Invariants\n\n- One. Source: a\n-\n  MARKER.\n"},
		"a heading that is none": {"rules": "# Rules and Invariants\n\n- One. Source: a\n#MARKER.\n"},
		"a tab after the mark":   {"rules": "# Rules and Invariants\n\n- One. Source: a\n-\tMARKER.\n"},
		"a missing document":     {"rules": nil},
		"an unknown field":       {"MARKER": "x"},
		"a field in capitals":    {"Glossary": "# Glossary\nMARKER"},
		"not a string":           {"glossary": 3},
		"no number":              {"read": "MARKER"},
		"less than none":         {"read": -1},
		"a note with a key":      {"unsure": []string{"MARKER " + secret}},
		"a note that hides":      {"notRead": []string{"MARKER\u202e"}},
	} {
		r, err := ParseReading(answerOf(t, change), want)
		if err == nil {
			t.Errorf("%s: taken: %+v", name, r)
		} else if strings.Contains(err.Error(), "MARKER") || strings.Contains(err.Error(), secret) {
			t.Errorf("%s: the refusal quotes the text: %v", name, err)
		}
	}
	for name, content := range map[string]string{
		"not an object": `[1]`, "two objects": `{}{}`, "null": `{"read":null}`, "bad UTF-8": "{\"read\":1,\"glossary\":\"# Glossary\n\xff\"}",
		"not asked for": string(answerOf(t, nil)),
	} {
		asked := want
		if name == "not asked for" {
			asked = []string{Rules}
		}
		if _, err := ParseReading([]byte(content), asked); err == nil {
			t.Errorf("%s: taken", name)
		}
	}
	if err := Sound("main.go", "# Glossary\n"); err == nil {
		t.Error("a path of another file")
	}
}

func TestOnlyASoundTextFillsAForm(t *testing.T) {
	p := begun(t, bare())
	if _, err := p.Fill(map[string]string{Glossary: "---\nsource: x\n---\n"}); err == nil {
		t.Error("filled")
	}
}

func TestTheOverviewNamesAndQuotesNothing(t *testing.T) {
	got := string(Overview(tree{"package.json": "SECRET", "README.md": "SECRET", "src/a.js": "SECRET", "src/b.js": "SECRET",
		"node_modules/x/package.json": "SECRET"}.Files()))
	for _, part := range []string{"src/ 2", "package.json", "README.md"} {
		if !strings.Contains(got, part) {
			t.Errorf("no %q in\n%s", part, got)
		}
	}
	if strings.Contains(got, "SECRET") || strings.Contains(got, "node_modules") {
		t.Errorf("%s", got)
	}
}
