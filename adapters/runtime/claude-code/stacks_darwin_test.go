package claudecode

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/executors"
)

// The profile.yaml files of Jig's stock profiles.
const (
	nodeProfile = `name: node
detect: [package.json]
scope: [changed, map, explain, environment]
checks: [tests, lint, typecheck]
checks.tests.narrowed: {selection}
checks.lint.narrowed: {selection}
carry: [node_modules]
`
	phpProfile = `name: php
detect: [composer.json]
scope: [changed, map, explain, environment]
checks: [tests, static, style, manifest]
checks.tests.narrowed: {selection}
checks.static.full: analyse --no-progress
checks.static.narrowed: analyse --no-progress {selection}
checks.style.full: --test
checks.style.narrowed: --test {selection}
checks.manifest.command: composer
checks.manifest.full: validate --no-check-publish
carry: [vendor]
`
	laravelProfile = `name: laravel
detect: [artisan]
extends: php
checks.tests.command: php artisan test
carry: [.env]
`
	shellProfile = `name: shell
scope: [changed, map, explain, environment]
checks: [lint, tests]
checks.lint.command: shellcheck
checks.lint.narrowed: -s bash -e SC1091 {selection}
checks.tests.command: tests/run.sh
checks.tests.narrowed: {selection}
`
)

// installed skips a test whose program a node does not see.
func installed(t *testing.T, names ...string) {
	t.Helper()
	for _, name := range names {
		found := false
		for _, dir := range []string{"/opt/homebrew/bin", "/opt/homebrew/sbin", "/usr/bin", "/bin"} {
			info, err := os.Stat(filepath.Join(dir, name))
			found = found || err == nil && !info.IsDir()
		}
		if !found {
			t.Skip(name + " is not on a node's search path")
		}
	}
}

// stacking is a verification of a tree with the files by the profiles, of a Reel that runs every stack.
func stacking(t *testing.T, files map[string]string, profiles ...string) *fixtureRun {
	t.Helper()
	f := checking(t, profiles[0], files, "")
	f.request.Checks.Profiles = append([]string{"generic"}, profiles...)
	f.request.Checks.Stacks = true
	return f
}

// runnable commits the files of the tree as executable ones.
func runnable(t *testing.T, f *fixtureRun, names ...string) {
	t.Helper()
	for _, name := range names {
		if err := os.Chmod(filepath.Join(f.request.Tree, name), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	git(t, f.request.Tree, "add", "-A")
	git(t, f.request.Tree, "commit", "-q", "--allow-empty", "-m", "executable")
	f.request.BaseCommit = git(t, f.request.Tree, "rev-parse", "HEAD")
}

func nodeFiles(manifest, test string) map[string]string {
	return map[string]string{".ai/profiles/node/profile.yaml": nodeProfile, "package.json": manifest, "t.js": test}
}

const nodeManifest = `{"name": "x", "version": "1.0.0", "scripts": {"test": "node t.js"}}`

func TestANodeProjectInTheRealSandbox(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		manager, manifest, test string
		want, checks            string
	}{
		"passes": {"npm", nodeManifest, "", "node: tests (npm test): pass", "passed"},
		"fails":  {"npm", nodeManifest, "process.exit(1)", "node: tests (npm test): fail", "failed"},
		// pnpm and yarn 1 read the person's home folder, which is closed: theirs is an empty one.
		"pnpm fails": {"pnpm", nodeManifest, "process.exit(1)", "node: tests (pnpm test): fail", "failed"},
		"yarn fails": {"yarn", nodeManifest, "process.exit(1)", "node: tests (yarn test): fail", "failed"},
		"a port":     {"npm", nodeManifest, "require('net').createServer().listen(0, '127.0.0.1')", "node: tests (npm test): blocked (the sandbox or the closed network refused it)", "blocked"},
		"no packages": {"npm", `{"name": "x", "scripts": {"test": "node t.js"}, "dependencies": {"left-pad": "1.3.0"}}`, "",
			"node: tests (npm test): blocked (node_modules is not in the tree", "blocked"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			installed(t, "node", c.manager)
			files := nodeFiles(c.manifest, c.test)
			switch c.manager {
			case "pnpm":
				files["pnpm-lock.yaml"] = "lockfileVersion: '9.0'\n"
			case "yarn":
				files["yarn.lock"] = "# yarn lockfile v1\n"
			}
			verdict(t, stacking(t, files, "node"), c.want, c.checks)
		})
	}
}

// phpFiles is a project whose one tool is a phpunit in vendor/bin, which git ignores, that ends with
// the code.
func phpFiles(t *testing.T, code int, more map[string]string, profiles ...string) *fixtureRun {
	t.Helper()
	installed(t, "php")
	files := map[string]string{
		".ai/profiles/php/profile.yaml": phpProfile, ".gitignore": "vendor\n",
		"composer.json": `{"name": "a/b", "description": "d", "license": "MIT"}` + "\n",
	}
	for name, content := range more {
		files[name] = content
	}
	f := stacking(t, files, profiles...)
	bin := filepath.Join(f.request.Tree, "vendor", "bin")
	if err := os.MkdirAll(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	stub(t, filepath.Join(bin, "phpunit"), "#!/usr/bin/env php\n<?php if (($argv[1] ?? '') === '--version') { echo \"PHPUnit 11.0.0\\n\"; exit(0); } exit("+strconv.Itoa(code)+");\n")
	return f
}

func TestAPHPProjectInTheRealSandbox(t *testing.T) {
	t.Parallel()
	t.Run("passes", func(t *testing.T) {
		t.Parallel()
		verdict(t, phpFiles(t, 0, nil, "php"), "php: tests (phpunit): pass (PHPUnit 11.0.0)", "passed")
	})
	t.Run("fails", func(t *testing.T) {
		t.Parallel()
		verdict(t, phpFiles(t, 1, nil, "php"), "php: tests (phpunit): fail (PHPUnit 11.0.0)", "failed")
	})
	// phpunit passes, so a red here is artisan's.
	t.Run("laravel", func(t *testing.T) {
		t.Parallel()
		f := phpFiles(t, 0, map[string]string{".ai/profiles/laravel/profile.yaml": laravelProfile, "artisan": "<?php exit(1);\n"}, "laravel")
		verdict(t, f, "php: tests (phpunit): fail (PHPUnit 11.0.0)", "failed")
	})
	// composer.lock is read from the snapshot: what it asks and vendor lacks blocks a tool that is not there.
	t.Run("an older vendor", func(t *testing.T) {
		t.Parallel()
		f := phpFiles(t, 0, map[string]string{"composer.lock": `{"packages-dev": [{"name": "acme/stan"}]}`}, "php")
		verdict(t, f, "php: static (phpstan): blocked (vendor has no acme/stan", "blocked")
	})
	t.Run("composer", func(t *testing.T) {
		t.Parallel()
		installed(t, "composer")
		verdict(t, phpFiles(t, 0, nil, "php"), "php: manifest (composer validate): pass", "passed")
	})
}

func TestAShellProjectInTheRealSandbox(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct{ script, want, checks string }{
		"passes": {"#!/bin/bash\necho hi\n", "shell: tests (tests/run.sh): pass", "passed"},
		"lint":   {"#!/bin/bash\necho $1\n", "shell: lint (shellcheck): fail (shellcheck ", "failed"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			installed(t, "shellcheck")
			f := stacking(t, map[string]string{
				".ai/profiles/shell/profile.yaml": shellProfile, "a": c.script, "tests/run.sh": "#!/bin/bash\nexit 0\n",
			}, "shell")
			runnable(t, f, "a", "tests/run.sh")
			res := verdict(t, f, c.want, c.checks)
			// A script with no .sh is found by its first line.
			if name == "lint" && !strings.Contains(string(res.Artifact), "In ./a line") && !strings.Contains(string(res.Artifact), "In a line") {
				t.Errorf("a was not linted:\n%s", res.Artifact)
			}
		})
	}
}

// The time of the checks stops a suite that hangs, with what it started.
func TestAHangingSuiteIsStopped(t *testing.T) {
	t.Parallel()
	installed(t, "node", "npm")
	f := stacking(t, nodeFiles(nodeManifest, `
		const child = require('child_process').spawn('sleep', ['300'], {stdio: 'ignore'});
		require('fs').writeFileSync(process.env.TMPDIR + '/pid', String(child.pid));
		setInterval(() => {}, 1000);`), "node")
	f.runtime.checksLimit = 20 * time.Second
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	defer cancel()
	execution := f.start(t)
	pid := 0
	for deadline := time.Now().Add(15 * time.Second); pid == 0 && time.Now().Before(deadline); time.Sleep(50 * time.Millisecond) {
		found, _ := filepath.Glob(filepath.Join(f.runtime.Data, "state", f.request.Attempt, "tmp", "pid"))
		if len(found) == 1 {
			text, _ := os.ReadFile(found[0])
			pid, _ = strconv.Atoi(strings.TrimSpace(string(text)))
		}
	}
	res, err := execution.Result(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if res.Status != executors.Failed || res.Failure.Kind != executors.Timeout || !strings.Contains(res.Failure.Message, "node: tests (npm test): incomplete (out of time)") {
		t.Fatalf("%s %+v %s", res.Status, res.Failure, artifacts.ChecksOf(res.Artifact))
	}
	if pid == 0 {
		t.Fatal("the suite did not start its child")
	}
	if err := syscall.Kill(pid, 0); !errors.Is(err, syscall.ESRCH) {
		t.Errorf("the child is left: %v", err)
	}
}

// A script fills Go's build cache, which stays between checks, with a green result of a test. The go
// profile runs the test itself.
func TestAPlantedGoResultIsNotBelieved(t *testing.T) {
	t.Parallel()
	installed(t, "go")
	table, err := os.ReadFile(filepath.Join("..", "..", "..", ".ai", "profiles", "go", "profile.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	f := stacking(t, map[string]string{
		".ai/profiles/own/verify.sh": `
			: > "$TMPDIR/ok"
			env -u GOFLAGS go test ./... && env -u GOFLAGS go test ./... | grep -q cached && echo "own: planted: pass"
		`,
		".ai/profiles/go/profile.yaml": string(table),
		"go.mod":                       "module example.com/x\n\ngo 1.22\n",
		"x.go":                         "package x\n",
		"x_test.go": "package x\n\nimport (\n\t\"os/exec\"\n\t\"testing\"\n)\n\nfunc TestX(t *testing.T) {\n" +
			"\tif err := exec.Command(\"/bin/sh\", \"-c\", `test -e \"$TMPDIR/ok\"`).Run(); err != nil {\n\t\tt.Fatal(\"not planted\")\n\t}\n}\n",
	}, "own", "go")
	res := verdict(t, f, "go: tests (go test): fail", "failed")
	if !strings.Contains(string(res.Artifact), "own: planted: pass") {
		t.Errorf("nothing was planted:\n%s", res.Artifact)
	}
}
