package claudecode

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/fapost-reel/reel/domain/artifacts"
)

// The runners are stubs that write their report in the real one's form. Their packages are ignored
// by git, as in life, so the copy a test fails in has them too.

// jestStub is jest and vitest: it loads the test file, whose failure is its assertion.
const jestStub = `#!/usr/bin/env node
const fs = require('fs'), path = require('path')
const args = process.argv.slice(2)
const file = path.resolve(args.find(a => a.endsWith('.test.js')))
const to = args.find(a => a.startsWith('--outputFile')).split('=')[1]
let results = [], message = ''
try {
  require(file)
  results = [{status: 'passed', fullName: 't', failureMessages: []}]
} catch (e) {
  if (e.code === 'MODULE_NOT_FOUND') message = e.message
  else results = [{status: 'failed', fullName: 't', failureMessages: [e.stack]}]
}
const ok = !message && results[0].status === 'passed'
fs.writeFileSync(to, JSON.stringify({success: ok, testResults: [{name: file, status: ok ? 'passed' : 'failed', message, assertionResults: results}]}))
process.exit(ok ? 0 : 1)
`

// phpStub is phpunit and pest, which writes the name and the message with nothing between; with no file it is the check of the full set.
const phpStub = `#!/usr/bin/env php
<?php
if ($argc < 4) exit(0);
class AssertionFailedError extends Exception {}
$file = realpath($argv[1]);
[$name, $stack] = basename($argv[0]) === 'pest' ? ['t', "\nat tests/ATest.php:512"] : ["T::t\n", "\n\n$file:512\n"];
[$in, $code] = ['', 0];
try {
    require $file;
} catch (AssertionFailedError $e) {
    [$in, $code] = ['<failure>' . htmlspecialchars($name . $e->getMessage() . $stack) . '</failure>', 1];
} catch (Throwable $e) {
    [$in, $code] = ['<error>' . htmlspecialchars($name . $e->getMessage() . $stack) . '</error>', 2];
}
file_put_contents($argv[3], "<testsuites><testsuite><testcase name=\"t\" file=\"$file\">$in</testcase></testsuite></testsuites>");
exit($code);
`

const suiteStub = `#!/bin/bash
only="${1-}"
rc=0
for f in tests/*.t.sh; do
  name=$(basename "$f" .t.sh)
  [ -z "$only" ] || [ "$name::" = "$only" ] || continue
  code=0
  bash "$f" || code=$?
  [ -z "${JIG_TEST_REPORT-}" ] || printf '%s\t0\t%s::test_it\n' "$code" "$name" >>"$JIG_TEST_REPORT"
  [ "$code" = 0 ] || rc=1
done
exit "$rc"
`

// witnessed is a project of the base files with the change on top of it, verified in the real
// sandbox by the profile and asked for the evidence of the tests.
func witnessed(t *testing.T, profile, content string, base, ignored, change map[string]string, tests ...string) *fixtureRun {
	t.Helper()
	base[".ai/profiles/"+profile+"/profile.yaml"] = content
	f := stacking(t, base, profile)
	if _, ok := base["tests/run.sh"]; ok {
		runnable(t, f, "tests/run.sh")
	}
	for _, files := range []map[string]string{ignored, change} {
		for name, text := range files {
			write(t, filepath.Join(f.request.Tree, name), text)
		}
	}
	for name := range ignored {
		if err := os.Chmod(filepath.Join(f.request.Tree, name), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	f.request.Checks.Proves = true
	f.request.Checks.Evidence = &artifacts.Evidence{Tests: tests}
	return f
}

func TestOtherStacksInTheRealSandbox(t *testing.T) {
	t.Parallel()
	for _, runner := range []string{"jest", "vitest"} {
		t.Run(runner, func(t *testing.T) {
			t.Parallel()
			installed(t, "node", "npm")
			f := witnessed(t, "node", nodeProfile,
				map[string]string{".gitignore": "node_modules\n", "a.js": "module.exports = 1\n", "check.js": "",
					"package.json": `{"name": "x", "scripts": {"test": "node check.js"}, "devDependencies": {"` + runner + `": "1"}}`},
				map[string]string{"node_modules/.bin/" + runner: jestStub},
				map[string]string{"a.js": "module.exports = 2\n", "b.js": "module.exports = 2\n",
					"a.test.js": "require('assert').strictEqual(require('./a'), 2)\n", "b.test.js": "require('assert').strictEqual(require('./b'), 2)\n"},
				"a.test.js", "b.test.js")
			res := verdict(t, f, "risk test: ", "passed")
			wantLines(t, res.Artifact, "a.test.js: pass (red without the change: AssertionError",
				"b.test.js: skip (not proved: the file could not be loaded: Cannot find module './b'")
		})
	}
	for _, runner := range []string{"phpunit", "pest"} {
		t.Run(runner, func(t *testing.T) {
			t.Parallel()
			installed(t, "php")
			name, test := "phpunit/phpunit", "T::t"
			if runner == "pest" {
				name, test = "pestphp/pest", "t"
			}
			asked := `{"require-dev": {"` + name + `": "1"}}`
			check := "if (value() !== 2) throw new AssertionFailedError('Failed asserting that ' . value() . ' is identical to 2.');\n"
			f := witnessed(t, "php", phpProfile,
				map[string]string{".gitignore": "vendor\n", "composer.json": asked, "A.php": "<?php function value() { return 1; }\n"},
				map[string]string{"vendor/bin/" + runner: phpStub, "vendor/" + name + "/composer.json": "{}"},
				map[string]string{"A.php": "<?php function value() { return 2; }\n", "B.php": "<?php class B {}\n",
					"tests/ATest.php": "<?php require __DIR__ . '/../A.php';\n" + check,
					"tests/BTest.php": "<?php @include __DIR__ . '/../B.php';\nnew B();\n"},
				"tests/ATest.php", "tests/BTest.php")
			res := verdict(t, f, "risk test: ", "passed")
			wantLines(t, res.Artifact, "tests/ATest.php: pass (red without the change: "+test+" Failed asserting that 1 is identical to 2.; green with it)",
				"tests/BTest.php: skip (not proved: it is an error and no assertion: "+test+` Class "B" not found`)
		})
	}
	t.Run("tests/run.sh", func(t *testing.T) {
		t.Parallel()
		f := witnessed(t, "shell", shellProfile,
			map[string]string{"a.sh": "#!/bin/bash\necho 1\n", "tests/run.sh": suiteStub},
			nil,
			map[string]string{"a.sh": "#!/bin/bash\necho 2\n", "b.sh": "#!/bin/bash\necho 2\n",
				"tests/a.t.sh": "#!/bin/bash\n[ \"$(bash a.sh)\" = 2 ]\n", "tests/b.t.sh": "#!/bin/bash\n[ \"$(bash b.sh)\" = 2 ]\n"},
			"tests/a.t.sh", "tests/b.t.sh")
		res := verdict(t, f, "risk test: ", "passed")
		wantLines(t, res.Artifact, "tests/a.t.sh: pass (red without the change: a::test_it; green with it)",
			"tests/b.t.sh: skip (not proved: the output shows a set-up that is absent")
	})
}
