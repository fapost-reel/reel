package verify_test

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/verify"
)

// The cases of Jig's profile-python and profile-python-scenarios.

// pythonTable is the profile.yaml of Jig's python profile.
const pythonTable = `name: python
detect: [pyproject.toml, requirements.txt, setup.py, setup.cfg, Pipfile]
scope: [changed, map, explain, environment]
checks: [lint, typecheck, tests]
checks.lint.full: check .
checks.lint.narrowed: check {selection}
checks.typecheck.full: .
checks.typecheck.narrowed: {selection}
checks.tests.narrowed: {selection}
`

const (
	mypyAll     = `.venv/bin/mypy . --exclude (^|/)(\.venv|venv)/`
	notThere    = "skip (not found in .venv or venv)"
	noPy        = "skip (scope: no changed .py files)"
	noTest      = "skip (scope: no changed file maps to a test)"
	leftToCI    = ", full set left to CI)"
	namedButNot = "blocked (the project names it, but it is not in .venv or venv and a check installs nothing; " +
		"a run's tree gets no environment by itself: one that can be moved (uv venv --relocatable) comes by worktree.carry)"
)

// pythonProject is a project with two modules, one of which a test is named after, mypy configured,
// and the tools in .venv.
func pythonProject(extra map[string]string, tools ...string) *project {
	files := map[string]string{
		".ai/profiles/python/profile.yaml": pythonTable, "mypy.ini": "[mypy]\n", "pkg/foo.py": "", "pkg/bar.py": "",
		"tests/test_foo.py": "",
	}
	for name, text := range extra {
		files[name] = text
	}
	p := &project{files: files, there: map[string]string{}, answer: versions(nil)}
	for _, tool := range tools {
		p.there[".venv/bin/"+tool] = "x"
	}
	return p
}

func pythonLines(lint, types, tests string) []string {
	return []string{"python: lint (ruff): " + lint, "python: typecheck (mypy): " + types, "python: tests (pytest): " + tests}
}

func TestPythonRunsItsToolsFromTheEnvironmentOfTheTree(t *testing.T) {
	t.Parallel()
	const pass = "pass (1.2.3)"
	p := pythonProject(nil, "ruff", "mypy", "pytest")
	expect(t, ".venv", p, p.stacked(t, "local", nil, "python"), verify.Passed, pythonLines(pass, pass, pass),
		[]string{".venv/bin/ruff check .", mypyAll, ".venv/bin/pytest"})
	for _, c := range p.got {
		for _, name := range []string{"PYTHONPYCACHEPREFIX", "RUFF_CACHE_DIR", "MYPY_CACHE_DIR"} {
			if _, ok := c.Dirs[name]; !c.Question && !ok {
				t.Errorf("%q keeps %s in the tree", c.Args, name)
			}
		}
	}

	// .venv goes before venv, one that cannot be run is none, and nothing of the PATH is asked.
	p = pythonProject(nil)
	p.there = map[string]string{".venv/bin/ruff": "x", "venv/bin/ruff": "x", ".venv/bin/mypy": "f", "venv/bin/mypy": "x"}
	expect(t, "venv", p, p.stacked(t, "local", nil, "python"), verify.Passed, pythonLines(pass, pass, notThere),
		[]string{".venv/bin/ruff check .", `venv/bin/mypy . --exclude (^|/)(\.venv|venv)/`})
	for _, c := range p.got {
		if len(c.Args) > 2 && strings.HasPrefix(c.Args[2], "command -v") {
			t.Errorf("asked the PATH: %q", c.Args)
		}
	}

	// No tool and none named: nothing was checked.
	p = pythonProject(nil)
	delete(p.files, "mypy.ini")
	expect(t, "nothing", p, p.stacked(t, "local", nil, "python"), verify.Blocked, pythonLines(notThere, notThere, notThere), nil)

	p = pythonProject(nil, "ruff", "mypy", "pytest")
	p.answer = versions(map[string]verify.Done{".venv/bin/ruff check .": {Code: 1}, ".venv/bin/pytest": {Code: 1}})
	expect(t, "fails", p, p.stacked(t, "local", nil, "python"), verify.Failed, pythonLines("fail (1.2.3)", pass, "fail (1.2.3)"),
		[]string{".venv/bin/ruff check .", mypyAll, ".venv/bin/pytest"})

	p = pythonProject(nil, "pytest")
	delete(p.files, "mypy.ini")
	p.answer = versions(map[string]verify.Done{".venv/bin/pytest": {Code: 5}})
	expect(t, "nothing collected", p, p.stacked(t, "local", nil, "python"), verify.Blocked,
		pythonLines(notThere, notThere, "skip (no tests collected; 1.2.3)"), []string{".venv/bin/pytest"})
}

// A tool that the project names and no environment has is no skip: the check would have run.
func TestPythonAToolThatIsNotInstalled(t *testing.T) {
	t.Parallel()
	for name, extra := range map[string]map[string]string{
		"pyproject.toml":   {"pyproject.toml": "[tool.ruff]\n[project.optional-dependencies]\ntest = [\"pytest>=8\"]\n"},
		"requirements":     {"requirements-dev.txt": "ruff==0.6 # lint\npytest\n"},
		"requirements/":    {"requirements/dev.txt": "ruff\npytest\n"},
		"their own files":  {".ruff.toml": "", "tests/sub/conftest.py": ""},
		"setup.py and tox": {"setup.py": "extras_require={'t': ['pytest']}\n", "tox.ini": "deps = ruff\n"},
	} {
		p := pythonProject(extra, "mypy")
		expect(t, name, p, p.stacked(t, "local", nil, "python"), verify.Blocked, pythonLines(namedButNot, "pass (1.2.3)", namedButNot),
			[]string{mypyAll})
	}

	// mypy is named by its configuration, pytest by pytest.ini.
	p := pythonProject(map[string]string{"pytest.ini": ""}, "ruff")
	expect(t, "configured", p, p.stacked(t, "local", nil, "python"), verify.Blocked, pythonLines("pass (1.2.3)", namedButNot, namedButNot),
		[]string{".venv/bin/ruff check ."})

	// A comment names nothing, and a link is not read.
	p = pythonProject(map[string]string{"requirements.txt": "# ruff, pytest\nx==1 # pytest\n", "Pipfile": "ruff pytest"}, "mypy")
	p.links = []string{"Pipfile"}
	expect(t, "not named", p, p.stacked(t, "local", nil, "python"), verify.Passed, pythonLines(notThere, "pass (1.2.3)", notThere),
		[]string{mypyAll})

	p = pythonProject(map[string]string{"requirements.txt": "ruff\n", "poetry.lock": ""}, "mypy")
	got := p.stacked(t, "local", nil, "python").Lines()[0]
	if want := "python: lint (ruff): blocked (the project names it, but it is not in .venv or venv and a check installs nothing; " +
		"an environment of poetry lies in the home folder, which a check does not read)"; got != want {
		t.Errorf("poetry: %q", got)
	}

	// The scope comes first: a change that reaches no check asks a person nothing, named or not.
	for name, extra := range map[string]map[string]string{
		"documents, named":   {"requirements.txt": "ruff\npytest\n", "README.md": ""},
		"documents, unnamed": {"README.md": ""},
	} {
		p = pythonProject(extra)
		expect(t, name, p, p.stacked(t, "ci", []string{"README.md"}, "python"), verify.Passed, pythonLines(noPy, noPy, noTest), nil)
	}

	for _, link := range []string{"pyproject.toml", "setup.cfg"} {
		p = pythonProject(map[string]string{link: ""}, "ruff", "mypy", "pytest")
		p.links = []string{link}
		expect(t, link, p, p.stacked(t, "local", nil, "python"), verify.Blocked,
			[]string{"python: checks: blocked (" + link + " is a link, which is not read)"}, nil)
	}
}

func TestPythonMypyRunsWhereItIsConfigured(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		file, text string
		ran        bool
	}{
		"mypy.ini":       {"mypy.ini", "", true},
		".mypy.ini":      {".mypy.ini", "", true},
		"pyproject.toml": {"pyproject.toml", "[tool.mypy]\nstrict = true\n", true},
		"setup.cfg":      {"setup.cfg", "[metadata]\n[mypy]\n", true},
		"elsewhere":      {"setup.cfg", "[tool.mypy]\n", false},
	} {
		p := pythonProject(map[string]string{c.file: c.text}, "mypy")
		if c.file != "mypy.ini" {
			delete(p.files, "mypy.ini")
		}
		line, ran := "pass (1.2.3)", []string{mypyAll}
		if !c.ran {
			line, ran = "skip (not configured: no mypy.ini, .mypy.ini, [tool.mypy] or [mypy] in setup.cfg)", nil
		}
		verdict := verify.Passed
		if !c.ran {
			verdict = verify.Blocked
		}
		expect(t, name, p, p.stacked(t, "local", nil, "python"), verdict, pythonLines(notThere, line, notThere), ran)
	}
}

func TestPythonNarrowsAsJigDoes(t *testing.T) {
	t.Parallel()
	const one = "pass (1.2.3, scope: 1 files)"
	const types = "pass (1.2.3, scope: 1 files, full set left to CI)"
	lintOf := func(files string) []string {
		return []string{".venv/bin/ruff check " + files, ".venv/bin/mypy " + files}
	}
	full := func(why string) string { return "skip (scope: " + why + leftToCI }
	for name, c := range map[string]struct {
		changed            []string
		extra              map[string]string
		lint, types, tests string
		ran                []string
	}{
		"a module with its test": {changed: []string{"pkg/foo.py"}, extra: map[string]string{"other/foo_test.py": ""}, lint: one, types: types,
			tests: "pass (1.2.3, scope: 2 test files)", ran: append(lintOf("pkg/foo.py"), ".venv/bin/pytest other/foo_test.py tests/test_foo.py")},
		"a test itself": {changed: []string{"tests/test_foo.py"}, lint: one, types: types, tests: "pass (1.2.3, scope: 1 test files)",
			ran: append(lintOf("tests/test_foo.py"), ".venv/bin/pytest tests/test_foo.py")},
		"no test named after it": {changed: []string{"pkg/bar.py"}, lint: one, types: types, tests: full("no test is named after pkg/bar.py"),
			ran: lintOf("pkg/bar.py")},
		"a name with a space": {changed: []string{"my file.py"}, extra: map[string]string{"my file.py": "", "test_my file.py": ""}, lint: one,
			types: types, tests: "pass (1.2.3, scope: 1 test files)",
			ran: append(lintOf("my file.py"), ".venv/bin/pytest test_my file.py")},
		"documents": {changed: []string{"docs/a.txt", "CHANGES.rst", ".ai/x"}, lint: noPy, types: noPy, tests: noTest},
		"a deleted requirements file": {changed: []string{"requirements-dev.txt"}, lint: noPy, types: noPy,
			tests: full("requirements-dev.txt can affect any test")},
		"a conftest.py": {changed: []string{"tests/sub/conftest.py"}, extra: map[string]string{"tests/sub/conftest.py": ""}, lint: one, types: types,
			tests: full("tests/sub/conftest.py can affect any test"), ran: lintOf("tests/sub/conftest.py")},
		"the lock": {changed: []string{"uv.lock"}, lint: noPy, types: noPy, tests: full("uv.lock can affect any test")},
		"ruff's configuration": {changed: []string{"ruff.toml"}, lint: full("ruff configuration changed"), types: noPy,
			tests: full("the profile cannot map ruff.toml to tests")},
		"mypy's configuration": {changed: []string{"mypy.ini"}, lint: noPy, types: full("mypy configuration changed"),
			tests: full("the profile cannot map mypy.ini to tests")},
		"front-end sources": {changed: []string{"assets/js/app.js", "assets/css/app.css"}, lint: noPy, types: noPy, tests: noTest},
		"beside python": {changed: []string{"assets/js/app.js", "pkg/foo.py"}, lint: one, types: types, tests: "pass (1.2.3, scope: 1 test files)",
			ran: append(lintOf("pkg/foo.py"), ".venv/bin/pytest tests/test_foo.py")},
		"the manifest of the front end": {changed: []string{"package.json"}, lint: noPy, types: noPy,
			tests: full("package.json changes the asset build, which browser tests load")},
		"the bundler": {changed: []string{"vite.config.ts"}, lint: noPy, types: noPy,
			tests: full("vite.config.ts changes the asset build, which browser tests load")},
		"a served asset": {changed: []string{"app/static/app/a.js"}, lint: noPy, types: noPy,
			tests: full("the profile cannot map app/static/app/a.js to tests")},
		"collected files": {changed: []string{"staticfiles/js/a.js"}, lint: noPy, types: noPy,
			tests: full("the profile cannot map staticfiles/js/a.js to tests")},
		"a fixture": {changed: []string{"tests/fixtures/a.js"}, lint: noPy, types: noPy,
			tests: full("the profile cannot map tests/fixtures/a.js to tests")},
		"the whole set beside a test": {changed: []string{"package.json", "pkg/foo.py"}, lint: one, types: types,
			tests: "pass (1.2.3, scope: 1 test files, full set left to CI)", ran: append(lintOf("pkg/foo.py"), ".venv/bin/pytest tests/test_foo.py")},
		"a map": {changed: []string{"pkg/bar.py"}, extra: map[string]string{".ai/verify/python.map": "pkg/bar.py tests/test_foo.py\n"},
			lint: one, types: types, tests: "pass (1.2.3, scope: 1 test files)",
			ran: append(lintOf("pkg/bar.py"), ".venv/bin/pytest tests/test_foo.py")},
		"a map of two": {changed: []string{"pkg/bar.py"}, extra: map[string]string{".ai/verify/python.map": "pkg/bar.py tests/test_a.py tests/test_b.py\n",
			"tests/test_a.py": "", "tests/test_b.py": ""}, lint: one, types: types, tests: "pass (1.2.3, scope: 2 test files)",
			ran: append(lintOf("pkg/bar.py"), ".venv/bin/pytest tests/test_a.py tests/test_b.py")},
		"a map that asks the rule": {changed: []string{"pkg/foo.py"}, extra: map[string]string{".ai/verify/python.map": "pkg/foo.py ?\n"},
			lint: one, types: types, tests: "pass (1.2.3, scope: 1 test files)",
			ran: append(lintOf("pkg/foo.py"), ".venv/bin/pytest tests/test_foo.py")},
		"a map that leaves it out": {changed: []string{"pkg/foo.py"}, extra: map[string]string{".ai/verify/python.map": "pkg/foo.py -\n"},
			lint: one, types: types, tests: noTest, ran: lintOf("pkg/foo.py")},
		"a map of everything": {changed: []string{"pkg/foo.py"}, extra: map[string]string{".ai/verify/python.map": "pkg/foo.py ALL\n"},
			lint: one, types: types, tests: full("not narrowable"), ran: lintOf("pkg/foo.py")},
		"a missing filter": {changed: []string{"pkg/foo.py"}, extra: map[string]string{".ai/verify/python.map": "pkg/foo.py tests/test_gone.py\n"},
			lint: one, types: types, tests: full("filter 'tests/test_gone.py' selects no tests"), ran: lintOf("pkg/foo.py")},
	} {
		p := pythonProject(c.extra, "ruff", "mypy", "pytest")
		expect(t, name, p, p.stacked(t, "ci", c.changed, "python"), verify.Passed, pythonLines(c.lint, c.types, c.tests), c.ran)
	}
}

func TestPythonTheTableAndACover(t *testing.T) {
	t.Parallel()
	p := pythonProject(map[string]string{".ai/profiles/python/profile.yaml": strings.Replace(pythonTable, "check {selection}", "check --fix {selection}", 1)}, "ruff")
	p.stacked(t, "ci", []string{"pkg/foo.py"}, "python")
	if !slices.Equal(p.ran, []string{".venv/bin/ruff check --fix pkg/foo.py"}) {
		t.Errorf("a changed row: %q", p.ran)
	}

	p = pythonProject(map[string]string{".ai/profiles/python/profile.yaml": "name: python\n"}, "ruff", "mypy", "pytest")
	report := p.stacked(t, "local", nil, "python")
	lines := report.Lines()
	if report.Verdict != verify.Failed || len(lines) != 3 || !strings.Contains(lines[0], "fail (profile.yaml names no check 'lint'") || len(p.ran) != 0 {
		t.Errorf("no table: %s %q", report.Verdict, lines)
	}

	p = pythonProject(map[string]string{
		".ai/profiles/own/profile.yaml": "name: own\ncovers: [python:lint, python:typecheck, python:tests]\n", ".ai/profiles/own/verify.sh": "",
	}, "ruff", "mypy", "pytest")
	report = p.covering(t, "local", nil, "own", "python")
	for i, role := range []string{"lint (ruff)", "typecheck (mypy)", "tests (pytest)"} {
		want := "python: " + role + ": skip (scope: covered by own, python:" + strings.Fields(role)[0] + ")"
		if !slices.Contains(report.Lines(), want) {
			t.Errorf("cover %d: %q", i, report.Lines())
		}
	}
	for _, ran := range p.ran {
		if strings.Contains(ran, ".venv/") {
			t.Errorf("a covered tool ran: %q", ran)
		}
	}
}

func TestPythonAPlanStartsNoTool(t *testing.T) {
	t.Parallel()
	p := pythonProject(nil, "ruff", "mypy", "pytest")
	var told []string
	p.run(t, verify.Request{Profiles: []string{"generic", "python"}, FullRun: "ci", Changed: []string{"pkg/foo.py"}, Stacks: true,
		Search: nobody, Tell: func(line string) { told = append(told, line) }})
	want := []string{"plan: python: lint (ruff): filtered (pkg/foo.py)", "plan: python: typecheck (mypy): filtered (pkg/foo.py)",
		"plan: python: tests (pytest): filtered (tests/test_foo.py)"}
	if !slices.Equal(told, want) {
		t.Errorf("%q", told)
	}
	// Each tool started once, for the run and not for the plan.
	if len(p.ran) != 3 || p.asked("direct_url.json") != 1 {
		t.Errorf("ran %q, asked %d times", p.ran, p.asked("direct_url.json"))
	}
}

// nobody is a search that finds nothing.
func nobody(context.Context, string) ([]string, error) { return nil, nil }

// asked counts the questions whose script holds the word.
func (p *project) asked(word string) (n int) {
	for _, c := range p.got {
		if len(c.Args) > 2 && c.Args[0] == "/bin/sh" && strings.Contains(c.Args[2], word) {
			n++
		}
	}
	return n
}

// Documents are read by no check but mypy, which the full set runs for any change.
func TestPythonDocumentsAndTheProofOfAPlan(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		mypy   bool
		types  string
		unread bool
	}{
		"mypy configured": {true, "python: typecheck (mypy): full (mypy is not narrowed by file)", false},
		"no mypy":         {false, "python: typecheck (mypy): skip (scope: no changed .py files)", true},
	} {
		p := pythonProject(map[string]string{"README.md": ""}, "ruff", "mypy", "pytest")
		if !c.mypy {
			delete(p.files, "mypy.ini")
		}
		req := verify.Request{Profiles: []string{"generic", "python"}, Root: root, Changed: []string{"README.md"}, Stacks: true}
		lines, err := verify.PlanLines(t.Context(), req, p, p, true, false)
		if err != nil || !slices.Contains(lines, c.types) {
			t.Errorf("%s: %q %v, want %q", name, lines, err, c.types)
		}
		req.FullRun, req.Search, req.Tell = "local", nobody, func(string) {}
		report := p.run(t, req)
		if got := strings.Contains(strings.Join(report.Lines(), "\n"), "no check reads what changed"); got != c.unread {
			t.Errorf("%s: %q", name, report.Lines())
		}
	}
}

// No runner of python is read from a report, so a test of it is not proven, and the line says why.
func TestPythonATestIsNotProven(t *testing.T) {
	t.Parallel()
	p := pythonProject(nil, "ruff", "mypy", "pytest")
	report := p.run(t, verify.Request{Profiles: []string{"generic", "python"}, FullRun: "local", Changed: []string{"tests/test_foo.py"}, Stacks: true,
		Proves: true, Evidence: &artifacts.Evidence{Tests: []string{"tests/test_foo.py"}}})
	const want = "risk test: tests/test_foo.py: skip (not proved: Reel cannot run one test of the profile python by itself yet)"
	if !slices.Contains(report.Lines(), want) {
		t.Errorf("%q", report.Lines())
	}
}

// A lock names documents for no check.
func TestPythonItsLocksReadNoDocument(t *testing.T) {
	t.Parallel()
	for _, lock := range []string{"poetry.lock", "uv.lock", "Pipfile.lock"} {
		p := pythonProject(map[string]string{"README.md": "", lock: ""}, "ruff", "pytest")
		delete(p.files, "mypy.ini")
		report := p.run(t, verify.Request{Profiles: []string{"generic", "python"}, FullRun: "local", Changed: []string{"README.md"}, Stacks: true,
			Search: func(_ context.Context, pattern string) ([]string, error) {
				if strings.Contains(pattern, "README") {
					return []string{lock}, nil
				}
				return nil, nil
			}})
		if !strings.Contains(strings.Join(report.Lines(), "\n"), "no check reads what changed") {
			t.Errorf("%s: %q", lock, report.Lines())
		}
	}
}

// A package read from another folder would be checked in place of the change.
func TestPythonAPackageFromAnotherFolder(t *testing.T) {
	t.Parallel()
	const pass = "pass (1.2.3)"
	const outside = "blocked (the environment holds a package from a folder outside this tree, so the checks would read other code " +
		"than the change's; a check installs nothing)"
	record := func(url, editable string) string {
		return `{"url": "` + url + `", "dir_info": {"editable": ` + editable + `}}`
	}
	for name, c := range map[string]struct {
		records string
		blocked bool
	}{
		"nothing recorded": {"", false},
		"the tree itself":  {record("file://"+root, "true") + record("file:///private"+root+"/libs/a%20b", "true"), false},
		"not editable":     {record("file:///elsewhere", "false"), false},
		"from the net":     {record("https://example.com/x.tar.gz", "true"), false},
		"another folder":   {record("file://"+root+"/a", "true") + "\n" + record("file:///elsewhere", "true"), true},
		"a name alike":     {record("file://"+root+"-2", "true"), true},
		"no JSON":          {"not json", false},
	} {
		p := pythonProject(nil, "ruff", "mypy", "pytest")
		p.installed = c.records
		types, verdict, ran := pass, verify.Passed, []string{".venv/bin/ruff check .", mypyAll, ".venv/bin/pytest"}
		if c.blocked {
			types, verdict, ran = outside, verify.Blocked, ran[:1]
		}
		expect(t, name, p, p.stacked(t, "local", nil, "python"), verdict, pythonLines(pass, types, types), ran)
		if n := p.asked("direct_url.json"); n != 1 {
			t.Errorf("%s: asked %d times", name, n)
		}
	}
	// Where the scope starts no check that imports, nothing is asked.
	p := pythonProject(map[string]string{"README.md": ""}, "ruff", "mypy", "pytest")
	p.stacked(t, "ci", []string{"README.md"}, "python")
	if n := p.asked("direct_url.json"); n != 0 {
		t.Errorf("documents: asked %d times", n)
	}
}

// What the set-up lacks is not the change's to mend.
func TestPythonWhatTheSetUpLacks(t *testing.T) {
	t.Parallel()
	const failed = "python: tests (pytest): fail (1.2.3)"
	const broken = "python: tests (pytest): blocked (the Python of the environment does not start here: it was made in another folder, " +
		"or its interpreter lies where a check does not read)"
	lacks := func(name string) string {
		return `python: tests (pytest): blocked (the change edits its packages, and the module "` + name + `" or its types are not installed; a check installs nothing)`
	}
	const missing = "E   ModuleNotFoundError: No module named 'httpx'"
	for name, c := range map[string]struct {
		output  string
		code    int
		changed []string
		want    string
	}{
		"a new package":    {missing, 2, []string{"pyproject.toml"}, lacks("httpx")},
		"in the lock":      {missing, 1, []string{"uv.lock"}, lacks("httpx")},
		"no new package":   {missing, 1, []string{"pkg/foo.py"}, failed},
		"a module it has":  {"ModuleNotFoundError: No module named 'bar'", 1, []string{"setup.py"}, failed},
		"a package it has": {"ModuleNotFoundError: No module named 'pkg'", 1, []string{"setup.py"}, failed},
		"a submodule":      {"ModuleNotFoundError: No module named 'httpx.x'", 1, []string{"setup.py"}, failed},
		"over two lines":   {"ModuleNotFoundError: No module named 'a\npython: tests (pytest): pass'", 1, []string{"setup.py"}, failed},
		// A Python that does not start says which module it lacks too.
		"no start": {"Fatal Python error: init_fs_encoding: failed\nModuleNotFoundError: No module named 'encodings'", 1,
			[]string{"pyproject.toml"}, broken},
		// The loader of macOS ends it by a signal.
		"no library":                    {"dyld[7]: Library not loaded: /Users/a/.pyenv/lib/libpython3.9.dylib\n  Reason: tried: (file system sandbox blocked open())", -1, nil, broken},
		"a module the change took away": {"ModuleNotFoundError: No module named 'old'", 1, []string{"pyproject.toml", "old/__init__.py"}, failed},
		"the change's own error":        {"PermissionError: [Errno 1] Operation not permitted: '/etc/hosts'", 1, nil, failed},
		"a port": {"E   PermissionError: [Errno 1] Operation not permitted", 1, nil,
			"python: tests (pytest): blocked (the sandbox or the closed network refused it)"},
	} {
		p := pythonProject(nil, "pytest")
		delete(p.files, "mypy.ini")
		done := verify.Done{Code: c.code, Output: []byte(c.output + "\n")}
		// What Keep asks for and the runner saw as refused.
		for line := range strings.Lines(c.output + "\n") {
			done.Refused = done.Refused || verify.Refusal([]byte(line))
		}
		p.answer = versions(map[string]verify.Done{".venv/bin/pytest tests/test_foo.py": done, ".venv/bin/pytest": done})
		report := p.stacked(t, "local", c.changed, "python")
		if got := report.Lines(); len(got) != 3 || got[2] != c.want {
			t.Errorf("%s: %q, want %q", name, got, c.want)
		}
		for _, command := range p.got {
			if !command.Question && (command.Keep == nil || !command.Keep.MatchString("Fatal Python error: init_x") || !command.Keep.MatchString(missing)) {
				t.Errorf("%q keeps neither line of a long output", command.Args)
			}
		}
	}
}

// mypy names a package that nobody installed in its own words, and a failure of it would go to a repair.
func TestMypyLacksANewPackage(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		output, module string
		changed        []string
	}{
		"a package":      {`pkg/foo.py:1: error: Cannot find implementation or library stub for module named "httpx"  [import-not-found]`, "httpx", []string{"pyproject.toml"}},
		"a submodule":    {`pkg/foo.py:1: error: Cannot find implementation or library stub for module named "google.cloud"  [import-not-found]`, "google", []string{"uv.lock"}},
		"its types":      {`pkg/foo.py:1: error: Library stubs not installed for "requests"  [import-untyped]`, "requests", []string{"requirements.txt"}},
		"no new package": {`pkg/foo.py:1: error: Cannot find implementation or library stub for module named "httpx"  [import-not-found]`, "", []string{"pkg/foo.py"}},
		// pretty = true breaks a long message between any two words, and never inside the quotes.
		"wrapped before the name": {"pkg/foo.py:1: error: Cannot find implementation or library stub for module named\n\"httpx\"  [import-not-found]\n    import httpx\n    ^", "httpx", []string{"pyproject.toml"}},
		"wrapped in the words":    {"pkg/a_long_name.py:1:1: error: Cannot find implementation or library\n    stub for module named \"httpx\"", "httpx", []string{"pyproject.toml"}},
		"its types, wrapped":      {"pkg/foo.py:1:1:1:9: error: Library stubs not installed for\n\"requests\"  [import-untyped]", "requests", []string{"pyproject.toml"}},
		"in colour": {"pkg/foo.py:1: \x1b[1m\x1b[31merror:\x1b(B\x1b[m Cannot find implementation or library stub for module named \x1b(B\x1b[m\x1b[1m\"httpx\"\x1b(B\x1b[m",
			"httpx", []string{"pyproject.toml"}},
		"with the context": {"pkg/foo.py: note: In function \"f\":\npkg/foo.py:1: error: Cannot find implementation or library stub for module named \"httpx\"", "httpx", []string{"pyproject.toml"}},
		"as JSON":          {`{"file": "pkg/foo.py", "message": "Cannot find implementation or library stub for module named \"httpx\"", "code": "import-not-found"}`, "httpx", []string{"pyproject.toml"}},
		"a plugin of mypy": {`pyproject.toml:1: error: Error importing plugin "pydantic.mypy": No module named 'pydantic'  [misc]`, "pydantic", []string{"pyproject.toml"}},
		"a fault of types": {`pkg/foo.py:1: error: Module "httpx" has no attribute "x"  [attr-defined]`, "", []string{"pyproject.toml"}},
		"its own":          {`pkg/foo.py:1: error: Cannot find implementation or library stub for module named "pkg.gone"  [import-not-found]`, "", []string{"pyproject.toml"}},
	} {
		p := pythonProject(nil, "mypy")
		p.answer = versions(map[string]verify.Done{".venv/bin/mypy . --exclude (^|/)(\\.venv|venv)/": {Code: 1, Output: []byte(c.output + "\n")}})
		want := "python: typecheck (mypy): fail (1.2.3)"
		if c.module != "" {
			want = `python: typecheck (mypy): blocked (the change edits its packages, and the module "` + c.module + `" or its types are not installed; a check installs nothing)`
		}
		if got := p.stacked(t, "local", c.changed, "python").Lines(); !slices.Contains(got, want) {
			t.Errorf("%s: %q, want %q", name, got, want)
		}
		for _, command := range p.got {
			if command.Args[0] == ".venv/bin/mypy" && !slices.Contains(command.Env, "MYPY_FORCE_TERMINAL_WIDTH=1000") {
				t.Errorf("%q may wrap its lines: %q", command.Args, command.Env)
			}
		}
	}
}

// What a tool asks for and nobody installed is told by each in its own words.
func TestPythonAToolAsksForWhatIsNotInstalled(t *testing.T) {
	t.Parallel()
	const pytest, ruff = "tests (pytest)", "lint (ruff)"
	lacks := func(name string) string {
		return `the change edits its packages, and the module "` + name + `" or its types are not installed; a check installs nothing`
	}
	older := "the change edits its packages, and the project asks for another version of the tool than the one installed; a check installs nothing"
	option := "the change edits its packages, and pytest does not know an option it is given, as when its plugin is not installed; a check installs nothing"
	for name, c := range map[string]struct {
		check, output, why string
		changed            string
	}{
		"in colour":            {pytest, "\x1b[31mE   ModuleNotFoundError: No module named 'httpx'\x1b[0m", lacks("httpx"), "uv.lock"},
		"one line":             {pytest, "/x/t.py:1: ModuleNotFoundError: No module named 'httpx'", lacks("httpx"), "uv.lock"},
		"a plugin":             {pytest, `ImportError: Error importing plugin "pytest_cov": No module named 'pytest_cov'`, lacks("pytest_cov"), "pyproject.toml"},
		"plugins it needs":     {pytest, "ERROR: Missing required plugins: pytest-cov, pytest-xdist", lacks("pytest-cov"), "pyproject.toml"},
		"its option":           {pytest, "ERROR: usage: pytest [options]\npytest: error: unrecognized arguments: --cov=pkg", option, "pyproject.toml"},
		"an option of its own": {pytest, "FAILED tests/test_cli.py\nmytool: error: unrecognized arguments: --verbose", "", "pyproject.toml"},
		"its option alone":     {pytest, "pytest: error: unrecognized arguments: --cov=pkg", "", "pytest.ini"},
		"pytest's version":     {pytest, "ERROR: /x/pyproject.toml: 'minversion' requires pytest-9, actual pytest-8.0.0'", older, "pyproject.toml"},
		"ruff's version":       {ruff, "ruff failed\n  Cause: Required version `>=9` does not match the running version `0.1.0`", older, "pyproject.toml"},
		"a fault of ruff":      {ruff, "pkg/foo.py:1:8: F401 `httpx` imported but unused", "", "pyproject.toml"},
	} {
		p := pythonProject(nil, "ruff", "pytest")
		failed := verify.Done{Code: 4, Output: []byte(c.output + "\n")}
		p.answer = versions(map[string]verify.Done{".venv/bin/pytest": failed})
		if c.check == ruff {
			p.answer = versions(map[string]verify.Done{".venv/bin/ruff check .": failed})
		}
		want := "python: " + c.check + ": fail (1.2.3)"
		if c.why != "" {
			want = "python: " + c.check + ": blocked (" + c.why + ")"
		}
		if got := p.stacked(t, "local", []string{c.changed}, "python").Lines(); !slices.Contains(got, want) {
			t.Errorf("%s: %q, want %q", name, got, want)
		}
	}
}

func TestPythonNamesWhatDecidesItsChecks(t *testing.T) {
	t.Parallel()
	p := pythonProject(nil, "ruff")
	decides := "pyproject.toml, setup.cfg, setup.py, Pipfile, requirements-dev.txt, requirements/a.txt, mypy.ini, .mypy.ini, ruff.toml, .ruff.toml, pytest.ini, tox.ini"
	report := p.stacked(t, "local", append(strings.Split(decides, ", "), "pkg/foo.py"), "python")
	if want := "The change touches what decides the checks: " + decides; !strings.Contains(report.Section(), want) {
		t.Errorf("%s", report.Section())
	}
}
