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

const (
	refusedBind = "    x_test.go:9: listen tcp 127.0.0.1:0: bind: operation not permitted"
	goVet       = "go: static (go vet): pass (go version go9)"
	goTest      = "go: tests (go test): "
	notJudged   = ": not judged here, and may hold real faults; the sandbox or the closed network refused them)"
)

// failedIn is what go test prints of a package that failed, with what its tests said.
func failedIn(pkg string, said ...string) string {
	out := "--- FAIL: TestX (0.00s)\n"
	for _, line := range said {
		out += line + "\n"
	}
	return out + "FAIL\nFAIL\texample.com/x/" + pkg + "\t0.1s\n"
}

func okIn(pkg string) string { return "ok  \texample.com/x/" + pkg + "\t0.1s\n" }

// A package with a refusal says nothing of its code, one without keeps what it says.
func TestGoTestIsJudgedByPackage(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		// kept is the output that is kept, saw all of it where that differs.
		kept, saw      string
		access         string
		ci, busy, late bool
		refused        bool
		verdict        verify.Verdict
		lines          []string
		left           []string
	}{
		"a fault beside a refusal": {kept: failedIn("cmd/bar", refusedBind) + failedIn("internal/foo", "    foo_test.go:9: got 1") + okIn("other") + "FAIL\n",
			access: "closed", ci: true, refused: true, verdict: verify.Failed,
			lines: []string{goVet, goTest + "fail (go version go9)", goTest + "left to CI (packages example.com/x/cmd/bar" + notJudged},
			left:  []string{"go: tests (go test), packages example.com/x/cmd/bar"}},
		"a refusal alone": {kept: failedIn("cmd/bar", refusedBind) + okIn("other") + "FAIL\n",
			access: "closed", ci: true, refused: true, verdict: verify.Passed,
			lines: []string{goVet, goTest + "left to CI (packages example.com/x/cmd/bar" + notJudged, goTest + "pass (go version go9, the other packages)"},
			left:  []string{"go: tests (go test), packages example.com/x/cmd/bar"}},
		"nobody waits for CI": {kept: failedIn("cmd/bar", refusedBind) + "FAIL\n", access: "closed", refused: true, verdict: verify.Blocked,
			lines: []string{goVet, goTest + "blocked (packages example.com/x/cmd/bar" + notJudged}},
		// The line of the refusal is long gone from what is kept.
		"a long output": {kept: "[40000 bytes left out]\nFAIL\nFAIL\texample.com/x/cmd/bar\t0.1s\n", saw: failedIn("cmd/bar", refusedBind),
			access: "closed", ci: true, refused: true, verdict: verify.Passed,
			lines: []string{goVet, goTest + "left to CI (packages example.com/x/cmd/bar" + notJudged},
			left:  []string{"go: tests (go test), packages example.com/x/cmd/bar"}},
		// What lies in the block of a build belongs to its package, and what did not build for it has no block.
		"a refused build": {kept: "# example.com/x/internal/foo\ninternal/foo/foo.go:3:8: open /Users/a/go/pkg/x: operation not permitted\n" +
			"FAIL\texample.com/x/internal/foo [build failed]\nFAIL\texample.com/x/cmd/bar [build failed]\n" + okIn("other") + "FAIL\n",
			access: "closed", ci: true, refused: true, verdict: verify.Passed,
			lines: []string{goVet, goTest + "left to CI (packages example.com/x/cmd/bar example.com/x/internal/foo" + notJudged,
				goTest + "pass (go version go9, the other packages)"},
			left: []string{"go: tests (go test), packages example.com/x/cmd/bar example.com/x/internal/foo"}},
		"no package failed": {kept: "go: open /Users/a/go/x: operation not permitted\n", access: "closed", ci: true, refused: true,
			verdict: verify.Passed, lines: []string{goVet, goTest + "left to CI (the sandbox or the closed network refused it)"},
			left: []string{"go: tests (go test)"}},
		"a busy port": {kept: failedIn("cmd/bar", "    x_test.go:9: listen tcp 127.0.0.1:80: bind: address already in use") +
			failedIn("other", refusedBind), access: "open", ci: true, busy: true, refused: true, verdict: verify.Blocked,
			lines: []string{goVet, goTest + "blocked (a port it needs is busy: packages example.com/x/cmd/bar)",
				goTest + "left to CI (packages example.com/x/other" + notJudged},
			left: []string{"go: tests (go test), packages example.com/x/other"}},
		// A run begun before a project said what its checks reach is judged as it was.
		"a run begun before": {kept: failedIn("cmd/bar", refusedBind), refused: true, verdict: verify.Blocked,
			lines: []string{goVet, goTest + "blocked (the sandbox or the closed network refused it)"}},
	} {
		p := goProject(nil)
		p.answer = func(line string) verify.Done {
			switch line {
			case "go version":
				return verify.Done{Output: []byte("go version go9\n")}
			case "go test ./...":
				return verify.Done{Code: 1, Output: []byte(c.kept), Refused: c.refused, Busy: c.busy, Late: c.late}
			}
			return verify.Done{}
		}
		if c.saw != "" {
			p.saw = map[string]string{"go test ./...": c.saw}
		}
		report := p.run(t, verify.Request{Profiles: []string{"generic", "go"}, FullRun: "local", Access: c.access, ToCI: c.ci})
		if got := report.Lines(); !slices.Equal(got, c.lines) {
			t.Errorf("%s: said\n%q\nwant\n%q", name, got, c.lines)
		}
		if report.Verdict != c.verdict || !slices.Equal(report.Left(), c.left) {
			t.Errorf("%s: %s, left %q, want %s %q", name, report.Verdict, report.Left(), c.verdict, c.left)
		}
	}
}
