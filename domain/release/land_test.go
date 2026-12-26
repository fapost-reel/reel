package release

import "testing"

// The forge's own word on which request a commit merged stands before a number in its title.
func TestTheForgesWordOnTheRequestStandsFirst(t *testing.T) {
	for _, c := range []struct {
		commit Commit
		want   int
	}{
		{Commit{Subject: "Fix login (#5)", Body: "See merge request o/p!12"}, 12},
		{Commit{Subject: "Merge branch 'x' into 'main'", Body: "Fix (#5)\n\nSee merge request o/p!12", Parents: []string{"a", "b"}}, 12},
		{Commit{Subject: "Merge pull request #8 from o/task/x", Body: "Fix (#5)", Parents: []string{"a", "b"}}, 8},
		{Commit{Subject: "Fix (#5)"}, 5},
	} {
		if got := Land(c.commit).Request; got != c.want {
			t.Errorf("%q: %d, not %d", c.commit.Subject, got, c.want)
		}
	}
}
