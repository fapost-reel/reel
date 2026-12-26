package artifacts

import (
	"slices"
	"testing"
)

func TestFailedNames(t *testing.T) {
	const head = "---\nresult: failed\nchecks: failed\n---\n\n## Checks run by Reel\n\n"
	cases := []struct {
		name, section string
		want          []string
		more          bool
	}{
		{name: "packages, files and tests of three runners", section: "go: tests (go test): fail\n\nOutput of go:\n\n" +
			"    --- FAIL: TestA/sub.case (0.00s)\n    FAIL\n    FAIL\tgithub.com/x/y/pkg\t1.2s\n    FAIL\tgithub.com/x/y/broken [build failed]\n" +
			"    ok  \tgithub.com/x/y/fine\t0.1s\n     FAIL  resources/js/a.test.ts > says it\n    \x1b[31mFAILED\x1b[0m tests/x.py::test_it - assert\n" +
			"    FAILED (failures=2)\n    FAIL\tgithub.com/x/y/pkg\t1.2s\n",
			want: []string{"github.com/x/y/pkg", "github.com/x/y/broken", "resources/js/a.test.ts", "tests/x.py::test_it"}},
		{name: "a package left to CI or blocked is not failed", section: "go: tests (go test): fail\n" +
			"go: tests (go test): left to CI (packages github.com/x/y/daemon github.com/x/y/ui: not judged here)\n" +
			"go: tests (go test): blocked (the port is taken: packages github.com/x/y/held)\n\nOutput of go:\n\n" +
			"    FAIL\tgithub.com/x/y/daemon\t1s\n    FAIL\tgithub.com/x/y/ui\t1s\n    FAIL\tgithub.com/x/y/held\t1s\n    FAIL\tgithub.com/x/y/red\t1s\n",
			want: []string{"github.com/x/y/red"}},
		{name: "a list of them that is cut", section: "go: tests (go test): left to CI (packages github.com/x/y/daemon and 3 more: not judged here)\n\n" +
			"Output of go:\n\n    FAIL\tgithub.com/x/y/daemon\t1s\n    FAIL\tgithub.com/x/y/red\t1s\n",
			// The three unnamed ones print FAIL too, so none of the names is sure to be a failure.
			more: true},
		{name: "a cut output", section: "Output of go:\n\n    [40000 bytes left out]\n    FAIL\tgithub.com/x/y/red\t1s\n",
			want: []string{"github.com/x/y/red"}, more: true},
		{name: "a line left out", section: "Output of go:\n\n    [a line over the size limit was left out]\n", more: true},
		{name: "the agent's words name nothing", section: "go: tests (go test): pass\n\n## The agent's report\n\n    FAIL\tgithub.com/x/y/pkg\t1s\n"},
		{name: "a result line is no output", section: "FAIL a.go\n"},
	}
	for _, c := range cases {
		got, more := FailedNames([]byte(head + c.section))
		if !slices.Equal(got, c.want) || more != c.more {
			t.Errorf("%s: %q %v, want %q %v", c.name, got, more, c.want, c.more)
		}
	}
}
