package knowledge_test

import (
	"reflect"
	"testing"

	"github.com/fapost-reel/reel/domain/knowledge"
)

// The files a page names for a glob are those a stage is given the document for.
func TestBindsNamesTheFilesAStageMatches(t *testing.T) {
	b := base(project(files{
		"a.md": feature("a", "paths: [app/*.go, \"web/**/*.vue\", docs/, none/*]"),
		"n.md": feature("n"),
	}, files{"app/x.go": "x", "app/sub/y.go": "y", "web/pages/Home.vue": "v", "web/pages/deep/Two.vue": "v", "docs/a.md": "d", "other.go": "o"}))
	got := knowledge.Binds(b, dir+"a.md")
	want := []knowledge.Glob{
		{Pattern: "app/*.go", Files: []string{"app/sub/y.go", "app/x.go"}},
		{Pattern: "web/**/*.vue", Files: []string{"web/pages/Home.vue", "web/pages/deep/Two.vue"}},
		{Pattern: "docs/", Files: []string{"docs/a.md"}},
		{Pattern: "none/*"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("%+v", got)
	}
	// What a stage is given by a file is what the glob names it for.
	for _, glob := range got {
		for _, f := range glob.Files {
			c, err := knowledge.Resolve(b, knowledge.Selectors{Files: []string{f}})
			if err != nil || len(c.Required) == 0 {
				t.Errorf("%s: %+v, %v", f, c.Required, err)
			}
		}
	}
	if got := knowledge.Binds(b, dir+"n.md"); len(got) != 0 {
		t.Errorf("without paths: %+v", got)
	}
}
