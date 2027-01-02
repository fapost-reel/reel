package settings

import (
	"errors"
	"maps"
	"slices"
	"strings"
	"testing"
)

// Only the keys that change are written, and the file says afterwards what was wanted.
func TestOnlyWhatChangesIsEdited(t *testing.T) {
	const file = "# ours\nworktree.carry: [node_modules] # copies\nx.unknown: 1\n"
	next, keys, err := Edit([]byte(file), true, Values{BranchTemplate: DefaultBranchTemplate, Carry: []string{"node_modules", "vendor/"}}, "main")
	if want := "# ours\nworktree.carry: [node_modules, vendor] # copies\nx.unknown: 1\n"; err != nil || string(next) != want || !slices.Equal(keys, []string{"worktree.carry"}) {
		t.Errorf("%q %q %v", next, keys, err)
	}
	// Emptied, a list the file names says so, and a template goes back to the default.
	next, _, err = Edit([]byte("git.branch_template: a/{id}\nworktree.carry: [a]\n"), true, Values{BranchTemplate: DefaultBranchTemplate, Carry: []string{}}, "main")
	if want := "git.branch_template: task/{id}\nworktree.carry: []\n"; err != nil || string(next) != want {
		t.Errorf("%q %v", next, err)
	}
	// What is not given keeps its line, whatever the file says by now.
	const newer = "git.branch_template: a/{id}\nworktree.carry: [a, b/]\nhooks.timeout: 5m\n"
	next, keys, err = Edit([]byte(newer), true, Values{Keys: map[string][]string{"hooks.timeout": {"1m"}}}, "main")
	if want := strings.Replace(newer, "5m", "1m", 1); err != nil || string(next) != want || !slices.Equal(keys, []string{"hooks.timeout"}) {
		t.Errorf("%q %q %v", next, keys, err)
	}
	// A file that is made names the base branch and only what is not the default.
	next, keys, err = Edit(nil, false, Values{BranchTemplate: "t/{id}"}, "trunk")
	if want := "git.base_branch: trunk\ngit.branch_template: t/{id}\n"; err != nil || string(next) != want || !slices.Equal(keys, []string{"git.base_branch", "git.branch_template"}) {
		t.Errorf("%q %q %v", next, keys, err)
	}
	var refused *FieldError
	if _, _, err := Edit([]byte(file), true, Values{Carry: []string{"node_modules"}}, "main"); !errors.As(err, &refused) || refused.Field != FieldFile {
		t.Errorf("no change: %v", err)
	}
	for _, bad := range []Values{{BranchTemplate: "a#{id}"}, {Carry: []string{"a,b"}}, {Carry: []string{"."}}, {Carry: []string{""}}} {
		if _, _, err := Edit([]byte(file), true, bad, "main"); !errors.As(err, &refused) {
			t.Errorf("%+v: %v", bad, err)
		}
	}
}

// verify.full_run is changed on its own line, by what it means; a page that does not name it leaves it.
func TestWhereTheFullSetRunsIsEdited(t *testing.T) {
	for name, c := range map[string]struct {
		file, want, next string
		keys             []string
	}{
		"added":            {"# ours\nx.unknown: 1\n", "ci", "# ours\nx.unknown: 1\nverify.full_run: ci\n", []string{"verify.full_run"}},
		"in its line":      {"verify.full_run: ci # why\ngit.flow: direct\n", "local", "verify.full_run: local # why\ngit.flow: direct\n", []string{"verify.full_run"}},
		"the default":      {"git.flow: direct\n", "local", "", nil},
		"the same":         {"verify.full_run: ci\n", "ci", "", nil},
		"not named":        {"verify.full_run: ci\n", "", "", nil},
		"no word of Jig's": {"git.flow: direct\n", "never", "", nil},
	} {
		next, keys, err := Edit([]byte(c.file), true, Values{FullRun: c.want}, "main")
		var refused *FieldError
		if c.next == "" {
			field := FieldFile
			if c.want == "never" {
				field = FieldFullRun
			}
			if !errors.As(err, &refused) || refused.Field != field {
				t.Errorf("%s: %q %v", name, next, err)
			}
		} else if err != nil || string(next) != c.next || !slices.Equal(keys, c.keys) {
			t.Errorf("%s: %q %q %v", name, next, keys, err)
		}
	}
	// Another change leaves a value that is there, and a file that is made may name one.
	if next, keys, err := Edit([]byte("verify.full_run: ci\n"), true, Values{Carry: []string{"a"}}, "main"); err != nil ||
		string(next) != "verify.full_run: ci\nworktree.carry: [a]\n" || !slices.Equal(keys, []string{"worktree.carry"}) {
		t.Errorf("%q %q %v", next, keys, err)
	}
	if next, _, err := Edit(nil, false, Values{FullRun: "ci"}, "trunk"); err != nil || string(next) != "git.base_branch: trunk\nverify.full_run: ci\n" {
		t.Errorf("%q %v", next, err)
	}
}

// The other keys of the tab go in one edit, in the same order each time. The rest of the file, and a key nobody named,
// stay byte for byte.
func TestTheOtherKeysAreEdited(t *testing.T) {
	const file = "# ours\nforge: github # why\nhooks.ship: [a.sh]\nhooks.consolidate: [b.sh]\nprofiles: [go]\n"
	want := Values{Keys: map[string][]string{
		"forge": {"gitlab"}, "git.base_branch": {"trunk"}, "hooks.ready": {"scripts/a.sh", "b.sh"}, "hooks.ship": {},
		"hooks.timeout": {"0"}, "knowledge.require_frontmatter": {"false"},
	}}
	const after = "# ours\nforge: gitlab # why\nhooks.ship: []\nhooks.consolidate: [b.sh]\nprofiles: [go]\n" +
		"git.base_branch: trunk\nhooks.ready: [scripts/a.sh, b.sh]\nhooks.timeout: 0\nknowledge.require_frontmatter: false\n"
	// A map has no order of its own: another text at the yes would be refused as another file.
	for range 20 {
		next, keys, err := Edit([]byte(file), true, want, "main")
		if err != nil || string(next) != after || !slices.Equal(keys, slices.Sorted(maps.Keys(want.Keys))) {
			t.Fatalf("%q %q %v", next, keys, err)
		}
	}
	if team, err := ParseTeam([]byte(after)); err != nil || team.Forge != "gitlab" || len(team.HooksShip) != 0 || !team.FrontmatterOptional {
		t.Errorf("%+v %v", team, err)
	}
	// Named with what it means already, a key gets no line.
	var refused *FieldError
	same := Values{Keys: map[string][]string{"forge": {"auto"}, "git.base_branch": {""}, "hooks.ready": {}, "hooks.timeout": {"5m"}, "knowledge.require_frontmatter": {"true"}}}
	if next, _, err := Edit([]byte("knowledge.require_frontmatter: yes\n"), true, same, "main"); !errors.As(err, &refused) || refused.Field != FieldFile {
		t.Errorf("no change: %q %v", next, err)
	}
	// One that the file says in days already is no change of the person's.
	if next, keys, err := Edit([]byte("hooks.timeout: 2\n"), true, Values{Keys: map[string][]string{"hooks.timeout": {"2"}, "forge": {"none"}}}, "main"); err != nil ||
		string(next) != "hooks.timeout: 2\nforge: none\n" || !slices.Equal(keys, []string{"forge"}) {
		t.Errorf("days in the file: %q %q %v", next, keys, err)
	}
	// In a file that is made, a person's branch stands in the place of the forge's.
	if next, keys, err := Edit(nil, false, Values{Keys: map[string][]string{"git.base_branch": {"trunk"}}}, "main"); err != nil ||
		string(next) != "git.base_branch: trunk\n" || !slices.Equal(keys, []string{"git.base_branch"}) {
		t.Errorf("a new file: %q %q %v", next, keys, err)
	}
}

// What would stop every run, or is not changed here, is refused at its own key.
func TestAWrongValueOfAnotherKeyIsRefused(t *testing.T) {
	const file = "git.base_branch: main\nprofiles: [go]\n"
	for _, c := range []struct {
		key   string
		given []string
		says  string
	}{
		{"forge", []string{"bitbucket"}, "auto, github, gitlab, none"},
		{"forge", []string{""}, "auto, github"},
		{"forge", []string{"github", "none"}, "one value"},
		{"forge", nil, "one value"},
		{"knowledge.require_frontmatter", []string{"maybe"}, "true, false"},
		{"hooks.timeout", []string{"soon"}, "such as 5m"},
		{"hooks.timeout", []string{""}, "such as 5m"},
		// Jig reads a bare number as days, which nobody who types one means.
		{"hooks.timeout", []string{"300"}, "such as 5m"},
		{"git.base_branch", []string{""}, "such as main"},
		{"git.base_branch", []string{"refs/heads/main"}, "own name"},
		{"git.base_branch", []string{"origin/main"}, "own name"},
		{"git.base_branch", []string{"a#b"}, "holds no #"},
		{"hooks.ready", []string{"ok.sh", "/abs.sh"}, `"/abs.sh" is absolute`},
		{"hooks.consolidate", []string{"../out.sh"}, `"../out.sh" leaves the project`},
		{"hooks.ship", []string{"a,b.sh"}, "no comma"},
		{"hooks.ship", []string{""}, "no comma"},
		// With git.flow alone Jig would ship for nobody: it needs git.staging_branch too.
		{"git.flow", []string{"staging"}, "edit the file"},
		{"profiles", []string{"generic"}, "edit the file"},
		{"x.unknown", []string{"1"}, "edit the file"},
	} {
		next, _, err := Edit([]byte(file), true, Values{Keys: map[string][]string{c.key: c.given}}, "main")
		var refused *FieldError
		if !errors.As(err, &refused) || refused.Field != c.key || !strings.Contains(refused.Reason, c.says) || next != nil {
			t.Errorf("%s %q: %q %v", c.key, c.given, next, err)
		}
	}
}
