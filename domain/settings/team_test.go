package settings

import (
	"errors"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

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
		"nothing":       {config: "", base: "main"},
		"the same base": {config: "git.base_branch: main\n", base: "main"},
		"staging":       {config: "git.flow: staging\n", refused: reach.Levels(), says: "git.flow"},
		// The project's scripts hold no run: their gates answer them.
		"hooks":              {config: "hooks.ready: [a]\nhooks.consolidate: [a]\nhooks.ship: a\n"},
		"no forge":           {config: "forge: none\n", says: "forge: none"},
		"another base":       {config: "git.base_branch: develop\n", base: "main", says: "develop"},
		"a base not yet had": {config: "git.base_branch: develop\n"},
	} {
		if c.refused == nil && c.says != "" {
			c.refused = []reach.Level{reach.Ask, reach.PullRequest, reach.Merge}
		}
		for _, level := range reach.Levels() {
			err := team(t, c.config).Permits(level, c.base, "GitHub")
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

// Where no gate is passed, the scripts hold back what would open a pull request.
func TestWhereNoGateIsPassedScriptsHold(t *testing.T) {
	t.Parallel()
	if err := team(t, "forge: auto\nhooks.ready: []\n").Ungated(reach.Merge); err != nil {
		t.Errorf("no scripts: %v", err)
	}
	for _, key := range []string{"hooks.ready", "hooks.consolidate", "hooks.ship"} {
		got := team(t, key+": [a.sh]\n")
		for _, level := range reach.Levels() {
			err := got.Ungated(level)
			held := level != reach.Commit && level != reach.Branch
			if (err != nil) != held || held && !strings.Contains(err.Error(), key+" is set") {
				t.Errorf("%s at %s: %v", key, level, err)
			}
		}
	}
}

// One script's limit is read as Jig reads a duration.
func TestTheLimitOfAScript(t *testing.T) {
	t.Parallel()
	for value, want := range map[string]struct {
		limit time.Duration
		shown string
		note  bool
	}{
		"":    {5 * time.Minute, "5m", false},
		"30s": {30 * time.Second, "30s", false},
		"2h":  {2 * time.Hour, "2h", false},
		"2":   {48 * time.Hour, "2", false},
		"0":   {0, "0", false},
		"abc": {5 * time.Minute, "5m", true},
		"5 m": {5 * time.Minute, "5m", true},
	} {
		limit, shown, note := team(t, "hooks.timeout: "+value+"\n").HookTimeout()
		if limit != want.limit || shown != want.shown || (note != "") != want.note || want.note && !strings.Contains(note, value+" is not a duration") {
			t.Errorf("%q: %v %q %q", value, limit, shown, note)
		}
	}
}

func TestThePathOfAScript(t *testing.T) {
	t.Parallel()
	for path, want := range map[string]string{
		"a.sh": "", "./a/b.sh": "", "a..b/c": "",
		"/a.sh": "is absolute", "c:/a.sh": "is absolute",
		"..": "leaves the project", "../a": "leaves the project", "a/..": "leaves the project", "a/../../b": "leaves the project",
	} {
		if got := HookProblem(path); got != want {
			t.Errorf("%q: %q, want %q", path, got, want)
		}
	}
}

// As Jig's isTrue: a key that is not there requires front matter.
func TestFrontMatterIsRequiredUnlessTurnedOff(t *testing.T) {
	t.Parallel()
	for config, optional := range map[string]bool{
		"": false, "knowledge.require_frontmatter:\n": false, "knowledge.require_frontmatter: true\n": false,
		"knowledge.require_frontmatter: yes\n": false, "knowledge.require_frontmatter: 1\n": false, "knowledge.require_frontmatter: on\n": false,
		"knowledge.require_frontmatter: false\n": true, "knowledge.require_frontmatter: no\n": true,
	} {
		if got := team(t, config).FrontmatterOptional; got != optional {
			t.Errorf("%q: optional %v", config, got)
		}
	}
}
