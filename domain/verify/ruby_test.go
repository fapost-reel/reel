package verify_test

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/fapost-reel/reel/domain/verify"
)

// The cases of Jig's profile-ruby and profile-ruby-scenarios.

// rubyTable is the profile.yaml of Jig's ruby profile.
const rubyTable = `name: ruby
detect: [Gemfile]
scope: [changed, map, explain, environment]
checks: [lint, tests]
checks.lint.command: bundle exec rubocop
checks.lint.narrowed: {selection}
checks.tests.narrowed: {selection}
`

const (
	noRb       = "skip (scope: no changed .rb or .rake files)"
	noBundle   = "blocked (bundle not found in $PATH; what is installed in the home folder the sandbox does not read)"
	noRunner   = "skip (no rspec or minitest runner found: no rspec-core/rspec in Gemfile.lock, no bin/rails, no Rakefile with a test/ directory)"
	rubyCarry  = "gems of the project's own folder (vendor/bundle, .bundle) come into a run's tree only by worktree.carry"
	rubyOtherV = "blocked (the project asks for another version of Ruby or Bundler than the one a check finds; " +
		"one that rbenv, asdf or mise keeps in the home folder it does not read)"
	rubyUnfit = "blocked (Gemfile.lock does not fit the Gemfile or this Mac; bundle install brings it up, and a check installs nothing)"
	rubyBuilt = "blocked (a gem was built for another Ruby or misses a library of this Mac; a check installs nothing)"
)

func lockOf(gems ...string) string {
	text := "GEM\n  remote: https://rubygems.org/\n  specs:\n"
	for _, gem := range gems {
		text += "    " + gem + " (1.0.0)\n"
	}
	return text + "\nPLATFORMS\n  ruby\n"
}

// rubyProject locks rubocop and rspec and has a model with its spec.
func rubyProject(extra map[string]string) *project {
	files := map[string]string{
		".ai/profiles/ruby/profile.yaml": rubyTable, "Gemfile": "", "Gemfile.lock": lockOf("rubocop", "rspec-core", "rspec"),
		"app/models/foo.rb": "", "spec/models/foo_spec.rb": "",
	}
	for name, text := range extra {
		files[name] = text
	}
	return &project{files: files, answer: versions(nil)}
}

func rubyLines(lint, tests string) []string {
	return []string{"ruby: lint (rubocop): " + lint, "ruby: tests (rspec): " + tests}
}

// minitestProject locks no rspec, so its tests are minitest's, through what extra gives.
func minitestProject(extra map[string]string) *project {
	p := rubyProject(extra)
	p.files["Gemfile.lock"] = lockOf("minitest", "rake")
	return p
}

func TestRubyRunsItsToolsThroughBundle(t *testing.T) {
	t.Parallel()
	const pass = "pass (1.2.3)"
	p := rubyProject(nil)
	expect(t, "full", p, p.stacked(t, "local", nil, "ruby"), verify.Passed, rubyLines(pass, pass),
		[]string{"bundle exec rubocop", "bundle exec rspec"})
	for _, c := range p.got {
		for _, v := range []string{"DISABLE_SPRING=1", "PARALLEL_WORKERS=1", "BUNDLE_FROZEN=true"} {
			if c.Args[0] == "bundle" && !slices.Contains(c.Env, v) {
				t.Errorf("%q without %s: %q", c.Args, v, c.Env)
			}
		}
	}

	p = rubyProject(nil)
	p.answer = versions(map[string]verify.Done{"bundle exec rubocop": {Code: 1}, "bundle exec rspec": {Code: 1}})
	expect(t, "fails", p, p.stacked(t, "local", nil, "ruby"), verify.Failed, rubyLines("fail (1.2.3)", "fail (1.2.3)"),
		[]string{"bundle exec rubocop", "bundle exec rspec"})

	p = rubyProject(map[string]string{"Gemfile.lock": lockOf("rspec")})
	expect(t, "no rubocop", p, p.stacked(t, "local", nil, "ruby"), verify.Passed,
		rubyLines("skip (rubocop not listed in Gemfile.lock)", pass), []string{"bundle exec rspec"})

	// Without a lock nothing is frozen: bundler writes one.
	p = minitestProject(map[string]string{"Rakefile": "", "test/a_test.rb": ""})
	delete(p.files, "Gemfile.lock")
	expect(t, "no lock", p, p.stacked(t, "local", nil, "ruby"), verify.Passed,
		[]string{"ruby: lint (rubocop): skip (no Gemfile.lock)", "ruby: tests (minitest): " + pass}, []string{"bundle exec rake test"})
	for _, c := range p.got {
		if slices.Contains(c.Env, "BUNDLE_FROZEN=true") {
			t.Errorf("%q is frozen without a lock", c.Args)
		}
	}

	p = minitestProject(nil)
	delete(p.files, "spec/models/foo_spec.rb")
	expect(t, "no runner", p, p.stacked(t, "local", nil, "ruby"), verify.Blocked,
		[]string{"ruby: lint (rubocop): skip (rubocop not listed in Gemfile.lock)", "ruby: tests: " + noRunner}, nil)

	p = rubyProject(nil)
	p.links = []string{"Gemfile.lock"}
	expect(t, "a link", p, p.stacked(t, "local", nil, "ruby"), verify.Blocked,
		[]string{"ruby: checks: blocked (Gemfile.lock is a link, which is not read)"}, nil)
}

func TestRubyMinitestThroughRailsAndRake(t *testing.T) {
	t.Parallel()
	const tests = "ruby: tests (minitest): "
	rails := map[string]string{"bin/rails": "", "test/models/foo_test.rb": ""}
	rake := map[string]string{"Rakefile": "", "test/foo_test.rb": ""}
	for name, c := range map[string]struct {
		files   map[string]string
		full    string
		changed []string
		want    string
		ran     []string
	}{
		"rails narrows": {rails, "ci", []string{"app/models/foo.rb"}, "pass (1.2.3, scope: 1 test files)",
			[]string{"bin/rails test test/models/foo_test.rb"}},
		"rails in full":     {rails, "local", nil, "pass (1.2.3)", []string{"bin/rails test"}},
		"rake in full":      {rake, "local", nil, "pass (1.2.3)", []string{"bundle exec rake test"}},
		"rake is not split": {rake, "ci", []string{"test/foo_test.rb"}, "skip (scope: not narrowable" + leftToCI, nil},
		// What maps to no test leaves nothing to CI.
		"rake and documents": {rake, "ci", []string{"README.md"}, noTest, nil},
	} {
		p := minitestProject(c.files)
		report := p.stacked(t, c.full, c.changed, "ruby")
		if got := report.Lines(); len(got) != 2 || got[1] != tests+c.want || !slices.Equal(p.ran, c.ran) {
			t.Errorf("%s: %q ran %q", name, got, p.ran)
		}
	}

	// bin/rails needs no bundle on the PATH, where the rest does.
	p := minitestProject(rails)
	p.files["Gemfile.lock"] = lockOf("rubocop")
	p.missing = []string{"bundle"}
	expect(t, "rails without bundle", p, p.stacked(t, "local", nil, "ruby"), verify.Blocked,
		[]string{"ruby: lint (rubocop): " + noBundle, tests + "pass (1.2.3)"}, []string{"bin/rails test"})
}

func TestRubyWithoutBundle(t *testing.T) {
	t.Parallel()
	p := rubyProject(nil)
	p.missing = []string{"bundle"}
	expect(t, "missing", p, p.stacked(t, "local", nil, "ruby"), verify.Blocked, rubyLines(noBundle, noBundle), nil)

	// The scope comes first: documents need no tool, so none is asked for.
	p = rubyProject(map[string]string{"README.md": ""})
	p.missing = []string{"bundle"}
	expect(t, "documents", p, p.stacked(t, "ci", []string{"README.md"}, "ruby"), verify.Passed, rubyLines(noRb, noTest), nil)
	if len(p.got) != 0 {
		t.Errorf("asked %+v", p.got)
	}

	// Another profile that passed does not stand in for this one.
	p = rubyProject(map[string]string{".ai/profiles/go/profile.yaml": goTable, "go.mod": "module example.com/x\n", "a.go": "package a\n"})
	p.missing = []string{"bundle"}
	if report := p.stacked(t, "local", nil, "go", "ruby"); report.Verdict != verify.Blocked {
		t.Errorf("beside go: %s %q", report.Verdict, report.Lines())
	}
}

func TestRubyNarrowsAsJigDoes(t *testing.T) {
	t.Parallel()
	const one = "pass (1.2.3, scope: 1 files)"
	tests := func(n string) string { return "pass (1.2.3, scope: " + n + " test files)" }
	full := func(why string) string { return "skip (scope: " + why + leftToCI }
	rspec := func(files string) string { return "bundle exec rspec " + files }
	cop := func(files string) string { return "bundle exec rubocop " + files }
	both := func(source, spec string) []string { return []string{cop(source), rspec(spec)} }
	for name, c := range map[string]struct {
		changed     []string
		extra       map[string]string
		lint, tests string
		ran         []string
	}{
		"a model with its spec": {changed: []string{"app/models/foo.rb"}, lint: one, tests: tests("1"),
			ran: both("app/models/foo.rb", "spec/models/foo_spec.rb")},
		"a spec itself": {changed: []string{"spec/models/foo_spec.rb"}, lint: one, tests: tests("1"),
			ran: both("spec/models/foo_spec.rb", "spec/models/foo_spec.rb")},
		"lib, spec beside": {changed: []string{"lib/bar.rb"}, extra: map[string]string{"lib/bar.rb": "", "spec/bar_spec.rb": ""}, lint: one,
			tests: tests("1"), ran: both("lib/bar.rb", "spec/bar_spec.rb")},
		"lib, spec/lib first": {changed: []string{"lib/baz.rb"},
			extra: map[string]string{"lib/baz.rb": "", "spec/lib/baz_spec.rb": "", "spec/baz_spec.rb": ""}, lint: one, tests: tests("1"),
			ran: both("lib/baz.rb", "spec/lib/baz_spec.rb")},
		"in order": {changed: []string{"app/models/foo.rb", "lib/bar.rb", "spec/other_spec.rb", "README.md"},
			extra: map[string]string{"lib/bar.rb": "", "spec/bar_spec.rb": "", "spec/other_spec.rb": ""}, lint: "pass (1.2.3, scope: 3 files)",
			tests: tests("3"), ran: both("app/models/foo.rb lib/bar.rb spec/other_spec.rb",
				"spec/bar_spec.rb spec/models/foo_spec.rb spec/other_spec.rb")},
		"a rake file": {changed: []string{"lib/tasks/x.rake"}, extra: map[string]string{"lib/tasks/x.rake": ""}, lint: one,
			tests: full("the profile cannot map lib/tasks/x.rake to tests"), ran: []string{cop("lib/tasks/x.rake")}},
		"lib without a spec": {changed: []string{"lib/tool.rb"}, extra: map[string]string{"lib/tool.rb": ""}, lint: one,
			tests: full("no test is named after lib/tool.rb"), ran: []string{cop("lib/tool.rb")}},
		"a model without a spec": {changed: []string{"app/orphan/missing.rb"}, extra: map[string]string{"app/orphan/missing.rb": ""}, lint: one,
			tests: full("filter 'spec/orphan/missing_spec.rb' selects no tests"), ran: []string{cop("app/orphan/missing.rb")}},
		"documents": {changed: []string{"README.md", "docs/a.txt", ".ai/x"}, lint: noRb, tests: noTest},
		"the lock":  {changed: []string{"Gemfile.lock"}, lint: noRb, tests: full("Gemfile.lock can affect any test")},
		"a deleted config file": {changed: []string{"config/routes.rb"}, extra: map[string]string{"config/application.rb": ""}, lint: noRb,
			tests: full("config/routes.rb can affect any test")},
		"rubocop's configuration": {changed: []string{".rubocop.yml"}, lint: full(".rubocop.yml changed"),
			tests: full("the profile cannot map .rubocop.yml to tests")},
		"front-end sources": {changed: []string{"app/javascript/app.js", "app/assets/stylesheets/a.css", "app/assets/images/a.png"},
			lint: noRb, tests: noTest},
		"beside ruby": {changed: []string{"app/javascript/app.js", "app/models/foo.rb"}, lint: one, tests: tests("1"),
			ran: both("app/models/foo.rb", "spec/models/foo_spec.rb")},
		"the manifest of the front end": {changed: []string{"package.json"}, lint: noRb,
			tests: full("package.json changes the asset build, which browser tests load")},
		"the bundler": {changed: []string{"vite.config.ts"}, lint: noRb,
			tests: full("vite.config.ts changes the asset build, which browser tests load")},
		"webpacker": {changed: []string{"webpacker.yml"}, lint: noRb,
			tests: full("webpacker.yml changes the asset build, which browser tests load")},
		"the assets' config": {changed: []string{"app/assets/config/manifest.js"}, lint: noRb,
			tests: full("app/assets/config/manifest.js changes the asset build, which browser tests load")},
		"a built asset": {changed: []string{"public/packs/js/app.js"}, lint: noRb,
			tests: full("the profile cannot map public/packs/js/app.js to tests")},
		"a fixture": {changed: []string{"spec/fixtures/sample.js"}, lint: noRb,
			tests: full("the profile cannot map spec/fixtures/sample.js to tests")},
		"the whole set beside a spec": {changed: []string{"Gemfile.lock", "spec/models/foo_spec.rb"}, lint: one,
			tests: "pass (1.2.3, scope: 1 test files, full set left to CI)", ran: both("spec/models/foo_spec.rb", "spec/models/foo_spec.rb")},
		"a map": {changed: []string{"app/models/foo.rb"},
			extra: map[string]string{".ai/verify/ruby.map": "app/models/foo.rb spec/custom_spec.rb\n", "spec/custom_spec.rb": ""}, lint: one,
			tests: tests("1"), ran: both("app/models/foo.rb", "spec/custom_spec.rb")},
		"a map of two": {changed: []string{"app/models/foo.rb"},
			extra: map[string]string{".ai/verify/ruby.map": "app/models/foo.rb spec/a_spec.rb spec/b_spec.rb\n", "spec/a_spec.rb": "",
				"spec/b_spec.rb": ""}, lint: one, tests: tests("2"), ran: both("app/models/foo.rb", "spec/a_spec.rb spec/b_spec.rb")},
		"a map that leaves it out": {changed: []string{"app/models/foo.rb"},
			extra: map[string]string{".ai/verify/ruby.map": "app/models/foo.rb -\n"}, lint: one, tests: noTest,
			ran: []string{cop("app/models/foo.rb")}},
	} {
		p := rubyProject(c.extra)
		expect(t, name, p, p.stacked(t, "ci", c.changed, "ruby"), verify.Passed, rubyLines(c.lint, c.tests), c.ran)
	}
}

// What bundler could not set up is not the change's to mend.
func TestRubyWhatTheSetUpLacks(t *testing.T) {
	t.Parallel()
	lacks := func(name string) string {
		if name != "" {
			name = ": " + name
		}
		return "blocked (the gems the project asks for are not all installed where a check looks" + name +
			"; a check installs nothing, and gems in the home folder it does not read: " + rubyCarry + ")"
	}
	const failed = "fail (1.2.3)"
	for name, c := range map[string]struct {
		output string
		code   int
		want   string
	}{
		"no command":        {"bundler: command not found: rspec\nInstall missing gem executables with `bundle install`", 127, lacks("rspec")},
		"no gem":            {"Bundler::GemNotFound: Could not find minitest-5.20.0 in any of the sources", 1, lacks("minitest-5.20.0")},
		"said after":        {"...: Could not find rspec-core-3.13.0 in any of the sources (Bundler::GemNotFound)", 1, lacks("rspec-core-3.13.0")},
		"from a source":     {"Bundler::GemNotFound: Could not find gem 'httparty' in any of the gem sources listed in your Gemfile.", 1, lacks("httparty")},
		"installed":         {"Could not find rake-13 in locally installed gems", 1, lacks("rake-13")},
		"a git gem":         {"https://example.com/x.git (at main) is not yet checked out. Run `bundle install` first.", 1, lacks("")},
		"a git error":       {"Bundler::GitError", 1, lacks("")},
		"unsolved":          {"Bundler::SolveFailure", 1, lacks("")},
		"no host":           {"Bundler::HTTPError Could not reach host index.rubygems.org.", 1, lacks("")},
		"a test's own host": {"Failure/Error: expect(error).to eq('Could not reach host')", 1, failed},
		"a port and a gem": {"Bundler::GemNotFound\nErrno::EPERM: Operation not permitted - bind(2) for \"127.0.0.1\" port 0", 1,
			"blocked (the sandbox or the closed network refused it)"},
		"bundler itself": {"Could not find 'bundler' (2.5.4) required by your <tree>/Gemfile.lock. (Gem::GemNotFoundException)", 1, rubyOtherV},
		"another ruby":   {"Bundler::RubyVersionMismatch: Your Ruby version is 2.6.10, but your Gemfile specified 3.3.0", 1, rubyOtherV},
		// Wrapped at 80 columns, in colour.
		"a changed Gemfile": {"\x1b[31mBundler::ProductionError: You are trying to install in deployment mode after changing\nyour Gemfile.\x1b[0m", 16, rubyUnfit},
		"frozen":            {"Your lockfile cannot be written because frozen mode is set", 1, rubyUnfit},
		"another platform": {"Gem::Exception: can't find executable rake for gem rake. rake is not currently included in the bundle, " +
			"perhaps you meant to add it to your Gemfile?", 1, rubyUnfit},
		// A gem of the tree that the change edits is the change's to mend.
		"path gems changed": {"Bundler::ProductionError: The gemspecs for path gems changed", 1, failed},
		"another build":     {"LoadError: incompatible library version - <tree>/vendor/x.bundle", 1, rubyBuilt},
		"another libruby":   {"linked to incompatible /opt/x/libruby.dylib - <tree>/vendor/x.bundle", 1, rubyBuilt},
		"no library":        {"dyld[7]: Library not loaded: /opt/homebrew/opt/x/lib/libx.dylib", -1, rubyBuilt},
		"a broken Gemfile":  {"[!] There was an error parsing `Gemfile`: syntax error", 4, failed},
		"a missing file":    {"LoadError: cannot load such file -- foo", 1, failed},
		"a failed spec":     {"Failure/Error: expect(1).to eq(2)", 1, failed},
		"it passed":         {"prints bundler: command not found: x", 0, "pass (1.2.3)"},
		"a port": {`Errno::EPERM: Operation not permitted - bind(2) for "127.0.0.1" port 0`, 1,
			"blocked (the sandbox or the closed network refused it)"},
	} {
		p := rubyProject(map[string]string{"Gemfile.lock": lockOf("rspec")})
		done := verify.Done{Code: c.code, Output: []byte(c.output + "\n")}
		for line := range strings.Lines(c.output + "\n") {
			done.Refused = done.Refused || verify.Refusal([]byte(line))
		}
		p.answer = versions(map[string]verify.Done{"bundle exec rspec": done})
		report := p.stacked(t, "local", nil, "ruby")
		if got := report.Lines(); len(got) != 2 || got[1] != "ruby: tests (rspec): "+c.want {
			t.Errorf("%s: %q, want %q", name, got, c.want)
		}
		if c.want == failed || c.code == 0 || done.Refused {
			continue
		}
		for _, command := range p.got {
			first, _, _ := strings.Cut(c.output, "\n")
			if !command.Question && (command.Keep == nil || !command.Keep.MatchString(first)) {
				t.Errorf("%s: %q keeps no line of a long output", name, command.Args)
			}
		}
	}
}

func TestRubyTheTableACoverAndAPlan(t *testing.T) {
	t.Parallel()
	p := rubyProject(map[string]string{".ai/profiles/ruby/profile.yaml": strings.Replace(rubyTable, "narrowed: {selection}\nchecks.tests", "narrowed: --parallel {selection}\nchecks.tests", 1)})
	p.stacked(t, "ci", []string{"app/models/foo.rb"}, "ruby")
	if len(p.ran) != 2 || p.ran[0] != "bundle exec rubocop --parallel app/models/foo.rb" {
		t.Errorf("a changed row: %q", p.ran)
	}

	p = rubyProject(map[string]string{".ai/profiles/ruby/profile.yaml": "name: ruby\n"})
	report := p.stacked(t, "local", nil, "ruby")
	lines := report.Lines()
	if report.Verdict != verify.Failed || len(lines) != 2 || !strings.Contains(lines[0], "fail (profile.yaml names no check 'lint'") || len(p.ran) != 0 {
		t.Errorf("no table: %s %q", report.Verdict, lines)
	}

	p = rubyProject(map[string]string{
		".ai/profiles/own/profile.yaml": "name: own\ncovers: [ruby:lint, ruby:tests]\n", ".ai/profiles/own/verify.sh": "",
	})
	p.missing = []string{"bundle"}
	report = p.covering(t, "local", nil, "own", "ruby")
	for _, want := range []string{"ruby: lint (rubocop): skip (scope: covered by own, ruby:lint)", "ruby: tests (rspec): skip (scope: covered by own, ruby:tests)"} {
		if !slices.Contains(report.Lines(), want) {
			t.Errorf("covered: %q", report.Lines())
		}
	}

	p = rubyProject(nil)
	var told []string
	p.run(t, verify.Request{Profiles: []string{"generic", "ruby"}, FullRun: "ci", Changed: []string{"app/models/foo.rb"}, Stacks: true,
		Search: nobody, Tell: func(line string) { told = append(told, line) }})
	want := []string{"plan: ruby: lint (rubocop): filtered (app/models/foo.rb)", "plan: ruby: tests (rspec): filtered (spec/models/foo_spec.rb)"}
	if !slices.Equal(told, want) || len(p.ran) != 2 {
		t.Errorf("%q ran %q", told, p.ran)
	}
}

// A lock names documents for no check, and the set-up of a tool is named when it changes.
func TestRubyItsLockAndWhatDecidesItsChecks(t *testing.T) {
	t.Parallel()
	for name, p := range map[string]*project{
		"rspec": rubyProject(map[string]string{"README.md": ""}),
		"rake":  minitestProject(map[string]string{"README.md": "", "Rakefile": "", "test/a_test.rb": ""}),
	} {
		report := p.run(t, verify.Request{Profiles: []string{"generic", "ruby"}, FullRun: "local", Changed: []string{"README.md"}, Stacks: true,
			Search: func(_ context.Context, pattern string) ([]string, error) {
				if strings.Contains(pattern, "README") {
					return []string{"Gemfile.lock"}, nil
				}
				return nil, nil
			}})
		if !strings.Contains(strings.Join(report.Lines(), "\n"), "no check reads what changed") {
			t.Errorf("%s: %q", name, report.Lines())
		}
	}

	p := rubyProject(nil)
	const decides = "Gemfile, .rubocop.yml, .rubocop_todo.yml, app/.rubocop.yml, .rspec, Rakefile, .bundle/config"
	report := p.stacked(t, "local", append(strings.Split(decides, ", "), "app/models/foo.rb"), "ruby")
	if want := "The change touches what decides the checks: " + decides; !strings.Contains(report.Section(), want) {
		t.Errorf("%s", report.Section())
	}
}
