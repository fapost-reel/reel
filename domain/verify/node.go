package verify

// The node profile without a script of the project's, as Jig's module runs it (profiles/node.ts): the
// project's test, lint and typecheck scripts through its package manager, narrowed through jest or
// vitest and eslint where the project has them.

import (
	"context"
	"fmt"
	"path"
	"regexp"
	"slices"
	"strings"
)

var (
	sourceExtensions = []string{".js", ".jsx", ".ts", ".tsx", ".mjs", ".cjs", ".mts", ".cts"}
	assetExtensions  = []string{".css", ".scss", ".sass", ".less", ".styl", ".svg", ".png", ".jpg", ".jpeg", ".gif", ".webp", ".ico", ".woff", ".woff2", ".ttf", ".eot"}
	// An asset under these is served, already built or read by a test as data.
	assetsRead = []string{"public/*", "dist/*", "build/*", "*/__fixtures__/*", "*/__mocks__/*", "test/fixtures/*", "tests/fixtures/*"}
	// nodeWide are the files whose change can alter lint or a test anywhere: those that set a tool up,
	// and the locks a package manager writes.
	nodeLocks  = []string{"package-lock.json", "pnpm-lock.yaml", "yarn.lock", "bun.lock", "bun.lockb"}
	nodeConfig = []string{"package.json", "tsconfig.json", "tsconfig.*.json", ".eslintrc", ".eslintrc.*", "eslint.config.*",
		"vite.config.*", "vitest.config.*", "jest.config.*"}
	nodeWide = slices.Concat(nodeConfig, nodeLocks)
	nodeDocs = []string{"*.md", "*.mdx", "docs/*", ".ai/*"}
	// nodeEnvironment keeps a check from installing a package or a manager, or looking for a newer one.
	nodeEnvironment = []string{
		"npm_config_update_notifier=false", "npm_config_verify_deps_before_run=false", "pnpm_config_verify_deps_before_run=false",
		"npm_config_manage_package_manager_versions=false", "pnpm_config_pm_on_fail=ignore", "COREPACK_ENABLE_NETWORK=0"}

	managerField = regexp.MustCompile(`"packageManager"\s*:\s*"[a-zA-Z0-9._-]+@[^"]+"`)
	eslintScript = regexp.MustCompile(`"lint"\s*:\s*"[^"]*eslint`)
	noPackage    = regexp.MustCompile(`(?:Cannot find (?:module|package) '|Failed to resolve import ")([^'"\n]+)['"]|the current global version of Yarn is`)
)

func declares(manifest, name string) bool {
	return regexp.MustCompile(`"` + regexp.QuoteMeta(name) + `"\s*:`).MatchString(manifest)
}

// testRunner is the runner of tests package.json names, "" for none that Reel knows.
func testRunner(manifest string) string {
	for _, name := range []string{"vitest", "jest"} {
		if declares(manifest, name) {
			return name
		}
	}
	return ""
}

// manager is the one package.json names, else the one whose lock file is there, else npm.
func (c *checks) manager(manifest string) string {
	field := managerField.FindString(manifest)
	for _, name := range []string{"pnpm", "yarn", "bun", "npm"} {
		if strings.Contains(field, name+"@") {
			return name
		}
	}
	for _, lock := range []struct{ file, manager string }{{"pnpm-lock.yaml", "pnpm"}, {"yarn.lock", "yarn"}, {"bun.lock", "bun"}, {"bun.lockb", "bun"}} {
		if _, ok := c.files[lock.file]; ok {
			return lock.manager
		}
	}
	return "npm"
}

// lacks is what a failed output misses that no change can mend: the version of yarn the project asks
// for, or a package the change brings and nobody installed. An alias or a path that is wrong is the
// change's.
func (m *module) lacks(packages map[string]bool, output string) string {
	if strings.Contains(output, "the current global version of Yarn is") {
		return "package.json asks for another version of yarn than the one installed; a check installs nothing"
	}
	if !m.changedAny(append([]string{"package.json"}, nodeLocks...)...) {
		return ""
	}
	for _, found := range noPackage.FindAllStringSubmatch(output, -1) {
		parts := strings.SplitN(found[1], "/", 3)
		name := parts[0]
		if strings.HasPrefix(name, "@") && len(parts) > 1 {
			name += "/" + parts[1]
		}
		if !packages[name] {
			continue
		}
		if done, ok := m.ask("/bin/sh", "-c", thereScript, "sh", "node_modules/"+name); ok && len(done.Output) == 0 {
			return "the change brings the package " + quoted(name) + ", which is not installed; a check installs nothing"
		}
	}
	return ""
}

func assetAlone(name string) bool {
	return slices.ContainsFunc(assetExtensions, func(e string) bool { return strings.HasSuffix(name, e) }) && !matches(name, assetsRead...)
}

func isSource(name string) bool { return slices.Contains(sourceExtensions, path.Ext(name)) }

// nodeReaches is what a changed path reaches: for jest the path itself, whose related tests jest
// finds, for vitest a test file alone.
func nodeReaches(runner string) func(string) []string {
	return func(name string) []string {
		switch {
		case matches(name, nodeWide...):
		case matches(name, nodeDocs...) || assetAlone(name):
			return nil
		case !isSource(name):
		case runner == "jest" || strings.Contains(path.Base(name), ".test.") || strings.Contains(path.Base(name), ".spec."):
			return []string{name}
		}
		return []string{all}
	}
}

func nodeWhy(name string) string {
	switch {
	case name == "":
		return "not narrowable"
	case matches(name, nodeWide...):
		return quoted(name) + " can affect any test"
	case isSource(name):
		return "no related tests found for " + quoted(name)
	}
	return "the profile cannot map " + quoted(name) + " to tests"
}

func (c *checks) nodeModule(ctx context.Context, r *result, rows []row, s *scope) error {
	manifest, ok, err := c.manifest(r, "package.json")
	if !ok {
		return err
	}
	m := &module{checks: c, ctx: ctx, r: r, rows: rows, s: s, keep: noPackage, env: nodeEnvironment}
	packages := required(manifest, "dependencies", "devDependencies", "optionalDependencies")
	m.cause = func(output string) string { return m.lacks(packages, output) }
	manager := c.manager(manifest)
	there, ok := m.there("node_modules", ".pnp.cjs", "node_modules/.bin/eslint", "node_modules/.bin/jest", "node_modules/.bin/vitest")
	if !ok {
		return m.err
	}
	found, ok := m.found("checks", manager)
	if !ok {
		return m.err
	}
	if len(packages) > 0 && there["node_modules"] == "" && there[".pnp.cjs"] == "" {
		m.unmet = "node_modules is not in the tree and a check installs nothing; a run takes it from the project's folder as it was when it started, by the profile's carry or worktree.carry"
	}
	version := ""
	of := func() string {
		if version == "" {
			version = m.version(manager, "--version")
		}
		return version
	}
	scripted := func(role, script, command string, run func(label string, full []string)) {
		label := fmt.Sprintf("%s (%s)", role, command)
		switch {
		case m.dropped(role, label):
		case !declares(manifest, script):
			m.absent(label, "no "+script+" script")
		case !found:
			r.line(label, "blocked", manager+" not found in $PATH; what is installed in the home folder the sandbox does not read")
		default:
			run(label, strings.Fields(command))
		}
	}
	test, run := manager+" test", manager+" run "
	// bun test is Bun's own runner and reads no script.
	if manager == "bun" {
		test = "bun run test"
	}
	local := func(tool string) string {
		if bin := "node_modules/.bin/" + tool; there[bin] != "" {
			return bin
		}
		return ""
	}

	scripted("tests", "test", test, func(label string, full []string) {
		if s == nil {
			m.check("tests", label, of(), full, nil)
			return
		}
		runner, bin := testRunner(manifest), ""
		if runner != "" {
			bin = local(runner)
		}
		if runner != "" && m.unmet != "" {
			bin = "node_modules/.bin/" + runner
		}
		if bin == "" {
			m.wide(label, "not narrowable")
			return
		}
		version := m.version(bin, "--version")
		reaches := nodeReaches(runner)
		filters, note := s.selected(reaches)
		gone := c.missingFile(filters)
		switch {
		case len(filters) == 0:
			r.skip(label, "scope: no changed file maps to a test")
		case slices.Equal(filters, []string{all}):
			m.wide(label, nodeWhy(s.cause(reaches)))
		case gone != "":
			m.wide(label, fmt.Sprintf("filter '%s' selects no tests", quoted(gone)))
		case m.unmet != "":
			r.line(label, "blocked", m.unmet)
		case runner == "vitest":
			m.check("tests", label, fmt.Sprintf("%s, scope: vitest related, %d files%s", version, len(filters), note), []string{bin, "run"}, arguments(filters))
		default:
			// It lists and runs nothing.
			listed, ok := m.ask(append([]string{bin, "--listTests", "--findRelatedTests"}, arguments(filters)...)...)
			n := 0
			if text := strings.TrimSpace(string(listed.Output)); listed.Code == 0 && text != "" {
				n = 1 + strings.Count(text, "\n")
			}
			switch {
			case !ok:
				m.unanswered(label, "jest --listTests")
			case n == 0:
				m.wide(label, "jest finds no related tests")
			default:
				m.check("tests", label, fmt.Sprintf("%s, scope: jest related, %d files%s", version, n, note), []string{bin, "--findRelatedTests"}, arguments(filters))
			}
		}
	})

	scripted("lint", "lint", run+"lint", func(label string, full []string) {
		bin := ""
		if eslintScript.MatchString(manifest) {
			if bin = local("eslint"); m.unmet != "" {
				bin = "node_modules/.bin/eslint"
			}
		}
		switch {
		case s == nil:
			m.check("lint", label, of(), full, nil)
		case bin == "":
			m.wide(label, "not narrowable")
		case c.changedAny(nodeWide...):
			m.wide(label, "project configuration changed")
		default:
			if files := c.changedFiles(sourceExtensions...); len(files) == 0 {
				r.skip(label, "scope: no changed lintable files")
			} else {
				m.check("lint", label, fmt.Sprintf("%s, scope: eslint, %d files", m.version(bin, "--version"), len(files)), []string{bin}, arguments(files))
			}
		}
	})

	scripted("typecheck", "typecheck", run+"typecheck", func(label string, full []string) {
		if s == nil {
			m.check("typecheck", label, of(), full, nil)
		} else {
			m.wide(label, "not narrowable")
		}
	})
	return m.err
}
