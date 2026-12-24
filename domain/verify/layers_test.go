package verify_test

import (
	"strings"
	"testing"

	"github.com/fapost-reel/reel/domain/verify"
)

// The cases of Jig's verify-laravel, verify-override-run, verify-layer-refusal and
// verify-profiles-model.

// laravelTable is the profile.yaml of Jig's laravel profile.
const laravelTable = `name: laravel
detect: [artisan]
extends: php
checks.tests.command: php artisan test
carry: [.env]
`

func laravelProject(extra map[string]string) *project {
	files := map[string]string{".ai/profiles/laravel/profile.yaml": laravelTable}
	for name, text := range extra {
		files[name] = text
	}
	p := phpProject(files, "phpunit", "phpstan", "pint")
	p.missing = []string{"composer"}
	return p
}

const noComposer = "php: manifest (composer validate): skip (composer not found in $PATH)"

var laravelRan = []string{"php artisan test", "vendor/bin/phpstan analyse --no-progress", "vendor/bin/pint --test"}

func TestLaravelRunsPHPsTestsThroughArtisan(t *testing.T) {
	t.Parallel()
	lines := []string{"php: tests (phpunit): pass (1.2.3)", "php: static (phpstan): pass (1.2.3)", "php: style (pint): pass (1.2.3)", noComposer}
	for name, profiles := range map[string][]string{
		"the layer": {"laravel"}, "the base first": {"php", "laravel"}, "both": {"laravel", "php"},
	} {
		p := laravelProject(nil)
		report := p.stacked(t, "local", nil, profiles...)
		expect(t, name, p, report, verify.Passed, lines, laravelRan)
		for _, want := range []string{"laravel is a layer over php; its checks run in its bases", "php:tests: command from laravel"} {
			if !strings.Contains(report.Section(), want) {
				t.Errorf("%s: no %q in\n%s", name, want, report.Section())
			}
		}
	}
	p := laravelProject(nil)
	expect(t, "php alone", p, p.stacked(t, "local", nil, "php"), verify.Passed, lines,
		[]string{"vendor/bin/phpunit", "vendor/bin/phpstan analyse --no-progress", "vendor/bin/pint --test"})

	// Narrowed, artisan is handed the files php selects.
	p = laravelProject(nil)
	p.stacked(t, "ci", []string{"src/Foo.php"}, "laravel")
	if len(p.ran) == 0 || p.ran[0] != "php artisan test tests/unit/FooTest.php" {
		t.Errorf("narrowed: %q", p.ran)
	}

	// A run begun before Reel ran layers goes on as it did.
	p = laravelProject(nil)
	report := p.run(t, verify.Request{Profiles: []string{"generic", "laravel"}, FullRun: "local"})
	expect(t, "an old run", p, report, verify.Passed, []string{"laravel: checks: skip (Reel does not run this profile yet; its checks are left to you)"}, nil)
}

// The maps of the layers go before the base's, and a broken one names itself.
func TestTheMapsOfALayerGoFirst(t *testing.T) {
	t.Parallel()
	maps := map[string]string{".ai/verify/laravel.map": "src/Bar.php tests/unit/FooTest.php\n", ".ai/verify/php.map": "src/** -\n"}
	p := laravelProject(maps)
	p.stacked(t, "ci", []string{"src/Bar.php"}, "laravel")
	if len(p.ran) == 0 || p.ran[0] != "php artisan test tests/unit/FooTest.php" {
		t.Errorf("%q", p.ran)
	}
	for name, file := range map[string]string{"the layer's": ".ai/verify/laravel.map", "the base's": ".ai/verify/php.map"} {
		p = laravelProject(map[string]string{file: "x\n"})
		expect(t, name, p, p.stacked(t, "ci", []string{"src/Bar.php"}, "laravel"), verify.Failed,
			[]string{"php: map: fail (map " + file + ":1: no decision for x)"}, nil)
	}
}

// layered is a project with a layer "own" over laravel, of the given profile.yaml.
func layered(own string) *project {
	return laravelProject(map[string]string{".ai/profiles/own/profile.yaml": own})
}

func TestALayerOfTheProjectChangesAndDropsChecks(t *testing.T) {
	t.Parallel()
	p := layered("extends: laravel\nchecks.tests.full: --parallel\nchecks.style.drop: true\n")
	report := p.stacked(t, "local", nil, "own")
	expect(t, "field by field", p, report, verify.Passed, []string{
		"php: tests (phpunit): pass (1.2.3)", "php: static (phpstan): pass (1.2.3)", "php: style (pint): skip (scope: dropped by own, php:style)", noComposer,
	}, []string{"php artisan test --parallel", "vendor/bin/phpstan analyse --no-progress"})
	for _, want := range []string{"own is a layer over laravel; its checks run in its bases", "php:tests: command from laravel; full from own"} {
		if !strings.Contains(report.Section(), want) {
			t.Errorf("no %q in\n%s", want, report.Section())
		}
	}

	all := "extends: laravel\nchecks.tests.drop: true\nchecks.static.drop: true\nchecks.style.drop: true\nchecks.manifest.drop: true\n"
	dropped := []string{
		"php: tests (phpunit): skip (scope: dropped by own, php:tests)", "php: static (phpstan): skip (scope: dropped by own, php:static)",
		"php: style (pint): skip (scope: dropped by own, php:style)", "php: manifest (composer validate): skip (scope: dropped by own, php:manifest)",
	}
	const note = "every check of php was dropped by own; nothing verified it"
	for full, verdict := range map[string]verify.Verdict{"local": verify.Blocked, "ci": verify.Passed} {
		p = layered(all)
		report = p.stacked(t, full, []string{"src/Foo.php"}, "own")
		expect(t, "all dropped, "+full, p, report, verdict, dropped, nil)
		if !strings.Contains(report.Section(), note) {
			t.Errorf("no %q in\n%s", note, report.Section())
		}
	}
}

// A check that a layer dropped hides no check the project lacks.
func TestADroppedCheckBesideNoToolIsNoPass(t *testing.T) {
	t.Parallel()
	p := layered("extends: laravel\nchecks.manifest.drop: true\n")
	p.there = map[string]string{"vendor": "d"}
	if r := p.stacked(t, "local", nil, "own"); r.Verdict != verify.Blocked {
		t.Errorf("%s %q", r.Verdict, r.Lines())
	}
}

// A stack or a layer that cannot work runs nothing.
func TestABrokenLayerRunsNothing(t *testing.T) {
	t.Parallel()
	line := func(layer, reason string) []string { return []string{layer + ": profile.yaml: fail (" + reason + ")"} }
	const goTable = "checks: [static, tests]\nchecks.tests.full: test ./...\nchecks.static.full: vet ./...\n"
	for name, c := range map[string]struct {
		files    map[string]string
		profiles []string
		lines    []string
	}{
		"a cycle":    {map[string]string{"a": "extends: b\n", "b": "extends: a\n"}, []string{"a"}, line("a", "extends cycle: a -> b -> a")},
		"a list":     {map[string]string{"a": "extends: [go]\n"}, []string{"a"}, line("a", "extends names one profile, not a list ([go])")},
		"a bad name": {map[string]string{"a": "extends: ../go\n"}, []string{"a"}, line("a", "extends '../go' is not a profile name")},
		"generic":    {map[string]string{"a": "extends: generic\n"}, []string{"a"}, line("a", "extends 'generic', which is always first and is no base")},
		"checks of its own": {map[string]string{"a": "extends: go\nchecks: [x]\n", "go": goTable}, []string{"a"},
			line("a", "profile.yaml:2: a layer with no verify.sh runs no check of its own, so checks: must be empty; its checks.<role>.* rows name roles of its bases")},
		"a role of nobody": {map[string]string{"a": "extends: go\nchecks.x.full: y\n", "go": goTable}, []string{"a"},
			line("a", "profile.yaml:2: role 'x' is in no checks: of a's chain (go)")},
		"a drop that is not true": {map[string]string{"a": "extends: go\nchecks.tests.drop: false\n", "go": goTable}, []string{"a"},
			line("a", "profile.yaml:2: drop must be exactly true")},
		"a drop beside a field": {map[string]string{"a": "extends: go\nchecks.tests.full: x\nchecks.tests.drop: true\n", "go": goTable}, []string{"a"},
			line("a", "profile.yaml:3: checks.tests.drop cannot be combined with another field of tests")},
		"a base that does not narrow": {map[string]string{"a": "extends: go\nchecks.tests.narrowed: x {selection}\n", "go": goTable}, []string{"a"},
			line("a", "profile.yaml:2: go:tests does not narrow; a narrowed override would never be read")},
		"a base with no table": {map[string]string{"a": "extends: b\nchecks.tests.full: x\n", "b": "checks: [tests]\n"}, []string{"a"},
			line("a", "profile.yaml:2: b declares no check table; an override of b:tests would not be read")},
		"over a dropped role": {map[string]string{"a": "extends: b\nchecks.tests.full: x\n", "b": "extends: go\nchecks.tests.drop: true\n", "go": goTable}, []string{"a"},
			line("a", "profile.yaml:2: go:tests is dropped by b; an override here would never be read")},
		"two branches": {map[string]string{"a": "extends: go\nchecks.tests.full: x\n", "b": "extends: go\nchecks.tests.full: y\n", "go": goTable}, []string{"a", "b"},
			line("b", "profile.yaml:2: a and b both override go:tests; go runs once, so one of them would be ignored")},
	} {
		files := map[string]string{}
		for profile, text := range c.files {
			files[".ai/profiles/"+profile+"/profile.yaml"] = text
		}
		p := &project{files: files}
		expect(t, name, p, p.stacked(t, "local", nil, c.profiles...), verify.Failed, c.lines, nil)
	}

	p := &project{files: map[string]string{".ai/profiles/a/profile.yaml": "extends: gone\n"}}
	expect(t, "no base", p, p.stacked(t, "local", nil, "a"), verify.Blocked,
		[]string{"a: profile.yaml: blocked (extends 'gone', and there is no .ai/profiles/gone in the tree)"}, nil)
}

// A layer with a script of its own runs it, its base runs with what the layer says, and a script as a
// base is handed the merged table.
func TestALayerOverAndUnderAScript(t *testing.T) {
	t.Parallel()
	p := goProject(map[string]string{
		".ai/profiles/own/verify.sh": "", ".ai/profiles/own/profile.yaml": "extends: go\nchecks: [lint]\nchecks.tests.full: test -race ./...\n",
	})
	report := p.stacked(t, "local", nil, "own")
	expect(t, "over go", p, report, verify.Passed, []string{"own: verify.sh: pass", "go: static (go vet): pass (unknown)", "go: tests (go test): pass (unknown)"},
		[]string{"bash " + root + "/.ai/profiles/own/verify.sh", "go vet ./...", "go test -race ./..."})

	p = &project{files: map[string]string{
		".ai/profiles/base/verify.sh":     "",
		".ai/profiles/base/profile.yaml":  "checks: [a, b]\nchecks.a.command: x\nchecks.b.full: z\n",
		".ai/profiles/layer/profile.yaml": "extends: base\nchecks.a.command: y\nchecks.b.drop: true\n",
	}}
	p.stacked(t, "local", nil, "layer")
	const want = "a\tlisted\t\nb\tlisted\t\na\tcommand\ty\nb\tdrop\tlayer\n"
	if len(p.got) != 1 || string(p.got[0].Files["JIG_VERIFY_CHECKS"]) != want {
		t.Errorf("%+v", p.got)
	}
}

// Reel does not read covers: the check it names runs too, and the report says so.
func TestACoveredCheckRunsTooAndIsNamed(t *testing.T) {
	t.Parallel()
	p := laravelProject(map[string]string{".ai/profiles/own/verify.sh": "", ".ai/profiles/own/profile.yaml": "covers: [laravel:tests]\n"})
	report := p.stacked(t, "local", nil, "own", "laravel")
	if len(p.ran) != 4 || p.ran[1] != "php artisan test" {
		t.Errorf("%q", p.ran)
	}
	if want := "own covers php:tests, which Reel does not read; Reel runs it too."; !strings.Contains(report.Section(), want) {
		t.Errorf("no %q in\n%s", want, report.Section())
	}
}
