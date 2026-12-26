package verify_test

import (
	"slices"
	"testing"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/verify"
)

// Whether work is merged unasked is read from the lines Reel writes, so what this package writes has to
// be what that reading knows.
func TestTheReportSaysWhatRanHere(t *testing.T) {
	t.Parallel()
	mapped := map[string]string{}
	goes := func(full string, changed ...string) verify.Report {
		p := goProject(mapped)
		p.answer = func(line string) verify.Done { return verify.Done{Output: []byte("go version go9\n")} }
		return p.run(t, verify.Request{Profiles: []string{"generic", "go"}, FullRun: full, Changed: changed})
	}
	leaves := func() verify.Report {
		mapped[".ai/verify/go.map"] = "other/** -\n"
		defer delete(mapped, ".ai/verify/go.map")
		return goes("ci", "other/o.go")
	}
	unknown := func(profiles ...string) verify.Report {
		p := &project{files: map[string]string{".ai/profiles/dart/profile.yaml": "name: dart\n", ".ai/profiles/own/verify.sh": ""}}
		p.answer = func(string) verify.Done { return verify.Done{} }
		return p.run(t, verify.Request{Profiles: append([]string{"generic"}, profiles...), FullRun: "local", Stacks: true})
	}
	dropped := layered("extends: laravel\nchecks.tests.drop: true\nchecks.static.drop: true\nchecks.style.drop: true\nchecks.manifest.drop: true\n")
	for name, c := range map[string]struct {
		report  verify.Report
		ran     bool
		without []string
	}{
		"all of go":                   {goes("local"), true, nil},
		"a package under ci":          {goes("ci", "other/o.go"), true, nil},
		"documents under ci":          {goes("ci", "README.md"), true, nil},
		"code no check knows":         {goes("ci", "README.md", "tool.sql"), false, nil},
		"code the map leaves to CI":   {leaves(), false, nil},
		"go.mod under ci":             {goes("ci", "go.mod"), false, nil},
		"every check dropped":         {dropped.stacked(t, "ci", []string{"src/Foo.php"}, "own"), false, nil},
		"generic alone":               {unknown(), false, nil},
		"an unknown profile":          {unknown("dart"), false, []string{"dart"}},
		"an unknown profile and more": {unknown("own", "dart"), true, []string{"dart"}},
	} {
		if c.report.Verdict != verify.Passed {
			t.Errorf("%s: control: %s\n%s", name, c.report.Verdict, c.report.Section())
		}
		ran, without := artifacts.RanHere(verify.Document(c.report, []byte("---\nresult: passed\n---\nall is well\n")))
		if ran != c.ran || !slices.Equal(without, c.without) {
			t.Errorf("%s: %v %q, want %v %q\n%s", name, ran, without, c.ran, c.without, c.report.Section())
		}
	}
}
