package verify_test

import (
	"context"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/fapost-reel/reel/domain/verify"
)

// The cases of Jig's verify-covers, verify-stack-run, verify-override-run and verify-laravel.

// own is a profile with a script of the project's and the given profile.yaml.
func own(name, table string) map[string]string {
	return map[string]string{".ai/profiles/" + name + "/verify.sh": "", ".ai/profiles/" + name + "/profile.yaml": table}
}

// owning is a project of such profiles.
func owning(files ...map[string]string) *project {
	out := map[string]string{}
	for _, f := range files {
		maps.Copy(out, f)
	}
	return &project{files: out, there: map[string]string{}, answer: versions(nil)}
}

func scriptOf(name string) string { return "bash " + root + "/.ai/profiles/" + name + "/verify.sh" }

// printing has the script of each profile print its lines and end with its code.
func (p *project) printing(scripts map[string]verify.Done) *project {
	old := p.answer
	p.answer = func(line string) verify.Done {
		for name, done := range scripts {
			if line == scriptOf(name) {
				return done
			}
		}
		if old != nil {
			return old(line)
		}
		return verify.Done{}
	}
	return p
}

func prints(code int, lines ...string) verify.Done {
	return verify.Done{Code: code, Output: []byte(strings.Join(lines, "\n") + "\n")}
}

// covering is a run of a Reel that reads covers, whose base has the tree as it is.
func (p *project) covering(t *testing.T, full string, changed []string, profiles ...string) verify.Report {
	t.Helper()
	return p.run(t, verify.Request{Profiles: append([]string{"generic"}, profiles...), FullRun: full, Changed: changed, Stacks: true, Main: p})
}

// told is what each script was told is covered, "" for nothing.
func (p *project) told(name string) string {
	for _, c := range p.got {
		if strings.Join(c.Args, " ") == scriptOf(name) {
			for _, v := range c.Env {
				if words, ok := strings.CutPrefix(v, "JIG_VERIFY_COVERED="); ok {
					return words
				}
			}
		}
	}
	return ""
}

func noted(t *testing.T, name string, report verify.Report, notes ...string) {
	t.Helper()
	for _, note := range notes {
		if !strings.Contains(report.Section(), note) {
			t.Errorf("%s: no %q in\n%s", name, note, report.Section())
		}
	}
}

func TestACoveredCheckRunsOnce(t *testing.T) {
	t.Parallel()
	laravel := func() *project { return laravelProject(own("myapp", "covers: [laravel:tests]\n")) }
	p := laravel()
	report := p.covering(t, "local", nil, "myapp", "laravel")
	expect(t, "a module's check", p, report, verify.Passed, []string{
		"myapp: verify.sh: pass",
		"php: tests (phpunit): skip (scope: covered by myapp, php:tests)", "php: static (phpstan): pass (1.2.3)", "php: style (pint): pass (1.2.3)", noComposer,
	}, []string{scriptOf("myapp"), "vendor/bin/phpstan analyse --no-progress", "vendor/bin/pint --test"})
	if strings.Contains(report.Section(), "Reel does not read") || p.told("myapp") != "" {
		t.Errorf("%q\n%s", p.told("myapp"), report.Section())
	}

	// The plan says the same as a skip.
	p = laravel()
	lines, err := verify.PlanLines(t.Context(), verify.Request{Profiles: []string{"generic", "myapp", "laravel"}, Root: root, Stacks: true, Main: p}, p, p, false, false)
	if want := "php: tests (phpunit): skip (scope: covered by myapp, php:tests)"; err != nil || !slices.Contains(lines, want) {
		t.Errorf("no %q in %q %v", want, lines, err)
	}

	// A script is told, and only the one whose check is covered.
	p = owning(own("upper", "covers: [lower:tests]\n"), own("lower", "checks: [tests]\n"), own("bystander", ""))
	p.covering(t, "local", nil, "upper", "lower", "bystander")
	if p.told("lower") != "tests=upper" || p.told("upper") != "" || p.told("bystander") != "" {
		t.Errorf("lower %q, upper %q, bystander %q", p.told("lower"), p.told("upper"), p.told("bystander"))
	}
}

func TestTheFirstCoverWins(t *testing.T) {
	t.Parallel()
	p := owning(own("upper", "covers: [lower:tests, lower:tests]\n"), own("second", "covers: [lower:tests]\n"), own("lower", "checks: [tests]\n"))
	p.covering(t, "local", nil, "upper", "second", "lower")
	if p.told("lower") != "tests=upper" {
		t.Errorf("%q", p.told("lower"))
	}
}

func TestACoverThatDoesNotHold(t *testing.T) {
	t.Parallel()
	const lower = "checks: [tests]\n"
	for name, c := range map[string]struct {
		files    map[string]string
		links    []string
		profiles []string
		changed  []string
		note     string
	}{
		"the coverer is not in the run": {files: own("upper", "covers: [lower:tests]\n"), profiles: []string{"lower"}},
		"the coverer has no script": {files: map[string]string{".ai/profiles/upper/profile.yaml": "covers: [lower:tests]\n"},
			note: "profile 'upper' covers 'lower:tests', but Reel does not run 'upper', so it still runs"},
		"the coverer is a link": {files: own("upper", "covers: [lower:tests]\n"), links: []string{".ai/profiles/upper/profile.yaml"},
			note: "profile 'upper' covers 'lower:tests', but Reel does not run 'upper', so it still runs"},
		"the coverer is a layer alone": {files: map[string]string{".ai/profiles/upper/profile.yaml": "extends: base\ncovers: [lower:tests]\n",
			".ai/profiles/base/verify.sh": "", ".ai/profiles/base/profile.yaml": ""},
			note: "profile 'upper' covers 'lower:tests', but Reel does not run 'upper', so it still runs"},
		"detect matches nothing": {files: own("upper", "detect: [docker/**/Dockerfile]\ncovers: [lower:tests]\n"),
			note: "profile 'upper' covers 'lower:tests', but its detect matches nothing in the tree, so it still runs"},
		"detect matches only what is installed": {files: map[string]string{".ai/profiles/upper/verify.sh": "",
			".ai/profiles/upper/profile.yaml": "detect: [\"**/Dockerfile\"]\ncovers: [lower:tests]\n", "vendor/a/Dockerfile": ""},
			note: "but its detect matches nothing in the tree"},
		"the change edits the coverer": {files: own("upper", "covers: [lower:tests]\n"), changed: []string{".ai/profiles/upper/verify.sh"},
			note: "profile 'upper' is changed here, so 'lower:tests' runs beside what it covers"},
		"the change edits a layer over it": {files: map[string]string{".ai/profiles/upper/verify.sh": "", ".ai/profiles/upper/profile.yaml": "covers: [lower:tests]\n",
			".ai/profiles/top/profile.yaml": "extends: upper\n"}, profiles: []string{"top", "lower"}, changed: []string{".ai/profiles/top/profile.yaml"},
			note: "profile 'upper' is changed here, so 'lower:tests' runs beside what it covers"},
		"the change edits the owner": {files: own("upper", "covers: [lower:tests]\n"), changed: []string{".ai/profiles/lower/profile.yaml"},
			note: "profile 'lower' is changed here, so 'lower:tests' runs beside what 'upper' covers"},
		"the change edits the profile named": {files: map[string]string{".ai/profiles/upper/verify.sh": "", ".ai/profiles/upper/profile.yaml": "covers: [mid:tests]\n",
			".ai/profiles/mid/profile.yaml": "extends: lower\n"}, profiles: []string{"upper", "mid"}, changed: []string{".ai/profiles/mid/profile.yaml"},
			note: "profile 'mid' is changed here, so 'lower:tests' runs beside what 'upper' covers"},
		"no check named": {files: own("upper", "covers: [lower:lint]\n"),
			note: "profile 'upper' covers 'lower:lint', but 'lower' names no check 'lint' (checks:), so it still runs"},
		"no colon":    {files: own("upper", "covers: [lower]\n"), note: "profile 'upper' covers 'lower', which is not <profile>:<check>; ignored"},
		"a bad check": {files: own("upper", "covers: [lower:Bad]\n"), note: "profile 'upper' covers 'lower:Bad', which is not <profile>:<check>; ignored"},
		"an unknown profile": {files: own("upper", "covers: [ghost:tests]\n"),
			note: "profile 'upper' covers 'ghost:tests', but 'ghost' is not in this run, so nothing is covered"},
		"a profile with no program": {files: map[string]string{".ai/profiles/upper/verify.sh": "", ".ai/profiles/upper/profile.yaml": "covers: [dart:tests]\n",
			".ai/profiles/dart/profile.yaml": lower}, profiles: []string{"upper", "dart", "lower"},
			note: "profile 'upper' covers 'dart:tests', but Reel does not run 'dart', so nothing is covered"},
	} {
		p := owning(own("lower", lower), c.files)
		p.links = c.links
		profiles := c.profiles
		if profiles == nil {
			profiles = []string{"upper", "lower"}
		}
		report := p.covering(t, "local", c.changed, profiles...)
		if !slices.Contains(p.ran, scriptOf("lower")) || p.told("lower") != "" {
			t.Errorf("%s: ran %q, told %q", name, p.ran, p.told("lower"))
		}
		if c.note != "" {
			noted(t, name, report, c.note)
		}
	}

	// The stack of the coverer is there, a folder counting as a path.
	for _, detect := range []string{"always", "[docker/**/Dockerfile]", "[docker]", "[*.tf, docker/a/*]"} {
		p := owning(own("upper", "detect: "+detect+"\ncovers: [lower:tests]\n"), own("lower", lower), map[string]string{"docker/a/Dockerfile": ""})
		p.covering(t, "local", nil, "upper", "lower")
		if p.told("lower") != "tests=upper" {
			t.Errorf("%s: %q", detect, p.told("lower"))
		}
	}
}

// Without the mark, or without stacks, nothing is covered.
func TestACoverTheTreeAloneGivesDoesNotCount(t *testing.T) {
	t.Parallel()
	p := owning(own("upper", "covers: [lower:tests]\n"), own("lower", "checks: [tests]\n"))
	p.run(t, verify.Request{Profiles: []string{"generic", "upper", "lower"}, FullRun: "local", Stacks: true})
	if p.told("lower") != "" {
		t.Errorf("%q", p.told("lower"))
	}
}

func TestACircleOfCoversRunsEveryCheck(t *testing.T) {
	t.Parallel()
	files := []map[string]string{own("left", "covers: [right:tests, tail:tests]\nchecks: [tests]\n"), own("right", "covers: [left:tests]\nchecks: [tests]\n"), own("tail", "checks: [tests]\n")}
	p := owning(files...)
	report := p.covering(t, "local", nil, "left", "right", "tail")
	noted(t, "a circle", report, "profile 'left' covers 'right:tests' in a circle of covers that runs it nowhere; ignored, so it still runs",
		"profile 'right' covers 'left:tests' in a circle of covers that runs it nowhere",
		"profile 'left' covers 'tail:tests' in a circle of covers that runs it nowhere")
	for _, name := range []string{"left", "right", "tail"} {
		if p.told(name) != "" || !slices.Contains(p.ran, scriptOf(name)) {
			t.Errorf("%s: told %q, ran %q", name, p.told(name), p.ran)
		}
	}

	// A chain goes to the profile that really runs the check.
	p = owning(own("top", "covers: [middle:tests]\nchecks: [tests]\n"), own("middle", "covers: [bottom:tests]\nchecks: [tests]\n"), own("bottom", "checks: [tests]\n"))
	p.covering(t, "local", nil, "middle", "top", "bottom")
	if p.told("bottom") != "tests=top" || p.told("middle") != "tests=top" {
		t.Errorf("bottom %q, middle %q", p.told("bottom"), p.told("middle"))
	}
}

func TestTheMapFollowsTheTests(t *testing.T) {
	t.Parallel()
	const reads, blind = "scope: [changed, map]\n", "scope: [changed]\n"
	mapping := func(upper, lower string) *project {
		return owning(own("upper", "covers: [lower:tests]\n"+upper), own("lower", "checks: [tests]\n"+lower),
			map[string]string{".ai/verify/lower.map": "a.sh suite::\n", "a.sh": "", "b.sh": ""})
	}
	mapped := func(p *project, name string) string {
		for _, c := range p.got {
			if strings.Join(c.Args, " ") == scriptOf(name) {
				return string(c.Files["JIG_VERIFY_MAPPED"])
			}
		}
		return ""
	}
	// The coverer reads no map: the owner's would be lost, so the owner runs.
	p := mapping(blind, reads)
	report := p.covering(t, "ci", []string{"a.sh"}, "upper", "lower")
	noted(t, "a blind coverer", report, "profile 'upper' runs 'lower:tests' but reads no map, so .ai/verify/lower.map keeps 'lower' running it")
	if p.told("lower") != "" {
		t.Errorf("told %q", p.told("lower"))
	}
	// Nothing is narrowed, so no map is read.
	p = mapping(blind, reads)
	p.covering(t, "local", []string{"a.sh"}, "upper", "lower")
	if p.told("lower") != "tests=upper" {
		t.Errorf("full: told %q", p.told("lower"))
	}
	// The coverer gets the map with the tests.
	p = mapping(reads, reads)
	p.covering(t, "ci", []string{"a.sh"}, "upper", "lower")
	if p.told("lower") != "tests=upper" || mapped(p, "upper") != "a.sh\tsuite::\n" {
		t.Errorf("told %q, mapped %q", p.told("lower"), mapped(p, "upper"))
	}
	// An owner that reads no map has none to hand over.
	p = mapping(reads, blind)
	p.covering(t, "ci", []string{"a.sh"}, "upper", "lower")
	if p.told("lower") != "tests=upper" || mapped(p, "upper") != "" {
		t.Errorf("told %q, mapped %q", p.told("lower"), mapped(p, "upper"))
	}
	// A module reads maps whatever its scope says, as the owner and as the coverer.
	table := strings.Replace(phpTable, "scope: [changed, map, explain, environment]", blind, 1)
	q := phpProject(map[string]string{".ai/profiles/php/profile.yaml": table, ".ai/verify/php.map": "src/Bar.php tests/unit/FooTest.php\n"}, "phpunit")
	maps.Copy(q.files, own("upper", "covers: [php:tests]\n"+blind))
	report = q.covering(t, "ci", []string{"src/Bar.php"}, "upper", "php")
	noted(t, "a module's map", report, "so .ai/verify/php.map keeps 'php' running it")
	q = shellProject(map[string]string{".ai/verify/lower.map": "b.sh a::\n"})
	maps.Copy(q.files, own("lower", "checks: [tests]\n"+reads))
	q.files[".ai/profiles/shell/profile.yaml"] = shellTable + "covers: [lower:tests]\n"
	q.covering(t, "ci", []string{"b.sh"}, "shell", "lower")
	if q.told("lower") != "tests=shell" || !slices.Contains(q.ran, "tests/run.sh a::") {
		t.Errorf("a module as the coverer: told %q, ran %q", q.told("lower"), q.ran)
	}
}

func TestACoverReachesThroughLayers(t *testing.T) {
	t.Parallel()
	covering := func(covers string, more map[string]string) *project {
		p := laravelProject(own("myapp", "covers: ["+covers+"]\nscope: [changed, map]\n"))
		maps.Copy(p.files, more)
		return p
	}
	p := covering("laravel:tests", map[string]string{".ai/profiles/warehouse/profile.yaml": "extends: laravel\nchecks.tests.full: --parallel\n"})
	report := p.covering(t, "local", nil, "warehouse", "myapp")
	noted(t, "a layer above", report, "warehouse overrides php:tests, but myapp runs it in this run (covers), so the override has no effect")
	if strings.Contains(report.Section(), "laravel overrides") || slices.Contains(p.ran, "php artisan test --parallel") {
		t.Errorf("ran %q\n%s", p.ran, report.Section())
	}

	p = covering("laravel:tests", map[string]string{".ai/verify/laravel.map": "resources/js/app.js tests/Feature/AppTest.php\n",
		".ai/verify/php.map": "resources/css/** ALL\n", "resources/js/app.js": "", "resources/css/app.css": ""})
	p.covering(t, "ci", []string{"resources/css/app.css", "resources/js/app.js"}, "laravel", "myapp")
	i := slices.IndexFunc(p.got, func(c verify.Command) bool { return strings.Join(c.Args, " ") == scriptOf("myapp") })
	if want := "resources/css/app.css\tALL\nresources/js/app.js\ttests/Feature/AppTest.php\n"; i < 0 || string(p.got[i].Files["JIG_VERIFY_MAPPED"]) != want {
		t.Errorf("the maps of the layers: ran %q", p.ran)
	}

	p = covering("laravel:nothing", nil)
	report = p.covering(t, "local", nil, "laravel", "myapp")
	noted(t, "nothing", report, "profile 'myapp' covers 'laravel:nothing', but no profile of laravel's chain names a check 'nothing' (checks:), so nothing is covered")
	if !slices.Contains(p.ran, "php artisan test") {
		t.Errorf("%q", p.ran)
	}
}

// low and up are profiles with a table of one check, up covering low's; warehouse is a layer over up.
func coverOverride(more ...map[string]string) *project {
	const table = "checks: [tests]\nchecks.tests.command: cmd\nchecks.tests.full: all\n"
	files := []map[string]string{own("up", "covers: [low:tests]\n"+table), own("low", table),
		{".ai/profiles/warehouse/profile.yaml": "extends: up\n"}}
	return owning(append(files, more...)...)
}

func TestADroppedCheckCoversNothing(t *testing.T) {
	t.Parallel()
	drop := map[string]string{".ai/profiles/warehouse/profile.yaml": "extends: up\nchecks.tests.drop: true\n"}
	p := coverOverride()
	p.covering(t, "local", nil, "warehouse", "low")
	if p.told("low") != "tests=up" {
		t.Errorf("held: %q", p.told("low"))
	}
	p = coverOverride(drop)
	report := p.covering(t, "local", nil, "warehouse", "low")
	noted(t, "dropped", report, "up:tests is dropped by warehouse, so up no longer covers low:tests; low runs it")
	if p.told("low") != "" {
		t.Errorf("dropped: %q", p.told("low"))
	}

	// A dropped check that is itself covered keeps its own cover.
	myapp := own("myapp", "covers: [up:tests]\nchecks: [tests]\nchecks.tests.full: all\n")
	p = coverOverride(drop, myapp)
	report = p.covering(t, "local", nil, "myapp", "warehouse", "low")
	noted(t, "covered above", report, "warehouse overrides up:tests, but myapp runs it in this run (covers), so the override has no effect")
	if p.told("low") != "tests=myapp" || p.told("up") != "tests=myapp" || strings.Contains(report.Section(), "no longer covers") ||
		strings.Contains(report.Section(), "was dropped by") {
		t.Errorf("low %q, up %q\n%s", p.told("low"), p.told("up"), report.Section())
	}

	// Nothing above runs it any more: low runs the suite, and each line names who does.
	p = coverOverride(drop, myapp, map[string]string{".ai/profiles/mytop/profile.yaml": "extends: myapp\nchecks.tests.drop: true\n"})
	report = p.covering(t, "local", nil, "mytop", "warehouse", "low")
	noted(t, "all lifted", report, "up:tests is dropped by warehouse, so up no longer covers low:tests; low runs it",
		"myapp:tests is dropped by mytop, so myapp no longer covers up:tests; low runs it")
	if p.told("low") != "" {
		t.Errorf("low %q", p.told("low"))
	}
	// Dropped on the owner too: nothing runs it.
	p = coverOverride(drop, map[string]string{".ai/profiles/cellar/profile.yaml": "extends: low\nchecks.tests.drop: true\n"})
	report = p.covering(t, "local", nil, "warehouse", "cellar")
	noted(t, "nothing runs it", report, "up:tests is dropped by warehouse, so up no longer covers low:tests; nothing runs it")

	p = coverOverride(drop)
	lines, err := verify.PlanLines(t.Context(), verify.Request{Profiles: []string{"generic", "warehouse", "low"}, Root: root, Stacks: true, Main: p}, p, p, false, false)
	if err != nil || slices.ContainsFunc(lines, func(l string) bool { return strings.Contains(l, "covered by") }) {
		t.Errorf("%q %v", lines, err)
	}
}

func TestAnOverrideOfACoveredCheckIsNamed(t *testing.T) {
	t.Parallel()
	const warning = "shop overrides low:tests, but up runs it in this run (covers), so the override has no effect"
	shop := map[string]string{".ai/profiles/shop/profile.yaml": "extends: low\nchecks.tests.full: --x\n"}
	p := coverOverride(shop)
	report := p.covering(t, "local", nil, "up", "shop")
	noted(t, "covered", report, warning)
	p = coverOverride(shop)
	report = p.covering(t, "local", nil, "shop")
	if strings.Contains(report.Section(), "warning") || strings.Contains(report.Section(), warning) || p.told("low") != "" {
		t.Errorf("out of the run: %q\n%s", p.told("low"), report.Section())
	}
}

func TestRequiresOnlyWarns(t *testing.T) {
	t.Parallel()
	const note = "profile 'upper' requires 'ghost', which is not active"
	p := owning(own("upper", "requires: [lower, ghost]\n"), own("lower", ""))
	report := p.covering(t, "local", nil, "upper", "lower")
	noted(t, "requires", report, note)
	if report.Verdict != verify.Passed || len(p.ran) != 2 || strings.Contains(report.Section(), "requires 'lower'") {
		t.Errorf("%s %q\n%s", report.Verdict, p.ran, report.Section())
	}
	// It is the base commit's.
	base := owning(own("upper", ""), own("lower", ""))
	p = owning(own("upper", "requires: [ghost]\n"), own("lower", ""))
	report = p.run(t, verify.Request{Profiles: []string{"generic", "upper", "lower"}, FullRun: "local", Stacks: true, Main: base})
	if strings.Contains(report.Section(), "requires") {
		t.Errorf("%s", report.Section())
	}
}

func TestACovererThatRanNothingBlocks(t *testing.T) {
	t.Parallel()
	const blocked = "lower: tests: blocked (upper covers it and ran nothing)"
	honours := prints(2, "lower: tests: skip (scope: covered by upper, lower:tests)")
	for name, c := range map[string]struct {
		upper, lower verify.Done
		blocked      bool
		note         string
	}{
		"its suite was skipped":          {upper: prints(2, "upper: tests: skip (docker not found)"), lower: honours, blocked: true},
		"lint passed, the suite skipped": {upper: prints(0, "upper: lint: pass", "upper: tests (x): skip (docker not found)"), lower: honours, blocked: true},
		"nothing printed":                {upper: verify.Done{Code: 2}, lower: honours, blocked: true},
		"another check, skipped":         {upper: prints(2, "upper: suite: skip (docker not found)"), lower: honours, blocked: true},
		"the owner says nothing":         {upper: prints(2, "upper: tests: skip (docker not found)"), lower: verify.Done{Code: 2}, blocked: true},
		"another check beside a pass": {upper: prints(0, "upper: suite: pass", "upper: lint: skip (no eslint)"), lower: honours,
			note: "upper covers lower:tests and names no check of it; it skipped: upper: lint: skip (no eslint)"},
		"one suite by the scope, one for want of a tool": {upper: prints(0, "upper: tests (a): skip (docker not found)", "upper: tests (b): skip (scope: nothing)", "upper: lint: pass"),
			lower: honours, blocked: true},
		"it dropped a check": {upper: prints(0, "upper: lint: pass", "upper: suite: skip (scope: dropped by top, upper:suite)"), lower: honours,
			note: "upper covers lower:tests and names no check of it; it skipped: upper: suite: skip (scope: dropped by top, upper:suite)"},
		"nothing but a dropped check beside the scope": {upper: prints(2, "upper: lint: skip (scope: nothing)", "upper: suite: skip (scope: dropped by top, upper:suite)"),
			lower: honours, note: "it skipped: upper: suite: skip (scope: dropped by top, upper:suite)"},
		"it passed":                     {upper: prints(0, "upper: tests: pass"), lower: honours},
		"one of two passed":             {upper: prints(0, "upper: tests (a): pass", "upper: tests (b): skip (no b)"), lower: honours},
		"the scope skipped it":          {upper: prints(2, "upper: tests: skip (scope: nothing)"), lower: honours},
		"the owner ran it all the same": {upper: prints(2, "upper: tests: skip (docker not found)"), lower: prints(0, "lower: tests: pass")},
	} {
		p := owning(own("upper", "covers: [lower:tests]\n"), own("lower", "checks: [tests]\n")).printing(map[string]verify.Done{"upper": c.upper, "lower": c.lower})
		report := p.covering(t, "local", nil, "upper", "lower")
		if got := slices.Contains(report.Lines(), blocked); got != c.blocked || c.blocked && report.Verdict != verify.Blocked {
			t.Errorf("%s: %s %q", name, report.Verdict, report.Lines())
		}
		if c.note != "" {
			noted(t, name, report, c.note)
		}
	}

	// A module without its tool, over a module and over a script.
	p := phpProject(nil, "phpstan")
	p.files[".ai/profiles/go/profile.yaml"], p.files["go.mod"] = goTable+"covers: [php:tests]\n", ""
	p.missing = []string{"go", "composer"}
	report := p.covering(t, "local", nil, "go", "php")
	if !slices.Contains(report.Lines(), "php: tests: blocked (go covers it and ran nothing)") || report.Verdict != verify.Blocked {
		t.Errorf("%s %q", report.Verdict, report.Lines())
	}
	p = owning(own("lower", "checks: [tests]\n"), map[string]string{".ai/profiles/go/profile.yaml": goTable + "covers: [lower:tests]\n", "go.mod": ""})
	p.printing(map[string]verify.Done{"lower": honours})
	p.missing = []string{"go"}
	report = p.covering(t, "local", nil, "go", "lower")
	if !slices.Contains(report.Lines(), "lower: tests: blocked (go covers it and ran nothing)") {
		t.Errorf("%q", report.Lines())
	}
}

func TestACoveredGoIsNamedWithoutGo(t *testing.T) {
	t.Parallel()
	p := goProject(own("upper", "covers: [go:tests]\n"))
	p.missing = []string{"go"}
	report := p.covering(t, "local", nil, "upper", "go")
	expect(t, "go missing", p, report, verify.Passed, []string{
		"upper: verify.sh: pass", "go: static (go vet): skip (go not found in $PATH)", "go: tests (go test): skip (scope: covered by upper, go:tests)",
	}, []string{scriptOf("upper")})
}

// A role that a layer dropped and a profile covers is not dropped.
func TestACoveredRoleIsNotDropped(t *testing.T) {
	t.Parallel()
	p := coverOverride(own("myapp", "covers: [up:tests]\n"), map[string]string{".ai/profiles/warehouse/profile.yaml": "extends: up\nchecks.tests.drop: true\n"})
	report := p.covering(t, "local", nil, "myapp", "warehouse", "low")
	if strings.Contains(report.Section(), "nothing verified it") || report.Verdict != verify.Passed {
		t.Errorf("%s\n%s", report.Verdict, report.Section())
	}
}

func TestAChangeNoCheckReadsBesideACover(t *testing.T) {
	t.Parallel()
	const reads = "scope: [changed, map, explain]\n"
	table := func(more map[string]string) *project {
		p := goProject(own("upper", "covers: [go:tests]\n"+reads))
		p.files["README.md"] = ""
		maps.Copy(p.files, more)
		return p
	}
	plans := func(p *project, changed, whole string) explaining {
		return explaining{p, answer(changed), answer(whole)}
	}
	skips, runs := "PLAN upper: t: skip (scope: nothing to do)", "PLAN upper: t: full (the full set)"
	e := plans(table(nil), skips, runs)
	report, _ := e.verify(t, verify.Request{Profiles: []string{"generic", "upper", "go"}, FullRun: "local", Changed: []string{"README.md"}, Main: e.project})
	if !isUnread(report) {
		t.Errorf("a cover: %s", report.Section())
	}
	// The map of the covered tests names one for the document: the coverer's plan selects it.
	e = plans(table(map[string]string{".ai/verify/go.map": "README.md ./other\n"}), "PLAN upper: t: filtered (other)", runs)
	report, _ = e.verify(t, verify.Request{Profiles: []string{"generic", "upper", "go"}, FullRun: "local", Changed: []string{"README.md"}, Main: e.project})
	i := slices.IndexFunc(e.got, func(c verify.Command) bool {
		return slices.Contains(c.Env, "JIG_VERIFY_EXPLAIN=1") && slices.Contains(c.Env, "JIG_VERIFY_SCOPE=changed")
	})
	if isUnread(report) || i < 0 || string(e.got[i].Files["JIG_VERIFY_MAPPED"]) != "README.md\t./other\n" {
		t.Errorf("a handed map: %s", report.Section())
	}
}

// The test of a risk is still seen red where its profile's tests are covered.
func TestACoveredTestIsStillProven(t *testing.T) {
	t.Parallel()
	const test = fooTest
	covered := func(green, red func(verify.Command) verify.Done) *proving {
		p := proof(own("upper", "covers: [go:tests]\nscope: [changed]\n"))
		scripted := func(script, other func(verify.Command) verify.Done) func(verify.Command) verify.Done {
			return func(c verify.Command) verify.Done {
				if c.Args[0] == "bash" {
					return script(c)
				}
				return other(c)
			}
		}
		p.green, p.red = scripted(green, passes), scripted(red, breaks)
		return p
	}
	with := func(r *verify.Request) {
		r.Profiles, r.Stacks = []string{"generic", "upper", "go"}, true
		r.Main = &project{files: map[string]string{}}
	}
	goRuns := func(p *proving) int {
		n := 0
		for _, c := range p.runs {
			if c.Args[0] == "go" {
				n++
			}
		}
		return n
	}
	script := func(code int, line string) func(verify.Command) verify.Done { return says(code, line) }
	// The coverer proves it: go is not asked.
	p := covered(script(0, "upper: tests: pass"), script(1, "upper: tests: fail"))
	r := p.prove(t, risks(test), changedFoo, with)
	one(t, "by the coverer", r, verify.Passed, "risk test: "+test+": pass (", "upper: tests: fail")
	if goRuns(p) != 0 {
		t.Errorf("go ran %d times", goRuns(p))
	}
	// The coverer cannot: the covered tests of go prove it.
	for name, c := range map[string][2]func(verify.Command) verify.Done{
		"it skips the file": {script(2, "upper: tests: skip (scope: not mine)"), script(2, "upper: tests: skip (scope: not mine)")},
		"it never fails":    {script(0, "upper: tests: pass"), script(0, "upper: tests: pass")},
	} {
		p = covered(c[0], c[1])
		r = p.prove(t, risks(test), changedFoo, with)
		one(t, name, r, verify.Passed, "risk test: "+test+": pass (", "got 1, want 2")
	}
	// A failure of the coverer on the change stands.
	p = covered(script(1, "upper: tests: fail (broken)"), script(1, "upper: tests: fail"))
	r = p.prove(t, risks(test), changedFoo, with)
	one(t, "the coverer fails it", r, verify.Failed, "risk test: "+test+": fail (", "upper: tests: fail (broken)")
	// A go that proves nothing either leaves the coverer's answer.
	p = covered(script(0, "upper: tests: pass"), script(0, "upper: tests: pass"))
	p.red = func(c verify.Command) verify.Done {
		if c.Args[0] == "bash" {
			return script(0, "upper: tests: pass")(c)
		}
		return passes(c)
	}
	r = p.prove(t, risks(test), changedFoo, with)
	one(t, "neither", r, verify.Failed, "risk test: "+test+": fail (never seen red: ")

	// Where the coverer runs nothing, a failure the covered tests find is not lost.
	p = covered(script(2, "upper: tests: skip (scope: not mine)"), script(0, ""))
	p.green = func(c verify.Command) verify.Done {
		if c.Args[0] == "bash" {
			return script(2, "upper: tests: skip (scope: not mine)")(c)
		}
		return breaks(c)
	}
	r = p.prove(t, risks(test), changedFoo, with)
	one(t, "go fails it", r, verify.Failed, "risk test: "+test+": fail (it does not pass run by itself: ", "got 1, want 2")

	// Nor is it where the coverer saw the test pass and proved nothing.
	for name, red := range map[string]func(verify.Command) verify.Done{
		"it skips the red": script(2, "upper: tests: skip (scope: not mine)"),
		"it is never red":  script(0, "upper: tests: pass"),
	} {
		p = covered(script(0, "upper: tests: pass"), red)
		onGreen := p.green
		p.green = func(c verify.Command) verify.Done {
			if c.Args[0] == "bash" {
				return onGreen(c)
			}
			return breaks(c)
		}
		r = p.prove(t, risks(test), changedFoo, with)
		one(t, "go fails it, "+name, r, verify.Failed, "risk test: "+test+": fail (it does not pass run by itself: ", "got 1, want 2")
		// A go that was killed says nothing of the test.
		p.green = func(c verify.Command) verify.Done {
			if c.Args[0] == "bash" {
				return onGreen(c)
			}
			return verify.Done{Code: 137}
		}
		r = p.prove(t, risks(test), changedFoo, with)
		if lines := said(r); len(lines) != 1 || strings.Contains(lines[0], "killed") {
			t.Errorf("go is killed, %s: %q", name, lines)
		}
	}

	p = covered(script(2, "upper: tests: skip (scope: not mine)"), script(0, ""))
	r = p.prove(t, bugs(test), changedFoo, with)
	one(t, "a hotfix", r, verify.Passed, "bug test: "+test+": pass (seen passing by itself")
}

// coveringScript answers a script of the project's beside the runs a report is read of.
type coveringScript struct {
	*witnessing
	script func(verify.Command) verify.Done
}

func (c *coveringScript) Run(ctx context.Context, cmd verify.Command) (verify.Done, error) {
	if !cmd.Report && !cmd.Question && cmd.Args[0] == "bash" {
		return c.script(cmd), nil
	}
	return c.witnessing.Run(ctx, cmd)
}

// A failure that the report of a covered profile shows is not lost either.
func TestACoveredTestOfNodeThatFailsIsTold(t *testing.T) {
	t.Parallel()
	s := node("jest")
	p := s.project()
	maps.Copy(p.files, own("upper", "covers: [node:tests]\nscope: [changed]\n"))
	p.files[s.test], p.files[".ai/profiles/node/profile.yaml"] = "", nodeTable
	w := &coveringScript{&witnessing{project: p, green: s.red, red: s.red}, func(c verify.Command) verify.Done {
		if len(c.Without) > 0 {
			return says(2, "upper: tests: skip (scope: not mine)")(c)
		}
		return says(0, "upper: tests: pass")(c)
	}}
	r, err := verify.Run(t.Context(), verify.Request{Profiles: []string{"generic", "upper", "node"}, FullRun: "local", Root: root, Before: before,
		Base: strings.Repeat("a", 40), Changed: s.changed, Stacks: true, Proves: true, Main: p, Evidence: risks(s.test)}, p, w)
	if err != nil {
		t.Fatal(err)
	}
	s.line(t, "node fails it", r, "fail", "it does not pass run by itself: AssertionError: expected 1 to be 2")
}
