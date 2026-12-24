package verify_test

import (
	"testing"

	"github.com/fapost-reel/reel/domain/verify"
)

// A dropped check is a gap of a full run alone: a change of documents needs nothing of it.
func TestADroppedCheckUnderCIIsNoGap(t *testing.T) {
	t.Parallel()
	p := layered("extends: laravel\nchecks.manifest.drop: true\n")
	p.there, p.files["r.md"] = map[string]string{"vendor": "d"}, ""
	if r := p.stacked(t, "ci", []string{"r.md"}, "own"); r.Verdict != verify.Passed {
		t.Errorf("%s %q", r.Verdict, r.Lines())
	}
}

// A tool packed as a phar names itself so in PHP's warnings.
func TestAWarningOfAPharIsNoVersion(t *testing.T) {
	t.Parallel()
	p := phpProject(nil, "phpstan")
	p.answer = versions(map[string]verify.Done{"vendor/bin/phpstan --version": {Output: []byte("Deprecated: x in phar:///private/tmp/phpstan.phar on line 1\nPHPStan 2.0.0\n")}})
	if got := p.stacked(t, "local", nil, "php").Lines(); got[1] != "php: static (phpstan): pass (PHPStan 2.0.0)" {
		t.Errorf("%q", got)
	}
}

// A dropped check excuses no change of code: with nothing else to run, nothing was checked.
func TestADroppedCheckOfAChangeOfCodeIsNoPass(t *testing.T) {
	t.Parallel()
	php := layered("extends: laravel\nchecks.manifest.drop: true\n")
	php.there = map[string]string{"vendor": "d"}
	for _, changed := range [][]string{{"composer.json"}, {"src/Foo.php"}, {"src/Foo.php", "r.md"}} {
		if r := php.stacked(t, "ci", changed, "own"); r.Verdict != verify.Blocked {
			t.Errorf("%q: %s %q", changed, r.Verdict, r.Lines())
		}
	}
}
