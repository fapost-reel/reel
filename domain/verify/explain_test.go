package verify_test

import (
	"context"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/fapost-reel/reel/domain/verify"
)

type planned struct {
	project  func() *project
	profile  string
	code     string
	document string
}

// plans are a project of each stack Reel runs, with a change of its code and a document that one of
// its files names.
func plans() map[string]planned {
	doc := map[string]string{"README.md": "", "reads.txt.sh": "cat README.md\n"}
	return map[string]planned{
		"go":      {func() *project { return goProject(doc) }, "go", "internal/foo/foo.go", "README.md"},
		"php":     {func() *project { return phpProject(doc, "phpunit", "phpstan", "pint") }, "php", "src/Foo.php", "README.md"},
		"laravel": {func() *project { return laravelProject(doc) }, "laravel", "src/Foo.php", "README.md"},
		"shell":   {func() *project { return shellProject(doc) }, "shell", "a.sh", "README.md"},
		"node": {func() *project {
			p := nodeProject(`{"scripts": {"test": "jest", "lint": "eslint .", "typecheck": "tsc"}, "devDependencies": {"jest": "1", "eslint": "9"}}`, doc)
			p.there = map[string]string{"node_modules": "d", "node_modules/.bin/jest": "x", "node_modules/.bin/eslint": "x"}
			p.answer = versions(map[string]verify.Done{"node_modules/.bin/jest --listTests --findRelatedTests src/a.js": {Output: []byte("a.test.js\n")}})
			return p
		}, "node", "src/a.js", "README.md"},
	}
}

func TestAPlanStartsNoTool(t *testing.T) {
	t.Parallel()
	for name, c := range plans() {
		for _, full := range []string{"local", "ci"} {
			for _, changed := range []string{c.code, c.document} {
				p := c.project()
				var told []string
				p.run(t, verify.Request{Profiles: []string{"generic", c.profile}, FullRun: full, Changed: []string{changed}, Stacks: true,
					Search: p.searched(), Tell: func(line string) {
						told = append(told, line)
						for _, command := range p.got {
							if command.Args[0] != "/bin/sh" {
								t.Errorf("%s %s %s: a plan started %q", name, full, changed, command.Args)
							}
						}
					}})
				if len(told) == 0 {
					t.Errorf("%s %s %s: no plan", name, full, changed)
				}
				if slices.ContainsFunc(told, func(l string) bool { return strings.Contains(l, "full set possible") }) {
					t.Errorf("%s %s %s: %q", name, full, changed, told)
				}
			}
		}
	}
	for name, c := range map[string]struct{ profile, needs string }{
		"go":   {"go", "go: tests (go test): conditional (needs go list"},
		"node": {"node", "node: tests (npm test): conditional (needs jest --listTests"},
	} {
		for _, toCI := range []bool{false, true} {
			plan := plans()[name]
			p := plan.project()
			lines, err := verify.PlanLines(context.Background(), verify.Request{Profiles: []string{"generic", c.profile}, Root: root,
				Changed: []string{plan.code}, Stacks: true}, p, p, true, toCI)
			i := slices.IndexFunc(lines, func(l string) bool { return strings.HasPrefix(l, c.needs) })
			if err != nil || i < 0 || strings.Contains(lines[i], "full set possible") == toCI {
				t.Errorf("%s, left to CI %v: %q %v", name, toCI, lines, err)
			}
			if slices.ContainsFunc(p.got, func(command verify.Command) bool { return command.Args[0] != "/bin/sh" }) {
				t.Errorf("%s: a plan started %v", name, p.got)
			}
		}
	}
}

var checkLine = regexp.MustCompile(`^(.*): (pass|fail|skip|blocked|incomplete|full|filtered|conditional)\b`)

// states are the checks of the lines with their states.
func states(lines []string, prefix string) map[string]string {
	out := map[string]string{}
	for _, line := range lines {
		rest, ok := strings.CutPrefix(line, prefix)
		if m := checkLine.FindStringSubmatch(rest); ok && m != nil {
			out[m[1]] = m[2]
		}
	}
	return out
}

func TestAPlanNamesWhatTheRunDoes(t *testing.T) {
	t.Parallel()
	for name, c := range plans() {
		for _, full := range []string{"local", "ci"} {
			for _, changed := range []string{c.code, c.document} {
				p := c.project()
				report, told := p.judged(t, verify.Request{FullRun: full}, []string{changed}, c.profile)
				plan, run := states(told, "plan: "), states(report.Lines(), "")
				delete(plan, "the checks run")
				same := len(plan) == len(run) && len(run) > 0
				for check, state := range plan {
					same = same && run[check] != "" && (state != "skip" || run[check] == "skip")
				}
				if !same {
					t.Errorf("%s %s %s: told %q, ran %q", name, full, changed, told, report.Lines())
				}
			}
		}
	}
}

// The plan of the run is told before any check starts, each line as one.
func TestThePlanIsToldBeforeTheRun(t *testing.T) {
	t.Parallel()
	for full, want := range map[string][]string{
		"local": {"plan: go: static (go vet): full (the full set)", "plan: go: tests (go test): full (the full set)"},
		"ci":    {"plan: go: static (go vet): filtered (./internal/foo)", "plan: go: tests (go test): conditional (needs go list for the importers)"},
	} {
		p := goProject(nil)
		_, told := p.judged(t, verify.Request{FullRun: full}, []string{"internal/foo/foo.go"}, "go")
		if !slices.Equal(told, want) {
			t.Errorf("%s: told %q", full, told)
		}
	}
}
