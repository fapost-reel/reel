package verify_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/verify"
)

// The cases of Jig's profile-node and profile-node-scenarios.

// nodeTable is the profile.yaml of Jig's node profile.
const nodeTable = `name: node
detect: [package.json]
scope: [changed, map, explain, environment]
checks: [tests, lint, typecheck]
checks.tests.narrowed: {selection}
checks.lint.narrowed: {selection}
`

const packageScripts = `{"scripts": {"test": "jest", "lint": "eslint .", "typecheck": "tsc"}`

// nodeProject has a package.json of the given text and source a.js with its test.
func nodeProject(manifest string, extra map[string]string) *project {
	files := map[string]string{
		".ai/profiles/node/profile.yaml": nodeTable, "package.json": manifest, "src/a.js": "", "a.test.js": "",
	}
	for name, text := range extra {
		files[name] = text
	}
	return &project{files: files, there: map[string]string{}}
}

// versions answers every question of a version.
func versions(more map[string]verify.Done) func(string) verify.Done {
	return func(line string) verify.Done {
		if done, ok := more[line]; ok {
			return done
		}
		if strings.HasSuffix(line, " --version") {
			return verify.Done{Output: []byte("\n1.2.3\n")}
		}
		return verify.Done{}
	}
}

// stacked is a run of the profiles by a Reel that runs every stack.
func (p *project) stacked(t *testing.T, full string, changed []string, profiles ...string) verify.Report {
	t.Helper()
	return p.run(t, verify.Request{Profiles: append([]string{"generic"}, profiles...), FullRun: full, Changed: changed, Stacks: true})
}

func expect(t *testing.T, name string, p *project, report verify.Report, verdict verify.Verdict, lines, ran []string) {
	t.Helper()
	if !slices.Equal(report.Lines(), lines) {
		t.Errorf("%s: lines %q, want %q", name, report.Lines(), lines)
	}
	if report.Verdict != verdict {
		t.Errorf("%s: verdict %s, want %s", name, report.Verdict, verdict)
	}
	if !slices.Equal(p.ran, ran) {
		t.Errorf("%s: ran %q, want %q", name, p.ran, ran)
	}
}

func TestNodeRunsTheScriptsThroughTheirManager(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		manifest string
		extra    map[string]string
		commands []string
	}{
		"npm":            {manifest: packageScripts + "}", commands: []string{"npm test", "npm run lint", "npm run typecheck"}},
		"the field wins": {manifest: packageScripts + `, "packageManager": "pnpm@9.1.0"}`, extra: map[string]string{"yarn.lock": ""}, commands: []string{"pnpm test", "pnpm run lint", "pnpm run typecheck"}},
		"pnpm's lock":    {manifest: packageScripts + "}", extra: map[string]string{"pnpm-lock.yaml": ""}, commands: []string{"pnpm test", "pnpm run lint", "pnpm run typecheck"}},
		"yarn's lock":    {manifest: packageScripts + "}", extra: map[string]string{"yarn.lock": ""}, commands: []string{"yarn test", "yarn run lint", "yarn run typecheck"}},
		"bun":            {manifest: packageScripts + "}", extra: map[string]string{"bun.lockb": ""}, commands: []string{"bun run test", "bun run lint", "bun run typecheck"}},
	} {
		p := nodeProject(c.manifest, c.extra)
		p.answer = versions(nil)
		report := p.stacked(t, "local", nil, "node")
		expect(t, name, p, report, verify.Passed, []string{
			"node: tests (" + c.commands[0] + "): pass (1.2.3)",
			"node: lint (" + c.commands[1] + "): pass (1.2.3)",
			"node: typecheck (" + c.commands[2] + "): pass (1.2.3)",
		}, c.commands)
	}
}

// Nothing of a check installs or reaches the network, and the home folder a command sees is empty.
func TestNodeCommandsInstallNothing(t *testing.T) {
	t.Parallel()
	p := nodeProject(packageScripts+"}", nil)
	p.stacked(t, "local", nil, "node")
	if len(p.ran) != 3 {
		t.Fatalf("ran %q", p.ran)
	}
	for _, c := range p.got {
		if c.Args[0] != "npm" {
			continue
		}
		home, ok := c.Dirs["HOME"]
		if !ok || len(home) != 0 {
			t.Errorf("%q: the home folder %v", c.Args, c.Dirs)
		}
		for _, want := range []string{"npm_config_update_notifier=false", "npm_config_verify_deps_before_run=false", "pnpm_config_verify_deps_before_run=false",
			"npm_config_manage_package_manager_versions=false", "pnpm_config_pm_on_fail=ignore", "COREPACK_ENABLE_NETWORK=0"} {
			if !slices.Contains(c.Env, want) {
				t.Errorf("%q: no %s in %q", c.Args, want, c.Env)
			}
		}
	}
}

// A script that is not there is a skip, and a manager that is not seen blocks what the project
// declares, also beside a profile that passed.
func TestNodeWithoutScriptsOrManager(t *testing.T) {
	t.Parallel()
	p := nodeProject(`{"name": "x"}`, nil)
	expect(t, "no script", p, p.stacked(t, "local", nil, "node"), verify.Blocked, []string{
		"node: tests (npm test): skip (no test script)",
		"node: lint (npm run lint): skip (no lint script)",
		"node: typecheck (npm run typecheck): skip (no typecheck script)",
	}, nil)

	p = nodeProject(`{"scripts": {"test": "x"}}`, map[string]string{".ai/profiles/own/verify.sh": ""})
	p.missing = []string{"npm"}
	expect(t, "no manager", p, p.stacked(t, "local", nil, "own", "node"), verify.Blocked, []string{
		"own: verify.sh: pass",
		"node: tests (npm test): blocked (npm not found in $PATH; what is installed in the home folder the sandbox does not read)",
		"node: lint (npm run lint): skip (no lint script)",
		"node: typecheck (npm run typecheck): skip (no typecheck script)",
	}, []string{"bash " + root + "/.ai/profiles/own/verify.sh"})
}

// Packages the project names and the tree lacks are no red of the code and no green either.
func TestNodeWithoutInstalledPackages(t *testing.T) {
	t.Parallel()
	const manifest = `{"scripts": {"test": "x"},
  "devDependencies": {
    "jest": "1"
  }}`
	why := "blocked (node_modules is not in the tree and a check installs nothing; a run takes it from the project's folder as it was when it started, by the profile's carry or worktree.carry)"
	skips := []string{"node: lint (npm run lint): skip (no lint script)", "node: typecheck (npm run typecheck): skip (no typecheck script)"}
	p := nodeProject(manifest, nil)
	expect(t, "none", p, p.stacked(t, "local", nil, "node"), verify.Blocked, append([]string{"node: tests (npm test): " + why}, skips...), nil)

	for name, path := range map[string]string{"node_modules": "node_modules", "yarn's plug and play": ".pnp.cjs"} {
		p = nodeProject(manifest, nil)
		p.there[path] = "d"
		expect(t, name, p, p.stacked(t, "local", nil, "node"), verify.Passed, append([]string{"node: tests (npm test): pass (unknown)"}, skips...), []string{"npm test"})
	}
	p = nodeProject(`{"scripts": {"test": "x"}, "dependencies": {}}`, nil)
	expect(t, "an empty block", p, p.stacked(t, "local", nil, "node"), verify.Passed, append([]string{"node: tests (npm test): pass (unknown)"}, skips...), []string{"npm test"})

	// What the scope skips is skipped all the same, and a script the project has not is no gap beside it.
	p = nodeProject(manifest, map[string]string{"r.md": "", "a.js": ""})
	expect(t, "narrowed to nothing", p, p.stacked(t, "ci", []string{"r.md"}, "node"), verify.Passed, append([]string{
		"node: tests (npm test): skip (scope: no changed file maps to a test)"}, skips...), nil)
	expect(t, "narrowed", p, p.stacked(t, "ci", []string{"a.js"}, "node"), verify.Blocked, append([]string{"node: tests (npm test): " + why}, skips...), nil)
}

// One test of these profiles is not run by itself yet, and the line of the test says so.
func TestNoTestOfTheseProfilesIsProven(t *testing.T) {
	t.Parallel()
	p := nodeProject(`{"scripts": {"test": "x"}}`, map[string]string{"a.test.js": ""})
	report := p.run(t, verify.Request{Profiles: []string{"generic", "node"}, FullRun: "local", Stacks: true, Changed: []string{"a.test.js"},
		Evidence: &artifacts.Evidence{Tests: []string{"a.test.js"}}, Before: "/w/before"})
	if got := report.Lines(); got[len(got)-1] != "risk test: a.test.js: skip (not proved: Reel cannot run one test of the profile node by itself yet)" {
		t.Errorf("%q", got)
	}
}

// A package the change brings and nobody installed is not the change's to mend; a wrong path is.
func TestNodeAPackageTheChangeBrings(t *testing.T) {
	t.Parallel()
	const manifest = `{"scripts": {"test": "x"}, "dependencies": {"left-pad": "1", "@scope/pkg": "1", "there": "1"}}`
	blocked := func(name string) string {
		return "node: tests (npm test): blocked (the change brings the package " + name + ", which is not installed; a check installs nothing)"
	}
	const failed = "node: tests (npm test): fail (unknown)"
	for name, c := range map[string]struct {
		output  string
		changed []string
		want    string
	}{
		"declared":          {"Error: Cannot find module 'left-pad'", []string{"package-lock.json"}, blocked("left-pad")},
		"the manifest":      {"Error: Cannot find package 'left-pad' imported from x", []string{"package.json"}, blocked("left-pad")},
		"vite":              {`Failed to resolve import "left-pad" from "src/a.js"`, []string{"yarn.lock"}, blocked("left-pad")},
		"a part of it":      {"Cannot find module '@scope/pkg/sub'", []string{"pnpm-lock.yaml"}, blocked("@scope/pkg")},
		"an alias":          {"Cannot find module '@/left-pad'", []string{"package.json"}, failed},
		"a script's name":   {"Cannot find module 'test/helpers'", []string{"package.json"}, failed},
		"a part it has not": {"Cannot find module 'there/nope'", []string{"package.json"}, failed},
		"another yarn": {"packageManager\": \"yarn@4.5.0\". However the current global version of Yarn is 1.22.22.", nil,
			"node: tests (npm test): blocked (package.json asks for another version of yarn than the one installed; a check installs nothing)"},
		"a path":         {"Cannot find module './left-pad'", []string{"package.json"}, failed},
		"another name":   {"Cannot find module 'right-pad'", []string{"package.json"}, failed},
		"no new package": {"Cannot find module 'left-pad'", []string{"src/a.js"}, failed},
	} {
		p := nodeProject(manifest, nil)
		p.there["node_modules"], p.there["node_modules/there"] = "d", "d"
		p.answer = func(line string) verify.Done {
			if line == "npm test" {
				return verify.Done{Code: 1, Output: []byte(c.output + "\n")}
			}
			return verify.Done{}
		}
		report := p.stacked(t, "local", c.changed, "node")
		if got := report.Lines(); len(got) == 0 || got[0] != c.want {
			t.Errorf("%s: %q, want %q", name, got, c.want)
		}
	}
}

// Under verify.full_run ci the tests narrow through jest or vitest, lint through eslint, and what
// needs the full set is left to CI.
func TestNodeNarrowsAsJigDoes(t *testing.T) {
	t.Parallel()
	const left = ", full set left to CI)"
	const typecheck = "node: typecheck (npm run typecheck): skip (scope: not narrowable, full set left to CI)"
	const jest = `{"scripts": {"test": "jest", "lint": "eslint .", "typecheck": "tsc"}, "jest": {}, "eslint": "9"`
	tests := func(rest string) string { return "node: tests (npm test): " + rest }
	lint := func(rest string) string { return "node: lint (npm run lint): " + rest }
	listed := "node_modules/.bin/jest --listTests --findRelatedTests src/a.js"
	for name, c := range map[string]struct {
		manifest         string
		changed          []string
		extra            map[string]string
		answers          map[string]verify.Done
		testLine, eslint string
		ran              []string
	}{
		"jest and eslint": {
			manifest: jest + "}", changed: []string{"src/a.js"}, answers: map[string]verify.Done{listed: {Output: []byte("a.test.js\n")}},
			testLine: tests("pass (1.2.3, scope: jest related, 1 files)"), eslint: lint("pass (1.2.3, scope: eslint, 1 files)"),
			ran: []string{"node_modules/.bin/jest --findRelatedTests src/a.js", "node_modules/.bin/eslint src/a.js"},
		},
		"jest finds none": {
			manifest: jest + "}", changed: []string{"src/a.js"},
			testLine: tests("skip (scope: jest finds no related tests" + left), eslint: lint("pass (1.2.3, scope: eslint, 1 files)"),
			ran: []string{"node_modules/.bin/eslint src/a.js"},
		},
		"a deleted file": {
			manifest: jest + "}", changed: []string{"src/gone.js"},
			testLine: tests("skip (scope: filter 'src/gone.js' selects no tests" + left), eslint: lint("skip (scope: no changed lintable files)"),
		},
		"a filter of the map": {
			manifest: jest + "}", changed: []string{"src/a.js"}, extra: map[string]string{".ai/verify/node.map": "src/** a.test.js\n"},
			answers:  map[string]verify.Done{"node_modules/.bin/jest --listTests --findRelatedTests a.test.js": {Output: []byte("a.test.js\n")}},
			testLine: tests("pass (1.2.3, scope: jest related, 1 files)"), eslint: lint("pass (1.2.3, scope: eslint, 1 files)"),
			ran: []string{"node_modules/.bin/jest --findRelatedTests a.test.js", "node_modules/.bin/eslint src/a.js"},
		},
		"a lock file": {
			manifest: jest + "}", changed: []string{"package-lock.json"}, extra: map[string]string{"package-lock.json": ""},
			testLine: tests("skip (scope: package-lock.json can affect any test" + left), eslint: lint("skip (scope: project configuration changed" + left),
		},
		"a style": {
			manifest: jest + "}", changed: []string{"src/a.css"}, extra: map[string]string{"src/a.css": ""},
			testLine: tests("skip (scope: no changed file maps to a test)"), eslint: lint("skip (scope: no changed lintable files)"),
		},
		"a served image": {
			manifest: jest + "}", changed: []string{"public/a.png"}, extra: map[string]string{"public/a.png": ""},
			testLine: tests("skip (scope: the profile cannot map public/a.png to tests" + left), eslint: lint("skip (scope: no changed lintable files)"),
		},
		"vitest, its own test": {
			manifest: `{"scripts": {"test": "vitest", "lint": "biome", "typecheck": "tsc"}, "vitest": "1"}`, changed: []string{"a.test.js"},
			testLine: tests("pass (1.2.3, scope: vitest related, 1 files)"), eslint: lint("skip (scope: not narrowable" + left),
			ran: []string{"node_modules/.bin/vitest run a.test.js"},
		},
		"vitest, a source": {
			manifest: `{"scripts": {"test": "vitest", "lint": "biome", "typecheck": "tsc"}, "vitest": "1"}`, changed: []string{"src/a.js"},
			testLine: tests("skip (scope: no related tests found for src/a.js" + left), eslint: lint("skip (scope: not narrowable" + left),
		},
		"no runner": {
			manifest: `{"scripts": {"test": "node t.js", "lint": "biome", "typecheck": "tsc"}}`, changed: []string{"src/a.js"},
			testLine: tests("skip (scope: not narrowable" + left), eslint: lint("skip (scope: not narrowable" + left),
		},
	} {
		p := nodeProject(c.manifest, c.extra)
		for _, tool := range []string{"node_modules/.bin/jest", "node_modules/.bin/eslint", "node_modules/.bin/vitest"} {
			p.there[tool] = "x"
		}
		p.answer = versions(c.answers)
		verdict := verify.Passed
		report := p.stacked(t, "ci", c.changed, "node")
		expect(t, name, p, report, verdict, []string{c.testLine, c.eslint, typecheck}, c.ran)
	}
}

// A name from the project is one argument, never shell text or an option.
func TestNodeANameIsAnArgument(t *testing.T) {
	t.Parallel()
	names := []string{"-x.test.js", "a b;rm -rf.test.js"}
	p := nodeProject(`{"scripts": {"test": "vitest"}, "vitest": "1"}`, map[string]string{names[0]: "", names[1]: ""})
	p.there["node_modules/.bin/vitest"] = "x"
	p.stacked(t, "ci", names, "node")
	var got []string
	for _, c := range p.got {
		if !c.Question {
			got = c.Args
		}
		if len(c.Args) > 2 && c.Args[0] == "/bin/sh" && strings.Contains(c.Args[2], ".test.js") {
			t.Errorf("a name stands in the text of the shell: %q", c.Args[2])
		}
	}
	if want := []string{"node_modules/.bin/vitest", "run", "./-x.test.js", "a b;rm -rf.test.js"}; !slices.Equal(got, want) {
		t.Errorf("%q, want %q", got, want)
	}
}

// The check table is what runs, and one that names no check fails loudly.
func TestNodeReadsTheCheckTable(t *testing.T) {
	t.Parallel()
	p := nodeProject(packageScripts+"}", map[string]string{".ai/profiles/node/profile.yaml": `checks: [tests, typecheck]
checks.tests.command: node run.js
checks.tests.full: --all
checks.typecheck.command: tsc
`})
	expect(t, "a table", p, p.stacked(t, "local", nil, "node"), verify.Failed, []string{
		"node: tests (npm test): pass (unknown)",
		"node: lint (npm run lint): fail (profile.yaml names no check 'lint'; carry your edits onto the stock profile's new profile.yaml)",
		"node: typecheck (npm run typecheck): pass (unknown)",
	}, []string{"node run.js --all", "tsc"})
}

// A runner that was killed while it listed the tests decides nothing.
func TestNodeAKilledQuestionIsNotGreen(t *testing.T) {
	t.Parallel()
	p := nodeProject(`{"scripts": {"test": "jest"}, "jest": {}}`, nil)
	p.there["node_modules/.bin/jest"] = "x"
	p.answer = func(line string) verify.Done {
		if strings.Contains(line, "--listTests") {
			return verify.Done{Code: 137}
		}
		return verify.Done{}
	}
	report := p.stacked(t, "ci", []string{"src/a.js"}, "node")
	if got := report.Lines(); len(got) == 0 || got[0] != "node: tests (npm test): incomplete (jest --listTests was killed)" || report.Verdict != verify.Unfinished {
		t.Errorf("%s %q", report.Verdict, got)
	}
}
