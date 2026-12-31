package release

import (
	"strings"
	"testing"
)

func TestTheRulesAreReadWholeOrNotAtAll(t *testing.T) {
	doc := "# How\n\nNumber: VERSION\nNotes: docs/CHANGELOG.md\nTag: vX.Y.Z by a person\n\nA fix raises the last part.\n"
	got, err := ReadRules([]byte(doc))
	if want := (Rules{"VERSION", "docs/CHANGELOG.md", "vX.Y.Z by a person"}); err != nil || got != want {
		t.Fatalf("%+v %v", got, err)
	}
	if prefix, ok := got.Prefix(); !ok || prefix != "v" {
		t.Errorf("prefix %q %v", prefix, ok)
	}
	if got, err := ReadRules([]byte("Number: only in the tag\r\nNotes: none\r\nTag: X.Y.Z by CI\r\n")); err != nil || got != (Rules{"", "", "X.Y.Z by CI"}) {
		t.Errorf("%+v %v", got, err)
	}
	for name, change := range map[string][2]string{
		"a line missing":         {"Notes: docs/CHANGELOG.md\n", ""},
		"a line without value":   {"docs/CHANGELOG.md", ""},
		"a line twice":           {"Number: VERSION\n", "Number: VERSION\nNumber: other\n"},
		"a tag without its doer": {"vX.Y.Z by a person", "vX.Y.Z"},
		"a tag of no form":       {"vX.Y.Z by a person", "when ready"},
		"outside":                {"VERSION", "../VERSION"},
		"absolute":               {"VERSION", "/etc/passwd"},
		"git's":                  {"VERSION", ".GIT/config"},
		"git's below":            {"VERSION", "sub/.git/config"},
		"reel's knowledge":       {"VERSION", ".ai/state"},
		"a backslash":            {"VERSION", `a\b`},
		"neither file nor tag":   {"Number: VERSION\nNotes: docs/CHANGELOG.md\nTag: vX.Y.Z by a person", "Number: only in the tag\nNotes: none\nTag: none"},
	} {
		if got, err := ReadRules([]byte(strings.Replace(doc, change[0], change[1], 1))); err == nil {
			t.Errorf("%s: read as %+v", name, got)
		}
	}
}

func TestTheWrittenRulesReadBack(t *testing.T) {
	for _, r := range []Rules{
		{"VERSION", "CHANGELOG.md", "vX.Y.Z by a person"},
		{"package.json", "", ""},
		{"", "NEWS", "release-X.Y.Z by CI"},
	} {
		doc, err := WriteRules(r, "A fix raises the last part.", "2026-12-26")
		if err != nil {
			t.Fatal(err)
		}
		if got, err := ReadRules(doc); err != nil || got != r {
			t.Errorf("%+v read back as %+v, %v", r, got, err)
		}
	}
	for name, words := range map[string]string{"none": " ", "a line of the rules": "Notes: x\n"} {
		if _, err := WriteRules(Rules{"VERSION", "", ""}, words, "2026-12-26"); err == nil {
			t.Errorf("%s is written", name)
		}
	}
	if _, err := WriteRules(Rules{"a\nNotes: b", "", ""}, "x", "2026-12-26"); err == nil {
		t.Error("an answer of two lines is written")
	}
}

// What raises the number is read back from the document it was written into.
func TestTheWordsOnWhatRaisesTheNumber(t *testing.T) {
	text, err := WriteRules(Rules{Number: "VERSION", Tag: "vX.Y.Z by a person"}, "A break raises the first part.\n\nA fix the last.", "2026-12-31")
	if err != nil {
		t.Fatal(err)
	}
	if got := Raises(text); got != "A break raises the first part.\n\nA fix the last." {
		t.Errorf("%q", got)
	}
	if got := Raises([]byte("Number: VERSION\n")); got != "" {
		t.Errorf("%q", got)
	}
}
