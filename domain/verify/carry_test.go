package verify_test

import (
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/journal"
	"github.com/fapost-reel/reel/domain/verify"
)

var seenAt = time.Date(2026, 12, 24, 10, 30, 0, 0, time.UTC)

const carriedStart = "verify: carried the green run of 2026-12-24T10:30:00Z: "

func carrying(since ...string) verify.Request {
	return verify.Request{Carried: &verify.Carried{At: seenAt, Since: since}}
}

func TestAGreenRunIsCarried(t *testing.T) {
	t.Parallel()
	files := map[string]string{"README.md": "", ".ai/knowledge/x.md": ""}
	changed := []string{"internal/foo/foo.go", "README.md"}
	for name, c := range map[string]struct {
		since []string
		want  string
	}{
		"nothing":      {nil, carriedStart + "nothing changed since"},
		"a document":   {[]string{"README.md"}, carriedStart + "since then only documents changed: `README.md`"},
		"of knowledge": {[]string{".ai/knowledge/x.md", "README.md"}, carriedStart + "since then only documents changed: `.ai/knowledge/x.md`, `README.md`"},
	} {
		p := goProject(files)
		report, _ := p.judged(t, carrying(c.since...), changed, "go")
		if !slices.Equal(report.Lines(), []string{c.want}) || len(p.ran) > 0 || !report.Carried() || report.Green() || report.Verdict != verify.Passed {
			t.Errorf("%s: %s, ran %q\n%s", name, report.Verdict, p.ran, report.Section())
		}
		note := strings.TrimPrefix(c.want, "verify: ")
		if got := report.CheckResults(); len(got) != 1 || got[0].Check != "" || got[0].Reason != note || got[0].Availability != journal.NotApplicable {
			t.Errorf("%s: results %+v", name, got)
		}
		if document := verify.Document(report, nil); artifacts.ChecksOf(document) != "passed" || strings.Contains(report.Section(), "verify: 0 profiles") {
			t.Errorf("%s:\n%s", name, document)
		}
	}
	// The notes of the settings stay.
	p := goProject(files)
	req := carrying()
	req.FullRun, req.Access = "ci", "closed"
	report, _ := p.judged(t, req, []string{".ai/verify/go.map"}, "go")
	for _, want := range []string{"Access of the checks: closed", "touches what decides the checks",
		"What is carried is of what changed since aaaaaaaaaaaa alone; the full set is left to CI (verify.full_run: ci)."} {
		if !report.Carried() || !strings.Contains(report.Section(), want) {
			t.Errorf("no %q:\n%s", want, report.Section())
		}
	}
	if strings.Contains(report.Section(), "Reel ran only") {
		t.Errorf("a carried run ran nothing:\n%s", report.Section())
	}
	// A narrowed run with nothing left to CI in a line is one to carry.
	mapped := goProject(map[string]string{".ai/verify/go.map": "internal/* ./internal/foo\n"})
	mapped.answer = func(line string) verify.Done {
		done, _ := listing(line)
		return done
	}
	narrowed, _ := mapped.judged(t, verify.Request{FullRun: "ci"}, []string{"internal/foo/foo.go"}, "go")
	if !narrowed.Green() || !strings.Contains(narrowed.Section(), "Reel ran only what changed since") {
		t.Errorf("narrowed:\n%s", narrowed.Section())
	}
}

func TestACarryNeedsTheWholeProof(t *testing.T) {
	t.Parallel()
	docs := []string{"README.md"}
	for name, c := range map[string]struct {
		files   map[string]string
		links   []string
		changed []string
		since   []string
		req     func(*verify.Request)
		told    bool
	}{
		"code":                    {since: []string{"internal/foo/foo.go"}, told: true},
		"a folder of data":        {files: map[string]string{"testdata/a.md": ""}, since: []string{"testdata/a.md"}, told: true},
		"a test that names it":    {files: map[string]string{"x_test.go": "// README.md\n"}, since: docs, told: true},
		"a map that names a test": {files: map[string]string{".ai/verify/go.map": "README.md ./internal/foo\n"}, since: docs, told: true},
		// Nothing but the plans of the checks can tell, so commands ran and nothing may search again.
		"a map, the whole change documents": {files: map[string]string{".ai/verify/go.map": "README.md ./internal/foo\n"}, changed: docs, since: docs, told: true},
		"a link":                            {files: map[string]string{"l": "x"}, links: []string{"l"}, since: docs, told: true},
		"a change of what decides":          {changed: []string{"README.md", ".ai/profiles/go/profile.yaml"}, since: docs, told: true},
		"no stack":                          {since: nil, req: func(r *verify.Request) { r.Stacks = false }},
		"nobody to search":                  {since: nil, req: func(r *verify.Request) { r.Search = nil }},
	} {
		p := goProject(with(map[string]string{"README.md": ""}, c.files))
		p.links = c.links
		changed := c.changed
		if changed == nil {
			changed = []string{"internal/foo/foo.go", "README.md"}
		}
		var told []string
		req := verify.Request{Profiles: []string{"generic", "go"}, FullRun: "local", Changed: changed, Stacks: true,
			Search: p.searched(), Tell: func(l string) { told = append(told, l) }, Carried: &verify.Carried{At: seenAt, Since: c.since}}
		if c.req != nil {
			c.req(&req)
		}
		report := p.run(t, req)
		if report.Carried() || !slices.Contains(p.ran, "go test ./...") {
			t.Errorf("%s: ran %q\n%s", name, p.ran, report.Section())
		}
		said := slices.ContainsFunc(told, func(l string) bool { return strings.HasPrefix(l, "plan: the checks run: ") })
		if said != c.told {
			t.Errorf("%s: told %q", name, told)
		}
	}
}

func TestWhatIsNoGreenRun(t *testing.T) {
	t.Parallel()
	code := []string{"internal/foo/foo.go"}
	green, _ := goProject(nil).judged(t, verify.Request{}, code, "go")
	if !green.Green() || green.Carried() {
		t.Fatalf("a passing run:\n%s", green.Section())
	}
	refused := func(string) verify.Done {
		return verify.Done{Code: 1, Refused: true, Output: []byte("FAIL\texample.com/x/internal/foo\t1s\n")}
	}
	for name, c := range map[string]struct {
		p        func() *project
		changed  []string
		req      verify.Request
		profiles []string
	}{
		"red": {p: func() *project {
			p := goProject(nil)
			p.answer = func(string) verify.Done { return verify.Done{Code: 1} }
			return p
		}},
		"out of time": {p: func() *project {
			p := goProject(nil)
			p.answer = func(string) verify.Done { return verify.Done{Code: -1, Late: true} }
			return p
		}},
		"left to CI": {p: func() *project { p := goProject(nil); p.answer = refused; return p }, req: verify.Request{Access: "closed", ToCI: true}},
		"the full set left to CI": {p: func() *project {
			return goProject(map[string]string{".ai/verify/go.map": "internal/* ALL ./cmd/bar\n"})
		},
			req: verify.Request{FullRun: "ci"}},
		"a missing tool":     {p: func() *project { p := goProject(nil); p.missing = []string{"go"}; return p }},
		"an unknown profile": {p: func() *project { return goProject(map[string]string{".ai/profiles/dart/profile.yaml": "name: dart\n"}) }, profiles: []string{"go", "dart"}},
		"nothing checked": {p: func() *project { return goProject(map[string]string{".ai/profiles/dart/profile.yaml": "name: dart\n"}) },
			profiles: []string{"dart"}},
		"a skip for want of a tool": {p: func() *project {
			p := shellProject(map[string]string{".ai/profiles/go/profile.yaml": goTable, "go.mod": "module example.com/x\n", "a.go": "package a\n"})
			p.missing, p.there = []string{"shellcheck"}, map[string]string{}
			return p
		}, profiles: []string{"go", "shell"}},
		"every check of a profile dropped": {p: func() *project {
			p := layered("extends: laravel\nchecks.tests.drop: true\nchecks.static.drop: true\nchecks.style.drop: true\nchecks.manifest.drop: true\n")
			maps.Copy(p.files, goProject(nil).files)
			p.answer = func(line string) verify.Done { done, _ := listing(line); return done }
			return p
		}, req: verify.Request{FullRun: "ci"}, profiles: []string{"own", "go"}},
		"a change no check reads": {p: func() *project { return goProject(map[string]string{"README.md": ""}) }, changed: []string{"README.md"}},
		"a test not proved": {p: func() *project { return goProject(map[string]string{"x.py": ""}) }, changed: []string{"x.py", "internal/foo/foo.go"},
			req: verify.Request{Evidence: &artifacts.Evidence{Tests: []string{"x.py"}}}},
	} {
		changed, profiles := c.changed, c.profiles
		if changed == nil {
			changed = code
		}
		if profiles == nil {
			profiles = []string{"go"}
		}
		report, _ := c.p().judged(t, c.req, changed, profiles...)
		if report.Green() {
			t.Errorf("%s counts as green: %s\n%s", name, report.Verdict, report.Section())
		}
	}
}

func TestACarriedRunStillProvesTheTests(t *testing.T) {
	t.Parallel()
	p := goProject(map[string]string{"README.md": ""})
	req := carrying()
	req.Evidence = &artifacts.Evidence{Hotfix: true}
	report, _ := p.judged(t, req, []string{"README.md"}, "go")
	if !report.Carried() || report.Verdict != verify.Failed || !strings.Contains(report.Section(), "bug test: What can break: fail") {
		t.Errorf("%s\n%s", report.Verdict, report.Section())
	}
	p = goProject(map[string]string{"internal/foo/foo_test.go": "package foo\n\nimport \"testing\"\n\nfunc TestFoo(t *testing.T) {}\n"})
	req = carrying()
	req.Evidence = &artifacts.Evidence{Hotfix: true, Tests: []string{"internal/foo/foo_test.go"}}
	report, _ = p.judged(t, req, []string{"internal/foo/foo.go", "internal/foo/foo_test.go"}, "go")
	if !report.Carried() || !slices.ContainsFunc(p.ran, func(l string) bool { return strings.HasPrefix(l, "go test ") }) {
		t.Errorf("ran %q\n%s", p.ran, report.Section())
	}
}
