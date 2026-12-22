package jigformat

import (
	"slices"
	"strings"
	"testing"
)

const doc = "---\r\n" +
	"id: rule-x # keep me\r\n" +
	"summary: \"Terms: a, b\"\n" +
	"single: 'x # y'   # tail\n" +
	"glued: a#b\n" +
	"domains: [core, \"a, b\", 'c']   # inline\n" +
	"paths:\n" +
	"# why\n" +
	"  - \"src/**\"  # sources\n" +
	"\n" +
	"- docs/*.md\n" +
	"none: []\n" +
	"empty:\n" +
	"note:    # nothing yet\n" +
	"block: |\n" +
	"  text\n" +
	"folded: one\n" +
	"  two\n" +
	"flow: [a,\n" +
	"  b]\n" +
	"x-owner: me\n" +
	"_p: 3\n" +
	"x_unknown: 1\n" +
	"x_unknown: 2\n" +
	"---\n" +
	"# Body\n" +
	"id: not a field\n" +
	"---\r\n"

func TestDocumentRoundTrip(t *testing.T) {
	for _, in := range append(slices.Clone(hand), doc, "---\n", "---\nid: x\n", "---\n---", "\xef\xbb\xbf---\n---\n") {
		if got := string(ParseDocument([]byte(in)).Bytes()); got != in {
			t.Errorf("ParseDocument(%q).Bytes() = %q", in, got)
		}
	}
}

func TestDocumentReads(t *testing.T) {
	d := ParseDocument([]byte(doc))
	if !d.HasFrontmatter() {
		t.Fatal("front matter not found")
	}
	scalars := map[string]string{
		"id": "rule-x", "summary": "Terms: a, b", "single": "x # y", "glued": "a#b",
		"empty": "", "note": "", "x-owner": "me", "_p": "3", "x_unknown": "1",
	}
	for key, want := range scalars {
		if got, ok := d.Get(key); !ok || got != want {
			t.Errorf("Get(%q) = %q, %v; want %q", key, got, ok, want)
		}
		if _, ok := d.List(key); ok {
			t.Errorf("List(%q) read a scalar as a list", key)
		}
	}
	listed := map[string][]string{
		"domains": {"core", "a, b", "c"}, "paths": {"src/**", "docs/*.md"}, "none": {},
	}
	for key, want := range listed {
		if got, ok := d.List(key); !ok || !slices.Equal(got, want) {
			t.Errorf("List(%q) = %q, %v; want %q", key, got, ok, want)
		}
		if got, ok := d.Get(key); ok {
			t.Errorf("Get(%q) read a list as the scalar %q", key, got)
		}
	}
	for _, key := range []string{"block", "folded", "flow", "absent"} {
		if got, ok := d.Get(key); ok {
			t.Errorf("Get(%q) = %q for a value that is not one line", key, got)
		}
	}
	keys := []string{"id", "summary", "single", "glued", "domains", "paths", "none", "empty", "note", "block", "folded", "flow", "x-owner", "_p", "x_unknown", "x_unknown"}
	if !slices.Equal(d.Keys(), keys) {
		t.Errorf("Keys() = %q", d.Keys())
	}
	if want := "# Body\nid: not a field\n---\r\n"; string(d.Body()) != want {
		t.Errorf("Body() = %q", d.Body())
	}
}

func TestDocumentWithoutFrontmatter(t *testing.T) {
	for _, in := range []string{"", "# Title\n---\nid: x\n---\n", "---\nid: x\n", "--- \nid: x\n---\n", "---\nid: x\n--- \n"} {
		d := ParseDocument([]byte(in))
		if d.HasFrontmatter() || d.Keys() != nil {
			t.Errorf("%q: front matter found", in)
		}
		if string(d.Body()) != in {
			t.Errorf("%q: Body() = %q", in, d.Body())
		}
		if err := d.Set("id", "y"); err == nil || string(d.Bytes()) != in {
			t.Errorf("%q: Set was accepted or changed the file: %q", in, d.Bytes())
		}
	}
}

func TestDocumentSet(t *testing.T) {
	cases := []struct{ name, in, key, value, want string }{
		{"keeps comment and ending", "a: old   # why\r\n", "a", "new", "a: new   # why\r\n"},
		{"keeps quotes", "a: \"x: y\"\n", "a", "plain", "a: \"plain\"\n"},
		{"single quotes become double", "a: 'x'\n", "a", "y", "a: \"y\"\n"},
		{"quotes colon", "a: x\n", "a", "k: v", "a: \"k: v\"\n"},
		{"quotes trailing colon", "a: x\n", "a", "k:", "a: \"k:\"\n"},
		{"quotes reserved start", "a: x\n", "a", "*.md", "a: \"*.md\"\n"},
		{"quotes bracket", "a: x\n", "a", "[id]", "a: \"[id]\"\n"},
		{"quotes dash space", "a: x\n", "a", "- x", "a: \"- x\"\n"},
		{"plain dash", "a: x\n", "a", "-x", "a: -x\n"},
		{"to empty", "a: x # c\n", "a", "", "a: \"\" # c\n"},
		{"backslash plain", "a: x\n", "a", `C:\x`, "a: C:\\x\n"},
		{"backslash leaves quotes", "a: \"x\"\n", "a", `C:\x`, "a: C:\\x\n"},
		{"empty with comment", "a:    # nothing yet\n", "a", "v", "a:    v # nothing yet\n"},
		{"no blank after colon", "a:\n", "a", "v", "a: v\n"},
		{"first of repeats", "a: 1\na: 2\n", "a", "3", "a: 3\na: 2\n"},
		{"new key", "a: 1\n", "b", "2", "a: 1\nb: 2\n"},
	}
	for _, c := range cases {
		// The body repeats the key to show that only the front matter is edited.
		d := ParseDocument([]byte("---\n" + c.in + "---\na: body"))
		if err := d.Set(c.key, c.value); err != nil {
			t.Errorf("%s: %v", c.name, err)
			continue
		}
		if got, want := string(d.Bytes()), "---\n"+c.want+"---\na: body"; got != want {
			t.Errorf("%s: got %q, want %q", c.name, got, want)
		}
		if got, ok := d.Get(c.key); !ok || got != c.value {
			t.Errorf("%s: reads back %q, want %q", c.name, got, c.value)
		}
	}
}

// Every other line stays: lists, comments, quotes, unknown and repeated keys, and the body.
func TestDocumentSetKeepsTheRest(t *testing.T) {
	d := ParseDocument([]byte(doc))
	if err := d.Set("id", "rule-y"); err != nil {
		t.Fatal(err)
	}
	want := strings.Replace(doc, "id: rule-x # keep me\r\n", "id: rule-y # keep me\r\n", 1)
	if got := string(d.Bytes()); got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestDocumentSetNewKeyTakesEnding(t *testing.T) {
	d := ParseDocument([]byte("---\r\na: 1\r\n---"))
	if err := d.Set("b", "2"); err != nil {
		t.Fatal(err)
	}
	if got, want := string(d.Bytes()), "---\r\na: 1\r\nb: 2\r\n---"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestDocumentSetRefuses(t *testing.T) {
	refused := func(key, value string) {
		t.Helper()
		d := ParseDocument([]byte(doc))
		if err := d.Set(key, value); err == nil {
			t.Errorf("Set(%q, %q) was accepted", key, value)
		}
		if got := string(d.Bytes()); got != doc {
			t.Errorf("Set(%q, %q) changed the file: %q", key, value, got)
		}
	}
	for _, value := range []string{"a # b", "a#b", `say "x"`, "x\ny", "x\r", "x\x00", " x", "x ", "\tx", `k: \v`} {
		refused("id", value)
	}
	for _, key := range []string{"domains", "paths", "none", "block", "folded", "flow"} {
		refused(key, "x")
	}
	refused("bad key", "x")
	refused("x-new", "x")
}
