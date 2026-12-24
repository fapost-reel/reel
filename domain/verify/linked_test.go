package verify_test

import (
	"errors"
	"testing"

	"github.com/fapost-reel/reel/domain/verify"
)

// linked is a tree whose links have no text to read, as a snapshot's.
type linked struct{ *project }

func (l linked) Read(name string) ([]byte, error) {
	if l.Files()[name] {
		return nil, errors.New(name + " is a link")
	}
	return l.project.Read(name)
}

// A link among what a module reads ends no run of the checks: the profile says what it did not read.
func TestALinkedManifestIsSaid(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		profile, link string
		want          string
	}{
		"package.json":  {"node", "package.json", "node: checks: blocked (package.json is a link, which is not read)"},
		"composer.json": {"php", "composer.json", "php: checks: blocked (composer.json is a link, which is not read)"},
		"a test":        {"shell", "tests/b.t.sh", "shell: lint (shellcheck): pass (shellcheck unknown, scope: 1 files)"},
	} {
		p := &project{files: map[string]string{
			".ai/profiles/node/profile.yaml": nodeTable, ".ai/profiles/php/profile.yaml": phpTable, ".ai/profiles/shell/profile.yaml": shellTable,
			"a.sh": "", "tests/a.t.sh": "", c.link: "elsewhere",
		}, links: []string{c.link}, there: map[string]string{"tests/run.sh": "x"}}
		report, err := verify.Run(t.Context(), verify.Request{Profiles: []string{"generic", c.profile}, FullRun: "ci", Changed: []string{"a.sh"}, Stacks: true, Root: root, Base: "abc"}, linked{p}, p)
		if err != nil || len(report.Lines()) == 0 || report.Lines()[0] != c.want {
			t.Errorf("%s: %v %q, want %q", name, err, report.Lines(), c.want)
		}
	}
}
