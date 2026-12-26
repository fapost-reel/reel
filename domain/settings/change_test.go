package settings

import (
	"errors"
	"slices"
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
	next, _, err = Edit([]byte("git.branch_template: a/{id}\nworktree.carry: [a]\n"), true, Values{}, "main")
	if want := "git.branch_template: task/{id}\nworktree.carry: []\n"; err != nil || string(next) != want {
		t.Errorf("%q %v", next, err)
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
