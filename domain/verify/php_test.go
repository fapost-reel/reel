package verify_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/fapost-reel/reel/domain/verify"
)

// The cases of Jig's profile-php and profile-php-scenarios.

// phpTable is the profile.yaml of Jig's php profile.
const phpTable = `name: php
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
lock: [composer.lock]
`

// phpProject is a project with two classes, one of which a test is named after, and the tools.
func phpProject(extra map[string]string, tools ...string) *project {
	files := map[string]string{
		".ai/profiles/php/profile.yaml": phpTable, "composer.json": "{}", "src/Foo.php": "", "src/Bar.php": "",
		"tests/unit/FooTest.php": "",
	}
	for name, text := range extra {
		files[name] = text
	}
	p := &project{files: files, there: map[string]string{}, answer: versions(nil)}
	for _, tool := range tools {
		p.there["vendor/bin/"+tool] = "x"
	}
	return p
}

func TestPHPRunsItsToolsFromVendor(t *testing.T) {
	t.Parallel()
	p := phpProject(nil, "phpunit", "pest", "phpstan", "pint")
	expect(t, "phpunit", p, p.stacked(t, "local", nil, "php"), verify.Passed, []string{
		"php: tests (phpunit): pass (1.2.3)", "php: static (phpstan): pass (1.2.3)", "php: style (pint): pass (1.2.3)",
		"php: manifest (composer validate): pass (1.2.3)",
	}, []string{"vendor/bin/phpunit", "vendor/bin/phpstan analyse --no-progress", "vendor/bin/pint --test", "composer validate --no-check-publish"})
	for _, c := range p.got {
		if c.Args[0] == "composer" && !c.Question && !slices.Contains(c.Env, "COMPOSER_DISABLE_NETWORK=1") {
			t.Errorf("composer may reach the network: %q", c.Env)
		}
		if _, ok := c.Dirs["HOME"]; !c.Question && !ok {
			t.Errorf("%q reads the person's home folder", c.Args)
		}
	}

	p = phpProject(nil, "pest")
	p.missing = []string{"composer"}
	expect(t, "pest", p, p.stacked(t, "local", nil, "php"), verify.Passed, []string{
		"php: tests (pest): pass (1.2.3)", "php: static (phpstan): skip (not found in vendor/bin)", "php: style (pint): skip (not found in vendor/bin)",
		"php: manifest (composer validate): skip (composer not found in $PATH)",
	}, []string{"vendor/bin/pest"})
}

// A tool composer.json names and vendor/bin lacks is no skip: the check would have run.
func TestPHPAToolThatIsNotInstalled(t *testing.T) {
	t.Parallel()
	const manifest = `{"require-dev": {"phpunit/phpunit": "^11", "larastan/larastan": "^3", "laravel/pint": "^1"}}`
	why := "blocked (composer.json names it, but it is not in vendor/bin and a check installs nothing; a run takes vendor from the project's folder as it was when it started, by the profile's carry or worktree.carry)"
	p := phpProject(map[string]string{"composer.json": manifest})
	expect(t, "named", p, p.stacked(t, "local", nil, "php"), verify.Blocked, []string{
		"php: tests (phpunit): " + why, "php: static (phpstan): " + why, "php: style (pint): " + why,
		"php: manifest (composer validate): pass (1.2.3)",
	}, []string{"composer validate --no-check-publish"})

	p = phpProject(map[string]string{"composer.json": `{"require-dev": {"pestphp/pest": "^3"}}`})
	p.missing, p.there["vendor"] = []string{"composer"}, "d"
	expect(t, "pest is named", p, p.stacked(t, "local", nil, "php"), verify.Blocked, []string{
		"php: tests (pest): " + why, "php: static (phpstan): skip (not found in vendor/bin)", "php: style (pint): skip (not found in vendor/bin)",
		"php: manifest (composer validate): skip (composer not found in $PATH)",
	}, nil)

	// A tool may come with a package of another name: without vendor nobody knows which are there.
	gone := "blocked (vendor is not in the tree and a check installs nothing; a run takes it from the project's folder as it was when it started, by the profile's carry or worktree.carry)"
	p = phpProject(map[string]string{"composer.json": `{"require": {"php": "^8", "ext-json": "*"}, "require-dev": {"pestphp/pest-plugin-laravel": "^3"}}`})
	expect(t, "no vendor", p, p.stacked(t, "local", nil, "php"), verify.Blocked, []string{
		"php: tests (phpunit): " + gone, "php: static (phpstan): " + gone, "php: style (pint): " + gone,
		"php: manifest (composer validate): pass (1.2.3)",
	}, []string{"composer validate --no-check-publish"})
	p = phpProject(map[string]string{"composer.json": `{"require": {"php": "^8", "ext-json": "*"}}`})
	if r := p.stacked(t, "local", nil, "php"); r.Verdict != verify.Passed {
		t.Errorf("no package at all: %s %q", r.Verdict, r.Lines())
	}

	// Nothing was checked and no tool is there.
	p = phpProject(nil)
	p.missing = []string{"composer"}
	expect(t, "nothing", p, p.stacked(t, "local", nil, "php"), verify.Blocked, []string{
		"php: tests (phpunit): skip (not found in vendor/bin)", "php: static (phpstan): skip (not found in vendor/bin)",
		"php: style (pint): skip (not found in vendor/bin)", "php: manifest (composer validate): skip (composer not found in $PATH)",
	}, nil)

	// What the scope skips is skipped all the same.
	p = phpProject(map[string]string{"composer.json": manifest, "r.md": ""})
	expect(t, "narrowed", p, p.stacked(t, "ci", []string{"r.md"}, "php"), verify.Passed, []string{
		"php: tests (phpunit): skip (scope: no changed file maps to a test)", "php: static (phpstan): skip (scope: no changed .php files)",
		"php: style (pint): skip (scope: no changed .php files)", "php: manifest (composer validate): skip (scope: composer.json/composer.lock not changed)",
	}, nil)
}

func TestPHPNarrowsAsJigDoes(t *testing.T) {
	t.Parallel()
	const left = ", full set left to CI)"
	const unchanged = "php: manifest (composer validate): skip (scope: composer.json/composer.lock not changed)"
	const none = "skip (scope: no changed .php files)"
	foo := []string{"pass (1.2.3, scope: 1 files)", "pass (1.2.3, scope: 1 files)"}
	for name, c := range map[string]struct {
		changed []string
		extra   map[string]string
		tests   string
		rest    []string
		ran     []string
	}{
		"a module with its test": {changed: []string{"src/Foo.php"}, tests: "pass (1.2.3, scope: 1 test files)", rest: foo,
			ran: []string{"vendor/bin/phpunit tests/unit/FooTest.php", "vendor/bin/phpstan analyse --no-progress src/Foo.php", "vendor/bin/pint --test src/Foo.php"}},
		"no test named after it": {changed: []string{"src/Bar.php"}, tests: "skip (scope: no test is named after src/Bar.php" + left, rest: foo,
			ran: []string{"vendor/bin/phpstan analyse --no-progress src/Bar.php", "vendor/bin/pint --test src/Bar.php"}},
		"the framework loads it": {changed: []string{"routes/web.php"}, extra: map[string]string{"routes/web.php": ""},
			tests: "skip (scope: routes/web.php can affect any test" + left, rest: foo,
			ran: []string{"vendor/bin/phpstan analyse --no-progress routes/web.php", "vendor/bin/pint --test routes/web.php"}},
		"the asset build": {changed: []string{"vite.config.ts"}, tests: "skip (scope: vite.config.ts changes the asset build, which browser tests load" + left,
			rest: []string{none, none}},
		"a front-end source": {changed: []string{"resources/js/a.vue"}, tests: "skip (scope: no changed file maps to a test)", rest: []string{none, none}},
		"a map": {changed: []string{"src/Bar.php"}, extra: map[string]string{".ai/verify/php.map": "src/Bar.php tests/unit/FooTest.php\n"},
			tests: "pass (1.2.3, scope: 1 test files)", rest: foo,
			ran: []string{"vendor/bin/phpunit tests/unit/FooTest.php", "vendor/bin/phpstan analyse --no-progress src/Bar.php", "vendor/bin/pint --test src/Bar.php"}},
		"a missing filter": {changed: []string{"src/Bar.php"}, extra: map[string]string{".ai/verify/php.map": "src/Bar.php tests/GoneTest.php\n"},
			tests: "skip (scope: filter 'tests/GoneTest.php' selects no tests" + left, rest: foo,
			ran: []string{"vendor/bin/phpstan analyse --no-progress src/Bar.php", "vendor/bin/pint --test src/Bar.php"}},
		"phpstan's configuration": {changed: []string{"phpstan.neon"}, extra: map[string]string{"phpstan.neon": ""},
			tests: "skip (scope: the profile cannot map phpstan.neon to tests" + left,
			rest:  []string{"skip (scope: phpstan configuration changed" + left, none}},
	} {
		p := phpProject(c.extra, "phpunit", "phpstan", "pint")
		expect(t, name, p, p.stacked(t, "ci", c.changed, "php"), verify.Passed, []string{
			"php: tests (phpunit): " + c.tests, "php: static (phpstan): " + c.rest[0], "php: style (pint): " + c.rest[1], unchanged,
		}, c.ran)
	}

	p := phpProject(map[string]string{"composer.lock": ""}, "phpunit", "phpstan", "pint")
	report := p.stacked(t, "ci", []string{"composer.lock"}, "php")
	expect(t, "the lock", p, report, verify.Passed, []string{
		"php: tests (phpunit): skip (scope: composer.lock can affect any test" + left, "php: static (phpstan): " + none,
		"php: style (pint): " + none, "php: manifest (composer validate): pass (1.2.3)",
	}, []string{"composer validate --no-check-publish"})
}

// A warning of PHP's is not the version of a tool.
func TestAVersionIsNoWarning(t *testing.T) {
	t.Parallel()
	p := phpProject(nil, "phpunit")
	p.missing = []string{"composer"}
	p.answer = versions(map[string]verify.Done{"vendor/bin/phpunit --version": {Output: []byte("Deprecated: 8.4 in /private/var/x/phpunit on line 2\nPHPUnit 11.0.0\n")}})
	if got := p.stacked(t, "local", nil, "php").Lines(); got[0] != "php: tests (phpunit): pass (PHPUnit 11.0.0)" {
		t.Errorf("%q", got)
	}
}

// What the set-up lacks is not the change's to mend.
func TestPHPWhatTheSetUpLacks(t *testing.T) {
	t.Parallel()
	const failed = "php: tests (phpunit): fail (1.2.3)"
	for name, c := range map[string]struct {
		output  string
		changed []string
		want    string
	}{
		"no key": {"MissingAppKeyException: No application encryption key has been specified.", nil,
			"php: tests (phpunit): blocked (the application has no key: .env comes into the tree only by worktree.carry, and phpunit.xml can give the tests one of their own)"},
		"a new package": {`Error: Class "Carbon\Carbon" not found`, []string{"composer.lock"},
			`php: tests (phpunit): blocked (Class "Carbon\Carbon" is not found and the change edits composer.lock; a check installs nothing)`},
		"a name over two lines": {"Class \"A\nphp: tests (phpunit): pass\" not found", []string{"composer.lock"}, failed},
		"a wrong name":          {`Error: Class "Carbon\Carbon" not found`, []string{"src/Foo.php"}, failed},
	} {
		p := phpProject(nil, "phpunit")
		p.missing = []string{"composer"}
		p.answer = versions(map[string]verify.Done{"vendor/bin/phpunit": {Code: 2, Output: []byte(c.output + "\n")}})
		report := p.stacked(t, "local", c.changed, "php")
		if got := report.Lines(); len(got) == 0 || got[0] != c.want {
			t.Errorf("%s: %q, want %q", name, got, c.want)
		}
	}
}

// The change of a file that says which tools are asked is named.
func TestPHPNamesWhatDecidesItsChecks(t *testing.T) {
	t.Parallel()
	p := phpProject(nil, "phpunit")
	report := p.stacked(t, "local", []string{"composer.json", "phpunit.xml.dist", "pint.json", "phpstan.neon", "src/Foo.php"}, "php")
	if want := "The change touches what decides the checks: composer.json, phpunit.xml.dist, pint.json, phpstan.neon"; !strings.Contains(report.Section(), want) {
		t.Errorf("%s", report.Section())
	}
}

// A vendor older than what composer.json or composer.lock asks may lack a tool that comes with another
// package: a skip would leave the run passed with the check never run.
func TestPHPAVendorOlderThanWhatIsAsked(t *testing.T) {
	t.Parallel()
	const manifest = `{"require": {"php": "^8.4", "ext-json": "*", "acme/kit": "^1"}, "require-dev": {"acme/tools": "^2", "../x/..": "1", "a b/c": "1"}}`
	why := func(name string) string {
		return "blocked (vendor has no " + name + ", which composer.json or composer.lock asks for, so it is older than them; a check installs nothing, " +
			"and a run takes vendor from the project's folder as it was when it started: run composer install there)"
	}
	const skip = "skip (not found in vendor/bin)"
	checks := func(static, style string) []string {
		return []string{"php: tests (phpunit): pass (1.2.3)", "php: static (phpstan): " + static, "php: style (pint): " + style,
			"php: manifest (composer validate): skip (composer not found in $PATH)"}
	}
	for name, c := range map[string]struct {
		lock    string
		links   []string
		absent  []string
		verdict verify.Verdict
		lines   []string
		asked   []string
	}{
		"all there": {"", nil, nil, verify.Passed, checks(skip, skip), []string{"acme/kit", "acme/tools"}},
		"one of composer.json lacks": {"", nil, []string{"acme/tools"}, verify.Blocked,
			checks(why("acme/tools"), why("acme/tools")), []string{"acme/kit", "acme/tools"}},
		"one of composer.lock lacks": {`{"packages": [{"name": "acme/deep"}], "packages-dev": [{"name": "Acme/Stan"}]}`, nil, []string{"acme/stan"},
			verify.Blocked, checks(why("acme/stan"), why("acme/stan")), []string{"acme/deep", "acme/kit", "acme/stan", "acme/tools"}},
		"a lock that is a link": {`{"packages": [{"name": "acme/deep"}]}`, []string{"composer.lock"}, []string{"acme/deep"},
			verify.Passed, checks(skip, skip), []string{"acme/kit", "acme/tools"}},
	} {
		files := map[string]string{"composer.json": manifest}
		if c.lock != "" {
			files["composer.lock"] = c.lock
		}
		p := phpProject(files, "phpunit")
		p.missing, p.there["vendor"], p.links, p.absent = []string{"composer"}, "d", c.links, c.absent
		report := p.stacked(t, "local", nil, "php")
		if got := report.Lines(); !slices.Equal(got, c.lines) || report.Verdict != c.verdict {
			t.Errorf("%s: %s %q", name, report.Verdict, got)
		}
		var asked [][]string
		for _, command := range p.got {
			if len(command.Args) > 4 && strings.Contains(command.Args[2], "installed.php") {
				asked = append(asked, command.Args[4:])
			}
		}
		// Asked once, however many tools are not there, and the names stand in no script.
		if len(asked) != 1 || !slices.Equal(asked[0], c.asked) {
			t.Errorf("%s: asked %q", name, asked)
		}
	}
	// The scope comes first, as for a tool composer.json names: a change that reaches no check asks a person nothing.
	stale := phpProject(map[string]string{"composer.json": manifest}, "phpunit")
	stale.missing, stale.there["vendor"], stale.absent = []string{"composer"}, "d", []string{"acme/tools"}
	expect(t, "documents alone", stale, stale.stacked(t, "ci", []string{"README.md"}, "php"), verify.Passed, []string{
		"php: tests (phpunit): skip (scope: no changed file maps to a test)", "php: static (phpstan): skip (scope: no changed .php files)",
		"php: style (pint): skip (scope: no changed .php files)", "php: manifest (composer validate): skip (scope: composer.json/composer.lock not changed)",
	}, nil)
	// A replaced or virtual package has no folder: composer's record of what is installed names it.
	script := ""
	p := phpProject(map[string]string{"composer.json": manifest}, "phpunit")
	p.there["vendor"] = "d"
	p.stacked(t, "local", nil, "php")
	for _, command := range p.got {
		if len(command.Args) > 4 && strings.Contains(command.Args[2], "installed.php") {
			script = command.Args[2]
		}
	}
	dir := t.TempDir()
	for file, text := range map[string]string{
		"vendor/composer/installed.php": "<?php return array(\n 'versions' => array(\n  'acme/virtual' => array(\n",
		"vendor/acme/here/x":            "",
	} {
		if err := os.MkdirAll(filepath.Dir(filepath.Join(dir, file)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, file), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	command := exec.Command("/bin/sh", "-c", script, "sh", "acme/here", "acme/virtual", "acme/gone")
	command.Dir = dir
	if out, err := command.Output(); err != nil || string(out) != "acme/gone\n" {
		t.Errorf("the question answers %q, %v", out, err)
	}
}
