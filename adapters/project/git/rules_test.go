package git

import (
	"context"
	"testing"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/knowledge"
	"github.com/fapost-reel/reel/domain/release"
)

// The rules of a release Reel writes are a knowledge document Jig's check finds nothing wrong with.
func TestTheRulesReelWritesAreSoundKnowledge(t *testing.T) {
	t.Parallel()
	rules := release.Rules{Number: "VERSION", Notes: "CHANGELOG.md", Tag: "vX.Y.Z by a person"}
	doc, err := release.WriteRules(rules, "A fix raises the last part.\n\n- a: colon", "2026-12-26")
	if err != nil {
		t.Fatal(err)
	}
	r, commit := newRepo(t, map[string]string{artifacts.ReleaseRulesFile: string(doc), "VERSION": "1\n", "CHANGELOG.md": "\n"})
	base, err := Source{}.Knowledge(context.Background(), r.root, commit)
	if err != nil {
		t.Fatal(err)
	}
	if found := knowledge.Check(base, true); len(found) != 0 || len(base.Docs) != 1 {
		t.Errorf("%+v, %d documents", found, len(base.Docs))
	}
}
