package verify_test

import (
	"strings"
	"testing"

	"github.com/fapost-reel/reel/domain/verify"
)

// A project whose profile Reel does not know goes on, and nothing says that its work was checked.
func TestAnUnknownProfileIsNotGreen(t *testing.T) {
	t.Parallel()
	const agent = "---\nresult: passed\n---\nall is well\n"
	const note = "Reel checked nothing itself: it does not run the profile python."
	files := func() map[string]string {
		return map[string]string{".ai/profiles/python/profile.yaml": "name: python\n", ".ai/profiles/own/verify.sh": ""}
	}
	for name, c := range map[string]struct {
		profiles []string
		stacks   bool
		done     verify.Done
		front    string
		noted    bool
	}{
		"alone":            {[]string{"python"}, true, verify.Done{}, "---\nresult: passed\nchecks: none\n---\n", true},
		"beside a pass":    {[]string{"own", "python"}, true, verify.Done{}, "---\nresult: passed\nchecks: passed\n---\n", false},
		"beside a skip":    {[]string{"own", "python"}, true, verify.Done{Code: 2, Output: []byte("own: x: skip (scope: -)\n")}, "---\nresult: passed\nchecks: none\n---\n", true},
		"beside a failure": {[]string{"own", "python"}, true, verify.Done{Code: 1}, "---\nresult: failed\nchecks: failed\n---\n", false},
		"an old run":       {[]string{"python"}, false, verify.Done{}, "---\nresult: passed\nchecks: passed\n---\n", false},
		"generic alone":    {nil, true, verify.Done{}, "---\nresult: passed\nchecks: passed\n---\n", false},
	} {
		p := &project{files: files()}
		p.answer = func(string) verify.Done { return c.done }
		report := p.run(t, verify.Request{Profiles: append([]string{"generic"}, c.profiles...), FullRun: "local", Stacks: c.stacks})
		doc := string(verify.Document(report, []byte(agent)))
		if !strings.HasPrefix(doc, c.front) || strings.Contains(doc, note) != c.noted {
			t.Errorf("%s:\n%s", name, doc)
		}
	}
}
