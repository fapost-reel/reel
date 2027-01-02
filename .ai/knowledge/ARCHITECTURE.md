# Architecture

Reel runs software development with AI coding agents as code, for engineers on macOS who have outgrown
Jig. A task goes through a route of stages; each stage is run by an executor (an agent CLI on a provider
and model); stages exchange only artifacts; every stage run is an immutable node that can be forked onto
another executor; a local web interface shows what happens as it happens; an evaluation engine checks
results and compares executors and processes. A project's knowledge, specs, tasks and queue stay in Jig's
file format (adr-20261221-reel-is-a-separate-successor-of-jig,
adr-20261221-jig-files-are-the-truth-reel-keeps-the-rest).

The plan that builds Reel is the spec `reel` (`.ai/specs/reel/`).

## Built

- **jigformat** (`domain/jigformat`) — lossless reading and one-field edits of Jig's knowledge, specs, task files
  and queue, and the counting of a roadmap as Jig counts it (feature-jigformat). It reads Jig's manifest and refuses an unknown major version.
- **attach** (`domain/attach`) — which files the next commit has when Reel takes Jig's place and when it leaves, and what a person
  is asked first; for a project without Jig, the files that begin its `.ai/` and what an agent may propose for them; and the section `board` of a tracker the person chose
  (adr-20261229-a-tracker-set-up-while-a-folder-is-connected-goes-with-its-commit); and the words for what of Reel's work a folder will not take (`Limit`). It works on the files of a commit and touches nothing; `adapters/project/git` makes the commit on a branch of
  its own, and `reel attach` and `reel detach` in `cmd/reel` show it and ask. Its port `attach.Folder`, which `cmd/reel` makes, serves the page
  "Connect project" too: `adapters/delivery/acts` asks it, and `domain/lead` sends the branch and holds the conversation that reads the folder.
- **The core** (feature-core-model) — plain Go packages; `nodes` depends on the others, never the reverse:
  - **process** (`domain/process`) — a project's process: routes and stages, Reel's default process file and stage
    instructions, a project's override of them, and the versions of both (feature-process-file);
  - **verify** (`domain/verify`) — which project checks and scripts of a gate run, what they came to, what the profiles ask a tree to be given, which version of a program the project asks for and which risk tests are proven, over a
    tree and a runner it is given;
  - **knowledge** (`domain/knowledge`) — which documents a stage is given, their check and the decisions about
    them, as in Jig, and what the program judges and writes in what consolidation left (feature-knowledge);
  - **artifacts** (`domain/artifacts`) — the envelope, the digest, form checks, questions and answers, acceptance criteria, the change with
    its patch, and the search for secrets;
  - **journal** (`domain/journal`) — events, observations and how each check of an attempt ended, a number always with unit, source, availability and method version;
  - **executors** (`domain/executors`) — the executor contract, the error taxonomy, and the one list of the providers and models a person chooses
    from on the page "Flow" (adr-20261231-a-stage-takes-the-persons-model-as-it-starts);
  - **nodes** (`domain/nodes`) — projects, tasks, runs, nodes, attempts, decisions, findings, every move between statuses,
    recovery, and the rules of the autopilot (adr-20261222-a-project-autopilot-has-two-modes);
  - **lead** (`domain/lead`) — carries running runs from node to node, merges, watches the pull requests it does not merge, and takes tasks from the queue while the
    autopilot is on, all in the daemon's process (feature-reel-run);
  - **reach** (`domain/reach`) — the levels of how far Reel takes a run's work, and which one holds;
  - **settings** (`domain/settings`) — the list of Reel's settings and whose each is, the team's file as types, what its
    rules let a run do, and the edit of it (convention-settings-map);
  - **tracker** (`domain/tracker`) — the project's tracker file, the port that reads one issue, the check of what came back, the
    draft of a task made of it and the comparison with a later reading (adr-20261224-an-issue-is-read-by-a-short-step);
  - **hooks** (`domain/hooks`) — the form of `.reel/hooks.yaml`, the project's scripts after a pull request is opened or merged, and the digest of what a
    person allows of it. `domain/lead` runs them on a loop of its own, their records are journal events that `nodes` writes
    (adr-20261225-a-projects-scripts-run-after-a-merge-once-allowed);
  - **notices** (`domain/notices`) — the text of a message to the person, what is cut out of it, and the ports `Telegram` and `Desktop`.
    `nodes` says which events are told and keeps a record of each, `lead` sends them on a loop of its own
    (adr-20261225-reel-tells-the-person-once-through-their-own-bot-and-a-program-of-its-own);
  - **external** (`domain/external`) — the stages of a route that happen outside Reel, the signals that end them, how long each waited, and the rounds of the
    review on the forge. `nodes` begins and ends them after ship, as events of the completed run (adr-20261225-an-external-stage-is-events-after-a-completed-run),
    and `lead` reads the reviews (adr-20261227-review-rounds-are-counted-from-readings-of-the-forge). It holds the team's board too: its description, the port
    `Board` and beside it `Tracker` for one that is asked over HTTP, `Connector` for setting one up on the page, the state of a card out of its
    events and the decision what to do with it. `nodes` says where a card belongs and writes, `lead` reads and moves
    on a loop of its own (adr-20261227-a-program-moves-the-card-and-never-twice,
    adr-20261228-a-trackers-setup-writes-the-board-and-one-adapter-speaks-http,
    adr-20261229-a-board-is-set-up-on-the-page-with-the-token-before-the-text,
    adr-20261230-a-board-of-github-projects-moves-with-the-token-of-gh,
    adr-20261231-a-board-of-gitlab-moves-between-its-lists-with-the-token-of-glab). And the team's channel: its description, the port `Channel` and what became of
    each message out of its events; `nodes` says what is due and writes, `lead` asks, sends on a press and looks for what was lost
    (adr-20261228-the-team-is-told-in-the-persons-name-after-each-yes). And the requests for the person's own review: what a pull request asks of an account. `nodes`
    keeps them as events of the project, `lead` looks for them on the forge and in the channel on a loop of its own
    (adr-20261228-review-requests-are-looked-for-by-name-and-the-forge-goes-first);
  - **builds** (`domain/builds`) — what `builds.json` holds, which build may take over the records (a release, or by a press of its own one of Reel's `main`), which builds are kept and when
    going back is allowed (convention-core-ports);
  - **release** (`domain/release`) — whether a change raises the version the project declares, what a release tag and the change log say, and what a
    project's branch holds since its last release and by which rules it releases (adr-20261226-a-release-is-a-queued-task-whose-notes-reach-the-tip-of-main);
  - **report** (`domain/report`) — the fault report: closed fields, their form, the title, the link and the check of the person's edit
    (adr-20261226-a-fault-is-reported-by-the-persons-own-press);
  - **forge** (`domain/forge`) — the port of the code host: account, remote, pull request, its checks, its reviews, its merge and whether commits have to be signed there.
- **Its adapters** — `adapters/store/sqlite` (records, with the framework's database package and plain SQL; it copies them before a migration,
  puts the copy back when one fails and refuses those of a newer build, convention-core-ports),
  `adapters/store/files` (contents of artifacts and texts of instructions), `adapters/tasks/jig` (task folders
  and the queue, through `jigformat`; it asks git whether the project ignores them, and whether an epic's branch is merged), `adapters/project/git` (a
  project's process, knowledge, specifications and team settings at a commit, and which repository holds it: the person's or Reel's copy of the default
  branch). What the ports promise: convention-core-ports.
- **The daemon and the interface** (adr-20261222-one-door-in-front-of-the-daemon, convention-daemon-and-page):
  - `cmd/reel` — the program, which keeps the last build that served beside the records (`last-good/` of the data folder) and
    says on "This Mac" which build runs and what a stop would cut off, and lists the programs Reel itself uses: whether
    each is there by Reel's own `PATH`, its version as the sandbox finds it; and where the product's adapters are wired: the command `serve`
    (adr-20261222-everything-is-done-on-the-page), `login`, which starts stable when the person logs in, and `mcp`, which an agent's client starts
    (adr-20261226-an-agent-acts-through-reels-tools-on-a-socket-of-its-own); running a task needs macOS, elsewhere the page only shows;
  - `serve --next` is the line *next* beside stable: a data folder marked `next`, no messages, checks closed and in no container, and no project
    that stable has (`nodes.Engine.MayAdd` and `MayDrive`, asked over the other line's socket);
  - on a data folder with `builds.json` `cmd/reel serve` is a parent that runs the current build as a child and puts the previous
    one back when a new one does not start, and on a Mac that follows main also when one falls over (`cmd/reel/fallen.go`), with growing pauses where none works; `reel back` does it
    by a person's word, over the socket or as the parent; the build that runs carries out a switch a person asked for;
  - `adapters/builds/local` — the folder of the builds, `builds.json`, the parent's lock, the child processes and what a follower and its next say to
    each other; no framework;
  - `cmd/reel-build` — `make next`, `make main` and `make stable`: a build of origin's main, of its newest commit that passed the check, or of its newest release, in a clone of its own, for stable its
    checks, and the folder put in place last; `make follow`, the follower: it keeps a next of its own builds on origin's main
    (adr-20261230-a-follower-keeps-next-on-main); `reel-build tag`, which only CI runs, tags the merge that raised `VERSION`.
    It asks GitHub through `adapters/forge/github`, as the account of the clone (convention-settings-map); `tag` asks with the token of its job;
  - `scripts/build-tools` — what `make build`, `next`, `follow` and `stable` run first: it names all a build lacks. The versions asked are stated
    in `go.mod` and the page's `package.json` alone;
  - `VERSION` and `CHANGELOG.md` at the root — the number, which `version.go` embeds, and what each release brings, for people;
  - `adapters/delivery/daemon` — the door, the way in, the socket on which `reel serve` asks for a link, the other line what to keep
    away from and a follower whether its next may stop, the socket of an agent's tools (and `reel mcp --socket` to a conversation's own), start and stop; no framework;
  - `adapters/delivery/acts` — the checks, locks and reading of a run that the page's handlers and an agent's tools share, an
    agent's proposals and the person's press on them (`Propose`, `Take`, `Decline`), the draft of a specification's edits through the
    leader's `SpecDrafts` (draft, standing, send), and the one list and count of what waits for the
    person (`ForPerson`), which the page of all projects, the rail, the `projects` tool and the `waiting` tool read
    (adr-20261226-an-agent-proposes-and-only-a-persons-press-carries-it-out); no framework;
  - `adapters/delivery/tools` — the closed list of an agent's tools and what each does, served on the tools socket; which repository a
    folder is of, it gets from `cmd/reel`. `adapters/delivery/tools/mcp` is the Model Context Protocol server of `reel mcp`
    (adr-20261226-an-agent-acts-through-reels-tools-on-a-socket-of-its-own);
  - `adapters/desktop/macos` — the system's window that chooses a project's folder, for the interface's `Folders`, and Reel's notifications, shown by
    `Reel.app`, a small Swift program that `make build` compiles into `reel`; macOS only;
  - `adapters/desktop/launchd` — the launchd agent that starts stable when the person logs in: its file, the copy of the program it
    runs, the record of its starts and their log, outside the data folder; `cmd/reel` alone gives it the home and `launchctl`
    (`reel login`, `reel serve --at-login`, the row on "This Mac");
  - `adapters/channel/telegram` — messages through the person's own bot; `adapters/channel/slack` — the team's channel, as the person themself;
    `adapters/channel/once` — the one request these two and `adapters/board/httpapi` make, which tells whether it may have arrived;
  - `adapters/board/mcp` — the team's board, through the server of its tracker that a person allowed, in the sandbox and with no agent;
    `adapters/board/httpapi` — the same over the HTTP API of any tracker, by the requests the project wrote down, in Reel's own process and by `once` too;
    `adapters/board/youtrack` — the setup of a board there: what is read of a YouTrack, a project made in it and the section that `httpapi` works by. It asks
    through `httpapi`, so both keep one distance, and moves no card; `adapters/board/githubprojects` — the same for GitHub Projects. It also says with which sections the token
    of `gh` may go, and `cmd/reel` gives `httpapi` both: that, and `adapters/forge/github`, which reads the token; `adapters/board/gitlabboards` — the same for the boards of a project in GitLab, with the token of
    `glab` from `adapters/forge/gitlab`. It makes no board, and asks the server whose the token is;
  - `adapters/delivery/laravel` — the framework application: pages, actions, Reverb and the Vue interface; `live`
    tells the pages of new events. It shows all projects on one page (feature-all-projects-page) and runs (feature-run-list), adds and disconnects projects (feature-disconnect-a-project), creates tasks (feature-new-task-page), starts, answers,
    repeats and cancels runs, moves the autopilot's switch, lays out an agent's proposals on the page of
    what they are about (`handlers/proposals`, pressed through `handlers/waiting`), holds conversations (`handlers/conversations`), shows and arranges the queue (feature-queue-page), takes a person's
    decisions on knowledge and their edits of what is in force (feature-knowledge-page), shows the specifications with their roadmaps (feature-specs-page) and the reviews with the team's board (feature-reviews-and-board-page), and has the settings of a project and of the machine;
  - `cmd/reel-demo` — for development: runs of a fake executor in a data directory of its own.
- **Where a node works** (`domain/workspace`) — the ports of the sandbox, of the programs it finds, of the trees and of the containers, with their adapters
  `adapters/sandbox/seatbelt` and `adapters/trees/apfs`, macOS only (feature-seatbelt-sandbox), and `adapters/container/docker`,
  which runs a project's checks in its Devilbox container (adr-20261225-checks-run-in-the-container-a-person-allowed). The set of
  projects git is held off lies there too, and whoever starts git asks it. Two starts there have no
  limits: the port `Scripts`, for a script a person allowed, and the sandbox's `StartDocker`, for Docker's client alone.
  `adapters/hometools` finds the versions of tools in the person's home folder that they may let a project's runs read.
- **Claude Code** (`adapters/runtime/claude-code`) — the first runtime: one attempt in the sandbox, from the inputs to
  an artifact, events, usage and an outcome. It knows the sandbox as a port only, so its tests on recorded streams run
  on Linux too. Its raw stream, cleared of known secrets, is kept in Reel's data directory and is no artifact, as are
  the records of green runs of the checks. It runs
  the project's checks and its scripts at the gates too, for ship and for the knowledge stage of a resolving run through the port `Gates`
  (adr-20261224-the-projects-scripts-guard-three-gates), and the short step that reads an issue, outside any run. An
  agent runs on a token of its own, read through the secrets port when an attempt starts, never on the person's login
  (adr-20261222-a-node-runs-on-a-token-of-its-own). It also asks a program for its version as a check would find it, whether
  Claude Code is installed or not.
- **Conversations** (adr-20261224-one-terminal-is-one-socket-and-one-agent) — a person talks with an agent in a terminal on the
  page: the port `Talker` (`domain/executors`), which Claude Code fills; `domain/lead` gives the agent a copy of the project and
  cleans up; `adapters/delivery/laravel/terminal` is the ticket and the WebSocket. One is the dialog about a new task, no node:
  no task exists yet. Others are about a step of a run or a gate (adr-20261225-a-person-talks-about-a-step-and-the-stage-runs-again,
  feature-stage-conversations). A conversation about a project (`lead.Converse`, the page's section Conversations,
  `handlers/conversations`) acts through Reel's tools on a socket of its own that `cmd/reel` opens behind
  `tools.Handler.Bound` through the port `lead.ToolSockets`, bound to its project and name; any terminal takes a pasted image
  into its own state directory (adr-20261226-a-project-conversation-acts-through-a-socket-of-its-own). A conversation about a
  project is held by the daemon (`terminal.live`, with its replay in memory) and its page only attaches: up to three live, it
  ends on a press, the agent's exit, its limits or the daemon's stop, and one cut off by a killed daemon is offered to be
  continued, never resumed by itself (adr-20261226-a-project-conversation-lives-in-the-daemon).
- **Ship** (`adapters/runtime/ship`, `adapters/forge`) — the last stage that Reel carries out, to GitHub or a GitLab
  (adr-20261224-reel-asks-a-gitlab-itself-with-the-token-glab-holds): Reel builds the commit from the
  artifacts and takes it as far as the level says (adr-20261222-reel-ships-the-work-itself,
  adr-20261223-a-project-has-one-level-and-the-mode-says-who-asks). `domain/lead`
  merges after the run, and has a branch that fell behind brought up to date first
  (adr-20261223-a-merge-follows-the-latest-checks-on-an-up-to-date-branch). The same adapter fetches the default branch into Reel's copy for the runs of the autopilot
  (adr-20261223-an-autopilot-run-starts-from-a-copy-of-main-that-reel-keeps), and sends a person's change of the team's
  file (adr-20261223-the-teams-settings-stand-in-jigs-file-and-a-persons-own-in-reel) or a set of their decisions on knowledge
  (adr-20261224-decisions-on-knowledge-travel-as-the-teams-file-does), an edit of a document in force among them
  (adr-20270102-a-person-edits-knowledge-in-force-on-its-page) or a set of their roadmap edits
  (adr-20261226-roadmap-edits-travel-as-decisions-on-knowledge-do) or a set of an agent's edits of a specification that the person pressed
  (adr-20261226-a-specification-is-edited-by-an-agents-draft-and-a-persons-press) or the section `board` a person set up
  (adr-20261229-a-board-is-set-up-on-the-page-with-the-token-before-the-text), and reads a change from its patch
  for the receipt of a review. It also puts the knowledge of a consolidation together for judging and writes the
  finished documents into the run's tree, in a manual run the person's checkout (feature-knowledge).
- **Secrets** (`domain/secrets`) — the port that gives a secret the person saved, and its adapter
  `adapters/secrets/keychain`, macOS only, through `/usr/bin/security`. The token of the nodes
  is saved by the person and only read. The tokens of the Telegram bot, of Slack and of trackers, one for each address, they type on the page, and Reel writes
  them through the port `Keeper`. The token of `gh`, which the forge asks for and keeps nowhere, serves a board of GitHub Projects too, and that of `glab` a board of GitLab.
- **Recorded runtime streams** (`adapters/runtime/<name>/testdata`, recorder in `adapters/runtime/testdata/tools`)
  — what Claude Code, Codex CLI and OpenCode really send, for the adapters' contract tests, and the matrix of
  what each can do (feature-cli-capabilities). The adapters of Codex CLI and OpenCode are not built.
- **Git in a person's folder** (`internal/foldergit`) — for every adapter that asks git about such a folder outside the sandbox: finds
  the repository by its files and gives git a stand-in for its shared folder, so the folder's own settings are never read (RULES.md).
- **The form of a patch** (`internal/gitpatch`) — one place for the adapter that writes down a run's change, the one that puts it into another
  tree and the one that tells a conflict of a pull request (`adapters/runtime/ship`), so that a patch can be compared byte for byte.
- **Which tests run when** — tests only, nothing of the program: `internal/verifymap` also holds `docs/` to the code (convention-documentation-follows-the-code); `.ai/verify/go.map`, held to the packages by
  `internal/verifymap`, for a short check; `make mac` for those of the heavy tests that a change reaches and CI cannot check, and whole a heavy package whose own file changed, chosen by `scripts/mac-passed`, which also keeps what they passed on;
  `scripts/in-turn`, which every check on a Mac goes through, one at a time in a checkout and on its share of the processor, held by `internal/turn`; `internal/prepared` copies a repository that a test package built once (convention-checks-on-this-mac, convention-continuous-integration);
  `domain/jigformat/jigtest` holds the one copy of Jig that tests run or install (feature-jigformat).
- **Sandbox experiment** (`spikes/parallel-sandbox`) — a Seatbelt profile, a proxy with a host list and a run of
  two real CLIs at once, as evidence for the sandbox adapter (feature-seatbelt-sandbox). It is not the adapter,
  and its tests run by hand on macOS, not in CI. `spikes/` holds such experiments; no product code uses them.

## Intended — not built yet

### Domains

Plain Go packages under `domain/<module>/`; none imports the framework
(adr-20261221-the-core-is-go-with-laravel-for-go-at-the-edges).

- **process** — still to come: a variant of an instruction per executor or model.
- **nodes** — still to come: forks and picks
  (adr-20261221-stages-exchange-only-artifacts-and-runs-are-immutable-nodes).
- **artifacts** — still to come: the pointer to the accepted version.
- **executors** — still to come: budgets, provider limits and the live executor switch
  (adr-20261221-an-executor-is-runtime-provider-and-model).
- **workspace** — still to come: one shared reading tree per commit, port offsets and the fork limit
  (adr-20261221-macos-only-with-a-launchd-daemon).
- **evaluation** — checkers, evaluators, verdicts, evidence, reference tasks and experiments.
- **external** — still to come: stages that end by the board or the channel
  (adr-20261221-the-external-contour-is-ports-for-board-channel-and-forge).

### Ports and adapters

Adapters live under `adapters/<port>/<name>/`.

| Port | Adapters |
|---|---|
| runtime | claude-code, ship (Reel itself), codex, opencode, script |
| provider | subscriptions, openrouter, ollama |
| forge | github (its API, the token from `gh`): pull requests, checks, reviews, merge; gitlab (its API, the token from `glab`): merge requests, pipelines, merge; the address of `origin` chooses. Later the reviews of GitLab |
| board | mcp: any tracker with a server of the Model Context Protocol on stdio; httpapi: any tracker that reads and moves a card by one request each, with a token of the person's, typed or held by `gh` or `glab`. The setup on the page: youtrack, githubprojects, gitlabboards |
| channel | telegram: messages to the person themself; slack: the team's channel |
| sandbox | seatbelt |
| trees | apfs |
| containers | docker |
| desktop | macos: the window that chooses a folder, notifications; launchd: starting at login |
| secrets | keychain |
| store | sqlite, files |
| tasks | jig |
| project | git |
| delivery | daemon: the door and the sockets; laravel: Inertia pages, Reverb, later queue workers; acts: the actions the page and the tools share; tools and tools/mcp: an agent's way in |

The Laravel for Go application — its bootstrap, routes, handlers and the Vue pages — follows the framework's own
skeleton. It is a delivery adapter and gets everything it works with from `cmd/reel`.

### Boundaries and dependency direction

- `domain/*` depends only on the Go standard library and on other domain packages; it defines the ports
  as Go interfaces.
- `adapters/*` depend on `domain/*` and on their outside world (a CLI, the Keychain, SQLite, the
  framework).
- `cmd/reel` depends on both and is the only place that wires them for the product; `cmd/reel-demo` wires what its fake
  runs need, and `cmd/reel-build` what places a build.
- The interface (Inertia + Vue) receives server props and journal events; it never owns state
  (adr-20261221-one-repository-with-an-inertia-vue-interface). The exceptions are the unsent draft of a new task
  (feature-new-task-page), the marks on knowledge that are not sent yet and the edited text of a document in force (feature-knowledge-page), the answers on a folder's
  proposed documents until "Connect" (lost with the page), the choices of a board's setup until "Send and allow", or until "Connect" for a folder (lost with the
  page), the values of the team's settings that are changed and not sent yet (lost with the page), the rules and the first commit chosen for a release until its press (lost with the page), the roadmap edits chosen and not sent yet
  (feature-specs-page), the edited text of an agreement that is not confirmed yet, with the ticks of what it takes back (feature-stage-conversations) and the title and text of a pull request that are being written and not saved yet, with the documents ticked to be left out and the words and the cause of a "Send back" (`SendPreview.vue`), the edited text of a
  fault report (adr-20261226-a-fault-is-reported-by-the-persons-own-press), which the browser tab keeps,
  and how a person likes to look at a page: the theme, the view of a run's route (adr-20261227-a-run-is-read-in-tabs-and-decided-on-one), the queue
  as a board or a list with its folded columns, the view of a conversation's terminal, and the tab of the knowledge page, which the browser keeps.

### Runtime flows

1. **A task runs.** The person starts a task on the page or has an agent start it through Reel's tools, or the autopilot takes it from the queue → the process gives its route,
   for a task with no class the one stage that judges it, after which another run follows the class → for each stage, nodes builds a node from its parents' artifacts → executors starts an attempt in a
   workspace tree inside the sandbox, with the stage instructions and the project's knowledge in the stage
   request
   → the artifact is checked and published → the journal records every step and the interface shows it
   live → ship takes the work as far as the level says, and a merge follows the run. On the routes of T3 and T4 the run stops at its design, at T4 with the specification and the alternatives, for a yes before anything is changed
   (adr-20261224-a-design-waits-for-a-yes-to-the-text-that-was-shown). A stop is told to the
   person by macOS and, when they set up a bot, by Telegram.
2. **A fork.** From any node the person forks onto another executor or route → the new node reuses its
   parents' outputs → both branches run side by side → the person picks a result → the other trees are
   cleaned up.
3. **Attach.** `reel attach`, or the page "Connect project", reads Jig's manifest, asks about edited files and makes a commit on the branch `reel/attach` that
   removes Jig's machinery, puts Reel's skill and tools there and keeps knowledge, specs, tasks and the queue. It holds once it is
   merged. `reel detach` does the same the other way, from the project's history, and leaves a valid Jig project. On the page a project
   that never had Jig is connected too: once the person said that they trust the project (adr-20270101-a-person-says-once-whether-they-trust-a-project) an agent may read it and propose the shared documents, and the commit takes those a person accepted. A board of a tracker can be set up there too, and goes with the same commit; its moves are allowed after the merge
   (adr-20261229-a-tracker-set-up-while-a-folder-is-connected-goes-with-its-commit).
   Until the merge one press takes the connection back, there and here (adr-20261228-a-connection-is-taken-back-by-one-press).

## System-wide constraints and invariants

See `RULES.md`. The ones that shape everything: Jig's files are never damaged
(adr-20261221-jig-files-are-the-truth-reel-keeps-the-rest); stages see only their stage request
(adr-20261221-stages-exchange-only-artifacts-and-runs-are-immutable-nodes); success comes only from a
checker (adr-20261221-success-is-a-checker-and-numbers-stay-apart); the domain imports no framework
(adr-20261221-the-core-is-go-with-laravel-for-go-at-the-edges).
