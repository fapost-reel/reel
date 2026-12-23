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
