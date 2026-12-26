package claudecode

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

// rubyProfile is the profile.yaml of Jig's ruby profile.
const rubyProfile = `name: ruby
detect: [Gemfile]
scope: [changed, map, explain, environment]
checks: [lint, tests]
checks.lint.command: bundle exec rubocop
checks.lint.narrowed: {selection}
checks.tests.narrowed: {selection}
`

// gemVersions are asked of Ruby once: every case of every test names the same gems.
var gemVersions = map[string]func() ([]byte, error){
	"minitest": sync.OnceValues(func() ([]byte, error) { return askGem("minitest") }),
	"rake":     sync.OnceValues(func() ([]byte, error) { return askGem("rake") }),
}

// gemVersion is the version of a gem of the Ruby a node finds; the test is skipped without it.
func gemVersion(t *testing.T, name string) string {
	t.Helper()
	out, err := gemVersions[name]()
	if err != nil {
		t.Skip(name + " is no gem of this machine's Ruby")
	}
	return string(out)
}

func askGem(name string) ([]byte, error) {
	ruby := "/opt/homebrew/bin/ruby"
	if _, err := os.Stat(ruby); err != nil {
		ruby = "/usr/bin/ruby"
	}
	cmd := exec.Command(ruby, "-e", "print Gem::Specification.find_by_name(ARGV[0]).version", name)
	cmd.Env = []string{"HOME=" + builtDir}
	return cmd.Output()
}

// rubyRun is a verification of a minitest project whose lock names the gems of this machine. gemfile
// and specs are what the case adds to the two, test is the body of its one test.
func rubyRun(t *testing.T, gemfile, specs, platform, test string) *fixtureRun {
	t.Helper()
	installed(t, "bundle", "rake", "ruby")
	lock := "GEM\n  remote: https://rubygems.org/\n  specs:\n    minitest (" + gemVersion(t, "minitest") + ")\n" + specs +
		"    rake (" + gemVersion(t, "rake") + ")\n\nPLATFORMS\n  " + platform + "\n\nDEPENDENCIES\n  minitest\n  rake\n"
	for line := range strings.Lines(specs) {
		lock += "  " + strings.Fields(line)[0] + "\n"
	}
	return stacking(t, map[string]string{
		".ai/profiles/ruby/profile.yaml": rubyProfile, "Gemfile.lock": lock,
		"Gemfile":        "source 'https://rubygems.org'\ngem 'minitest'\ngem 'rake'\n" + gemfile,
		"Rakefile":       "require 'rake/testtask'\nRake::TestTask.new { |t| t.pattern = 'test/**/*_test.rb' }\n",
		"test/a_test.rb": "require 'minitest/autorun'\nrequire 'socket'\nclass ATest < Minitest::Test\n  def test_a\n    " + test + "\n  end\nend\n",
	}, "ruby")
}

func TestARubyProjectInTheRealSandbox(t *testing.T) {
	t.Parallel()
	const tests = "ruby: tests (minitest): "
	const unfit = tests + "blocked (Gemfile.lock does not fit the Gemfile or this Mac"
	home := os.Getenv("HOME")
	for name, c := range map[string]struct {
		gemfile, specs, platform, test string
		want, checks                   string
	}{
		"passes": {"", "", "ruby", "assert_equal %w[1 1], ENV.values_at('DISABLE_SPRING', 'PARALLEL_WORKERS')", tests + "pass (rake", "passed"},
		"fails":  {"", "", "ruby", "assert_equal 1, 2", tests + "fail (rake", "failed"},
		"a port": {"", "", "ruby", "TCPServer.new('127.0.0.1', 0)", tests + "blocked (the sandbox or the closed network refused it)", "blocked"},
		"a closed folder": {"", "", "ruby", "Dir.children('" + home + "')",
			tests + "blocked (the sandbox or the closed network refused it)", "blocked"},
		"a gem that is not installed": {"gem 'reel_no_such_gem'\n", "    reel_no_such_gem (9.9.9)\n", "ruby", "assert true",
			tests + "blocked (the gems the project asks for are not all installed where a check looks: reel_no_such_gem-9.9.9;", "blocked"},
		"another Ruby": {"ruby '9.9.9'\n", "", "ruby", "assert true",
			tests + "blocked (the project asks for another version of Ruby or Bundler", "blocked"},
		"a Gemfile ahead of its lock": {"gem 'reel_no_such_gem'\n", "", "ruby", "assert true", unfit, "blocked"},
		// Unfrozen, bundler would add this Mac to the lock, and an untouched project would be red.
		"a lock of another platform": {"", "", "x86_64-linux", "assert true", unfit, "blocked"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := rubyRun(t, c.gemfile, c.specs, c.platform, c.test)
			res := verdict(t, f, c.want, c.checks)
			if strings.Contains(string(res.Artifact), "files changed by the checks") {
				t.Errorf("the lock was rewritten:\n%s", res.Artifact)
			}
			if _, err := os.Stat(filepath.Join(f.request.Tree, ".bundle")); err == nil {
				t.Error("bundler left its settings in the tree")
			}
		})
	}
}
