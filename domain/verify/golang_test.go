package verify_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/fapost-reel/reel/domain/verify"
)

// listing answers go list as the toolchain would for goProject.
func listing(line string) (verify.Done, bool) {
	switch {
	case strings.Contains(line, "{{.ImportPath}} {{.Dir}}"):
		return verify.Done{Output: []byte("example.com/x/internal/foo /w/tree/internal/foo\nexample.com/x/cmd/bar /w/tree/cmd/bar\nexample.com/x/other /w/tree/other\n")}, true
	case strings.Contains(line, "{{.Dir}} {{join .Deps"):
		return verify.Done{Output: []byte("/w/tree/internal/foo fmt\n/w/tree/cmd/bar example.com/x/internal/foo fmt\n/w/tree/other fmt\n")}, true
	}
	return verify.Done{}, false
}

// The cases of Jig's tests profile-go and profile-go-scenarios.
func TestGoNarrowsAsJigDoes(t *testing.T) {
	t.Parallel()
	const whole = "scope: module-wide file changed, whole project)"
	for name, c := range map[string]struct {
		changed []string
		full    string
		extra   map[string]string
		noList  bool
		ran     []string
		lines   []string
	}{
		"the full set": {full: "local", changed: []string{"internal/foo/foo.go"},
			ran:   []string{"go vet ./...", "go test ./..."},
			lines: []string{"go: static (go vet): pass (go version go9)", "go: tests (go test): pass (go version go9)"}},
		"a package and its importers": {full: "ci", changed: []string{"internal/foo/foo.go"},
			ran:   []string{"go vet ./internal/foo", "go test ./cmd/bar ./internal/foo"},
			lines: []string{"go: static (go vet): pass (go version go9, scope: 1 packages)", "go: tests (go test): pass (go version go9, scope: 2 packages)"}},
		"testdata belongs to its package": {full: "ci", changed: []string{"other/testdata/golden.txt"},
			ran:   []string{"go vet ./other", "go test ./other"},
			lines: []string{"go: static (go vet): pass (go version go9, scope: 1 packages)", "go: tests (go test): pass (go version go9, scope: 1 packages)"}},
		"go.mod under ci": {full: "ci", changed: []string{"go.mod"},
			lines: []string{"go: static (go vet): skip (scope: module-wide file changed, whole project, full set left to CI)",
				"go: tests (go test): skip (scope: module-wide file changed, whole project, full set left to CI)"}},
		"go.mod beside a package under ci": {full: "ci", changed: []string{"go.sum", "other/o.go"},
			ran: []string{"go vet ./other", "go test ./other"},
			lines: []string{"go: static (go vet): pass (go version go9, scope: 1 packages, full set left to CI)",
				"go: tests (go test): pass (go version go9, scope: 1 packages, full set left to CI)"}},
		"a deleted package": {full: "ci", changed: []string{"internal/dead/x.go"},
			lines: []string{"go: static (go vet): skip (scope: package './internal/dead' has no .go files, full set left to CI)",
				"go: tests (go test): skip (scope: package './internal/dead' has no .go files, full set left to CI)"}},
		"documentation": {full: "ci", changed: []string{"README.md", "docs/a.txt", ".ai/x.yaml"},
			lines: []string{"go: static (go vet): skip (scope: no changed file maps to a package)", "go: tests (go test): skip (scope: no changed file maps to a package)"}},
		"go list fails": {full: "ci", changed: []string{"other/o.go"}, noList: true,
			lines: []string{"go: static (go vet): pass (go version go9, scope: 1 packages)", "go: tests (go test): skip (scope: go list failed, full set left to CI)"},
			ran:   []string{"go vet ./other"}},
		"the map names a package": {full: "ci", changed: []string{"notes.txt"}, extra: map[string]string{".ai/verify/go.map": "notes.txt ./other\n"},
			ran:   []string{"go vet ./other", "go test ./other"},
			lines: []string{"go: static (go vet): pass (go version go9, scope: 1 packages)", "go: tests (go test): pass (go version go9, scope: 1 packages)"}},
		// A filter ending in / is this repository's way to ask for the package alone.
		"a filter with a slash": {full: "ci", changed: []string{"notes.txt"}, extra: map[string]string{".ai/verify/go.map": "notes.txt ./internal/foo/\n"},
			ran:   []string{"go vet ./internal/foo/", "go test ./internal/foo/"},
			lines: []string{"go: static (go vet): pass (go version go9, scope: 1 packages)", "go: tests (go test): pass (go version go9, scope: 1 packages)"}},
		"the map says nothing": {full: "ci", changed: []string{"other/o.go"}, extra: map[string]string{".ai/verify/go.map": "other/** -\n"},
			lines: []string{"go: static (go vet): skip (scope: no changed file maps to a package)", "go: tests (go test): skip (scope: no changed file maps to a package)"}},
		"a bad map": {full: "ci", changed: []string{"other/o.go"}, extra: map[string]string{".ai/verify/go.map": "other/**\n"},
			lines: []string{"go: map: fail (map .ai/verify/go.map:1: no decision for other/**)"}},
		"a table that names no check": {full: "local", extra: map[string]string{".ai/profiles/go/profile.yaml": "name: go\nscope: [changed]\n"},
			lines: []string{
				"go: static (go vet): fail (profile.yaml names no check 'static'; carry your edits onto the stock profile's new profile.yaml)",
				"go: tests (go test): fail (profile.yaml names no check 'tests'; carry your edits onto the stock profile's new profile.yaml)"}},
		"a bad table": {full: "local", extra: map[string]string{".ai/profiles/go/profile.yaml": "checks: [static]\nchecks.static.command: \"go\"\n"},
			lines: []string{"go: profile.yaml: fail (profile.yaml:2: a value cannot contain quotes, $, backtick or backslash)"}},
	} {
		p := goProject(c.extra)
		p.answer = func(line string) verify.Done {
			if done, ok := listing(line); ok {
				if c.noList {
					return verify.Done{Code: 1}
				}
				return done
			}
			if line == "go version" {
				return verify.Done{Output: []byte("go version go9\n")}
			}
			return verify.Done{}
		}
		report := p.run(t, verify.Request{Profiles: []string{"generic", "go"}, FullRun: c.full, Changed: c.changed})
		if !slices.Equal(p.ran, c.ran) {
			t.Errorf("%s: ran %q, want %q", name, p.ran, c.ran)
		}
		if got := report.Lines(); !slices.Equal(got, c.lines) {
			t.Errorf("%s: said %q, want %q", name, got, c.lines)
		}
	}
}

// Without go nothing was checked, which is no pass.
func TestWithoutGo(t *testing.T) {
	t.Parallel()
	p := goProject(nil)
	p.answer = func(line string) verify.Done { return verify.Done{Code: 127} }
	report := p.run(t, verify.Request{Profiles: []string{"generic", "go"}, FullRun: "local"})
	want := []string{"go: static (go vet): skip (go not found in $PATH)", "go: tests (go test): skip (go not found in $PATH)"}
	if report.Verdict != verify.Blocked || !slices.Equal(report.Lines(), want) {
		t.Errorf("%s %q", report.Verdict, report.Lines())
	}
}
