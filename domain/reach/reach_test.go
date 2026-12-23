package reach

import "testing"

func TestEffectiveNeverGoesFurther(t *testing.T) {
	for _, c := range []struct {
		began, now, to Level
		show           bool
	}{
		{PullRequest, PullRequest, PullRequest, false},
		{Merge, PullRequest, PullRequest, false},
		{PullRequest, Merge, PullRequest, false},
		{Merge, Ask, PullRequest, true},
		{Ask, Merge, PullRequest, true},
		{Ask, Branch, Branch, true},
		{Branch, Ask, Branch, true},
		{Ask, Commit, Commit, false},
		{Commit, Merge, Commit, false},
		{"", "", PullRequest, false},
		{"", Commit, Commit, false},
		{"other", Merge, PullRequest, false},
		// What nobody knows never becomes a merge, although a merge is the default.
		{Merge, "", PullRequest, false},
		{Merge, "other", PullRequest, false},
	} {
		if to, show := Effective(c.began, c.now); to != c.to || show != c.show {
			t.Errorf("%q then %q: %s %v", c.began, c.now, to, show)
		}
	}
	for _, began := range Levels() {
		for _, now := range Levels() {
			to, _ := Effective(began, now)
			if !to.Valid() || to == Ask || to.far() > began.far() || to.far() > now.far() {
				t.Errorf("%s then %s goes to %s", began, now, to)
			}
		}
	}
}
