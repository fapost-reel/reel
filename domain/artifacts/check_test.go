package artifacts_test

import (
	"strings"
	"testing"

	"github.com/fapost-reel/reel/domain/artifacts"
)

func TestAVerificationNamesItsResult(t *testing.T) {
	for content, ok := range map[string]bool{
		"---\nresult: passed\n---\n# V\n":   true,
		"---\nresult: failed\n---\n# V\n":   true,
		"---\nresult: \"passed\"\n---\n":    true,
		"# V\n\nresult: passed\n":           false,
		"---\nresult: ok\n---\n# V\n":       false,
		"---\nresult:\n---\n# V\n":          false,
		"---\nother: passed\n---\n# V\n":    false,
		"---\nresult: passed\n# V\n":        false,
		"---\nresult: [passed]\n---\n# V\n": false,
	} {
		if err := artifacts.Check(artifacts.Verification, []byte(content)); (err == nil) != ok {
			t.Errorf("%q: %v", content, err)
		}
	}
}

func TestKnownKinds(t *testing.T) {
	for kind, known := range map[artifacts.Kind]bool{artifacts.Brief: true, artifacts.Answers: true, artifacts.Verification: true, "": false, "diff": false} {
		if kind.Known() != known {
			t.Errorf("%q", kind)
		}
	}
}

func TestAPlanAReviewAndAPlanCheckHaveForms(t *testing.T) {
	for _, c := range []struct {
		kind    artifacts.Kind
		content string
		ok      bool
	}{
		{artifacts.Plan, "# Plan\n", true},
		{artifacts.Plan, " \n", false},
		{artifacts.Plan, "---\nclass: T9\n---\n# Plan\n", false},
		{artifacts.Review, "---\nresult: passed\n---\n# R\n", true},
		{artifacts.Review, "---\nresult: failed\n---\n# R\n", true},
		{artifacts.Review, "# R\n", false},
		{artifacts.PlanCheck, "---\nfindings: 0\n---\nNo findings\n", true},
		{artifacts.PlanCheck, "---\nfindings: 8\n---\n", true},
		{artifacts.PlanCheck, "---\nfindings: 9\n---\n", false},
		{artifacts.PlanCheck, "---\nfindings: -1\n---\n", false},
		{artifacts.PlanCheck, "---\nfindings: none\n---\n", false},
		{artifacts.PlanCheck, "No findings\n", false},
	} {
		if err := artifacts.Check(c.kind, []byte(c.content)); (err == nil) != c.ok {
			t.Errorf("%s %q: %v", c.kind, c.content, err)
		}
	}
}

// The class can be asked for by what analyses, what plans and what reports the change.
func TestAskedClass(t *testing.T) {
	front := "---\nclass: T1\nclass_reason: \"one line\"\n---\n# x\n"
	hash := strings.Repeat("a", 40)
	change, err := artifacts.EncodeChange(artifacts.ChangeContent{Summary: front, Base: hash, Tree: hash, Patch: "p"})
	if err != nil {
		t.Fatal(err)
	}
	for kind, content := range map[artifacts.Kind][]byte{artifacts.Specification: []byte(front), artifacts.Plan: []byte(front), artifacts.Change: change} {
		if class, reason := artifacts.AskedClass(kind, content); class != "T1" || reason != "one line" {
			t.Errorf("%s: %q %q", kind, class, reason)
		}
		if err := artifacts.Check(kind, content); err != nil {
			t.Errorf("%s: %v", kind, err)
		}
	}
	if class, _ := artifacts.AskedClass(artifacts.Review, []byte(front)); class != "" {
		t.Errorf("a review asks for %q", class)
	}
	bad, _ := artifacts.EncodeChange(artifacts.ChangeContent{Summary: "---\nclass: T7\n---\n", Base: hash, Tree: hash, Patch: "p"})
	if artifacts.Check(artifacts.Change, bad) == nil {
		t.Error("a change asks for a class that is none")
	}
}

func TestDidNotPass(t *testing.T) {
	failed, passed := []byte("---\nresult: failed\n---\n"), []byte("---\nresult: passed\n---\n")
	for _, kind := range []artifacts.Kind{artifacts.Verification, artifacts.Review} {
		if !artifacts.DidNotPass(kind, failed) || artifacts.DidNotPass(kind, passed) {
			t.Errorf("%s", kind)
		}
	}
	if artifacts.DidNotPass(artifacts.Specification, failed) {
		t.Error("a specification did not pass")
	}
}
