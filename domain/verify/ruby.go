package verify

// The ruby profile without a script of the project's, as Jig's module runs it (profiles/ruby.ts):
// rubocop and the project's runner, rspec or minitest through bin/rails or rake, through bundle.

import (
	"context"
	"fmt"
	"regexp"
	"slices"
	"strings"
)

var (
	// rubyWide can change the result of any test.
	rubyWide = []string{"Gemfile", "Gemfile.lock", "spec/spec_helper.rb", "spec/rails_helper.rb", "test/test_helper.rb", "config/*", ".rspec"}
	// rubyAssets are how the front end is built, rubyFront its sources, which a test neither bundles
	// nor serves but for what lies under rubyBuilt.
	rubyAssets = slices.Concat(assetFiles, []string{"webpacker.yml", "app/assets/config/*"})
	rubyFront  = slices.Concat(sourceFiles, []string{"app/assets/images/*", "app/assets/fonts/*"})
	rubyBuilt  = []string{"public/assets/*", "public/packs/*", "spec/*", "test/*"}

	// What bundler and Ruby say of a set-up that no repair mends, in a text without line ends.
	rubyOtherRuby = regexp.MustCompile(`Could not find 'bundler' \(|Your Ruby (?:version|engine) is [^,]{1,80}, but your Gemfile specified `)
	rubyUnfitLock = regexp.MustCompile(`Bundler::ProductionError|frozen mode is set|is not currently included in the bundle`)
	// rubyOwnGems is a gem of the tree that the change edits: its lock is the change's to mend.
	rubyOwnGems = regexp.MustCompile(`gemspecs? for path gems changed`)
	rubyNoGems  = regexp.MustCompile(`Bundler::(?:GemNotFound|GitError|SolveFailure|HTTPError)|bundler: command not found:|` +
		`Could not find .{1,200}? in (?:any of the sources|locally installed gems|any of the gem sources)|` +
		"is not yet checked out\\. Run `bundle install`")
	rubyGemName = regexp.MustCompile(`bundler: command not found: ([\w.-]+)|Could not find (?:gem ')?([\w.-]+)`)
	rubyBuild   = regexp.MustCompile(`incompatible library version|linked to incompatible|Library not loaded`)
	// rubySetUp are the lines of a long output that may hold a part of any of these.
	rubySetUp = regexp.MustCompile(rubyBuild.String() + "|" + rubyOwnGems.String() + "|" + rubyUnfitLock.String() +
		`|Bundler::|bundler: command not found|Could not find|is not yet checked out|Your Ruby (?:version|engine)`)
)

// rubyLacks says why a command could not run for want of what bundle install would have brought,
// "" for a failure that is the change's.
func rubyLacks(output string) string {
	output = strings.Join(strings.Fields(plain(output)), " ")
	switch {
	case rubyOtherRuby.MatchString(output):
		return "the project asks for another version of Ruby or Bundler than the one a check finds; " +
			"one that rbenv, asdf or mise keeps in the home folder it does not read"
	case rubyOwnGems.MatchString(output):
	case rubyUnfitLock.MatchString(output):
		return "Gemfile.lock does not fit the Gemfile or this Mac; bundle install brings it up, and a check installs nothing"
	case rubyNoGems.MatchString(output):
		name := ""
		if found := rubyGemName.FindStringSubmatch(output); found != nil {
			name = ": " + found[1] + found[2]
		}
		return "the gems the project asks for are not all installed where a check looks" + name +
			"; a check installs nothing, and gems in the home folder it does not read: " +
			"gems of the project's own folder (vendor/bundle, .bundle) come into a run's tree only by worktree.carry"
	case rubyBuild.MatchString(output):
		return "a gem was built for another Ruby or misses a library of this Mac; a check installs nothing"
	}
	return ""
}

func rubyTest(name string) bool {
	return strings.HasPrefix(name, "spec/") && strings.HasSuffix(name, "_spec.rb") ||
		strings.HasPrefix(name, "test/") && strings.HasSuffix(name, "_test.rb")
}

// rubyTests is what a changed path reaches: a test file itself, the test named after a file of app
// or lib, and anything unknown all of them.
func (c *checks) rubyTests(rspec bool) func(string) []string {
	folder, suffix := "test/", "_test.rb"
	if rspec {
		folder, suffix = "spec/", "_spec.rb"
	}
	return func(name string) []string {
		switch {
		case matches(name, rubyWide...):
		case matches(name, docFiles...):
			return nil
		// Before the front end: vite.config.ts is both.
		case matches(name, rubyAssets...):
		case !matches(name, rubyBuilt...) && matches(name, rubyFront...):
			return nil
		case !strings.HasSuffix(name, ".rb"):
		case rubyTest(name):
			return []string{name}
		case strings.HasPrefix(name, "app/"):
			// Whether it is there, the narrowing says.
			return []string{folder + strings.TrimSuffix(strings.TrimPrefix(name, "app/"), ".rb") + suffix}
		case strings.HasPrefix(name, "lib/"):
			rest := strings.TrimSuffix(strings.TrimPrefix(name, "lib/"), ".rb") + suffix
			for _, test := range []string{folder + "lib/" + rest, folder + rest} {
				if _, ok := c.files[test]; ok {
					return []string{test}
				}
			}
		}
		return []string{all}
	}
}

func rubyWhy(name string) string { return whyAll(name, ".rb", rubyAssets, rubyWide) }

func (c *checks) rubyModule(ctx context.Context, r *result, rows []row, s *scope) error {
	lock, ok, err := c.manifest(r, "Gemfile.lock")
	if !ok {
		return err
	}
	_, locks := c.files["Gemfile.lock"]
	// A locked gem is a line of four blanks under specs.
	locked := func(gem string) bool {
		return slices.ContainsFunc(strings.Split(lock, "\n"), func(l string) bool { return strings.HasPrefix(l, "    "+gem+" (") })
	}
	_, rails := c.files["bin/rails"]
	_, rakefile := c.files["Rakefile"]

	// Spring keeps a server on a socket, and Rails splits its tests over one: the sandbox opens neither.
	env := []string{"DISABLE_SPRING=1", "PARALLEL_WORKERS=1"}
	if locks {
		// Else bundler adds the platform of this Mac to the lock, and an untouched project is red.
		env = append(env, "BUNDLE_FROZEN=true")
	}
	m := &module{checks: c, ctx: ctx, r: r, rows: rows, s: s, env: env, keep: rubySetUp}
	m.judged = func(label, _ string, done Done) bool {
		// What the sandbox refused is no gem that is missing.
		if done.Code == 0 || done.Refused {
			return false
		}
		why := rubyLacks(string(done.Output) + "\n" + string(done.Kept))
		if why == "" {
			return false
		}
		r.output = append(r.output, done.Output...)
		r.line(label, "blocked", why)
		return true
	}

	// bundled looks for bundle, once, where a check would start; ok is false when that was not learnt.
	asked, found := false, false
	bundled := func(label string) (ok bool) {
		if !asked {
			there, ok := m.found(label, "bundle")
			if !ok {
				return false
			}
			asked, found = true, there
		}
		if !found {
			m.unmet = "bundle not found in $PATH; what is installed in the home folder the sandbox does not read"
		}
		return true
	}
	version := func(args ...string) string {
		if m.unmet != "" {
			return ""
		}
		return m.version(args...)
	}

	const lint = "lint (rubocop)"
	if !m.dropped("lint", lint) {
		files := c.changedFiles(".rb", ".rake")
		configured := c.changedAny(".rubocop.yml")
		cop := []string{"bundle", "exec", "rubocop"}
		switch {
		// The scope comes first: a change that gives it nothing to check asks for no tool.
		case s != nil && !configured && len(files) == 0:
			r.skip(lint, "scope: no changed .rb or .rake files")
		case !locks:
			m.absent(lint, "no Gemfile.lock")
		case !locked("rubocop"):
			m.absent(lint, "rubocop not listed in Gemfile.lock")
		case s != nil && configured:
			m.wide(lint, ".rubocop.yml changed")
		case bundled(lint):
			v := version(append(cop, "--version")...)
			if s == nil {
				m.check("lint", lint, v, cop, nil)
			} else {
				m.check("lint", lint, fmt.Sprintf("%s, scope: %d files", v, len(files)), cop, arguments(files))
			}
		}
	}

	rspec := locked("rspec-core") || locked("rspec")
	tests, program, asks := "tests (rspec)", []string{"bundle", "exec", "rspec"}, []string{"bundle", "exec", "rspec", "--version"}
	runner := true
	switch {
	case rspec:
	case rails:
		tests, program, asks = "tests (minitest)", []string{"bin/rails", "test"}, []string{"bin/rails", "--version"}
	case rakefile && c.has("test"):
		tests, program, asks = "tests (minitest)", []string{"bundle", "exec", "rake", "test"}, []string{"bundle", "exec", "rake", "--version"}
	default:
		tests, runner = "tests", false
	}
	rake := program[len(program)-2] == "rake"
	reaches := c.rubyTests(rspec)
	m.unmet = ""
	if m.dropped("tests", tests) {
		return m.err
	}
	if s != nil {
		if filters, _ := s.selected(reaches); len(filters) == 0 {
			r.skip(tests, "scope: no changed file maps to a test")
			return m.err
		}
	}
	switch {
	case !runner:
		m.absent(tests, "no rspec or minitest runner found: no rspec-core/rspec in Gemfile.lock, no bin/rails, no Rakefile with a test/ directory")
	case rake && s != nil:
		m.wide(tests, "not narrowable")
	// bin/rails is a file of the tree, which asks for no bundle on the path.
	case program[0] != "bundle" || bundled(tests):
		v := version(asks...)
		run := func(note string, filters []string) { m.check("tests", tests, note, program, filters) }
		if s == nil {
			run(v, nil)
		} else {
			m.narrowed(tests, v, reaches, rubyWhy, run)
		}
	}
	return m.err
}
