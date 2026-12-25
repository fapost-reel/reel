package claudecode

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// pythonProfile is the profile.yaml of Jig's python profile.
const pythonProfile = `name: python
detect: [pyproject.toml, requirements.txt, setup.py, setup.cfg, Pipfile]
scope: [changed, map, explain, environment]
checks: [lint, typecheck, tests]
checks.lint.full: check .
checks.lint.narrowed: check {selection}
checks.typecheck.full: .
checks.typecheck.narrowed: {selection}
checks.tests.narrowed: {selection}
`

// environment makes .venv in the folder with no pip, so that nothing is installed, and a stub for
// each tool, a script of the environment's python like the ones an installer writes.
func environment(t *testing.T, dir string, tools map[string]string) {
	t.Helper()
	program := "/opt/homebrew/bin/python3"
	if _, err := os.Stat(program); err != nil {
		program = "/usr/bin/python3"
	}
	if out, err := exec.Command(program, "-m", "venv", "--without-pip", filepath.Join(dir, ".venv")).CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	for name, body := range tools {
		stub(t, filepath.Join(dir, ".venv", "bin", name), "#!"+dir+"/.venv/bin/python\nimport os, sys\n"+
			"if sys.argv[1:] == ['--version']:\n    print('"+name+" 1.0')\n    sys.exit(0)\n"+body+"\n")
	}
}

// pythonRun is a verification of a project with a module and, in .gitignore, the environment alone.
func pythonRun(t *testing.T, more map[string]string) *fixtureRun {
	t.Helper()
	installed(t, "python3")
	files := map[string]string{
		".ai/profiles/python/profile.yaml": pythonProfile, ".gitignore": ".venv\n", "mod.py": "x = 1\n",
		"pyproject.toml": "[project]\nname = \"x\"\n[tool.mypy]\n",
	}
	for name, content := range more {
		files[name] = content
	}
	return stacking(t, files, "python")
}

func TestAPythonProjectInTheRealSandbox(t *testing.T) {
	t.Parallel()
	all := func(tests string) map[string]string {
		return map[string]string{"ruff": "", "mypy": "", "pytest": tests}
	}
	for name, c := range map[string]struct {
		tools        map[string]string
		files        map[string]string
		want, checks string
	}{
		// [tool.mypy] is read from the snapshot: without it mypy would be skipped.
		"passes": {all(""), nil, "python: lint (ruff): pass (ruff 1.0)\npython: typecheck (mypy): pass (mypy 1.0)\npython: tests (pytest): pass (pytest 1.0)\n", "passed"},
		"fails":  {all("sys.exit(1)"), nil, "python: tests (pytest): fail (pytest 1.0)", "failed"},
		"a port": {all("import socket\nsocket.socket().bind(('127.0.0.1', 0))"), nil,
			"python: tests (pytest): blocked (the sandbox or the closed network refused it)", "blocked"},
		"named and missing": {map[string]string{"mypy": "", "pytest": ""}, map[string]string{"requirements.txt": "ruff\n"},
			"python: lint (ruff): blocked (the project names it, but it is not in .venv or venv", "blocked"},
		// The stubs cache where they are told, and in the tree when nobody tells them.
		"caches": {map[string]string{
			"ruff":   "os.makedirs(os.environ.get('RUFF_CACHE_DIR') or '.ruff_cache', exist_ok=True)\nopen(os.path.join(os.environ.get('RUFF_CACHE_DIR') or '.ruff_cache', 'x'), 'w').close()",
			"mypy":   "os.makedirs(os.environ.get('MYPY_CACHE_DIR') or '.mypy_cache', exist_ok=True)\nopen(os.path.join(os.environ.get('MYPY_CACHE_DIR') or '.mypy_cache', 'x'), 'w').close()",
			"pytest": "sys.path.insert(0, os.getcwd())\nimport mod",
		}, nil, "python: tests (pytest): pass (pytest 1.0)", "passed"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := pythonRun(t, c.files)
			environment(t, f.request.Tree, c.tools)
			verdict(t, f, c.want, c.checks)
		})
	}

	// An environment keeps the paths of the folder it was made in, which a check does not read.
	t.Run("made in another folder", func(t *testing.T) {
		t.Parallel()
		f := pythonRun(t, nil)
		other := realDir(t)
		environment(t, other, all(""))
		if out, err := exec.Command("/bin/cp", "-cR", filepath.Join(other, ".venv"), filepath.Join(f.request.Tree, ".venv")).CombinedOutput(); err != nil {
			t.Fatalf("%v: %s", err, out)
		}
		verdict(t, f, "python: tests (pytest): blocked (the Python of the environment does not start here", "blocked")
	})

	t.Run("a package from another folder", func(t *testing.T) {
		t.Parallel()
		f := pythonRun(t, nil)
		environment(t, f.request.Tree, all(""))
		site, err := filepath.Glob(filepath.Join(f.request.Tree, ".venv", "lib", "python*", "site-packages"))
		if err != nil || len(site) != 1 {
			t.Fatalf("%v %q", err, site)
		}
		write(t, filepath.Join(site[0], "x-1.0.dist-info", "direct_url.json"), `{"url": "file://`+realDir(t)+`", "dir_info": {"editable": true}}`)
		verdict(t, f, "python: tests (pytest): blocked (the environment holds a package from a folder outside this tree", "blocked")
	})
}
