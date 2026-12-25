package verify

// The python profile without a script of the project's, as Jig's module runs it (profiles/python.ts):
// ruff, mypy and pytest from .venv or venv of the tree and nowhere else. A poetry environment lies in
// the home folder, which a check does not read, so it is not asked for.

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"path"
	"regexp"
	"slices"
	"strings"
)

var (
	// pythonWide can change the result of any test.
	pythonWide = []string{"pyproject.toml", "requirements*.txt", "setup.py", "setup.cfg", "Pipfile", "Pipfile.lock", "poetry.lock",
		"uv.lock", "tox.ini", "pytest.ini", "conftest.py", "*/conftest.py"}
	pythonLocks = []string{"poetry.lock", "uv.lock", "Pipfile.lock"}
	// pythonManifests say which packages the project asks for.
	pythonManifests = []string{"pyproject.toml", "setup.cfg", "setup.py", "Pipfile", "requirements*.txt", "requirements/*.txt"}
	// Under pythonServed a front-end source is what a test may load.
	pythonServed = []string{"static/*", "*/static/*", "staticfiles/*", "*/staticfiles/*", "tests/*"}
	pythonEnvs   = []string{".venv", "venv"}

	ruffConfig = []string{"pyproject.toml", "ruff.toml", ".ruff.toml"}
	mypyConfig = []string{"mypy.ini", ".mypy.ini", "pyproject.toml", "setup.cfg"}

	// unstarted is a Python that lacks its own modules, or its shared library, by which a signal ends it.
	unstarted = regexp.MustCompile(`Fatal Python error: init_|dyld\[\d+\]: Library not loaded`)
	// notThere is a module that is not installed, as Python, pytest and mypy say it, in a text without
	// line ends: mypy breaks a long message between any two words. It writes JSON too.
	notThere = regexp.MustCompile(`(?:ModuleNotFoundError|Error importing plugin "[^"]*"): No module named '([^\s'.]+)'|` +
		`Missing required plugins: ([^\s,]+)|` +
		`(?:Cannot find implementation or library stub for module named|Library stubs not installed for) \\?"([^\s".\\]+)`)
	otherVersion  = regexp.MustCompile(`'minversion' requires pytest-|does not match the running version`)
	unknownOption = regexp.MustCompile(`\bpytest: error: unrecognized arguments: -`)
	// pythonSetUp are the lines of a long output that may hold a part of any of these.
	pythonSetUp = regexp.MustCompile(unstarted.String() + "|" + otherVersion.String() + "|" + unknownOption.String() +
		`|No module named|Missing required plugins|Cannot find implementation|library stub|Library stubs|\[import-`)
	mypyTool    = regexp.MustCompile(`(?m)^\[tool\.mypy\]`)
	mypySection = regexp.MustCompile(`(?m)^\[mypy\]`)
)

// PythonReads says whether the python module reads the text of a file of the tree.
func PythonReads(name string) bool {
	return matches(name, pythonManifests...) || name == "tox.ini"
}

// pythonTests is what a changed path reaches: a test file itself, a module the tests named after it,
// and anything unknown all of them.
func (c *checks) pythonTests(name string) []string {
	switch {
	case matches(name, pythonWide...):
	case matches(name, docFiles...):
		return nil
	// Before the front end: vite.config.ts is both.
	case matches(name, assetFiles...):
	case !matches(name, pythonServed...) && matches(name, sourceFiles...):
		return nil
	case !strings.HasSuffix(name, ".py"):
	case strings.HasPrefix(path.Base(name), "test_") || strings.HasSuffix(name, "_test.py"):
		return []string{name}
	default:
		stem := strings.TrimSuffix(path.Base(name), ".py")
		var out []string
		for file := range c.files {
			if base := path.Base(file); base == "test_"+stem+".py" || base == stem+"_test.py" {
				out = append(out, file)
			}
		}
		if len(out) > 0 {
			return out
		}
	}
	return []string{all}
}

func pythonWhy(name string) string {
	switch {
	case name == "":
		return "not narrowable"
	case matches(name, assetFiles...):
		return quoted(name) + " changes the asset build, which browser tests load"
	case matches(name, pythonWide...):
		return quoted(name) + " can affect any test"
	case strings.HasSuffix(name, ".py"):
		return "no test is named after " + quoted(name)
	}
	return "the profile cannot map " + quoted(name) + " to tests"
}

// ownModule says whether the project has a module or a package of the name, at any depth, or had one
// that the change took away.
func (c *checks) ownModule(name string) bool {
	is := func(file string) bool {
		return path.Base(file) == name+".py" || strings.HasPrefix(file, name+"/") || strings.Contains(file, "/"+name+"/")
	}
	for file := range c.files {
		if is(file) {
			return true
		}
	}
	return slices.ContainsFunc(c.req.Changed, is)
}

// directScript prints where each package of an environment was installed from, when that is recorded.
const directScript = `cat "$1"/lib/python*/site-packages/*.dist-info/direct_url.json 2>/dev/null; :`

// outside says whether a package is installed to be read from a folder that is not in the tree.
func (c *checks) outside(records []byte) bool {
	// macOS names /private/var as /var too.
	plain := func(p string) string { return strings.TrimPrefix(path.Clean(p), "/private") }
	root := plain(c.req.Root)
	for decoder := json.NewDecoder(bytes.NewReader(records)); ; {
		var record struct {
			URL string                  `json:"url"`
			Dir struct{ Editable bool } `json:"dir_info"`
		}
		if decoder.Decode(&record) != nil {
			return false
		}
		from, err := url.Parse(record.URL)
		if err == nil && record.Dir.Editable && from.Scheme == "file" && plain(from.Path) != root && !strings.HasPrefix(plain(from.Path), root+"/") {
			return true
		}
	}
}

func (c *checks) pythonModule(ctx context.Context, r *result, rows []row, s *scope) error {
	project, ok, err := c.manifest(r, "pyproject.toml")
	if !ok {
		return err
	}
	setup, ok, err := c.manifest(r, "setup.cfg")
	if !ok {
		return err
	}
	// written is what the files that name the project's tools say.
	var written strings.Builder
	for name, link := range c.files {
		if !link && PythonReads(name) {
			text, err := c.read(name)
			if err != nil {
				return err
			}
			written.WriteString(text + "\n")
		}
	}
	// A comment names nothing.
	names := func(tool string) bool {
		return regexp.MustCompile(`(?m)^[^#\n]*\b` + tool + `\b`).MatchString(written.String())
	}
	exists := func(files ...string) bool {
		return slices.ContainsFunc(files, func(f string) bool { _, ok := c.files[f]; return ok })
	}

	const tests = "tests (pytest)"
	m := &module{checks: c, ctx: ctx, r: r, rows: rows, s: s, keep: pythonSetUp,
		// Wide enough that mypy breaks no line of a message that is read.
		env:  []string{"MYPY_FORCE_TERMINAL_WIDTH=1000"},
		dirs: []string{"PYTHONPYCACHEPREFIX", "RUFF_CACHE_DIR", "MYPY_CACHE_DIR"}}
	m.judged = func(label, note string, done Done) bool {
		switch {
		case done.Code != 0 && (unstarted.Match(done.Output) || unstarted.Match(done.Kept)):
			r.output = append(r.output, done.Output...)
			m.refuse(r, label, "the Python of the environment does not start here: it was made in another folder, or its interpreter lies where a check does not read")
		// A run that collected nothing proved nothing.
		case done.Code == 5 && label == tests && !done.Refused:
			r.output = append(r.output, done.Output...)
			m.absent(label, "no tests collected; "+note)
		default:
			return false
		}
		return true
	}
	m.cause = func(output string) string {
		if !c.changedAny(slices.Concat(pythonManifests, pythonLocks)...) {
			return ""
		}
		output = strings.Join(strings.Fields(plain(output)), " ")
		because := func(why string) string {
			return "the change edits its packages, and " + why + "; a check installs nothing"
		}
		for _, found := range notThere.FindAllStringSubmatch(output, -1) {
			if name := found[1] + found[2] + found[3]; !c.ownModule(name) {
				return because(fmt.Sprintf(`the module "%s" or its types are not installed`, quoted(name)))
			}
		}
		switch {
		case otherVersion.MatchString(output):
			return because("the project asks for another version of the tool than the one installed")
		case unknownOption.MatchString(output):
			return because("pytest does not know an option it is given, as when its plugin is not installed")
		}
		return ""
	}

	var paths []string
	for _, env := range pythonEnvs {
		paths = append(paths, env+"/bin/ruff", env+"/bin/mypy", env+"/bin/pytest")
	}
	there, ok := m.there(paths...)
	if !ok {
		return m.err
	}

	unmet := "the project names it, but it is not in .venv or venv and a check installs nothing"
	if exists("poetry.lock") {
		unmet += "; an environment of poetry lies in the home folder, which a check does not read"
	} else {
		unmet += "; a run's tree gets no environment by itself: one that can be moved (uv venv --relocatable) comes by worktree.carry"
	}
	// tool runs a check by a program of an environment. nothing says why the change gives it nothing
	// to check, which comes before the program is looked for.
	tool := func(role, name, nothing string, named bool, run func(label, env, bin string, version func() string)) {
		label := role + " (" + name + ")"
		m.unmet = ""
		switch {
		case m.dropped(role, label):
			return
		case nothing != "":
			r.skip(label, "scope: "+nothing)
			return
		}
		env, bin := "", ""
		if i := slices.IndexFunc(pythonEnvs, func(e string) bool { return there[e+"/bin/"+name] == "x" }); i >= 0 {
			env, bin = pythonEnvs[i], pythonEnvs[i]+"/bin/"+name
		} else if !named {
			m.absent(label, "not found in .venv or venv")
			return
		} else {
			m.unmet = unmet
		}
		run(label, env, bin, func() string {
			if m.unmet != "" {
				return ""
			}
			return m.version(bin, "--version")
		})
	}
	// reading starts a check that imports the packages of the environment: one that is read from
	// another folder would be checked in place of the change.
	asked := map[string]bool{}
	reading := func(label, env string, start func()) {
		if !m.explain && m.unmet == "" {
			outside, known := asked[env]
			if !known {
				done, ok := m.ask("/bin/sh", "-c", directScript, "sh", env)
				if !ok {
					m.unanswered(label, "the question where the packages are from")
					return
				}
				outside = c.outside(done.Output)
				asked[env] = outside
			}
			if outside {
				m.unmet = "the environment holds a package from a folder outside this tree, so the checks would read other code than the change's; a check installs nothing"
			}
		}
		start()
	}

	// untouched says that a narrowed run has no .py file to check, and no configuration changed.
	files := c.changedFiles(".py")
	untouched := func(config []string) string {
		if s != nil && len(files) == 0 && !c.changedAny(config...) {
			return "no changed .py files"
		}
		return ""
	}

	tool("lint", "ruff", untouched(ruffConfig), names("ruff") || exists("ruff.toml", ".ruff.toml"), func(label, _, bin string, version func() string) {
		v := version()
		switch {
		case s == nil:
			m.check("lint", label, v, []string{bin}, nil)
		case c.changedAny(ruffConfig...):
			m.wide(label, "ruff configuration changed")
		default:
			m.check("lint", label, fmt.Sprintf("%s, scope: %d files", v, len(files)), []string{bin}, arguments(files))
		}
	})

	configured := exists("mypy.ini", ".mypy.ini") || mypyTool.MatchString(project) || mypySection.MatchString(setup)
	// A plan that leaves nothing to CI is of the full set, which mypy runs for any change.
	whole := configured && c.explain && s != nil && !s.ci
	nothingTyped := untouched(mypyConfig)
	if whole {
		nothingTyped = ""
	}
	tool("typecheck", "mypy", nothingTyped, configured, func(label, env, bin string, version func() string) {
		// Without a configuration mypy reports on code nobody asked it to type-check.
		if !configured {
			m.absent(label, "not configured: no mypy.ini, .mypy.ini, [tool.mypy] or [mypy] in setup.cfg")
			return
		}
		v := version()
		switch {
		case s == nil:
			reading(label, env, func() {
				// The environment lies in the tree; mypy would walk it.
				m.check("typecheck", label, v, []string{bin}, nil, "--exclude", `(^|/)(\.venv|venv)/`)
			})
		case c.changedAny(mypyConfig...):
			m.wide(label, "mypy configuration changed")
		case whole:
			m.wide(label, "mypy is not narrowed by file")
		// What a changed file breaks in code that calls it is CI's to find.
		default:
			reading(label, env, func() {
				m.check("typecheck", label, fmt.Sprintf("%s, scope: %d files, full set left to CI", v, len(files)), []string{bin}, arguments(files))
			})
		}
	})

	nothing := ""
	if s != nil {
		if filters, _ := s.selected(c.pythonTests); len(filters) == 0 {
			nothing = "no changed file maps to a test"
		}
	}
	configures := exists("pytest.ini")
	for file := range c.files {
		configures = configures || path.Base(file) == "conftest.py"
	}
	tool("tests", "pytest", nothing, names("pytest") || configures, func(label, env, bin string, version func() string) {
		v := version()
		run := func(note string, filters []string) {
			reading(label, env, func() { m.check("tests", label, note, []string{bin}, filters) })
		}
		if s == nil {
			run(v, nil)
			return
		}
		m.narrowed(label, v, c.pythonTests, pythonWhy, run)
	})
	return m.err
}
