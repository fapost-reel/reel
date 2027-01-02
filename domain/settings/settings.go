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
	DefaultHooksTimeout   = "5m"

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
	// About tells a user of Reel what the setting does and where it is changed, for the reference of the documentation.
	About string
}

func number(name string, owner Owner, standard, highest int, about string, keys ...string) Setting {
	return Setting{Name: name, Owner: owner, Keys: keys, Default: strconv.Itoa(standard), Min: 1, Max: highest, About: about}
}

// All are the settings Reel has, the ones it only shows included.
func All() []Setting {
	return []Setting{
		{Name: "branch_template", Owner: OfTeam, Keys: []string{"git.branch_template"}, Default: DefaultBranchTemplate,
			About: "The name of the branch a run works on, where {id} stands for the task's id; change it on Settings, tab Team."},
		{Name: "carry", Owner: OfTeam, Keys: []string{"worktree.carry"},
			About: "Files and folders git ignores that are copied into the tree a run works in; change them on Settings, tab Team."},
		{Name: "full_run", Owner: OfTeam, Keys: []string{"verify.full_run"}, Default: choices["verify.full_run"][0],
			About: "Where all of the project's checks run: On this Mac (`local`), or In CI (`ci`), where Reel checks only what changed and leaves the rest to CI; change it on Settings, tab Team."},
		{Name: "base_branch", Owner: OfTeam, Keys: []string{"git.base_branch"},
			About: "The branch the team's work goes into; if it is not the default branch on GitHub or GitLab, Reel opens no pull request. Set it in .ai/config.yaml."},
		{Name: "flow", Owner: OfTeam, Keys: []string{"git.flow"}, Default: choices["git.flow"][0],
			About: "How the team's changes reach its main branch; with staging Reel starts no run. Set it in .ai/config.yaml."},
		{Name: "forge", Owner: OfTeam, Keys: []string{"forge"}, Default: choices["forge"][0],
			About: "With none, Reel opens no pull request; any other value changes nothing, because the address of the repository chooses GitHub or GitLab. Set it in .ai/config.yaml."},
		{Name: "hooks_ready", Owner: OfTeam, Keys: []string{"hooks.ready"},
			About: "The project's own scripts that must pass after the checks, before a change counts as verified. Set them in .ai/config.yaml."},
		{Name: "hooks_consolidate", Owner: OfTeam, Keys: []string{"hooks.consolidate"},
			About: "The project's own scripts that must pass after the run has written down what it learned. Set them in .ai/config.yaml."},
		{Name: "hooks_ship", Owner: OfTeam, Keys: []string{"hooks.ship"},
			About: "The project's own scripts that must pass before anything is committed or sent. Set them in .ai/config.yaml."},
		{Name: "hooks_timeout", Owner: OfTeam, Keys: []string{"hooks.timeout"}, Default: DefaultHooksTimeout,
			About: "How long each of the project's scripts may run, where 0 means no limit. Set it in .ai/config.yaml."},
		{Name: "profiles", Owner: OfTeam, Keys: []string{"profiles"}, Default: "generic",
			About: "Which sets of checks Reel runs on a change, such as go or node; generic alone checks nothing. Set it in .ai/config.yaml."},
		{Name: "require_frontmatter", Owner: OfTeam, Keys: []string{"knowledge.require_frontmatter"}, Default: choices["knowledge.require_frontmatter"][0],
			About: "Whether every knowledge document a run writes has to begin with a block of fields that describes it. Set it in .ai/config.yaml."},
		// Read from the checkout, where Jig's sessions read it, and not from a commit.
		{Name: "busy_ttl", Owner: OfTeam, Keys: []string{"checkout.busy_ttl"}, Default: "12h",
			About: "How long a Jig session counts as at work, while Reel neither takes its task nor starts by hand in its checkout. Set it in .ai/config.yaml."},
		// From the checkout too: the number in a task's id is read as `jig task new` reads it there.
		{Name: "issue_pattern", Owner: OfTeam, Keys: []string{"task.issue_pattern"},
			About: "The pattern that finds the number of a tracker issue at the start of a task's id, which the commit and the pull request then name. Set it in .ai/config.yaml."},
		{Name: "level", Owner: OfProject, Keys: []string{"agent.git", "autopilot.git"}, Default: "merge",
			About: "Level: how far Reel takes the work of a run, from showing it to you first up to merging it; change it on Settings, tab Yours."},
		{Name: "autopilot", Owner: OfProject, Keys: []string{"autopilot.unattended"}, Default: "off",
			About: "Autopilot: whether Reel takes tasks from the queue by itself, and whether it stops to ask you; switch it at the top of the page."},
		number("parallel", OfProject, DefaultParallel, MaxParallel, "Tasks at a time: how many runs of the autopilot work in this project at once; change it on Settings, tab Yours.", "autopilot.parallel"),
		number("checks_wait", OfProject, DefaultChecksWait, MaxChecksWait, "Wait for checks: how many minutes Reel waits for a pull request's checks before it gives up a merge; change it on Settings, tab Yours.", "agent.ci_timeout"),
		{Name: "account", Owner: OfProject, Keys: []string{"github.account"},
			About: "Account: the GitHub or GitLab account the project's work is sent as; choose it on Settings, tab Yours."},
		{Name: "route_depth", Owner: OfProject, Keys: []string{"route.depth"}, Default: "full",
			About: "Route depth: how much of its route a task takes unless it says so itself, where lean leaves out the plan of a T2 task; change it on Flow, tab Process."},
		// Jig has none: whether the person trusts the project, without which nothing begins.
		{Name: "trust", Owner: OfProject,
			About: "Trust: whether you trust this project, without which nothing starts in it; answer on Settings, tab Yours."},
		// Jig has none: it runs a project's checks with no sandbox.
		{Name: "check_access", Owner: OfProject, Default: "closed",
			About: "Access of checks: whether the checks that run on this Mac can reach its ports, which are closed unless you open them; change it on Settings, tab Yours."},
		// Jig has none: its checks read the whole home folder.
		{Name: "home_tools", Owner: OfProject,
			About: "Tools in your home folder: which versions of Node, Python or PHP from your home folder the project's runs may read; choose them on Settings, tab Yours."},
		// Not Jig's command: where the checks run, which a person chooses from what Reel found.
		{Name: "check_place", Owner: OfProject, Keys: []string{"run.exec"},
			About: "Where the checks run: on this Mac or in the container the project lives in; choose it on Settings, tab Yours."},
		// A provider and a model for each stage, for all of them and for the conversations.
		{Name: "models", Owner: OfProject, Keys: []string{"claude.implement_model", "claude.review_model"},
			About: "General model, Conversations model and the model of each stage: which model does the work; choose them on the page Flow."},
		// Jig has none: whoever talks with a person there is the one session that does everything.
		{Name: "conversations", Owner: OfProject, Default: "one",
			About: "Conversations: whether the agent you talk with remembers the whole task or starts anew every time; change it on Flow, tab Process."},
		number("machine_parallel", OfMachine, DefaultMachineParallel, MaxMachineParallel, "Runs at a time: how many runs of the autopilot work at once on this Mac, over all projects; change it on This Mac."),
		// Not Jig's keys: an agent of Jig follows its runtime's own file, and a project names the language of its documents.
		{Name: "spoken_language", Owner: OfMachine,
			About: "Agents speak: the language agents talk to you and write their questions and designs in; unless chosen, they follow the language you write in. Change it on This Mac."},
		{Name: "documents_language", Owner: OfMachine,
			About: "Documents: the language of knowledge, code comments, reports and pull requests in a project that names none; change it on This Mac."},
		{Name: "node_token", Owner: OfMachine,
			About: "Node token: what the agents of Reel sign in to Claude with, kept in the Keychain; This Mac shows when it was saved and how to replace it."},
		{Name: "slack_token", Owner: OfMachine,
			About: "Slack: your own token for the messages Reel sends your team and for finding those that ask you for a review, kept in the Keychain; save it on This Mac."},
		{Name: "tracker_tokens", Owner: OfMachine,
			About: "Tokens of trackers: your own tokens for the team boards Reel reads and moves, kept in the Keychain; add one in a project's Settings and remove it on This Mac."},
		{Name: "telegram_token", Owner: OfMachine, Keys: []string{"notify.telegram.token"},
			About: "Telegram bot: the token of your own bot that sends you messages, kept in the Keychain; save it on This Mac."},
		{Name: "telegram_chat", Owner: OfMachine, Keys: []string{"notify.telegram.chat_id"},
			About: "Chat: the Telegram chat your bot writes to; choose it on This Mac."},
		{Name: "notify_autopilot", Owner: OfMachine, Keys: []string{"notify.autopilot"}, Default: "on",
			About: "Runs of the autopilot: whether Telegram tells you about the runs the autopilot started; change it on This Mac."},
		{Name: "notify_manual", Owner: OfMachine, Keys: []string{"notify.interactive"}, Default: "off",
			About: "Runs you start: whether Telegram tells you about the runs you started yourself; change it on This Mac."},
		// Jig has none: it shows nothing on the desktop.
		{Name: "notify_mac", Owner: OfMachine, Default: "on",
			About: "On this Mac: whether macOS notifies you when a run or a request for your review waits for you; change it on This Mac."},
		{Name: "address", Owner: OfMachine,
			About: "Address: where Reel's page is served; This Mac shows it, and reel serve --port changes it."},
		{Name: "data_dir", Owner: OfMachine,
			About: "Data folder: where Reel keeps its records and the trees its runs work in; This Mac shows it, and reel serve --data changes it."},
		// Jig has none: it starts no daemon.
		{Name: "start_at_login", Owner: OfMachine, Default: "off",
			About: "Start at login: whether Reel starts when you log in to this Mac and comes back after a crash; change it on This Mac or with reel login."},
	}
}
