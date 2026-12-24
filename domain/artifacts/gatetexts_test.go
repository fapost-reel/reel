package artifacts_test

import (
	"bytes"
	"testing"

	a "github.com/fapost-reel/reel/domain/artifacts"
)

// The record of a gate is what a yes names, so it is read back byte for byte, and a gate of one text
// stays the bytes it always was.
func TestTheRecordOfAGateReadsOneWay(t *testing.T) {
	const design = "# Design\r\n\n<b> & \"c\" \\\n\n## Gate questions\n\nNone.\n"
	three := a.GateTexts{Specification: []byte("# S\n\n```\n{}\n```\n"), Alternatives: []byte("# A \u2028\n"), Design: []byte(design)}
	record := three.Encode()
	if bytes.Equal(record, three.Design) {
		t.Fatal("the specification and the alternatives are not in the record")
	}
	got := a.DecodeGate(record)
	if !bytes.Equal(got.Specification, three.Specification) || !bytes.Equal(got.Alternatives, three.Alternatives) || string(got.Design) != design {
		t.Errorf("%q %q %q", got.Specification, got.Alternatives, got.Design)
	}
	if alone := (a.GateTexts{Specification: []byte("s"), Design: []byte(design)}).Encode(); string(alone) != design {
		t.Errorf("a gate without alternatives is %q", alone)
	}
	for name, text := range map[string]string{
		"a design":           design,
		"another object":     `{"design":"x"}`,
		"a field more":       `{"specification":"s","alternatives":"a","design":"d","more":1}`,
		"no design":          `{"specification":"s","alternatives":"a","design":""}`,
		"no alternatives":    `{"specification":"s","design":"d"}`,
		"something behind":   `{"specification":"s","alternatives":"a","design":"d"} {}`,
		"a design in braces": "{}\n\n## Gate questions\n\nNone.\n",
	} {
		got := a.DecodeGate([]byte(text))
		if got.Specification != nil || got.Alternatives != nil || string(got.Design) != text {
			t.Errorf("%s: %q %q %q", name, got.Specification, got.Alternatives, got.Design)
		}
	}
}

func TestADocumentShownAtAGateIsWhole(t *testing.T) {
	for _, kind := range []a.Kind{a.Alternatives, a.Specification} {
		for name, text := range map[string]string{
			"empty":             "",
			"blank":             " \n\t\n",
			"front matter only": "---\nclass: T4\n---\n\n",
			"code never closed": "# A\n\n```\ncut",
			"a second block":    "# A\n\n~~~\nx\n~~~\n\n````\ny\n```\n",
			"not text":          "\xff\n",
		} {
			if err := a.CheckShown(kind, []byte(text)); err == nil {
				t.Errorf("%s %s passed", kind, name)
			}
		}
		if err := a.CheckShown(kind, []byte("---\nclass: T4\nclass_reason: money\n---\n# A\n\n```\nx\n```\n")); err != nil {
			t.Errorf("%s: %v", kind, err)
		}
	}
	if err := a.Check(a.Alternatives, []byte("# A\n\n```\n")); err == nil {
		t.Error("cut alternatives are published")
	}
	if err := a.Check(a.Alternatives, []byte("---\nclass: T9\n---\n# A\n")); err == nil {
		t.Error("a class Jig does not have")
	}
	if class, reason := a.AskedClass(a.Alternatives, []byte("---\nclass: T3\nclass_reason: a revert\n---\n# A\n")); class != "T3" || reason != "a revert" {
		t.Errorf("%q %q", class, reason)
	}
	// Only the document that is shown is held to the rule: a specification of another route is not.
	if err := a.Check(a.Specification, []byte("# S\n\n```\n")); err != nil {
		t.Error(err)
	}
}
