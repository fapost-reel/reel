package settings

import (
	"errors"
	"fmt"
	"path"
	"regexp"
	"slices"
	"strings"

	"github.com/fapost-reel/reel/domain/jigformat"
	"github.com/fapost-reel/reel/domain/reach"
)

// TeamFile is where the team's settings are, relative to the repository.
const TeamFile = ".ai/config.yaml"

// OwnFile is where a person's own settings of Jig are, beside the team's. It may hold a token, so no
// tree of a run gets it, and Reel does not open it.
const OwnFile = ".ai/config.local.yaml"

// HoldsOwnFile reports whether a path of the repository is OwnFile or a folder that holds it. A disk
// may take .AI for .ai.
func HoldsOwnFile(name string) bool {
	name = path.Clean(name)
	return strings.EqualFold(name, OwnFile) || strings.EqualFold(name, path.Dir(OwnFile))
}

// ErrInvalid reports team settings that no run may start on. The message names the key.
var ErrInvalid = errors.New("the team's settings cannot be used")

// Team is what the team's file sets that Reel acts on. A field the file does not set is empty, and
// the zero value is a project without the file.
type Team struct {
	BranchTemplate string
	// Carry are the ignored paths a run's tree is given besides the commit.
	Carry []string
	// BaseBranch, Flow and Forge are git.base_branch, git.flow and forge.
	BaseBranch, Flow, Forge string
	// The project's scripts at Jig's completion gates.
	HooksReady, HooksConsolidate, HooksShip []string
	// HooksTimeout is hooks.timeout as the file writes it.
	HooksTimeout string
	// Profiles are Jig's profiles of the project, generic first and each once; FullRun is
	// verify.full_run, "local" or "ci", where "" is local.
	Profiles []string
	FullRun  string
	// FrontmatterOptional is knowledge.require_frontmatter turned off: Jig's default requires it.
	FrontmatterOptional bool
}

// profileName is a name Jig takes for a profile: it becomes part of a path.
var profileName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]*$`)

// profiles reads the list as Jig does: brackets, commas and blanks all part the names.
func profiles(value string) ([]string, error) {
	out := []string{"generic"}
	for _, name := range strings.FieldsFunc(value, func(r rune) bool { return strings.ContainsRune("[], \t", r) }) {
		if !profileName.MatchString(name) {
			return nil, invalid("profiles names %q, which is no name of a profile", name)
		}
		if !slices.Contains(out, name) {
			out = append(out, name)
		}
	}
	return out, nil
}

func invalid(format string, args ...any) error {
	return fmt.Errorf("%w: %s: %s", ErrInvalid, TeamFile, fmt.Sprintf(format, args...))
}

// ParseTeam reads the team's file.
func ParseTeam(config []byte) (Team, error) {
	file, err := jigformat.ParseConfig(config)
	if err != nil {
		return Team{}, fmt.Errorf("%w: the format of %s is newer than this Reel: %w", ErrInvalid, TeamFile, err)
	}
	list := func(key string) []string { return jigformat.InlineList(file.Value(key)) }
	t := Team{
		BranchTemplate: file.Value("git.branch_template"), Carry: list("worktree.carry"),
		BaseBranch: file.Value("git.base_branch"), Flow: file.Value("git.flow"), Forge: file.Value("forge"),
		HooksReady: list("hooks.ready"), HooksConsolidate: list("hooks.consolidate"), HooksShip: list("hooks.ship"),
		HooksTimeout: file.Value("hooks.timeout"),
		FullRun:      file.Value("verify.full_run"),
	}
	// Jig's isTrue, over a default of true.
	if value := file.Value("knowledge.require_frontmatter"); value != "" {
		t.FrontmatterOptional = !slices.Contains([]string{"true", "yes", "1", "on"}, value)
	}
	if t.Profiles, err = profiles(file.Value("profiles")); err != nil {
		return Team{}, err
	}
	for _, choice := range []struct {
		key, value string
		known      []string
	}{
		{"git.flow", t.Flow, []string{"", "direct", "staging"}},
		{"forge", t.Forge, []string{"", "auto", "github", "gitlab", "none"}},
		{"verify.full_run", t.FullRun, []string{"", "local", "ci"}},
	} {
		if !slices.Contains(choice.known, choice.value) {
			return Team{}, invalid("%s is %q; it is one of: %s", choice.key, choice.value, strings.Join(choice.known[1:], ", "))
		}
	}
	return t, nil
}

// Branch is the branch name the team's template gives an id. Whether git takes it is git's to say.
func (t Team) Branch(id string) (string, error) {
	template := t.BranchTemplate
	if template == "" {
		template = DefaultBranchTemplate
	}
	if !strings.Contains(template, "{id}") {
		return "", invalid("git.branch_template is %q, which has no {id}: every task would have the same branch; set one such as %s",
			template, DefaultBranchTemplate)
	}
	return strings.Replace(template, "{id}", id, 1), nil
}

// Permits says how far the team lets a run go: nil when a run of the project may be taken to the
// level, and else why not and what to do. defaultBranch is the one the forge names, "" when it was
// not asked, and then git.base_branch is not compared with it.
func (t Team) Permits(level reach.Level, defaultBranch, service string) error {
	if t.Flow == "staging" {
		return fmt.Errorf("git.flow is staging in %s and Reel cannot work through a staging branch yet, so it starts no run in this project", TeamFile)
	}
	// These two open no pull request, which is what the rest is about.
	if level == reach.Commit || level == reach.Branch {
		return nil
	}
	const choose = "choose the level Commit or Branch"
	if t.Forge == "none" {
		return fmt.Errorf("forge: none in %s says that the project has no pull requests: %s", TeamFile, choose)
	}
	if t.BaseBranch != "" && defaultBranch != "" && t.BaseBranch != defaultBranch {
		return fmt.Errorf("git.base_branch is %q in %s and the default branch on %s is %q, so a pull request would go into another branch: %s",
			t.BaseBranch, TeamFile, service, defaultBranch, choose)
	}
	return nil
}

// Ungated refuses to open a pull request where the project's scripts would be passed by: in a run
// begun before Reel ran them, and for a change of the team's file or the branch that connects a project, which
// pass no gate.
func (t Team) Ungated(level reach.Level) error {
	if level == reach.Commit || level == reach.Branch {
		return nil
	}
	for _, gate := range Gates {
		if len(t.Scripts(gate)) > 0 {
			return fmt.Errorf("hooks.%s is set in %s and the project's scripts did not run over this work, so Reel opens no pull request for it: choose the level Commit or Branch", gate, TeamFile)
		}
	}
	return nil
}
