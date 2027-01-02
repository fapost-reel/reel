package settings

import (
	"bytes"
	"cmp"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"path"
	"slices"
	"strconv"
	"strings"

	"github.com/fapost-reel/reel/domain/jigformat"
)

// A person changes the team's file on the page. What is changed is worked out here and nothing else
// of the file is touched; sending it is not this package's.

// Values are what a person changed on the page. What is not given keeps its line, since the checkout the page
// shows may be behind the file: an empty BranchTemplate or FullRun, a nil Carry, a key that Keys does not name.
type Values struct {
	BranchTemplate string
	// Carry is the whole list, and empty but not nil where it was emptied.
	Carry   []string
	FullRun string
	// Keys are the other keys, by their name in the file: a list, or one value alone in one.
	Keys map[string][]string
}

// The fields a change is refused at.
const (
	FieldTemplate = "branch_template"
	FieldCarry    = "carry"
	FieldFullRun  = "full_run"
	FieldFile     = "file"
)

// Kind is how the value of a key is given.
type Kind string

const (
	OneOf Kind = "choice"
	Text  Kind = "text"
	Paths Kind = "list"
)

// Field is a key of Values.Keys: how its value is given, what it is now, the default where the file sets
// none, and the values a choice has.
type Field struct {
	Kind    Kind
	Now     []string
	Choices []string
}

// choices are the values of the keys that take one of a few, the default first.
var choices = map[string][]string{
	"git.flow":                      {"direct", "staging"},
	"forge":                         {"auto", "github", "gitlab", "none"},
	"verify.full_run":               {"local", "ci"},
	"knowledge.require_frontmatter": {"true", "false"},
}

// Field is false for a key that is not changed by its name in the file. git.flow is one: Reel works through no
// staging branch, and Jig needs git.staging_branch beside it.
func (t Team) Field(key string) (Field, bool) {
	switch key {
	case "git.base_branch":
		return Field{Kind: Text, Now: []string{t.BaseBranch}}, true
	case "forge":
		return Field{Kind: OneOf, Now: []string{cmp.Or(t.Forge, choices[key][0])}, Choices: choices[key]}, true
	case "hooks.ready":
		return Field{Kind: Paths, Now: t.HooksReady}, true
	case "hooks.consolidate":
		return Field{Kind: Paths, Now: t.HooksConsolidate}, true
	case "hooks.ship":
		return Field{Kind: Paths, Now: t.HooksShip}, true
	case "hooks.timeout":
		return Field{Kind: Text, Now: []string{cmp.Or(t.HooksTimeout, DefaultHooksTimeout)}}, true
	case "knowledge.require_frontmatter":
		return Field{Kind: OneOf, Now: []string{strconv.FormatBool(!t.FrontmatterOptional)}, Choices: choices[key]}, true
	}
	return Field{}, false
}

// value is what is written for a key, or why the given cannot be. Whether git takes the name of a branch is git's
// to say.
func (f Field) value(key string, given []string) (value, wrong string) {
	if f.Kind == Paths {
		for _, script := range given {
			if problem := HookProblem(script); problem != "" {
				return "", fmt.Sprintf("%q %s. Give a path from the root of the project, such as scripts/check.sh.", script, problem)
			}
		}
		list, err := jigformat.ConfigList(given)
		if err != nil {
			return "", "A path of a script is not empty and holds no comma, quote, bracket or #."
		}
		return list, ""
	}
	if len(given) != 1 {
		return "", key + " takes one value."
	}
	value = given[0]
	switch {
	case f.Kind == OneOf && !slices.Contains(f.Choices, value):
		return "", fmt.Sprintf("%s is one of: %s.", key, strings.Join(f.Choices, ", "))
	case key == "hooks.timeout":
		// A bare number is days to Jig, which nobody who types one here means.
		if limit, ok := jigformat.Duration(value); !ok || limit != 0 && !strings.ContainsAny(value, "smhd") {
			return "", "Give a number with s, m, h or d, such as " + DefaultHooksTimeout + ", or 0 for no limit."
		}
	case key == "git.base_branch" && value == "":
		return "", "Name the branch, such as main."
	case key == "git.base_branch" && (strings.HasPrefix(value, "refs/") || strings.HasPrefix(value, "origin/")):
		return "", "Give the branch's own name, such as main, without refs/heads/ or origin/."
	}
	return value, ""
}

// FieldError is why a change is refused, at the field that has to be put right: one of the above, or the key
// of Values.Keys.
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
	// A person's own word for it goes before the forge's.
	if _, own := want.Keys["git.base_branch"]; !had && !own && baseBranch != "" {
		if err := set(FieldFile, "git.base_branch", baseBranch); err != nil {
			return nil, nil, err
		}
	}
	// Compared by what they mean: a default is written only over a line that says otherwise.
	if template := want.BranchTemplate; template != "" && template != cmp.Or(team.BranchTemplate, DefaultBranchTemplate) {
		if _, err := (Team{BranchTemplate: template}).Branch("task"); err != nil {
			return refuse(FieldTemplate, "The template has no {id}, so every task would have the same branch. Set one such as %s.", DefaultBranchTemplate)
		}
		if err := set(FieldTemplate, "git.branch_template", template); err != nil {
			return nil, nil, err
		}
	}
	listed, _ := CarryPaths(team.Carry)
	if want.Carry != nil && (len(listed) != len(team.Carry) || !slices.Equal(carry, listed)) {
		value, err := jigformat.ConfigList(carry)
		if err != nil {
			return refuse(FieldCarry, "A path to carry holds no comma, quote, bracket or #.")
		}
		if err := set(FieldCarry, "worktree.carry", value); err != nil {
			return nil, nil, err
		}
	}
	places := choices["verify.full_run"]
	if want.FullRun != "" && !slices.Contains(places, want.FullRun) {
		return refuse(FieldFullRun, "The full set of the checks runs at %s, not at %q.", strings.Join(places, " or at "), want.FullRun)
	}
	if want.FullRun != "" && want.FullRun != cmp.Or(team.FullRun, places[0]) {
		if err := set(FieldFullRun, "verify.full_run", want.FullRun); err != nil {
			return nil, nil, err
		}
	}
	// Sorted, so that the text at the yes is the one that was shown.
	for _, key := range slices.Sorted(maps.Keys(want.Keys)) {
		field, ok := team.Field(key)
		if !ok {
			return refuse(key, "%s is not changed here: edit the file and commit it.", key)
		}
		if slices.Equal(want.Keys[key], field.Now) {
			continue
		}
		value, wrong := field.value(key, want.Keys[key])
		if wrong != "" {
			return refuse(key, "%s", wrong)
		}
		if err := set(key, key, value); err != nil {
			return nil, nil, err
		}
	}
	next = file.Bytes()
	if had && bytes.Equal(next, current) {
		return refuse(FieldFile, "Nothing would change.")
	}
	return next, keys, nil
}
