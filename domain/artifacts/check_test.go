package artifacts_test

import (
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
