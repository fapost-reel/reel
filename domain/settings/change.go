package settings

import (
	"bytes"
	"cmp"
	"errors"
	"fmt"
	"io/fs"
	"path"
	"slices"
	"strings"

	"github.com/fapost-reel/reel/domain/jigformat"
)

// A person changes the team's file on the page. What is changed is worked out here and nothing else
// of the file is touched; sending it is not this package's.

// Values are what the page lets a person change. An empty template stands for the default one. An empty
// FullRun leaves verify.full_run as it is: a page that knows nothing of it must not change it.
type Values struct {
	BranchTemplate string
	Carry          []string
	FullRun        string
}

// The fields a change is refused at.
const (
	FieldTemplate = "branch_template"
	FieldCarry    = "carry"
	FieldFullRun  = "full_run"
	FieldFile     = "file"
)

// FieldError is why a change is refused, at the field that has to be put right.
type FieldError struct{ Field, Reason string }

func (e *FieldError) Error() string { return e.Reason }

// CarryPath says of a path to be carried whether git ignores it in a tree, and whether the project's
// folder holds it. Why is what is in the way when git does not.
type CarryPath struct {
	Path    string
	Ignored bool
	Present bool
	Why     string
}

// CarryPaths are the wanted paths in their short form, each once. One that is not a path inside the
// repository is refused.
func CarryPaths(wanted []string) ([]string, error) {
	out := []string{}
	for _, given := range wanted {
		refuse := func(why string) ([]string, error) {
			return nil, &FieldError{FieldCarry, fmt.Sprintf("%q cannot be carried: %s.", given, why)}
		}
		clean := path.Clean(given)
		// ValidPath refuses an absolute path and one that leads out.
		if given == "" || clean == "." || !fs.ValidPath(clean) || strings.Contains(clean, `\`) {
			return refuse("give a path inside the repository, such as node_modules")
		}
		for part := range strings.SplitSeq(clean, "/") {
			// A disk may take .GIT for .git.
			if strings.EqualFold(part, ".git") {
				return refuse("it is git's own")
			}
		}
		if !slices.Contains(out, clean) {
			out = append(out, clean)
		}
	}
	return out, nil
}

// Edit writes the wanted values into the team's file, on the lines of the keys that change, and
// returns the new file with those keys. had says that there is a file, current what it holds.
// baseBranch is written into a file that is made.
func Edit(current []byte, had bool, want Values, baseBranch string) (next []byte, keys []string, err error) {
	refuse := func(field, format string, args ...any) ([]byte, []string, error) {
		return nil, nil, &FieldError{field, fmt.Sprintf(format, args...)}
	}
	file, err := jigformat.ParseConfig(current)
	if errors.Is(err, jigformat.ErrNewerFormat) {
		return refuse(FieldFile, "The format of %s is newer than this Reel.", TeamFile)
	}
	if err != nil {
		return nil, nil, err
	}
	team, err := ParseTeam(current)
	if err != nil {
		return refuse(FieldFile, "%s. Put it right in the file first.", err)
	}
	set := func(field, key, value string) error {
		if err := file.Set(key, value); err != nil {
			return &FieldError{field, fmt.Sprintf("%s cannot be written as %q: a value holds no # and no line break, and begins and ends with no blank.", key, value)}
		}
		keys = append(keys, key)
		return nil
	}
	carry, err := CarryPaths(want.Carry)
	if err != nil {
		return nil, nil, err
	}
	if !had && baseBranch != "" {
		if err := set(FieldFile, "git.base_branch", baseBranch); err != nil {
			return nil, nil, err
		}
	}
	// Compared by what they mean: a default is written only over a line that says otherwise.
	template, now := want.BranchTemplate, team.BranchTemplate
	if template == "" {
		template = DefaultBranchTemplate
	}
	if now == "" {
		now = DefaultBranchTemplate
	}
	if template != now {
		if _, err := (Team{BranchTemplate: template}).Branch("task"); err != nil {
			return refuse(FieldTemplate, "The template has no {id}, so every task would have the same branch. Set one such as %s.", DefaultBranchTemplate)
		}
		if err := set(FieldTemplate, "git.branch_template", template); err != nil {
			return nil, nil, err
		}
	}
	listed, _ := CarryPaths(team.Carry)
	if len(listed) != len(team.Carry) || !slices.Equal(carry, listed) {
		value, err := jigformat.ConfigList(carry)
		if err != nil {
			return refuse(FieldCarry, "A path to carry holds no comma, quote, bracket or #.")
		}
		if err := set(FieldCarry, "worktree.carry", value); err != nil {
			return nil, nil, err
		}
	}
	if want.FullRun != "" && want.FullRun != "local" && want.FullRun != "ci" {
		return refuse(FieldFullRun, "The full set of the checks runs at local or at ci, not at %q.", want.FullRun)
	}
	if want.FullRun != "" && want.FullRun != cmp.Or(team.FullRun, "local") {
		if err := set(FieldFullRun, "verify.full_run", want.FullRun); err != nil {
			return nil, nil, err
		}
	}
	next = file.Bytes()
	if had && bytes.Equal(next, current) {
		return refuse(FieldFile, "Nothing would change.")
	}
	return next, keys, nil
}
