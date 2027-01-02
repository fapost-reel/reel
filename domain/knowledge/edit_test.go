package knowledge_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/fapost-reel/reel/domain/knowledge"
)

// rewritten is the file an edit of the document at p below the knowledge folder leaves.
func rewritten(b knowledge.Base, id, p, text string) (string, error) {
	edits, err := knowledge.Decide(b, today, knowledge.Decision{Verdict: knowledge.Edited, ID: id, Path: dir + p, Text: text})
	return string(edits[dir+p]), err
}

// Only the text under the front matter is the person's: the front matter stays byte for byte but for
// the day of the look, whatever it holds.
func TestAnEditKeepsTheFrontMatter(t *testing.T) {
	front := "---\nid: feature-a\ntype: feature\nstatus: active   # так\nsummary: \"Оплата: як є\"\npaths:\n  - \"pay/**\"\n"
	for name, c := range map[string]struct{ was, head, want string }{
		"a new day":          {front + "---\nold\n", front + "---\n", front + "reviewed_at: " + today + "\n---\nnew\n"},
		"a day replaced":     {front + "reviewed_at: 2026-01-01\n---\nold\n", front + "reviewed_at: 2026-01-01\n---\n", front + "reviewed_at: " + today + "\n---\nnew\n"},
		"a rule in the text": {front + "---\n\na\n\n---\n\nb\n", front + "---\n", front + "reviewed_at: " + today + "\n---\nnew\n"},
	} {
		b := base(project(nil, files{dir + "a.md": c.was}))
		if got := string(knowledge.Head(b.Docs[dir+"a.md"])); got != c.head {
			t.Errorf("%s: head %q", name, got)
		}
		got, err := rewritten(b, "feature-a", "a.md", "new\n")
		if err != nil || got != c.want {
			t.Errorf("%s: %q, %v", name, got, err)
		}
	}
	// A global document has none, and no day is written into it.
	b := base(project(nil))
	if got := knowledge.Head(b.Docs[dir+"RULES.md"]); len(got) != 0 {
		t.Errorf("%q", got)
	}
	if got, err := rewritten(b, "", "RULES.md", "# Rules\n\n- One.\n\n---\n"); err != nil || got != "# Rules\n\n- One.\n\n---\n" {
		t.Errorf("%q, %v", got, err)
	}
	// A text that would be read as front matter.
	if got, err := rewritten(b, "", "RULES.md", "---\nstatus: rejected\n---\n# Rules\n"); !errors.Is(err, knowledge.ErrInvalid) {
		t.Errorf("%q, %v", got, err)
	}
}

// What is not in force, is not the document's own text or would not come back from the page as it is
// takes no edit, and says why.
func TestWhatTakesNoEdit(t *testing.T) {
	b := base(project(files{
		"on.md":        feature("feature-on"),
		"draft.md":     "id: feature-draft\ntype: feature\nstatus: proposed\n",
		"no.md":        "id: feature-no\ntype: feature\nstatus: rejected\n",
		"old.md":       "id: adr-old\ntype: adr\nstatus: superseded\n",
		"link.md":      feature("feature-link", "source: docs/x.md"),
		"yaml.md":      feature("feature-yaml"),
		"anonymous.md": "type: feature\nstatus: active\n",
	}, files{
		"docs/x.md":      "x\n",
		dir + "plain.md": "# No front matter\n",
		dir + "crlf.md":  "---\n" + feature("feature-crlf") + "---\na\r\nb\n",
		dir + "bytes.md": "---\n" + feature("feature-bytes") + "---\n\xff\n",
		dir + "short.md": "---\n" + feature("feature-short") + "---",
	}))
	// The reader of a stage may find a link where the other finds none.
	b.YAML = func(block []byte) knowledge.YAML {
		out := knowledge.YAML{Scalars: map[string]string{"status": "active"}}
		if strings.Contains(string(block), "feature-yaml") {
			out.Scalars["source"] = "docs/x.md"
		}
		return out
	}
	for p, c := range map[string]struct{ id, says string }{
		"on.md": {"feature-on", ""}, "anonymous.md": {"", ""}, "GLOSSARY.md": {"", ""},
		"draft.md": {"feature-draft", "not in force"}, "no.md": {"feature-no", "not in force"}, "old.md": {"adr-old", "not in force"},
		"plain.md": {"", "not in force"}, "none.md": {"", "not in force"},
		"link.md": {"feature-link", "docs/x.md"}, "yaml.md": {"feature-yaml", "docs/x.md"},
		"crlf.md": {"feature-crlf", "line"}, "bytes.md": {"feature-bytes", "UTF-8"}, "short.md": {"feature-short", "front matter"},
	} {
		err := knowledge.Editable(b, dir+p)
		_, sent := rewritten(b, c.id, p, "new\n")
		if c.says == "" {
			if err != nil || sent != nil {
				t.Errorf("%s: %v, %v", p, err, sent)
			}
			continue
		}
		for _, err := range []error{err, sent} {
			if !errors.Is(err, knowledge.ErrInvalid) || !strings.Contains(err.Error(), c.says) {
				t.Errorf("%s: %v", p, err)
			}
		}
	}
}

// A text that says nothing, changes nothing or is not what a page writes is refused, and so is a
// document that is another by now than the one that was named.
func TestAnEditThatIsNone(t *testing.T) {
	b := base(project(files{"on.md": feature("feature-on")}))
	for name, c := range map[string]struct{ id, text, says string }{
		"empty":        {"feature-on", " \n\n", "no text"},
		"the same":     {"feature-on", "body of on.md\n", "the same"},
		"no UTF-8":     {"feature-on", "\xff\n", "UTF-8"},
		"a CR":         {"feature-on", "a\r\nb\n", "line"},
		"another id":   {"fixes-everything", "new\n", "feature-on"},
		"an id of own": {"", "new\n", "feature-on"},
	} {
		if got, err := rewritten(b, c.id, "on.md", c.text); !errors.Is(err, knowledge.ErrInvalid) || !strings.Contains(err.Error(), c.says) {
			t.Errorf("%s: %q, %v", name, got, err)
		}
	}
	// A global document has no id, and takes none from whoever asks.
	if _, err := rewritten(b, "closes-7", "RULES.md", "new\n"); !errors.Is(err, knowledge.ErrInvalid) {
		t.Errorf("%v", err)
	}
}

// A document is called by its id, and one without by its file.
func TestTheNameOfADocument(t *testing.T) {
	for want, d := range map[string]knowledge.Decision{
		"feature-a":     {ID: "feature-a", Path: dir + "features/a.md"},
		"RULES.md":      {Path: dir + "RULES.md"},
		"features/a.md": {Path: dir + "features/a.md"},
	} {
		if got := d.Name(); got != want {
			t.Errorf("%q, not %q", got, want)
		}
	}
}
