// Package settings says which settings Reel has, whose each of them is, and what the team's file
// lets a run do.
//
// The team's settings are Jig's .ai/config.yaml, so that a project goes from Jig to Reel and back
// with one answer to each question. A person's own settings and those of the machine are in Reel's
// database.
package settings

import "strconv"

// Owner is whose a setting is.
type Owner string

const (
	// OfTeam is in the project's .ai/config.yaml, the same for everybody.
	OfTeam Owner = "team"
	// OfProject is a person's own for one project.
	OfProject Owner = "project"
	// OfMachine holds for every project of the machine.
	OfMachine Owner = "machine"
)

// The defaults and ranges of the settings that have them. A wait is in minutes.
const (
	DefaultBranchTemplate = "task/{id}"

	DefaultParallel = 1
	MaxParallel     = 64

	DefaultChecksWait = 30
	MaxChecksWait     = 1440

	DefaultMachineParallel = 16
	MaxMachineParallel     = 64
)

// Setting is one setting of Reel.
type Setting struct {
	Name  string
	Owner Owner
	// Keys are the keys of Jig's config files that this setting answers for.
	Keys []string
	// Default is "" where nothing is set unless somebody sets it.
	Default string
	// Min and Max bound a number; Max is 0 for what is no number.
	Min, Max int
}

func number(name string, owner Owner, standard, highest int, keys ...string) Setting {
	return Setting{Name: name, Owner: owner, Keys: keys, Default: strconv.Itoa(standard), Min: 1, Max: highest}
}

// All are the settings Reel has, the ones it only shows included.
func All() []Setting {
	return []Setting{
		{Name: "branch_template", Owner: OfTeam, Keys: []string{"git.branch_template"}, Default: DefaultBranchTemplate},
		{Name: "carry", Owner: OfTeam, Keys: []string{"worktree.carry"}},
		{Name: "full_run", Owner: OfTeam, Keys: []string{"verify.full_run"}, Default: "local"},
		{Name: "base_branch", Owner: OfTeam, Keys: []string{"git.base_branch"}},
		{Name: "flow", Owner: OfTeam, Keys: []string{"git.flow"}, Default: "direct"},
		{Name: "forge", Owner: OfTeam, Keys: []string{"forge"}, Default: "auto"},
		{Name: "hooks_ready", Owner: OfTeam, Keys: []string{"hooks.ready"}},
		{Name: "hooks_consolidate", Owner: OfTeam, Keys: []string{"hooks.consolidate"}},
		{Name: "hooks_ship", Owner: OfTeam, Keys: []string{"hooks.ship"}},
		{Name: "hooks_timeout", Owner: OfTeam, Keys: []string{"hooks.timeout"}, Default: "5m"},
		{Name: "profiles", Owner: OfTeam, Keys: []string{"profiles"}, Default: "generic"},
		{Name: "require_frontmatter", Owner: OfTeam, Keys: []string{"knowledge.require_frontmatter"}, Default: "true"},
		// Read from the checkout, where Jig's sessions read it, and not from a commit.
		{Name: "busy_ttl", Owner: OfTeam, Keys: []string{"checkout.busy_ttl"}, Default: "12h"},
		// From the checkout too: the number in a task's id is read as `jig task new` reads it there.
		{Name: "issue_pattern", Owner: OfTeam, Keys: []string{"task.issue_pattern"}},
		{Name: "level", Owner: OfProject, Keys: []string{"agent.git", "autopilot.git"}, Default: "merge"},
		{Name: "autopilot", Owner: OfProject, Keys: []string{"autopilot.unattended"}, Default: "off"},
		number("parallel", OfProject, DefaultParallel, MaxParallel, "autopilot.parallel"),
		number("checks_wait", OfProject, DefaultChecksWait, MaxChecksWait, "agent.ci_timeout"),
		{Name: "account", Owner: OfProject, Keys: []string{"github.account"}},
		{Name: "route_depth", Owner: OfProject, Keys: []string{"route.depth"}, Default: "full"},
		// Jig has none: whether the person trusts the project, without which nothing begins.
		{Name: "trust", Owner: OfProject},
		// Jig has none: it runs a project's checks with no sandbox.
		{Name: "check_access", Owner: OfProject, Default: "closed"},
		// Jig has none: its checks read the whole home folder.
		{Name: "home_tools", Owner: OfProject},
		// Not Jig's command: where the checks run, which a person chooses from what Reel found.
		{Name: "check_place", Owner: OfProject, Keys: []string{"run.exec"}},
		// A provider and a model for each stage, for all of them and for the conversations.
		{Name: "models", Owner: OfProject, Keys: []string{"claude.implement_model", "claude.review_model"}},
		// Jig has none: whoever talks with a person there is the one session that does everything.
		{Name: "conversations", Owner: OfProject, Default: "one"},
		number("machine_parallel", OfMachine, DefaultMachineParallel, MaxMachineParallel),
		// Not Jig's keys: an agent of Jig follows its runtime's own file, and a project names the language of its documents.
		{Name: "spoken_language", Owner: OfMachine},
		{Name: "documents_language", Owner: OfMachine},
		{Name: "node_token", Owner: OfMachine},
		{Name: "slack_token", Owner: OfMachine},
		{Name: "tracker_tokens", Owner: OfMachine},
		{Name: "telegram_token", Owner: OfMachine, Keys: []string{"notify.telegram.token"}},
		{Name: "telegram_chat", Owner: OfMachine, Keys: []string{"notify.telegram.chat_id"}},
		{Name: "notify_autopilot", Owner: OfMachine, Keys: []string{"notify.autopilot"}, Default: "on"},
		{Name: "notify_manual", Owner: OfMachine, Keys: []string{"notify.interactive"}, Default: "off"},
		// Jig has none: it shows nothing on the desktop.
		{Name: "notify_mac", Owner: OfMachine, Default: "on"},
		{Name: "address", Owner: OfMachine},
		{Name: "data_dir", Owner: OfMachine},
		// Jig has none: it starts no daemon.
		{Name: "start_at_login", Owner: OfMachine, Default: "off"},
	}
}
