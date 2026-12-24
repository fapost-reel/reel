package verify

// The php profile without a script of the project's, as Jig's module runs it (profiles/php.ts):
// phpunit or pest, phpstan and pint from vendor/bin and nowhere else, and composer validate. A layer
// such as laravel changes the words of a command, never what is selected.

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"path"
	"regexp"
	"slices"
	"strings"
	"sync"
)

var (
	// phpWide are loaded on every request and no test is named after them.
	phpWide = []string{"composer.json", "composer.lock", "phpunit.xml*", "routes/*", "config/*", "database/*", "bootstrap/*"}
	// assetBuild are how the front end is built, whose result a browser test loads.
	assetBuild = []string{"package.json", "package-lock.json", "npm-shrinkwrap.json", "yarn.lock", "pnpm-lock.yaml", "bun.lock", "bun.lockb",
		"vite.config.*", "webpack.mix.js", "webpack.config.*", "rollup.config.*", "tailwind.config.*", "postcss.config.*"}
	// frontEnd sources are neither built nor served by a test run, but for what lies under public and tests.
	frontEnd = []string{"*.vue", "*.svelte", "*.js", "*.mjs", "*.cjs", "*.jsx", "*.ts", "*.mts", "*.cts", "*.tsx", "*.css", "*.scss",
		"*.sass", "*.less", "*.styl", "resources/images/*", "resources/fonts/*"}
	phpstanConfig = []string{"phpstan.neon", "phpstan.neon.dist"}
	composerFiles = []string{"composer.json", "composer.lock"}

	phpSetUp = regexp.MustCompile(`No application encryption key has been specified|Class "([^"\n]+)" not found`)
	phpDocs  = []string{"*.md", "*.rst", "docs/*", ".ai/*"}
)

// phpTests is what a changed path reaches: a test file itself, a source the tests named after it,
// and anything unknown all of them.
func (c *checks) phpTests(name string) []string {
	switch {
	case matches(name, phpWide...):
	case matches(name, phpDocs...):
		return nil
	// Before the front end: vite.config.ts is both.
	case matches(name, assetBuild...):
	case !matches(name, "public/*", "tests/*") && matches(name, frontEnd...):
		return nil
	case !strings.HasSuffix(name, ".php"):
	case strings.HasSuffix(name, "Test.php"):
		return []string{name}
	default:
		named := strings.TrimSuffix(path.Base(name), ".php") + "Test.php"
		var out []string
		for file := range c.files {
			if strings.HasPrefix(file, "tests/") && path.Base(file) == named {
				out = append(out, file)
			}
		}
		if len(out) > 0 {
			return out
		}
	}
	return []string{all}
}

// packageName is a package of composer, which stands as a folder of vendor. php and its extensions
// have no slash and are none.
var packageName = regexp.MustCompile(`^[a-z0-9._-]+/[a-z0-9._-]+$`)

// packagesScript prints the packages of its arguments that have no folder in vendor and that
// composer's record of what is installed does not name: a replaced or virtual one stands there alone.
const packagesScript = `for p; do [ -d "vendor/$p" ] && continue; grep -qF "'$p' => array(" vendor/composer/installed.php 2>/dev/null && continue; echo "$p"; done`

// packages are those composer.json and composer.lock ask for. A lock that is a link is not read.
func (c *checks) packages(manifest string) []string {
	asked := required(manifest, "require", "require-dev")
	if !c.files["composer.lock"] {
		var lock map[string]json.RawMessage
		text, _ := c.read("composer.lock")
		_ = json.Unmarshal([]byte(text), &lock)
		for _, block := range []string{"packages", "packages-dev"} {
			var packages []struct{ Name string }
			_ = json.Unmarshal(lock[block], &packages)
			for _, p := range packages {
				asked[p.Name] = true
			}
		}
	}
	var out []string
	for name := range asked {
		name = strings.ToLower(name)
		parts := strings.Split(name, "/")
		if packageName.MatchString(name) && strings.Trim(parts[0], ".") != "" && strings.Trim(parts[1], ".") != "" {
			out = append(out, name)
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}

func phpWhy(name string) string {
	switch {
	case name == "":
		return "not narrowable"
	case matches(name, assetBuild...):
		return quoted(name) + " changes the asset build, which browser tests load"
	case matches(name, phpWide...):
		return quoted(name) + " can affect any test"
	case strings.HasSuffix(name, ".php"):
		return "no test is named after " + quoted(name)
	}
	return "the profile cannot map " + quoted(name) + " to tests"
}

func (c *checks) phpModule(ctx context.Context, r *result, rows []row, s *scope) error {
	manifest, ok, err := c.manifest(r, "composer.json")
	if !ok {
		return err
	}
	m := &module{checks: c, ctx: ctx, r: r, rows: rows, s: s, keep: phpSetUp, env: []string{"COMPOSER_DISABLE_NETWORK=1"}}
	m.cause = func(output string) string {
		found := phpSetUp.FindStringSubmatch(output)
		switch {
		case found == nil:
		case found[1] == "":
			return "the application has no key: .env comes into the tree only by worktree.carry, and phpunit.xml can give the tests one of their own"
		case c.changedAny("composer.lock"):
			return fmt.Sprintf(`Class "%s" is not found and the change edits composer.lock; a check installs nothing`, quoted(found[1]))
		}
		return ""
	}
	there, ok := m.there("vendor", "vendor/bin/phpunit", "vendor/bin/pest", "vendor/bin/phpstan", "vendor/bin/pint")
	if !ok {
		return m.err
	}
	asked := required(manifest, "require", "require-dev")
	names := func(packages ...string) bool {
		return slices.ContainsFunc(packages, func(p string) bool { return asked[p] })
	}
	// php and its extensions are no packages of vendor, and have no vendor before a slash.
	bare := there["vendor"] == "" && slices.ContainsFunc(slices.Collect(maps.Keys(asked)), func(p string) bool { return strings.Contains(p, "/") })
	// older names a package the project asks for that vendor lacks, asked only when a tool that no file
	// names is not there: it may come with that package, and vendor be older than the files.
	older := sync.OnceValues(func() (missing string, ok bool) {
		wanted := c.packages(manifest)
		if there["vendor"] == "" || len(wanted) == 0 {
			return "", true
		}
		done, ok := m.ask(append([]string{"/bin/sh", "-c", packagesScript, "sh"}, wanted...)...)
		missing, _, _ = strings.Cut(string(done.Output), "\n")
		return missing, ok
	})
	// tool runs a check by a program of vendor/bin. One that composer.json names and is not there
	// blocks the check where it would start.
	tool := func(role, name string, run func(label, bin string, version func() string), packages ...string) {
		label, bin := role+" ("+name+")", "vendor/bin/"+name
		m.unmet = ""
		switch {
		case m.dropped(role, label):
			return
		case there[bin] != "":
		case names(packages...):
			m.unmet = "composer.json names it, but it is not in vendor/bin and a check installs nothing; a run takes vendor from the project's folder as it was when it started, by the profile's carry or worktree.carry"
		case bare:
			m.unmet = "vendor is not in the tree and a check installs nothing; a run takes it from the project's folder as it was when it started, by the profile's carry or worktree.carry"
		default:
			switch missing, ok := older(); {
			case !ok:
				m.unanswered(label, "the question which packages are there")
				return
			case missing == "":
				m.absent(label, "not found in vendor/bin")
				return
			// Blocked where the check would start, as one composer.json names: the scope comes first.
			default:
				m.unmet = "vendor has no " + missing + ", which composer.json or composer.lock asks for, so it is older than them; " +
					"a check installs nothing, and a run takes vendor from the project's folder as it was when it started: run composer install there"
			}
		}
		run(label, bin, func() string {
			if m.unmet != "" {
				return ""
			}
			return m.version(bin, "--version")
		})
	}

	runner := "phpunit"
	if there["vendor/bin/phpunit"] == "" && (there["vendor/bin/pest"] != "" || names("pestphp/pest") && !names("phpunit/phpunit")) {
		runner = "pest"
	}
	tool("tests", runner, func(label, bin string, version func() string) {
		v := version()
		if s == nil {
			m.check("tests", label, v, []string{bin}, nil)
			return
		}
		filters, note := s.selected(c.phpTests)
		gone := c.missingFile(filters)
		switch {
		case len(filters) == 0:
			r.skip(label, "scope: no changed file maps to a test")
		case slices.Equal(filters, []string{all}):
			m.wide(label, phpWhy(s.cause(c.phpTests)))
		case gone != "":
			m.wide(label, fmt.Sprintf("filter '%s' selects no tests", quoted(gone)))
		default:
			m.check("tests", label, fmt.Sprintf("%s, scope: %d test files%s", v, len(filters), note), []string{bin}, arguments(filters))
		}
	}, "phpunit/phpunit", "pestphp/pest")

	// analyse is a check over the changed .php files, or over everything.
	analyse := func(role string, config []string, changed string) func(label, bin string, version func() string) {
		return func(label, bin string, version func() string) {
			v := version()
			switch {
			case s == nil:
				m.check(role, label, v, []string{bin}, nil)
			case c.changedAny(config...):
				m.wide(label, changed)
			default:
				if files := c.changedFiles(".php"); len(files) == 0 {
					r.skip(label, "scope: no changed .php files")
				} else {
					m.check(role, label, fmt.Sprintf("%s, scope: %d files", v, len(files)), []string{bin}, arguments(files))
				}
			}
		}
	}
	tool("static", "phpstan", analyse("static", phpstanConfig, "phpstan configuration changed"), "phpstan/phpstan", "larastan/larastan")
	tool("style", "pint", analyse("style", nil, ""), "laravel/pint")

	const label = "manifest (composer validate)"
	m.unmet = ""
	switch {
	case m.dropped("manifest", label):
	case s != nil && !c.changedAny(composerFiles...):
		r.skip(label, "scope: composer.json/composer.lock not changed")
	default:
		found, ok := m.found(label, "composer")
		switch {
		case !ok:
		case !found:
			m.lacking(label, "composer not found in $PATH")
		default:
			m.check("manifest", label, m.version("composer", "--version"), []string{"composer"}, nil)
		}
	}
	return m.err
}
