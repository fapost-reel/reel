package claudecode

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/fapost-reel/reel/adapters/hometools"
	"github.com/fapost-reel/reel/domain/workspace"
)

// copied copies a folder or a file as it is, its links among it.
func copied(t *testing.T, from, to string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("/bin/cp", "-cR", from, to).CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
}

// A project whose Node lies in the home folder, as nvm keeps it, passes its checks once the person
// chose that version, and fails without. The version there is the real one of this Mac, copied, and
// says so by a file that only it has.
func TestAProjectOnNodeFromNvmPassesItsChecks(t *testing.T) {
	t.Parallel()
	installed(t, "node", "npm")
	real, err := filepath.EvalSymlinks("/opt/homebrew/bin/node")
	if err != nil {
		t.Skip("no node of Homebrew's to copy")
	}
	npm, err := filepath.EvalSymlinks("/opt/homebrew/lib/node_modules/npm")
	if err != nil {
		t.Skip("no npm of Homebrew's to copy")
	}
	home := realDir(t)
	version := filepath.Join(home, ".nvm/versions/node/v20.1.0")
	copied(t, real, filepath.Join(version, "bin/node"))
	if err := os.MkdirAll(filepath.Join(version, "lib"), 0o755); err != nil {
		t.Fatal(err)
	}
	libs, _ := filepath.Glob(filepath.Join(filepath.Dir(real), "../lib/*.dylib"))
	for _, lib := range libs {
		copied(t, lib, filepath.Join(version, "lib", filepath.Base(lib)))
	}
	copied(t, npm, filepath.Join(version, "lib/node_modules/npm"))
	write(t, filepath.Join(version, "lib/node_modules/marked/index.js"), "")
	write(t, filepath.Join(home, ".ssh/id"), "secret lantern\n")
	for name, script := range map[string]string{"npm": "npm-cli.js", "npx": "npx-cli.js"} {
		if err := os.Symlink("../lib/node_modules/npm/bin/"+script, filepath.Join(version, "bin", name)); err != nil {
			t.Fatal(err)
		}
	}
	test := `const fs = require('fs'), path = require('path')
		if (!process.execPath.includes('.nvm')) { console.log('another node'); process.exit(1) }
		fs.readdirSync(path.join(process.execPath, '../../lib/node_modules/marked'))
		let read = false
		try { fs.readFileSync(path.join(process.execPath, '../../../../../../.ssh/id')); read = true } catch {}
		process.exit(read ? 1 : 0)`

	f := stacking(t, nodeFiles(nodeManifest, test), "node")
	f.runtime.HomeTools = hometools.Home{Dir: home}
	f.request.Tools = []workspace.HomeTool{{Manager: "nvm", Version: "v20.1.0"}}
	verdict(t, f, "node: tests (npm test): pass", "passed")

	f = stacking(t, nodeFiles(nodeManifest, test), "node")
	f.runtime.HomeTools = hometools.Home{Dir: home}
	verdict(t, f, "node: tests (npm test): fail", "failed")
}

// An environment made on a Python of pyenv finds the libraries of that version once it is chosen, and
// not without. The program there is the real one of this Mac, copied: the kernel starts a program that it
// lets nobody read, so what tells is a file beside it.
func TestAProjectOnPythonFromPyenvPassesItsChecks(t *testing.T) {
	t.Parallel()
	real, err := filepath.EvalSymlinks("/opt/homebrew/bin/python3")
	if err != nil {
		t.Skip("no python3 of Homebrew's to copy")
	}
	home := realDir(t)
	at := filepath.Join(home, ".pyenv/versions/3.12.1/bin/python3")
	copied(t, real, at)
	write(t, filepath.Join(home, ".pyenv/versions/3.12.1/lib/part"), "x")
	part := "open(os.path.join(os.path.dirname(os.path.realpath(sys.executable)), '../lib/part')).close()"
	for _, c := range []struct {
		tools        []workspace.HomeTool
		want, checks string
	}{
		{[]workspace.HomeTool{{Manager: "pyenv", Version: "3.12.1"}}, "python: tests (pytest): pass (pytest 1.0)", "passed"},
		{nil, "python: tests (pytest): blocked (the sandbox or the closed network refused it)", "blocked"},
	} {
		f := pythonRun(t, nil)
		environment(t, f.request.Tree, map[string]string{"ruff": "", "mypy": "", "pytest": part})
		link := filepath.Join(f.request.Tree, ".venv/bin/python")
		if err := errors.Join(os.Remove(link), os.Symlink(at, link)); err != nil {
			t.Fatal(err)
		}
		f.runtime.HomeTools, f.request.Tools = hometools.Home{Dir: home}, c.tools
		verdict(t, f, c.want, c.checks)
	}
}

// A project whose PHP is one of Herd's runs its checks and then its agent by that very one, under the
// name "php", once the person chose it: nothing else of Herd's opens with it, not its composer, another
// version or its link to the current one. Without the choice another PHP runs, which reads nothing there.
func TestAProjectOnAPHPOfHerdsRunsIt(t *testing.T) {
	t.Parallel()
	// A stand-in PHP runs the script it is given by the shell, which passes over its first line.
	php := func(version string) string {
		return "#!/bin/sh\n[ \"$1\" = --version ] && { echo 'PHP " + version + " (cli)'; exit 0; }\nexec /bin/sh \"$@\"\n"
	}
	home, bin := herdPHP(t, php("8.4.1"))
	tool := "#!/usr/bin/env php\n[ \"$1\" = --version ] && { echo 'PHPUnit 11.0.0'; exit 0; }\n" +
		"at='" + bin + "'\n" +
		"if [ \"$(php --version)\" = 'PHP 8.4.1 (cli)' ]; then\n" +
		"  for other in composer php83 php; do cat \"$at/$other\" >/dev/null 2>&1 && { echo \"read $other\"; exit 1; }; done\n" +
		"  exit 0\nfi\n" +
		"cat \"$at/php84\" >/dev/null 2>&1 && { echo 'read php84'; exit 1; }\n" +
		"echo 'another php'; exit 1\n"
	for name, tools := range map[string][]workspace.HomeTool{"chosen": herd84, "not chosen": nil} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			cli := ""
			if tools != nil {
				// The state directory is laid out anew after the checks: the agent finds it too.
				cli = `[ "$(php --version)" = 'PHP 8.4.1 (cli)' ] || exit 1`
			}
			f := checking(t, "php", map[string]string{
				".ai/profiles/php/profile.yaml": phpProfile, ".gitignore": "vendor\n",
				"composer.json": `{"name": "a/b", "description": "d", "license": "MIT"}` + "\n",
			}, cli)
			f.request.Checks.Stacks = true
			vendor := filepath.Join(f.request.Tree, "vendor", "bin")
			if err := os.MkdirAll(vendor, 0o755); err != nil {
				t.Fatal(err)
			}
			// Two checks, one after the other, each in a state directory laid out anew.
			stub(t, filepath.Join(vendor, "phpunit"), tool)
			stub(t, filepath.Join(vendor, "phpstan"), tool)
			stub(t, filepath.Join(filepath.Dir(f.runtime.Program), "php"), php("8.1.0"))
			// The Composer of this Mac is PHP itself, which the stand-in cannot run.
			stub(t, filepath.Join(filepath.Dir(f.runtime.Program), "composer"), "#!/bin/sh\necho 'Composer 2.8.0'\n")
			f.runtime.HomeTools, f.request.Tools = hometools.Home{Dir: home}, tools
			if tools == nil {
				res := verdict(t, f, "php: tests (phpunit): fail", "failed")
				if said := string(res.Artifact); !strings.Contains(said, "another php") || strings.Contains(said, "read php84") {
					t.Errorf("without a choice:\n%s", said)
				}
				return
			}
			res := verdict(t, f, "php: tests (phpunit): pass", "passed")
			if !strings.Contains(string(res.Artifact), "php: static (phpstan): pass") {
				t.Errorf("the second check:\n%s", res.Artifact)
			}
		})
	}
}
