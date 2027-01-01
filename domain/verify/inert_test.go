package verify_test

import (
	"cmp"
	"context"
	"errors"
	"maps"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/journal"
	"github.com/fapost-reel/reel/domain/verify"
)

// searched is the search the adapter makes: the files of the tree with a line that matches. Like it,
// it is refused once a command ran, which empties the folder git writes in.
func (p *project) searched() func(context.Context, string) ([]string, error) {
	return func(_ context.Context, pattern string) ([]string, error) {
		if len(p.got) > 0 {
			return nil, errors.New("the search came after a command")
		}
		// git takes no expression of Perl's.
		if _, err := regexp.CompilePOSIX(pattern); err != nil {
			return nil, err
		}
		re, err := regexp.Compile("(?i)" + pattern)
		if err != nil {
			return nil, err
		}
		var out []string
		for _, name := range slices.Sorted(maps.Keys(p.files)) {
			// git reads no link.
			if !slices.Contains(p.links, name) && slices.ContainsFunc(strings.Split(p.files[name], "\n"), re.MatchString) {
				out = append(out, name)
			}
		}
		return out, nil
	}
}

// judged is a run of a Reel that passes a change no check reads, with what it told.
func (p *project) judged(t *testing.T, req verify.Request, changed []string, profiles ...string) (verify.Report, []string) {
	t.Helper()
	var told []string
	req.Profiles, req.Changed, req.Stacks = append([]string{"generic"}, profiles...), changed, true
	req.FullRun = cmp.Or(req.FullRun, "local")
	req.Search, req.Tell = p.searched(), func(line string) { told = append(told, line) }
	return p.run(t, req), told
}

const unreadStart = "verify: no check reads what changed: "

func isUnread(report verify.Report) bool {
	return slices.ContainsFunc(report.Lines(), func(l string) bool { return strings.HasPrefix(l, unreadStart) })
}

// installedJig is what Jig leaves in a project: it names documents, and it is no reader of them.
var installedJig = map[string]string{
	".ai/scripts/jig":              "#!/bin/sh\ncat README.md docs/a.md '*.md'\n",
	".claude/skills/jig/SKILL.md":  "read `README.md`\n",
	".claude/settings.json":        `{"read": "README.md", "glob": "**/*.md", "dir": "docs/"}`,
	".github/workflows/checks.yml": "paths-ignore: ['docs/**', '*.md']\n",
	".gitignore":                   "docs/\n*.md\n",
	"vendor/a/b.php":               "'README.md'\n",
	"sub/node_modules/a/b.js":      "'README.md'\n",
	"sub/vendor/a.go":              "// README.md\n",
	"composer.lock":                `{"readme": "README.md"}`,
	"Package.resolved":             `{"readme": "README.md"}`,
	"package-lock.json":            `{"readme": "README.md"}`,
	"go.sum":                       "README.md\n",
	"README.md":                    "See docs/a.md\n",
	"docs/a.md":                    "See README.md and *.md\n",
}

func with(more ...map[string]string) map[string]string {
	out := map[string]string{}
	for _, m := range more {
		maps.Copy(out, m)
	}
	return out
}

const plainScripts = `{"scripts": {"test": "vitest run"}, "devDependencies": {"vitest": "1"}}`

func TestAChangeNoCheckReadsIsOneLine(t *testing.T) {
	t.Parallel()
	node := func() *project {
		p := nodeProject(plainScripts, with(installedJig, map[string]string{"package-lock.json": "{}"}))
		p.there = map[string]string{"node_modules": "d", "node_modules/.bin/vitest": "x"}
		p.answer = versions(nil)
		return p
	}
	for name, c := range map[string]struct {
		project  func() *project
		profiles []string
	}{
		"go":      {func() *project { return goProject(installedJig) }, []string{"go"}},
		"php":     {func() *project { return phpProject(installedJig, "phpunit", "phpstan", "pint") }, []string{"php"}},
		"laravel": {func() *project { return laravelProject(installedJig) }, []string{"laravel"}},
		"shell":   {func() *project { return shellProject(installedJig) }, []string{"shell"}},
		"node":    {node, []string{"node"}},
	} {
		for _, full := range []string{"local", "ci"} {
			p := c.project()
			report, told := p.judged(t, verify.Request{FullRun: full}, []string{"README.md", "docs/a.md", ".ai/knowledge/adr/x.md"}, c.profiles...)
			want := unreadStart + "`README.md`, `docs/a.md`, `.ai/knowledge/adr/x.md`\n"
			if report.Section() != want || report.Verdict != verify.Passed || len(p.ran) != 0 || len(told) != 0 {
				t.Errorf("%s %s: %s, ran %q, told %q\n%s", name, full, report.Verdict, p.ran, told, report.Section())
			}
			if got := report.CheckResults(); len(got) != 1 || got[0].Check != "" || got[0].Availability != journal.NotApplicable {
				t.Errorf("%s %s: results %+v", name, full, got)
			}
			if document := verify.Document(report, nil); artifacts.ChecksOf(document) != "passed" {
				t.Errorf("%s %s:\n%s", name, full, document)
			}
		}
	}
	// A name of a file does not read as a failed check.
	p := goProject(map[string]string{"fail.md": "", "x: fail.md": ""})
	report, _ := p.judged(t, verify.Request{}, []string{"fail.md", "x: fail.md"}, "go")
	if red := artifacts.RedChecks(verify.Document(report, nil)); !isUnread(report) || len(red) != 0 {
		t.Errorf("%q\n%s", red, report.Section())
	}
}

func TestWhatACheckReadsRunsTheChecks(t *testing.T) {
	t.Parallel()
	goWith := func(files map[string]string) func() *project { return func() *project { return goProject(files) } }
	doc := func(files ...string) func() *project {
		all := map[string]string{}
		for i := 0; i < len(files); i += 2 {
			all[files[i]] = files[i+1]
		}
		return goWith(all)
	}
	node := func(scripts string) func() *project {
		return func() *project {
			p := nodeProject(`{"scripts": `+scripts+`, "devDependencies": {"jest": "1", "eslint": "9"}}`, map[string]string{"README.md": ""})
			p.there = map[string]string{"node_modules": "d", "node_modules/.bin/jest": "x", "node_modules/.bin/eslint": "x"}
			p.answer = versions(nil)
			return p
		}
	}
	inData := "internal/foo/testdata/a.md"
	for name, c := range map[string]struct {
		project func() *project
		changed []string
		profile string
		unread  bool
		// told says that the reason is told: the change is of documents alone, and one is read.
		told bool
		// idle says that no check of the profile would start a command.
		idle bool
		link string
	}{
		"code":                              {project: goWith(nil), changed: []string{"internal/foo/foo.go"}},
		"code beside a document":            {project: doc("a.md", ""), changed: []string{"a.md", "internal/foo/foo.go"}},
		"a front-end file of php":           {project: func() *project { return phpProject(map[string]string{"resources/js/app.js": ""}, "phpunit") }, changed: []string{"resources/js/app.js"}, profile: "php"},
		"code under docs":                   {project: doc("docs/gen/x.go", "package gen\n"), changed: []string{"docs/gen/x.go"}},
		"golden":                            {project: doc(inData, ""), changed: []string{inData}, told: true},
		"a page of a view":                  {project: doc("app/Views/help.md", ""), changed: []string{"app/Views/help.md"}, told: true},
		"embedded":                          {project: doc("internal/foo/help.md", "", "internal/foo/embed.go", "package foo\n\n//go:embed *\nvar f string\n"), changed: []string{"internal/foo/help.md"}, told: true},
		"embedded elsewhere":                {project: doc("README.md", "", "other/embed.go", "package other\n\n//go:embed x\nvar f string\n"), changed: []string{"README.md"}, unread: true},
		"named":                             {project: doc("README.md", "", "other/o.go", "package other\n\nvar f = open(\"README.md\")\n"), changed: []string{"README.md"}, told: true},
		"deleted and named":                 {project: doc("other/o.go", "package other // gone.md\n"), changed: []string{"gone.md"}, told: true},
		"deleted":                           {project: goWith(nil), changed: []string{"gone.md"}, unread: true},
		"a rename, the old named":           {project: doc("new.md", "", "other/o.go", "package other // old.md\n"), changed: []string{"old.md", "new.md"}, told: true},
		"a rename":                          {project: doc("new.md", ""), changed: []string{"old.md", "new.md"}, unread: true},
		"its folder, higher":                {project: doc("docs/api/x.md", "", "other/o.go", "package other\n\nvar d = \"docs\"\n"), changed: []string{"docs/api/x.md"}, told: true},
		"its folder, in quotes":             {project: doc("docs/x.md", "", "a.py", "walk('docs')\n"), changed: []string{"docs/x.md"}, told: true},
		"its folder, a slash":               {project: doc("docs/x.md", "", "Makefile", "\tlint docs/\n"), changed: []string{"docs/x.md"}, told: true},
		"its folder, in ticks":              {project: doc("docs/x.md", "", "a.js", "read(`./docs`)\n"), changed: []string{"docs/x.md"}, told: true},
		"a part of another name":            {project: doc("docs/x.md", "", "a.js", "'mydocs/' \"my-docs\" my_docs/ docsy/ cmd md5\n"), changed: []string{"docs/x.md"}, unread: true},
		"its extension, a glob":             {project: doc("a.md", "", "Makefile", "\tlint **/*.md\n"), changed: []string{"a.md"}, told: true},
		"its extension, quoted":             {project: doc("a.md", "", "a.js", "f.endsWith('.md')\n"), changed: []string{"a.md"}, told: true},
		"its extension, first":              {project: doc("a.md", "", "a.js", "glob(\"x.{md,txt}\")\n"), changed: []string{"a.md"}, told: true},
		"its extension, last":               {project: doc("a.md", "", "a.js", "glob(\"x.{txt,md}\")\n"), changed: []string{"a.md"}, told: true},
		"its extension, escaped":            {project: doc("a.md", "", "a.js", "/\\.md$/.test(f)\n"), changed: []string{"a.md"}, told: true},
		"its folder, a bare word":           {project: doc("docs/x.md", "", "tests/docs.sh", "find docs -type f\n"), changed: []string{"docs/x.md"}, told: true},
		"its folder, at the end":            {project: doc("docs/x.md", "", "tests/docs.sh", "ls docs\n"), changed: []string{"docs/x.md"}, told: true},
		"its extension, a bare word":        {project: doc("a.md", "", "a.php", "$f->getExtension() === 'md'\n"), changed: []string{"a.md"}, told: true},
		"its extension, a choice":           {project: doc("a.md", "", "a.js", "/\\.(mdx|md)$/.test(f)\n"), changed: []string{"a.md"}, told: true},
		"its extension, a variable":         {project: doc("a.md", "", "a.sh", "cat $f.md\n"), changed: []string{"a.md"}, told: true},
		"its extension, or another":         {project: doc("a.md", "", "a.js", "/\\.mdx?$/.test(f)\n"), changed: []string{"a.md"}, told: true},
		"another, or its extension":         {project: doc("a.mdx", "", "a.js", "/\\.mdx?$/.test(f)\n"), changed: []string{"a.mdx"}, told: true},
		"its kind":                          {project: doc("a.md", "", "tests/run.sh", "markdownlint .\n"), changed: []string{"a.md"}, told: true},
		"its name in another case":          {project: doc("README.md", "", "a.js", "read('readme.md')\n"), changed: []string{"README.md"}, told: true},
		"its folder in another case":        {project: doc("Docs/x.txt", "", "a.js", "walk('docs')\n"), changed: []string{"Docs/x.txt"}, told: true},
		"its extension, bordered":           {project: doc("a.md", "", "a.go", "package x\n\nvar r = `\\bmd\\b`\n"), changed: []string{"a.md"}, told: true},
		"its folder, bordered":              {project: doc("docs/x.md", "", "a.go", "package x\n\nvar r = `\\bdocs\\b`\n"), changed: []string{"docs/x.md"}, told: true},
		"a script beside workflows":         {project: doc("README.md", "", ".github/scripts/docs.sh", "cat README.md\n"), changed: []string{"README.md"}, told: true},
		"a link that may lead to it":        {project: doc("a.md", "", "other/l", "../a.md"), changed: []string{"a.md"}, link: "other/l", told: true},
		"a link of a tool":                  {project: doc("a.md", "", ".claude/l", "../a.md"), changed: []string{"a.md"}, link: ".claude/l", unread: true},
		"a link":                            {project: doc("README.md", "x.go"), changed: []string{"README.md"}, link: "README.md"},
		"a map that names a test":           {project: doc("README.md", "", ".ai/verify/go.map", "README.md ./other/\n"), changed: []string{"README.md"}},
		"a map lifts no golden":             {project: doc(inData, "", "other/o.go", "package other // a.md\n", ".ai/verify/go.map", "internal/foo/testdata/* -\n"), changed: []string{inData}, told: true},
		"a map leaves code to CI":           {project: doc(".ai/verify/go.map", "internal/foo/foo.go -\n"), changed: []string{"internal/foo/foo.go"}},
		"prettier in lint":                  {project: node(`{"test": "jest", "lint": "prettier --check . && eslint ."}`), changed: []string{"README.md"}, profile: "node", told: true},
		"prettier after eslint":             {project: node(`{"lint": "eslint . && prettier --check ."}`), changed: []string{"README.md"}, profile: "node", told: true},
		"prettier before lint":              {project: node(`{"prelint": "prettier --check .", "lint": "eslint ."}`), changed: []string{"README.md"}, profile: "node", told: true},
		"markdownlint":                      {project: node(`{"lint": "markdownlint ."}`), changed: []string{"README.md"}, profile: "node", told: true},
		"a longer word":                     {project: node(`{"test": "jest-all"}`), changed: []string{"README.md"}, profile: "node", told: true},
		"plain tools":                       {project: node(`{"test": "jest --ci"}`), changed: []string{"README.md"}, profile: "node", unread: true},
		"eslint, whose plugins nobody sees": {project: node(`{"test": "jest", "lint": "eslint ."}`), changed: []string{"README.md"}, profile: "node", told: true},
		"no scripts":                        {project: node(`{}`), changed: []string{"README.md"}, profile: "node", idle: true},
		"no change":                         {project: goWith(nil)},
	} {
		p := c.project()
		if c.link != "" {
			p.links = []string{c.link}
		}
		report, told := p.judged(t, verify.Request{}, c.changed, cmp.Or(c.profile, "go"))
		if isUnread(report) != c.unread || !c.unread && len(c.changed) > 0 && len(p.ran) == 0 && !c.idle {
			t.Errorf("%s: ran %q\n%s", name, p.ran, report.Section())
		}
		reason := slices.ContainsFunc(told, func(l string) bool { return strings.HasPrefix(l, "plan: the checks run: ") })
		if reason != c.told {
			t.Errorf("%s: told %q", name, told)
		}
	}
}

// The settings, a profile, a map, a script of a gate and what sets a tool up are never a change that
// no check reads, though they be documents.
func TestWhatDecidesTheChecksIsNeverUnread(t *testing.T) {
	t.Parallel()
	files := map[string]string{
		"README.md": "", ".ai/config.yaml": "", ".ai/verify/go.map": "", ".ai/verify/notes.md": "",
		".ai/profiles/go/notes.md": "", "scripts/gate.txt": "",
	}
	for _, name := range []string{".ai/config.yaml", ".ai/verify/go.map", ".ai/verify/notes.md", ".ai/profiles/go/notes.md",
		".ai/profiles/go/profile.yaml", "scripts/gate.txt"} {
		p := goProject(files)
		report, _ := p.judged(t, verify.Request{Scripts: []string{"./scripts/gate.txt"}}, []string{"README.md", name}, "go")
		if isUnread(report) || len(p.ran) == 0 {
			t.Errorf("%s: %q\n%s", name, p.ran, report.Section())
		}
		p = goProject(files)
		report, _ = p.judged(t, verify.Request{Scripts: []string{"./scripts/gate.txt"}}, []string{name}, "go")
		if isUnread(report) {
			t.Errorf("%s alone:\n%s", name, report.Section())
		}
	}
	for profile, names := range map[string][]string{
		"node":  {"package.json", "eslint.config.md"},
		"php":   {"composer.json", "phpunit.xml.md"},
		"shell": {".shellcheckrc", "tests/run.sh"},
	} {
		for _, name := range names {
			p := map[string]func() *project{
				"node":  func() *project { return nodeProject("{}", map[string]string{name: "{}", "README.md": ""}) },
				"php":   func() *project { return phpProject(map[string]string{name: "{}", "README.md": ""}, "phpunit") },
				"shell": func() *project { return shellProject(map[string]string{name: "{}", "README.md": ""}) },
			}[profile]()
			report, _ := p.judged(t, verify.Request{}, []string{"README.md", name}, profile)
			if isUnread(report) {
				t.Errorf("%s: %s\n%s", profile, name, report.Section())
			}
		}
	}
	p := goProject(files)
	if report, _ := p.judged(t, verify.Request{Scripts: []string{"./scripts/gate.txt"}}, []string{"README.md"}, "go"); !isUnread(report) {
		t.Errorf("README.md alone:\n%s", report.Section())
	}
}

// What Reel does not know or cannot run is not turned into a pass by a change of documents.
func TestAnUnreadChangeHidesNoGap(t *testing.T) {
	t.Parallel()
	changed := []string{"README.md"}
	unknown := goProject(map[string]string{".ai/profiles/dart/profile.yaml": "name: dart\n", "README.md": ""})
	report, _ := unknown.judged(t, verify.Request{}, changed, "dart")
	if document := verify.Document(report, nil); isUnread(report) || artifacts.ChecksOf(document) != "none" {
		t.Errorf("an unknown profile:\n%s", document)
	}
	beside := goProject(map[string]string{".ai/profiles/dart/profile.yaml": "name: dart\n", "README.md": ""})
	if report, _ := beside.judged(t, verify.Request{}, changed, "go", "dart"); isUnread(report) {
		t.Errorf("an unknown profile beside go:\n%s", report.Section())
	}
	noGo := goProject(map[string]string{"README.md": ""})
	noGo.missing = []string{"go"}
	noVendor := phpProject(map[string]string{"composer.json": `{"require": {"a/b": "1"}}`, "README.md": ""})
	noLint := shellProject(map[string]string{"README.md": ""})
	noLint.missing, noLint.there = []string{"shellcheck"}, map[string]string{}
	// Another profile would start, and the narrowed plan lacks go all the same.
	lacking := shellProject(map[string]string{".ai/profiles/go/profile.yaml": goTable, "README.md": ""})
	lacking.missing = []string{"go"}
	if report, _ := lacking.judged(t, verify.Request{}, changed, "go", "shell"); isUnread(report) {
		t.Errorf("a missing tool beside another profile:\n%s", report.Section())
	}
	broken := goProject(map[string]string{"README.md": "", ".ai/verify/go.map": "a\n"})
	for name, c := range map[string]struct {
		p       *project
		profile string
		verdict verify.Verdict
	}{"no go": {noGo, "go", verify.Blocked}, "no vendor": {noVendor, "php", verify.Blocked}, "no shell tool": {noLint, "shell", verify.Blocked},
		"a broken map": {broken, "go", verify.Passed}} {
		report, _ := c.p.judged(t, verify.Request{}, changed, c.profile)
		if isUnread(report) || report.Verdict != c.verdict {
			t.Errorf("%s: %s\n%s", name, report.Verdict, report.Section())
		}
	}
}

// The tests are asked for after an unread change as after checks that passed.
func TestAnUnreadChangeIsStillAskedForItsTests(t *testing.T) {
	t.Parallel()
	p := goProject(map[string]string{"README.md": ""})
	report, _ := p.judged(t, verify.Request{Evidence: &artifacts.Evidence{Hotfix: true}}, []string{"README.md"}, "go")
	if !isUnread(report) || report.Verdict != verify.Failed || !strings.Contains(report.Section(), "bug test: What can break: fail") {
		t.Errorf("%s\n%s", report.Verdict, report.Section())
	}
	p = goProject(map[string]string{"README.md": ""})
	report, _ = p.judged(t, verify.Request{Evidence: &artifacts.Evidence{Tests: []string{"gone_test.go"}}}, []string{"README.md"}, "go")
	if !isUnread(report) || !strings.Contains(report.Section(), "Named under What can break and no file of this change: gone_test.go") {
		t.Errorf("%s\n%s", report.Verdict, report.Section())
	}
}

// A run begun before Reel passed such a change, one of a Reel that runs no stack and a request with
// nobody to search go on as they did.
func TestWithoutASearchNothingChanges(t *testing.T) {
	t.Parallel()
	ran := []string{"go vet ./...", "go test ./..."}
	for name, stacks := range map[string]bool{"begun before": true, "no stack": false} {
		p := goProject(map[string]string{"README.md": ""})
		req := verify.Request{Profiles: []string{"generic", "go"}, FullRun: "local", Changed: []string{"README.md"}, Stacks: stacks,
			Tell: func(line string) { t.Errorf("%s: told %q", name, line) }}
		if !stacks {
			req.Search = p.searched()
		}
		report := p.run(t, req)
		if isUnread(report) || !slices.Equal(p.ran, ran) || len(p.got) > 4 {
			t.Errorf("%s: ran %q of %d commands\n%s", name, p.ran, len(p.got), report.Section())
		}
	}
}

// explaining is a project whose verify.sh says what it would run, narrowed and whole.
type explaining struct {
	*project
	narrowed, whole verify.Done
}

func (e explaining) Run(ctx context.Context, c verify.Command) (verify.Done, error) {
	if !slices.Contains(c.Env, "JIG_VERIFY_EXPLAIN=1") {
		return e.project.Run(ctx, c)
	}
	e.got = append(e.got, c)
	if !c.Question {
		return verify.Done{}, errors.New("a plan is asked as a question")
	}
	if slices.Contains(c.Env, "JIG_VERIFY_SCOPE=changed") {
		return e.narrowed, nil
	}
	return e.whole, nil
}

func ownProject(table string) *project {
	return &project{files: map[string]string{
		".ai/profiles/own/verify.sh": "", ".ai/profiles/own/profile.yaml": table, "README.md": "", "a.sh": "",
		".ai/profiles/dart/profile.yaml": "name: dart\n",
	}}
}

const explains = "scope: [changed, explain]\n"

func answer(lines ...string) verify.Done {
	return verify.Done{Output: []byte(strings.Join(lines, "\n") + "\n")}
}

func (e explaining) verify(t *testing.T, req verify.Request) (verify.Report, []string) {
	t.Helper()
	var told []string
	req.Stacks, req.Root, req.Base = true, root, strings.Repeat("a", 40)
	req.Search, req.Tell = e.searched(), func(line string) { told = append(told, line) }
	report, err := verify.Run(t.Context(), req, e.project, e)
	if err != nil {
		t.Fatal(err)
	}
	return report, told
}

func TestTwoPlansDecide(t *testing.T) {
	t.Parallel()
	const (
		skips = "PLAN own: t: skip (scope: nothing to do)"
		runs  = "PLAN own: t: full (the full set)"
		also  = "PLAN own: u: skip (never)"
	)
	for name, c := range map[string]struct {
		narrowed, whole verify.Done
		table           string
		profiles        []string
		unread          bool
	}{
		"skipped, run in full":  {narrowed: answer(skips), whole: answer(runs), unread: true},
		"skipped in both":       {narrowed: answer(skips, also), whole: answer(runs, also), unread: true},
		"full":                  {narrowed: answer(runs), whole: answer(runs)},
		"filtered":              {narrowed: answer("PLAN own: t: filtered (a)"), whole: answer(runs)},
		"conditional":           {narrowed: answer("PLAN own: t: conditional (needs x)"), whole: answer(runs)},
		"one of two runs":       {narrowed: answer(skips, "PLAN own: u: full (x)"), whole: answer(runs, "PLAN own: u: full (x)")},
		"left to CI":            {narrowed: answer("PLAN own: t: skip (scope: a, full set left to CI)"), whole: answer(runs)},
		"only the narrowed one": {narrowed: answer(skips, also), whole: answer(runs)},
		"only the whole one":    {narrowed: answer(skips), whole: answer(runs, also)},
		"all skipped":           {narrowed: answer(skips), whole: answer(skips)},
		"a failed plan":         {narrowed: answer(skips), whole: verify.Done{Code: 1, Output: []byte(runs + "\n")}},
		"a late plan":           {narrowed: verify.Done{Late: true, Output: []byte(skips + "\n")}, whole: answer(runs)},
		"an empty plan":         {narrowed: verify.Done{}, whole: answer(runs)},
		"an unknown profile":    {narrowed: answer(skips), whole: answer(runs), profiles: []string{"own", "dart"}},
		"no explain":            {narrowed: answer(skips), whole: answer(runs), table: "scope: [changed]\n"},
		"no narrowing":          {narrowed: answer(skips), whole: answer(runs), table: "scope: [explain]\n"},
	} {
		e := explaining{ownProject(cmp.Or(c.table, explains)), c.narrowed, c.whole}
		profiles := c.profiles
		if profiles == nil {
			profiles = []string{"own"}
		}
		report, _ := e.verify(t, verify.Request{Profiles: profiles, FullRun: "local", Changed: []string{"README.md"}})
		ran := slices.Contains(e.ran, "bash "+root+"/.ai/profiles/own/verify.sh")
		if isUnread(report) != c.unread || ran == c.unread {
			t.Errorf("%s: ran %v\n%s", name, ran, report.Section())
		}
	}
}

func TestAPlanOfAScriptIsReadAsJigReadsIt(t *testing.T) {
	t.Parallel()
	unknown := func(lines []string) bool {
		return len(lines) == 1 && strings.HasPrefix(lines[0], "plan: own: plan: unknown (")
	}
	read := func(want ...string) func([]string) bool {
		return func(lines []string) bool { return slices.Equal(lines, want) }
	}
	for name, c := range map[string]struct {
		done verify.Done
		want func([]string) bool
	}{
		"colons and parentheses": {answer("PLAN own: tests (a: b (c)): skip (no files (here))", "", "PLAN own: lint: filtered (a.sh: x)"),
			read("plan: own: tests (a: b (c)): skip (no files (here))", "plan: own: lint: filtered (a.sh: x)")},
		"the last state counts": {answer("PLAN own: t: skip (x): full (y)"), read("plan: own: t: skip (x): full (y)")},
		"a carriage return":     {answer("PLAN own: t: conditional (x)\r"), read("plan: own: t: conditional (x)")},
		"another line":          {answer("PLAN own: t: skip (x)", "done"), unknown},
		"another profile":       {answer("PLAN go: t: skip (x)"), unknown},
		"another state":         {answer("PLAN own: t: pass (x)"), unknown},
		"no reason":             {answer("PLAN own: t: skip"), unknown},
		"an unclosed reason":    {answer("PLAN own: t: skip (x"), unknown},
		"nothing":               {verify.Done{}, unknown},
		"an exit code":          {verify.Done{Code: 2, Output: []byte("PLAN own: t: skip (x)\n")}, unknown},
		"late":                  {verify.Done{Late: true, Output: []byte("PLAN own: t: skip (x)\n")}, unknown},
	} {
		e := explaining{ownProject(explains), c.done, verify.Done{}}
		_, told := e.verify(t, verify.Request{Profiles: []string{"own"}, FullRun: "ci", Changed: []string{"a.sh"}})
		if !c.want(told) {
			t.Errorf("%s: told %q", name, told)
		}
	}
	e := explaining{ownProject("scope: [changed]\n"), answer("PLAN own: t: skip (x)"), verify.Done{}}
	if _, told := e.verify(t, verify.Request{Profiles: []string{"own"}, FullRun: "ci", Changed: []string{"a.sh"}}); !unknown(told) ||
		slices.ContainsFunc(e.got, func(c verify.Command) bool { return slices.Contains(c.Env, "JIG_VERIFY_EXPLAIN=1") }) {
		t.Errorf("a script that does not explain: told %q", told)
	}
}
