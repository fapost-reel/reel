package settings

import (
	"errors"
	"fmt"
	"path"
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
	}
	for _, choice := range []struct {
		key, value string
		known      []string
	}{
		{"git.flow", t.Flow, []string{"", "direct", "staging"}},
		{"forge", t.Forge, []string{"", "auto", "github", "gitlab", "none"}},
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
func (t Team) Permits(level reach.Level, defaultBranch string) error {
	if t.Flow == "staging" {
		return fmt.Errorf("git.flow is staging in %s and Reel cannot work through a staging branch yet, so it starts no run in this project", TeamFile)
	}
	// These two open no pull request, which is what the rest is about.
	if level == reach.Commit || level == reach.Branch {
		return nil
	}
	const choose = "choose the level Commit or Branch"
	for _, hooks := range []struct {
		key string
		set []string
	}{{"hooks.ready", t.HooksReady}, {"hooks.consolidate", t.HooksConsolidate}, {"hooks.ship", t.HooksShip}} {
		if len(hooks.set) > 0 {
			return fmt.Errorf("%s is set in %s and Reel runs no project hooks yet, so it opens no pull request: %s", hooks.key, TeamFile, choose)
		}
	}
	if t.Forge == "none" {
		return fmt.Errorf("forge: none in %s says that the project has no pull requests: %s", TeamFile, choose)
	}
	if t.BaseBranch != "" && defaultBranch != "" && t.BaseBranch != defaultBranch {
		return fmt.Errorf("git.base_branch is %q in %s and the default branch on GitHub is %q, so a pull request would go into another branch: %s",
			t.BaseBranch, TeamFile, defaultBranch, choose)
	}
	return nil
}
