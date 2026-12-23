package settings

import (
	"errors"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/fapost-reel/reel/domain/reach"
)

func team(t *testing.T, config string) Team {
	t.Helper()
	got, err := ParseTeam([]byte(config))
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func TestTheTeamFileIsRead(t *testing.T) {
	t.Parallel()
	got := team(t, "git.branch_template: t/{id}\nworktree.carry: [node_modules, vendor]\ngit.base_branch: trunk\n"+
		"git.flow: staging\nforge: none\nhooks.ready: [a.sh]\nhooks.consolidate: []\nhooks.ship: [b.sh, c.sh]\n")
	if got.BranchTemplate != "t/{id}" || got.BaseBranch != "trunk" || got.Flow != "staging" || got.Forge != "none" ||
		!slices.Equal(got.Carry, []string{"node_modules", "vendor"}) || !slices.Equal(got.HooksReady, []string{"a.sh"}) ||
		len(got.HooksConsolidate) != 0 || !slices.Equal(got.HooksShip, []string{"b.sh", "c.sh"}) {
		t.Errorf("%+v", got)
	}
	// Nothing set is what a project without the file has.
	for _, config := range []string{"", "git.flow:\nforge:   # which\n"} {
		branch, err := team(t, config).Branch("add-thing")
		if err != nil || branch != "task/add-thing" {
			t.Errorf("%q: %q, %v", config, branch, err)
		}
	}
}

// A value Reel does not understand is never read as the default.
func TestAValueThatCannotBeReadNamesItsKey(t *testing.T) {
	t.Parallel()
	for config, key := range map[string]string{
		"git.flow: Staging\n":  "git.flow",
		"forge: bitbucket\n":   "forge",
		"git:\n  flow: stag\n": "newer",
	} {
		if _, err := ParseTeam([]byte(config)); !errors.Is(err, ErrInvalid) || !strings.Contains(err.Error(), key) {
			t.Errorf("%q: %v", config, err)
		}
	}
	got := team(t, "git.branch_template: task/next\n")
	if _, err := got.Branch("a"); !errors.Is(err, ErrInvalid) || !strings.Contains(err.Error(), "git.branch_template") {
		t.Errorf("%v", err)
	}
}

func TestHowFarTheTeamLetsARunGo(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		config, base string
		// refused are the levels the team does not allow, says what the reason names.
		refused []reach.Level
		says    string
	}{
		"nothing":            {config: "", base: "main"},
		"the same base":      {config: "git.base_branch: main\n", base: "main"},
		"staging":            {config: "git.flow: staging\n", refused: reach.Levels(), says: "git.flow"},
		"a hook at ready":    {config: "hooks.ready: [a]\n", says: "hooks.ready"},
		"a hook at the end":  {config: "hooks.consolidate: [a]\n", says: "hooks.consolidate"},
		"a hook at ship":     {config: "hooks.ship: a\n", says: "hooks.ship"},
		"no forge":           {config: "forge: none\n", says: "forge: none"},
		"another base":       {config: "git.base_branch: develop\n", base: "main", says: "develop"},
		"a base not yet had": {config: "git.base_branch: develop\n"},
	} {
		if c.refused == nil && c.says != "" {
			c.refused = []reach.Level{reach.Ask, reach.PullRequest, reach.Merge}
		}
		for _, level := range reach.Levels() {
			err := team(t, c.config).Permits(level, c.base)
			if want := slices.Contains(c.refused, level); (err != nil) != want {
				t.Errorf("%s at %s: %v", name, level, err)
			} else if want && !strings.Contains(err.Error(), c.says) {
				t.Errorf("%s at %s does not name %s: %v", name, level, c.says, err)
			}
		}
	}
}

func TestEverySettingIsNamedOnce(t *testing.T) {
	t.Parallel()
	seen := map[string]bool{}
	for _, s := range All() {
		if seen[s.Name] || s.Name == "" || s.Owner != OfTeam && s.Owner != OfProject && s.Owner != OfMachine {
			t.Errorf("%+v", s)
		}
		seen[s.Name] = true
		if n, err := strconv.Atoi(s.Default); s.Max != 0 && (err != nil || s.Min < 1 || n < s.Min || n > s.Max) {
			t.Errorf("the range of %s: %+v", s.Name, s)
		}
	}
}

// The profiles and verify.full_run are read as Jig reads them.
func TestTheChecksOfTheTeam(t *testing.T) {
	t.Parallel()
	for config, want := range map[string]struct {
		profiles []string
		fullRun  string
	}{
		"":               {[]string{"generic"}, ""},
		"profiles: []\n": {[]string{"generic"}, ""},
		"profiles: [go, generic, go, interface]\n":      {[]string{"generic", "go", "interface"}, ""},
		"profiles: go interface\nverify.full_run: ci\n": {[]string{"generic", "go", "interface"}, "ci"},
		"verify.full_run: local # all\n":                {[]string{"generic"}, "local"},
	} {
		got := team(t, config)
		if !slices.Equal(got.Profiles, want.profiles) || got.FullRun != want.fullRun {
			t.Errorf("%q: %q %q", config, got.Profiles, got.FullRun)
		}
	}
	// A value that cannot be used names its key: no run guesses at the checks.
	for config, key := range map[string]string{
		"verify.full_run: never\n": "verify.full_run",
		"profiles: [../x]\n":       "profiles",
		"profiles: [\"go\"]\n":     "profiles",
	} {
		if _, err := ParseTeam([]byte(config)); !errors.Is(err, ErrInvalid) || !strings.Contains(err.Error(), key) {
			t.Errorf("%q: %v", config, err)
		}
	}
}
