package sqlite

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"go.laravel.com/db"
)

// guards are the triggers that keep history: what is only appended, what is written once and what
// is finished stays as it is. Which move a status may make is the rules' business, not theirs.
func guards() []string {
	var out []string
	forbid := func(table, name, event, when, why string) {
		out = append(out, fmt.Sprintf("create trigger %s_%s before %s on %s %s begin select raise(abort, '%s'); end",
			table, name, event, table, when, why))
	}
	for _, table := range []string{"projects", "tasks", "artifacts", "runs", "nodes", "attempts", "events", "observations", "decisions", "acceptances"} {
		forbid(table, "kept", "delete", "", "nothing is deleted")
	}
	for _, table := range []string{"tasks", "artifacts", "events", "observations", "decisions", "acceptances"} {
		forbid(table, "frozen", "update", "", "the record is only appended")
	}
	written := func(table, columns string) {
		var changed []string
		for _, c := range strings.Fields(columns) {
			changed = append(changed, fmt.Sprintf("new.%s is not old.%s", c, c))
		}
		forbid(table, "identity", "update", "when "+strings.Join(changed, " or "), "written once")
	}
	written("projects", "id path")
	written("runs", "id project_id task_id class route brief base_commit tree previous created_at")
	written("nodes", "id run_id stage inputs runtime provider model instruction_version max_attempts from_node created_at")
	written("attempts", "id node_id number runtime provider model created_at")
	forbid("runs", "finished", "update", "when old.status in ('completed', 'failed', 'cancelled', 'superseded')", "the run is finished")
	forbid("nodes", "finished", "update", "when old.status in ('completed', 'failed', 'cancelled')", "the node is finished")
	forbid("attempts", "finished", "update", "when old.status in ('completed', 'failed', 'cancelled', 'unknown')", "the attempt is finished")
	forbid("nodes", "forward", "update", "when new.status = 'pending' and old.status <> 'pending'", "a status does not go back")
	forbid("attempts", "forward", "update", "when new.status = 'scheduled' and old.status <> 'scheduled'", "a status does not go back")
	return out
}

// schema is the first version. A change after a release is a new migration.
var schema = []string{
	`create table projects (
		id text primary key, path text not null unique,
		autopilot text not null check (autopilot in ('off', 'stops', 'free')), suspended text not null, failures integer not null) strict`,
	`create table tasks (
		project_id text not null references projects (id), id text not null, created_at text not null,
		primary key (project_id, id)) strict`,
	`create table artifacts (
		id text primary key, project_id text not null, task_id text not null, kind text not null,
		schema_version integer not null, producer text not null, producer_node text not null,
		producer_attempt text not null, inputs text not null, digest text not null check (length(digest) = 64 and digest not glob '*[^0-9a-f]*'), size integer not null,
		created_at text not null,
		foreign key (project_id, task_id) references tasks (project_id, id)) strict`,
	`create table runs (
		id text primary key, project_id text not null, task_id text not null,
		mode text not null check (mode in ('manual', 'stops', 'free')),
		status text not null check (status in ('running', 'waiting', 'ready', 'completed', 'failed', 'cancelled', 'superseded')), need text not null, reason text not null,
		class text not null, route text not null, brief text not null references artifacts (id),
		base_commit text not null, tree text not null, previous text not null, created_at text not null,
		foreign key (project_id, task_id) references tasks (project_id, id)) strict`,
	`create table nodes (
		id text primary key, run_id text not null references runs (id), stage text not null, inputs text not null,
		runtime text not null, provider text not null, model text not null, instruction_version text not null,
		max_attempts integer not null, from_node text not null,
		status text not null check (status in ('pending', 'running', 'waiting', 'completed', 'failed', 'cancelled')), output text not null,
		created_at text not null) strict`,
	`create table attempts (
		id text primary key, node_id text not null references nodes (id), number integer not null,
		status text not null check (status in ('scheduled', 'running', 'completed', 'failed', 'cancelled', 'unknown')),
		runtime text not null, provider text not null, model text not null,
		actual_model text not null, runtime_version text not null, tree_hash text not null,
		failure text not null, message text not null, created_at text not null,
		unique (node_id, number)) strict`,
	`create table events (
		seq integer primary key autoincrement, project_id text not null, task_id text not null,
		run_id text not null, node_id text not null, attempt_id text not null, type text not null,
		actor text not null, reason text not null, version text not null check (version <> ''),
		occurred_at text not null, recorded_at text not null) strict`,
	`create table observations (
		seq integer primary key autoincrement, project_id text not null, task_id text not null,
		run_id text not null, node_id text not null, attempt_id text not null, metric text not null,
		value real, unit text not null, source text not null, availability text not null,
		method_version text not null, occurred_at text not null, recorded_at text not null,
		check (availability in ('unavailable', 'not_applicable') and value is null
			or availability in ('measured', 'estimated') and value is not null)) strict`,
	`create table decisions (
		seq integer primary key autoincrement, project_id text not null, task_id text not null,
		run_id text not null, node_id text not null, attempt_id text not null, kind text not null,
		question text not null, options text not null, choice text not null, reason text not null,
		made_by text not null, occurred_at text not null) strict`,
	`create table acceptances (run_id text primary key references runs (id), status text not null check (status in ('accepted', 'rejected'))) strict`,

	`create unique index one_unfinished_run on runs (project_id, task_id) where status in ('running', 'waiting', 'ready')`,
	`create unique index one_run_per_tree on runs (tree) where status in ('running', 'waiting', 'ready')`,
	`create unique index one_active_attempt on attempts (node_id) where status in ('scheduled', 'running')`,
	// A page of a run's journal is read by every open screen.
	`create index events_of_run on events (run_id, seq)`,
}

func migrations() []db.Migration {
	return []db.Migration{
		statements("0001_core", slices.Concat(schema, guards())...),
		statements("0002_sending", sending...),
		statements("0003_one_level", oneLevel...),
		statements("0004_settings", personalSettings...),
		statements("0005_route_depth", "alter table projects add column depth text not null default 'full' check (depth in ('full', 'lean'))"),
		statements("0006_findings", findingRecords...),
		statements("0007_tracker", trackerRecords...),
		// Closed for every project there is: what reaches this machine is opened by a person.
		statements("0008_check_access", "alter table projects add column access text not null default 'closed' check (access in ('closed', 'open'))"),
		statements("0009_decisions", decisionRecords...),
		statements("0010_scripts",
			"alter table projects add column scripts_digest text not null default ''",
			"alter table projects add column scripts_since integer not null default 0"),
		statements("0011_notices", noticeRecords...),
		// One session for the whole task unless a person says otherwise.
		statements("0012_conversations", "alter table projects add column conversations text not null default 'one' check (conversations in ('one', 'new'))"),
		statements("0013_check_place", placeRecords...),
		// Which conversation an agent acted in. Null for every other actor and every record before.
		statements("0014_agents",
			"alter table events add column conversation text", "alter table events add column client text",
			"alter table decisions add column conversation text", "alter table decisions add column client text"),
		// What agents propose. An older build would not know the records, so it refuses them.
		statements("0015_proposals", proposalRecords...),
		// Nothing for every project there is: what of the home folder is read is a person's to allow.
		statements("0016_home_tools", "alter table projects add column home_tools text not null default ''"),
		// A small fix is a manual run in a tree of Reel's own. An older build would take it for one in the
		// checkout, so it refuses the records.
		statements("0017_small_fix",
			"alter table runs add column fix integer not null default 0 check (fix in (0, 1))",
			"create trigger runs_fix_identity before update on runs when new.fix is not old.fix begin select raise(abort, 'written once'); end"),
		statements("0018_roadmap", roadmapRecords...),
		statements("0019_spec_text", specRecords...),
		// A project may now name a PHP of Laravel Herd's in home_tools. An older build knows no such
		// manager, so it refuses the records rather than read the choice as none.
		statements("0020_php_of_herd"),
		// A run that prepares a release works in a tree of Reel's own and is told what it releases. An
		// older build would take it for one in the checkout, so it refuses the records.
		statements("0021_release",
			"alter table runs add column release integer not null default 0 check (release in (0, 1))",
			"create trigger runs_release_identity before update on runs when new.release is not old.release begin select raise(abort, 'written once'); end"),
		// A verification may now say "unproven". An older build reads any word but "failed" as no failure, so it
		// refuses the records rather than take such work for passed.
		statements("0022_unproven"),
		// A person may take a project out of Reel. An older build would lead it on, so it refuses the
		// records.
		statements("0023_disconnected", "alter table projects add column disconnected integer not null default 0 check (disconnected in (0, 1))"),
		// The folders being connected that are no projects yet. An older build would add such a folder
		// and leave its row, so it refuses the records.
		statements("0024_connections", "create table connections (path text primary key, account text not null, at text not null) strict"),
		statements("0025_readings", "create table readings (path text primary key, content blob not null, at text not null) strict"),
		// The reviews of a pull request are read into the journal. An older build would take a reading for the
		// last move of its run, so it refuses the records.
		statements("0026_reviews"),
		// A person lets Reel move cards on a project's board, and what does not answer is known over a restart.
		// An older build would take what happens to a card for the last move of its run, so it refuses the records.
		statements("0027_board", "alter table projects add column board_digest text not null default ''",
			"alter table projects add column board_since integer not null default 0",
			"alter table projects add column board_leads text not null default ''",
			"create table silences (what text primary key, since text not null, looks integer not null) strict"),
		statements("0028_languages", languageRecords...),
		// What is said to a team in its channel is in the journal. An older build would take it for the last move of
		// its run, so it refuses the records.
		statements("0029_channel"),
		// Who asks for the person's review is in the journal, and a message may tell of it. An older build could not put
		// that message together, so it refuses the records.
		statements("0030_incoming"),
		// The trackers whose tokens Reel put into the Keychain. An older build would leave such a token where nobody
		// sees it, and reads no board over HTTP, so it refuses the records.
		statements("0031_trackers", "alter table machine add column trackers text not null default '{\"schema\":1,\"items\":[]}'"),
		// The section of the board is a fifth kind of change, and a project may have a place asked for in a tracker. An
		// older build would send the change as one of the team's file, so it refuses the records.
		statements("0032_board_setup", append(changesOf("'team', 'knowledge', 'roadmap', 'spec', 'board'"),
			"alter table projects add column board_place text not null default ''")...),
		// What Reel made in a tracker is kept by the folder, which may be no project yet. An older build would look for it
		// at the project and ask for a second one, so it refuses the records.
		statements("0033_tracker_places", "create table tracker_places (path text primary key, content text not null check (content <> '')) strict",
			"insert into tracker_places (path, content) select path, board_place from projects where board_place <> '' order by rowid",
			"alter table projects drop column board_place"),
		// A place in a tracker says of which kind it is, and a board whose token gh holds. An older build would take one
		// of GitHub for a project of YouTrack, so it refuses the records.
		statements("0034_board_of_github"),
		// A person's words for a pull request are a decision of the run. An older build would send its own text over a
		// sending begun with theirs and could not finish it, so it refuses the records.
		statements("0035_wording"),
		// A person accepts a criterion by a press, and a stage may hold its rows to the names of the documents. An
		// older build knows neither, so it would run the verification again without the person's word and could send
		// the work without it: it refuses the records.
		statements("0036_criterion"),
		// When macOS last took a test, so that a refusal from before it is shown no more. An older build does not
		// know it and would show that refusal again, so it refuses the records.
		statements("0038_desktop_shown", "alter table machine add column desktop_shown_at text not null default ''"),
		// A run continued on a newer commit works in a tree of Reel's own whatever its mode. An older build
		// would take it for one in the checkout, so it refuses the records.
		statements("0039_own_tree",
			"alter table runs add column own_tree integer not null default 0 check (own_tree in (0, 1))",
			"create trigger runs_own_tree_identity before update on runs when new.own_tree is not old.own_tree begin select raise(abort, 'written once'); end"),
		// A person chooses the models of a project's stages, and a node takes its executor when its first
		// attempt begins. An older build would run a stage on the model of its route against that choice, so
		// it refuses the records.
		statements("0040_own_models", "alter table projects add column models text not null default ''",
			"drop trigger nodes_identity",
			`create trigger nodes_identity before update on nodes when new.id is not old.id or new.run_id is not old.run_id or new.stage is not old.stage
				or new.inputs is not old.inputs or new.instruction_version is not old.instruction_version or new.max_attempts is not old.max_attempts
				or new.from_node is not old.from_node or new.created_at is not old.created_at
				or old.status <> 'pending' and (new.runtime is not old.runtime or new.provider is not old.provider or new.model is not old.model)
				begin select raise(abort, 'written once'); end`),
		// How each check of an attempt ended, and the time of it, is written with the attempt's result, since it
		// cannot be had later. An older build does not know the records, so it refuses them.
		statements("0042_check_results", checkRecords...),
		// A person leaves a document out of what is sent, which is a decision of the run. An older build would
		// not tell the next stage of it and could send the document after all, so it refuses the records.
		statements("0043_leave_out"),
		// A run may resolve a conflict of the pull request of the run before it. An older build would take
		// it for a run of another class and send it without the commit its branch holds, so it refuses the
		// records. Nothing of them changes.
		statements("0044_conflict"),
		// A person says whether they trust a project, and nothing begins without their yes. Those connected
		// until now have it. An older build would start work without the answer, so it refuses the records.
		statements("0045_trust",
			"alter table projects add column trust text not null default '' check (trust in ('', 'yes', 'no'))",
			"alter table connections add column trust text not null default '' check (trust in ('', 'yes', 'no'))",
			"update projects set trust = 'yes' where disconnected = 0"),
		// A person edits a document in force, which is recorded as a decision. An older build knows no such
		// verdict and would build another commit for the same set, so it refuses the records.
		statements("0046_knowledge_edit"),
	}
}

// sending is who the work of a project is sent as and how far it is taken. A run is pinned to the
// level it began under, so its column is written once, as the other pinned ones are.
var sending = []string{
	"alter table projects add column account text not null default ''",
	"alter table projects add column reach text not null default 'pull_request' check (reach in ('ask', 'commit', 'branch', 'pull_request', 'merge'))",
	"alter table runs add column reach text not null default 'pull_request' check (reach in ('ask', 'commit', 'branch', 'pull_request', 'merge'))",
	"create trigger runs_reach_identity before update on runs when new.reach is not old.reach begin select raise(abort, 'written once'); end",
}

// oneLevel is the level of a project from when the autopilot takes tasks and a manual run asks
// before it merges. A pull request was the default until then, so a project that stands at it and
// has no event of a person's choice becomes a merge; a level a person chose stays. A switch that was on was set when the autopilot took no task
// and merged nothing, so it is turned off once: the person who turns it on again says yes to the
// level. Every change has its event.
var oneLevel = []string{
	event("project.reach", "merge", unchosen),
	"update projects set reach = 'merge' where " + unchosen,
	event("autopilot.switched", "off", "autopilot <> 'off'"),
	"update projects set autopilot = 'off' where autopilot <> 'off'",
}

// unchosen are the projects that stand at the old default with no person having chosen it.
const unchosen = "reach = 'pull_request' and not exists (select 1 from events e where e.project_id = projects.id and e.type = 'project.reach' and e.actor = 'person')"

// event writes what migration 0003 changes about each of the projects into the journal.
func event(kind, reason, projects string) string {
	return `insert into events (project_id, task_id, run_id, node_id, attempt_id, type, actor, reason, version, occurred_at, recorded_at)
		select id, '', '', '', '', '` + kind + `', 'reel', '` + reason + `', 'migration 0003',
			strftime('%Y-%m-%dT%H:%M:%SZ', 'now'), strftime('%Y-%m-%dT%H:%M:%SZ', 'now')
		from projects where ` + projects + " order by rowid"
}

// personalSettings are a person's own limits of a project, those of the machine, which is one row,
// and the branch of a run, written once. A run from before has none and keeps the name Reel gave
// branches then.
var personalSettings = []string{
	"alter table projects add column parallel integer not null default 1 check (parallel between 1 and 64)",
	"alter table projects add column checks_wait integer not null default 30 check (checks_wait between 1 and 1440)",
	"alter table runs add column branch text not null default ''",
	"create trigger runs_branch_identity before update on runs when new.branch is not old.branch begin select raise(abort, 'written once'); end",
	"create table machine (id integer primary key check (id = 1), parallel integer not null check (parallel between 1 and 64)) strict",
	"insert into machine (id, parallel) values (1, 16)",
	"create trigger machine_kept before delete on machine begin select raise(abort, 'nothing is deleted'); end",
	// A change of the team's file, kept whole: a daemon that starts again builds the same commit.
	`create table team_changes (
		id text primary key, project_id text not null references projects (id), branch text not null, base text not null,
		base_branch text not null, level text not null check (level in ('commit', 'branch', 'pull_request', 'merge')),
		keys text not null, created integer not null, content text not null, commit_hash text not null, created_at text not null,
		state text not null check (state in ('sending', 'waiting', 'merged', 'opened', 'pushed', 'kept', 'failed')),
		reason text not null, pull_url text not null, pull_number integer not null, opened_at text not null,
		landed text not null, updated_at text not null) strict`,
	"create unique index one_team_change on team_changes (project_id) where state in ('sending', 'waiting')",
	"create trigger team_changes_kept before delete on team_changes begin select raise(abort, 'nothing is deleted'); end",
	"create trigger team_changes_identity before update on team_changes when new.id is not old.id or new.project_id is not old.project_id or new.branch is not old.branch or new.base is not old.base or new.base_branch is not old.base_branch or new.level is not old.level or new.keys is not old.keys or new.created is not old.created or new.content is not old.content or new.commit_hash is not old.commit_hash or new.created_at is not old.created_at begin select raise(abort, 'written once'); end",
	"create trigger team_changes_finished before update on team_changes when old.state not in ('sending', 'waiting') begin select raise(abort, 'the change has ended'); end",
	"create trigger team_changes_forward before update on team_changes when new.state = 'sending' and old.state <> 'sending' begin select raise(abort, 'a status does not go back'); end",
}

// decisionRecords have a change of the team's table be of a kind: a set of decisions on knowledge
// is sent as a change of the team's file is, and one of each may be under way. What a set is of is
// written once.
var decisionRecords = []string{
	"alter table team_changes add column kind text not null default 'team' check (kind in ('team', 'knowledge'))",
	"alter table team_changes add column files text not null default ''",
	"alter table team_changes add column decisions text not null default ''",
	"drop index one_team_change",
	"create unique index one_team_change on team_changes (project_id, kind) where state in ('sending', 'waiting')",
	"create trigger team_changes_kind_identity before update on team_changes when new.kind is not old.kind or new.files is not old.files or new.decisions is not old.decisions begin select raise(abort, 'written once'); end",
}

// roadmapRecords rebuild the table of changes, since SQLite changes no check: a set of roadmap edits
// is a third kind, sent as the other two are, and what it edits is written once. Every row, the index
// and the guards are there as before.
var roadmapRecords = []string{
	`create table team_changes_new (
		id text primary key, project_id text not null references projects (id), branch text not null, base text not null,
		base_branch text not null, level text not null check (level in ('commit', 'branch', 'pull_request', 'merge')),
		keys text not null, created integer not null, content text not null, commit_hash text not null, created_at text not null,
		state text not null check (state in ('sending', 'waiting', 'merged', 'opened', 'pushed', 'kept', 'failed')),
		reason text not null, pull_url text not null, pull_number integer not null, opened_at text not null,
		landed text not null, updated_at text not null,
		kind text not null default 'team' check (kind in ('team', 'knowledge', 'roadmap')),
		files text not null default '', decisions text not null default '', edits text not null default '') strict`,
	`insert into team_changes_new (id, project_id, branch, base, base_branch, level, keys, created, content, commit_hash, created_at, state,
		reason, pull_url, pull_number, opened_at, landed, updated_at, kind, files, decisions)
		select id, project_id, branch, base, base_branch, level, keys, created, content, commit_hash, created_at, state,
		reason, pull_url, pull_number, opened_at, landed, updated_at, kind, files, decisions from team_changes order by rowid`,
	"drop table team_changes",
	"alter table team_changes_new rename to team_changes",
	"create unique index one_team_change on team_changes (project_id, kind) where state in ('sending', 'waiting')",
	"create trigger team_changes_kept before delete on team_changes begin select raise(abort, 'nothing is deleted'); end",
	"create trigger team_changes_identity before update on team_changes when new.id is not old.id or new.project_id is not old.project_id or new.branch is not old.branch or new.base is not old.base or new.base_branch is not old.base_branch or new.level is not old.level or new.keys is not old.keys or new.created is not old.created or new.content is not old.content or new.commit_hash is not old.commit_hash or new.created_at is not old.created_at begin select raise(abort, 'written once'); end",
	"create trigger team_changes_finished before update on team_changes when old.state not in ('sending', 'waiting') begin select raise(abort, 'the change has ended'); end",
	"create trigger team_changes_forward before update on team_changes when new.state = 'sending' and old.state <> 'sending' begin select raise(abort, 'a status does not go back'); end",
	"create trigger team_changes_kind_identity before update on team_changes when new.kind is not old.kind or new.files is not old.files or new.decisions is not old.decisions or new.edits is not old.edits begin select raise(abort, 'written once'); end",
}

// specRecords rebuild the table of changes as roadmapRecords did: an edit of a specification is a
// fourth kind. Its files are written once, as those of the others are.
var specRecords = changesOf("'team', 'knowledge', 'roadmap', 'spec'")

// changesOf rebuild the table of changes for these kinds, with every row and guard it has since specRecords.
func changesOf(kinds string) []string {
	return []string{
		`create table team_changes_new (
		id text primary key, project_id text not null references projects (id), branch text not null, base text not null,
		base_branch text not null, level text not null check (level in ('commit', 'branch', 'pull_request', 'merge')),
		keys text not null, created integer not null, content text not null, commit_hash text not null, created_at text not null,
		state text not null check (state in ('sending', 'waiting', 'merged', 'opened', 'pushed', 'kept', 'failed')),
		reason text not null, pull_url text not null, pull_number integer not null, opened_at text not null,
		landed text not null, updated_at text not null,
		kind text not null default 'team' check (kind in (` + kinds + `)),
		files text not null default '', decisions text not null default '', edits text not null default '') strict`,
		`insert into team_changes_new (id, project_id, branch, base, base_branch, level, keys, created, content, commit_hash, created_at, state,
		reason, pull_url, pull_number, opened_at, landed, updated_at, kind, files, decisions, edits)
		select id, project_id, branch, base, base_branch, level, keys, created, content, commit_hash, created_at, state,
		reason, pull_url, pull_number, opened_at, landed, updated_at, kind, files, decisions, edits from team_changes order by rowid`,
		"drop table team_changes",
		"alter table team_changes_new rename to team_changes",
		"create unique index one_team_change on team_changes (project_id, kind) where state in ('sending', 'waiting')",
		"create trigger team_changes_kept before delete on team_changes begin select raise(abort, 'nothing is deleted'); end",
		"create trigger team_changes_identity before update on team_changes when new.id is not old.id or new.project_id is not old.project_id or new.branch is not old.branch or new.base is not old.base or new.base_branch is not old.base_branch or new.level is not old.level or new.keys is not old.keys or new.created is not old.created or new.content is not old.content or new.commit_hash is not old.commit_hash or new.created_at is not old.created_at begin select raise(abort, 'written once'); end",
		"create trigger team_changes_finished before update on team_changes when old.state not in ('sending', 'waiting') begin select raise(abort, 'the change has ended'); end",
		"create trigger team_changes_forward before update on team_changes when new.state = 'sending' and old.state <> 'sending' begin select raise(abort, 'a status does not go back'); end",
		"create trigger team_changes_kind_identity before update on team_changes when new.kind is not old.kind or new.files is not old.files or new.decisions is not old.decisions or new.edits is not old.edits begin select raise(abort, 'written once'); end",
	}
}

// noticeRecords are the messages to the person, one of an event on a channel, and what the machine says
// of them. The cursor starts at the end of the journal: nothing of the past is told after an update.
var noticeRecords = []string{
	`create table notices (
		event_seq integer not null, channel text not null check (channel in ('telegram', 'mac')),
		project_id text not null, task_id text not null, run_id text not null, kind text not null,
		state text not null check (state in ('due', 'sending', 'sent', 'failed', 'unknown', 'dropped')), note text not null,
		at text not null, updated_at text not null,
		primary key (event_seq, channel)) strict`,
	"create index notices_by_state on notices (channel, state, event_seq)",
	"create trigger notices_kept before delete on notices begin select raise(abort, 'nothing is deleted'); end",
	"create trigger notices_identity before update on notices when new.event_seq is not old.event_seq or new.channel is not old.channel or new.project_id is not old.project_id or new.task_id is not old.task_id or new.run_id is not old.run_id or new.kind is not old.kind or new.at is not old.at begin select raise(abort, 'written once'); end",
	"create trigger notices_finished before update on notices when old.state not in ('due', 'sending') begin select raise(abort, 'the message has ended'); end",
	// Claimed before it is sent, and never back: one event is one message.
	"create trigger notices_forward before update on notices when new.state = 'due' and old.state <> 'due' or new.state in ('sent', 'failed', 'unknown') and old.state <> 'sending' begin select raise(abort, 'a status does not go back'); end",
	"alter table machine add column notify_mac integer not null default 1 check (notify_mac in (0, 1))",
	"alter table machine add column notify_autopilot integer not null default 1 check (notify_autopilot in (0, 1))",
	"alter table machine add column notify_manual integer not null default 0 check (notify_manual in (0, 1))",
	"alter table machine add column telegram_chat text not null default ''",
	"alter table machine add column telegram_chat_name text not null default ''",
	"alter table machine add column notices_after integer not null default 0",
	"update machine set notices_after = (select coalesce(max(seq), 0) from events)",
}

// findingRecords are the states of the findings of review, only appended. Its constraints are what
// nodes.Finding.Validate refuses.
var findingRecords = []string{
	`create table findings (
		seq integer primary key autoincrement, project_id text not null, task_id text not null,
		run_id text not null, node_id text not null, attempt_id text not null, finding text not null check (finding <> ''),
		severity text not null check (severity in ('P0', 'P1', 'P2', 'P3')),
		status text not null check (status in ('open', 'fixed', 'closed', 'deferred', 'dismissed')),
		place text not null, summary text not null check (summary <> ''), reason text not null, found_by text not null,
		round integer not null, made_by text not null, occurred_at text not null,
		check (status <> 'deferred' or severity in ('P2', 'P3'))) strict`,
	"create index findings_of_task on findings (project_id, task_id, seq)",
	"create trigger findings_kept before delete on findings begin select raise(abort, 'nothing is deleted'); end",
	"create trigger findings_frozen before update on findings begin select raise(abort, 'the record is only appended'); end",
}

// checkRecords are how the checks of the attempts ended, only appended. Its constraints are what
// journal.CheckEnd.Validate refuses, and no more: a row it takes must not fail the result it is written with.
var checkRecords = []string{
	`create table check_results (
		seq integer primary key autoincrement, project_id text not null, task_id text not null,
		run_id text not null, node_id text not null, attempt_id text not null, profile text not null check (profile <> ''),
		check_name text not null, state text not null check (state in ('pass', 'fail', 'blocked', 'incomplete', 'skip', 'left', 'waived')),
		reason text not null, seconds real check (seconds >= 0), source text not null check (source <> ''),
		availability text not null check (availability in ('measured', 'estimated', 'unavailable', 'not_applicable')),
		method_version text not null check (method_version <> ''), occurred_at text not null, recorded_at text not null,
		check ((seconds is not null) = (availability in ('measured', 'estimated')))) strict`,
	"create index check_results_of_run on check_results (run_id, seq)",
	"create trigger check_results_kept before delete on check_results begin select raise(abort, 'nothing is deleted'); end",
	"create trigger check_results_frozen before update on check_results begin select raise(abort, 'the record is only appended'); end",
}

// trackerRecords are what a person allows of a project's tracker, and the issue of a run, written
// once: a repeated send has to give the same commit.
var trackerRecords = []string{
	"alter table projects add column tracker_consent text not null default ''",
	"alter table runs add column issue text not null default ''",
	"create trigger runs_issue_identity before update on runs when new.issue is not old.issue begin select raise(abort, 'written once'); end",
}

// placeRecords are where a person set a project's checks to run, what a check changed that nobody
// has looked at, and the folder Devilbox was last seen to share. Nothing is chosen for any project
// there is: a container is allowed by a person.
var placeRecords = []string{
	"alter table projects add column check_place text not null default '' check (check_place in ('', 'container', 'mac'))",
	"alter table projects add column place_digest text not null default ''",
	"alter table projects add column place_consent text not null default ''",
	"alter table projects add column tampered text not null default ''",
	"alter table machine add column shared_folder text not null default ''",
}

// languageRecords are the languages a person chose for what agents say and for documents, "" for none.
var languageRecords = []string{
	"alter table machine add column spoken_language text not null default ''",
	"alter table machine add column documents_language text not null default ''",
}

func statements(name string, all ...string) db.Migration {
	return db.Migration{Name: name, Run: func(ctx context.Context) error {
		for _, statement := range all {
			if _, err := db.From(ctx).ExecContext(ctx, statement); err != nil {
				return err
			}
		}
		return nil
	}}
}
