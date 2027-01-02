# Roadmap — Reel

Destination: Reel runs its own development instead of Jig in its own repository, on three agent CLIs and
several providers, shows each stage's cost and rounds in its interface as they happen, follows a task
through the team's board and its external review rounds, and compares variants on reference tasks.

## Phase 0 — Discovery

Goal: what the rest rests on is checked, not assumed. Done when: a capability matrix with recorded
fixtures exists for the three CLIs; a corpus of real Jig files passes a round-trip test; two CLIs ran in
parallel in the sandbox; the accepted decisions are ADRs; CI checks every pull request.

- [x] `cli-capabilities` — S1 CLI capabilities — Claude Code, Codex CLI, OpenCode: headless run, event stream, usage, cancel, permissions, an alternative provider, starting without the project's instructions; recorded event streams kept as fixtures for the adapters' contract tests
- [x] `jig-corpus` — S2 Jig corpus — real Jig files (knowledge, specs, tasks, queue) as fixtures, and a round-trip test that loses nothing
- [x] `parallel-sandbox` — S4 Parallel sandbox — two CLIs at once in Seatbelt, each in its own tree, without conflicts or duplicates
- [x] `close-adr-gaps` — Decisions as ADRs — the decisions of `spec.md` written as ADRs in `.ai/knowledge/adr/`
- [x] `ci-checks` — CI — GitHub Actions runs the checks on every pull request, so `agent.git: merge` has a green or red to wait for: plain-Go packages on Linux runners; macOS runners (ten times the minutes) only for the darwin-only adapters, by path filter or on demand

## Phase 1 — Reel runs one task and shows it

Goal: one real task is created and goes through Reel, and the person watches it happen. Done when: a
task created in the "New task" window (with or without the dialog) runs on Claude Code from its brief
through the technical specification to a pull request, the task folder and the queue are valid Jig, and
the web page shows its route, nodes, journal and numbers live.

- [x] `core-model` — Core model — projects (one daemon, many projects), task, route, node, attempt, artifact with envelope, journal, separate statuses, and the data §31.1 of the master document keeps from day one (after: S2 Jig corpus — the model writes Jig's files; after: S1 CLI capabilities — the attempt follows the executor contract)
- [x] `claude-code-executor` — Claude Code executor — the adapter, in Seatbelt, in its own tree (after: Core model — it runs nodes)
- [x] `stage-instructions-t1` — Stage instructions, T1 — versioned default instructions for the T1 route's stages, rewritten from Jig's skills for one-stage agents, and a project's override by file or section (after: Core model — the node records their version)
- [ ] `reel-run-t1` — reel run, route T1 — brief → analysis and plan (technical specification) → implement → verify → consolidate → pull request, on the CLI; the loop that leads a run, recovery after a crash (the raised class in `state` included) and a person's cancel recorded before the process is stopped (after: Claude Code executor — it needs an executor; after: Stage instructions, T1 — the stages need them)
- [x] `observation-screen` — Observation screen — the daemon serves an Inertia/Vue page with a project switcher: the task's route graph, a node's inputs and outputs, the journal, tokens, time and cost, live through Reverb; the project's autopilot switch (off, with stops, without stops), why it is suspended, and the list "decided without you" (after: Core model — it shows the journal)
- [x] `queue-in-reel` — Queue in Reel — tasks with a priority (0–5) in Jig's queue file; while the project's autopilot is on, a free slot (their number is the project's setting) starts the next task by priority in a tree of its own; a run that is ready after an answer goes first; off, the queue starts nothing (after: Core model — it starts runs)
- [x] `new-task-window` — New task window — the brief form (title, what and why, acceptance, class, priority), "create and start" (a manual run in the main checkout, outside the autopilot's limit) and "create into the queue"; a taken checkout sends the task to the queue (after: Observation screen — it is a page of it; after: Queue in Reel — it saves into the queue)
- [x] `agent-dialog` — Dialog with the agent — a terminal in the page (pty in the daemon, xterm.js, its own WebSocket behind the token and origin check); the agent runs with Reel's instructions only and ends the dialog by writing the brief into the form; the terminal is built so that any stage can use it later (after: New task window — it fills that form; after: Claude Code executor — the agent runs in it)
- [x] Node token — a long-lived Claude Code token of the nodes' own in the Keychain, handed to the CLI on a descriptor; the Keychain and other processes' debuggers closed to a node (after: Claude Code executor — it runs on that token)

## Phase 2 — Everything attaching needs

Goal: a project can work in Reel without Jig. Done when: every class's route runs with its gates, review
rounds and verify; knowledge reaches agents and proposals are accepted; the queue is used; recovery and
human control pass M4 and M6.

What Jig already does is ported here, not designed: same behaviour, names and defaults, with Jig's test cases carried
over to Go. An item says what is ported and what is new; the owner sees the differences only. New features come after the
ports.

- [x] `settings` — Settings — one place for a project's settings and the machine's; every key of `jig config keys` decided (read from Jig's file, kept by Reel, later, or not taken), executors and reviewers left out; the table kept in knowledge so no setting is invented twice (after: Queue in Reel — it moves the settings that task changes)
- [x] `port-parity-check` — Parity check of what is built — shipping, the queue, creating a task, worktrees and the task files checked once against Jig's tests: a missed case is added, a difference without a reason is removed, a difference with a reason goes to the owner (after: Settings — it still changes shipping and the queue)
- [x] `port-knowledge` — Knowledge in Reel — port: the project's knowledge resolved by files and stage into the stage brief, and what was read recorded; proposals and their acceptance; new: the page for them
- [x] `port-stage-instructions` — Stage instructions, all classes — port: what Jig's skills tell an agent about how to think and write, for every class's stages; their order, conditions and limits go into the items below as code (after: Knowledge in Reel — the instructions rely on what the brief carries)
- [x] `port-routes-and-gates` — All routes and gates — port: classes T0–T4, lean and hotfix depth, the gate with its questions, its pinned design and its answers; new: the program leads the route, the gate is approved on the page (after: Stage instructions, all classes — the stages need them)
- [x] `port-design-gate` — The design gate and the route of T3 — port: the route, the gate with its questions, the pinned design and its answers, the design read by a fresh agent before it; new: the gate is approved on the page (after: All routes and gates — taken out of it for its size)
- [x] `port-t4-route` — The route of T4 — port: its stages, specification, alternatives and independent review; the gate is the one of T3 (after: The design gate and the route of T3 — taken out of it for its size)
- [x] `agent-sets-class` — The agent sets the class and the criteria — new: the New task form asks for the title, what and why, and the priority; a short first step finds the class with its reason, the analysis writes the acceptance criteria, and the person sees and may correct both (after: All routes and gates — the class picks a route)
- [x] `port-review-rounds` — Review rounds — port: a fresh reviewer, findings by severity, P0/P1 block, receipts pinned to the diff, the limit of two repairs, going in circles noticed (after: All routes and gates — review is a stage of T2 and above)
- [x] `port-verify-and-consolidation` — Verify and consolidation — port: the stack profiles and the checks for the changed files, a test seen red first, the knowledge decision recorded, a task closed after its merge (after: All routes and gates — both are stages of every route)
- [x] `port-queue-order` — Queue order and dependencies — port: reorder by hand, dependencies between tasks, `next` advice with its reasons; new: the page for them
- [x] `control-and-recovery` — Control and recovery — port: pause and resume with what changed meanwhile; new: cancel and retry a node, reconciliation after a crash, an unknown outcome to a person, the intervention journal (M4, M6)
- [x] `notifications` — Notifications — port: which moments are told and how they are worded, Telegram; new: a macOS notification when a gate waits, a stage asks, or an outcome is unknown
- [x] `issue-to-task` — Task from the tracker — an issue given in the New task window fills the form: any tracker, through the MCP server the project's skill names, read only, its comments too; an id with the issue by `task.issue_pattern`, `issue` in `state`, the issue first in the commit and in the pull request's title; several tasks on one issue; a changed issue is shown and changes no brief; the dialog's agent sees the issue (after: New task window — it fills that form; after: Settings — the issue pattern and the branch template are settings)
- [x] `stage-conversations` — Conversation at every stage and gate — "Discuss" at each node in the dialog's terminal: a finished stage, a gate, a running stage; the outcome is an artifact the person confirms, and the stage runs again from it as a new node; the autopilot waits meanwhile (after: Dialog with the agent — it is the same terminal; after: All routes and gates — it is held at gates too; after: Control and recovery — changing a running stage stops it)

## Phase 3 — Reel attaches to itself (MVP)

Goal: Reel is its own development tool. Done when: `reel attach` replaced Jig in this repository without
losing knowledge, specs or tasks; a detached copy passes `jig status`; tasks are filed from this spec in
Reel (M1, M7); the person leads the project by conversation inside Reel.

- [x] `attach-and-detach` — reel attach and detach — remove Jig's machinery by its manifest, ask about edited files; the round-trip test in CI (after: Phase 2 — without it attaching loses features; after: Tools and skills for an agent — it puts them where Jig's skills were)
- [x] `specs-in-reel` — Specs in Reel — port: read specs, file tasks from a roadmap (after: Queue order and dependencies — filed tasks carry their dependencies)
- [x] `specs-file-tasks` — File tasks from a roadmap — a task filed from an item with its priority and dependencies, a merged item checked, the edits sent together as one pull request (after: Specs in Reel — it is done from that page)
- [ ] `agent-tools` — Tools and skills for an agent — an MCP server in Reel and a few short skills: an agent reads everything about the project, files several tasks in one step with their order, starts, pauses and stops, from a session outside Reel; an entry of its own on the socket, the agent named in the journal
- [x] `agent-proposals` — The agent's proposals — what needs the person's press lies ready in "Waiting for you": the draft of an answer, closing a task, cancelling a run; one made for a state that has passed is refused (after: Tools and skills for an agent — it proposes through them)
- [x] `small-fix-run` — Small fix from a conversation — a T0 task that starts at once in a tree of its own, leaves the person's checkout alone and asks for one yes, for sending and for merging after green checks (after: Tools and skills for an agent — it is started through them)
- [x] `spec-by-words` — The spec by words — an idea discussed, the spec and the roadmap edited by the agent, the text shown word for word and sent by a press (after: File tasks from a roadmap — the edits go the same way; after: The agent's proposals — the sending is one of them)
- [x] `project-conversations` — Conversations — a section of the page: a list of sessions and a terminal with the real Claude Code and Reel's tools, "Waiting for you" beside it, links to what it touched; an earlier session can be gone on with (after: Tools and skills for an agent — the agent works through them; after: The agent's proposals — they stand beside the terminal)
- [x] `conversations-live-on` — Conversations live on — a conversation goes on when its page is closed, several run at once, and one cut off by a restart is offered to be resumed (after: Conversations — it changes how they live)
- [x] `all-projects-page` — All projects page — every project on the machine with its running tasks, its queue and what waits for the person; the entry page of the interface (after: Observation screen — it links into each project)
- [x] `stable-and-next-channels` — Stable and next channels — work runs on a stable build, development on next, an explicit switch with no run in progress
- [ ] `stable-comes-from-releases` — Stable comes from releases — a version, a tag and notes for people; stable takes only a release, next goes on taking `main` (after: Stable and next channels — it changes what stable accepts)
- [x] `reel-at-login` — Reel starts at login — a launchd agent runs `reel serve`, with a `PATH` of its own; first what macOS asks of the person is tried on their Mac (after: Stable and next channels — the agent starts the current build)
- [ ] `connect-a-project` — Connect a project — "Connect project" in the interface: pick a folder, Reel does the rest; with Jig, the attach path; without Jig, Reel's own init (`.ai/` skeleton in Jig's format, process file, knowledge populated by an interactive node), one commit (after: reel attach and detach — a folder with Jig goes there; after: All projects page — the button lives there)
- [ ] `plan-a-release` — Reel plans a release — what is merged since the last tag, what else goes in, the number proposed with its reason and decided by the person, the notes written from the real changes; the tag and the merge stay with the person (after: Stable comes from releases — it defines what a release is; before The cutover, which takes the release skill of Jig away)
- [ ] Desktop app — a menu bar app, a native Swift shell around the daemon's page: a WKWebView window entered by a one-time code over the daemon's socket, the menu bar item showing what waits for the person and opening the window, no Dock icon; the daemon registered as a login item through `SMAppService`, so `reel serve` is no longer run by hand; a press on a notification opens the window (after: Stable and next channels — the app starts only the stable daemon; after: All projects page — the window opens on it; after: Notifications — a press leads into the window)
- [x] `REEL-37-model-for-each-stage` — A model for each stage — the page "Flow": a person chooses a provider and a model for every stage and for one stage, for themself and one project, with no commit; the next stage that starts takes it (after: Settings — it is a setting of the person's own)
- [x] `REEL-49-model-for-each-class` — A model for each class — on the page "Flow" a person chooses the model of a stage for one class or for a release, over their choice for every class (after: A model for each stage — it is one more layer of that choice)
- [ ] REEL-50 Default models — Reel's own process names a model for each stage of each class, in place of one model for all (after: A model for each class — the table is laid over the same way)
- [ ] REEL-38 Own instructions of a stage — a person changes what a stage is told, for themself and one project, with no commit (after: A model for each stage — it is the same kind of a person's own choice)
- [ ] REEL-51 History of the choices — a person sees how their models and instructions changed, compares two states and brings one back (after: Own instructions of a stage — the history covers both)
- [ ] REEL-52 Preview and exact repeat — a person sees what a stage will get before it starts, and repeats it with exactly what it had (after: Own instructions of a stage — they are a part of what is shown)
- [ ] REEL-53 Context and rights of a stage — a person sees and narrows what a stage reads and may do
- [ ] `the-cutover` — The cutover — Reel's own repository moves from Jig to Reel (after: A model for each stage — else every stage runs on one model; after: reel attach and detach — the cutover is the attach; after: Stable and next channels — Reel must not replace itself mid-run; after: Stable comes from releases — Reel moves to itself on a released version; after: Reel plans a release — Jig's release skill goes with Jig; after: The spec by words, Small fix from a conversation, Conversations live on — without them the person loses the way they lead the project today)

## Phase 4 — External contour

Goal: a task's life outside Reel is followed too — the team's board, review by colleagues, review requests
addressed to the person. Done when: a pull request sent for review shows its external rounds per reviewer
from the forge; the board's card follows the task by the project's policy and is never moved back unasked;
requests addressed to the person are listed by state and notified; the contour is the profile of a first
team's flow and not its model (M8).

- [x] `external-stage-nodes` — External stage nodes — a route may hold a stage that ends on a signal, not on an executor; waiting is a state with its time counted apart, shown in the route graph (after: Review rounds — external review is the stage's first use; after: Notifications — a waiting person is told)
- [x] `forge-reviews-and-rounds` — Forge reviews and rounds — GitHub adapter: requested reviewers, reviews and the commits after them; external rounds counted per reviewer and per pull request; the three waits measured (after: External stage nodes — it feeds their signals; after: reel run, route T1 — it opens the pull request)
- [x] `board-and-move-policy` — Board adapter and move policy — any tracker, through the MCP server the project's skill names; the project's columns, the mapping from Reel's events to board actions and the policy (forward only, forward alone and back after asking, free) in the process file; a difference between the card and Reel's record goes to the person (after: External stage nodes — the card follows them; after: Task from the tracker — it knows the task's issue and reads the tracker already)
- [x] `review-channel` — Review channel adapter — Slack first; a review request put in the channel, replies and signals as hints, each outbound message shown and sent only after the person's yes (after: Forge reviews and rounds — signals are reconciled against the forge)
- [x] `incoming-review-requests` — Incoming review requests — requests addressed to the person found in the channel and on the forge, each pull request in a state (new, follow-up, waiting for the author, done), notified through macOS (after: Review channel adapter; after: Forge reviews and rounds)
- [x] `review-and-board-screen` — Review and board screen — the page: my cards by board column, my pull requests with rounds and waits, requests addressed to me; the external stages in the task's route graph (after: Board adapter and move policy; after: Incoming review requests)
- [ ] fog: more adapters — Jira, Linear, GitHub Projects, GitLab's boards and reviews (sending the work there is the tasks `gitlab-forge` and `gitlab-merge`), Teams, Telegram; need a second team's board to know what the port lacks

## Phase 5 — Runtimes and providers

Goal: any stage can run on any of the three CLIs and several providers. Done when: a node runs on Codex CLI
and on OpenCode with a local model; a preflight refuses a combination that cannot work.

- [ ] Codex CLI executor — the adapter, in Seatbelt (after: Claude Code executor — it follows the same contract)
- [ ] Choice of the agent in a conversation — the head of every terminal on the page (a talk about the project, a new task, a step, a design at its gate) names the agent, and the person switches it there at any moment; no setting of the project or of Reel, the last choice is what the next conversation begins with. An agent that is not installed or not signed in stands in the list with the reason. The design settles what the new agent is given of what was said so far, since each CLI keeps a memory of its own, and what a switch does while the old one is answering (after: Codex CLI executor — with one agent there is nothing to choose)
- [ ] OpenCode executor — the adapter, with Ollama for local models (after: Claude Code executor — the same contract)
- [ ] Providers — OpenRouter and Ollama profiles, added to the lists of the page "Flow" and described with no file for the person to edit, keys in the Keychain, budgets, the context-window and memory check before a local stage
- [ ] Limits and live executor switch — a provider's limit pauses its work and resumes after the reset; a running task moves to another executor, carrying the interrupted attempt's tree and inputs (after: Providers — it needs a second provider)
- [ ] Instruction variants per executor — a stage instruction chosen by executor or model, with what it changes against the default shown in the UI (after: OpenCode executor — local models need them first)
- [ ] CLI drift guard — contract tests on recorded streams in CI, a version check at daemon start, a regular live smoke run (after: Codex CLI executor; after: OpenCode executor — it guards all three)

## Phase 6 — Forks and multi-review

Goal: variants run side by side and the person picks. Done when: two implementations from one plan on
different executors and two independent reviewers of one diff run and are compared in the UI (M2, M3).

- [ ] Forks — fork from any node at any time; shared reading trees, APFS clones, linked dependencies, port offsets; pick a result; cleanup and a fork limit; answering again a question the autopilot has answered (after: Phase 3 — forks are built through Reel)
- [ ] Multi-review — independent reviewers on one snapshot; findings deduplicated by code snippet, an adversarial verifier for P0/P1, disagreement kept

## Phase 7 — Basic evaluation engine

Goal: every run is evaluated and the numbers can be trusted. Done when: a slow or costly task is found on
the dashboard and followed down to its attempts and evidence; unavailable data shows as unavailable (M5).

- [ ] Evaluators and gates — deterministic evaluators, checkers outside the tree, a verdict as the input of a policy, the evidence store (after: Phase 3 — built through Reel)
- [ ] Dashboards — runs, rounds (internal and external, apart), findings, waiting time, cost of an accepted change, drill-down to an attempt

## Phase 8 — Evaluation engine, extended

Goal: decisions about executors and processes rest on measured experiments. Done when: one experiment
from `research.md` (local vs cloud implementer) ran on reference tasks with several runs per variant.

- [ ] Reference tasks and experiments — frozen tasks with checkers, the experiment registry, several runs per variant, one judge (after: Forks — experiments are forks; after: Evaluators and gates — they need checkers)
- [ ] Review quality and instruction regression — precision and recall on labelled fixtures, stage-instruction regression tests
- [ ] fog: strategy profiles and routing recommendations — need the experiments' data before the question can be stated
- [ ] fog: teams and a shared server — after the first version
- [ ] fog: Jig's epics, releases and pull-request review in Reel — after the MVP

## Phase 9 — Reel for other people

Goal: people other than the owner use Reel, a wider circle at each step. Done when: a colleague gets from a clone to a
first run by the README alone; the repository is open under MIT; three people of a closed circle each led five tasks to a
merge in projects of their own without the owner's help, and the ready program is offered to everybody.

The number is a name, not an order: the first five items come now, beside phase 3; the ready program comes after the cutover.

Now, for those who build from the sources:

- [x] `readme-and-licence` — README and licence — what to install, the build, the first run, the token, where to report a fault, changes by pull request only; `LICENSE` (MIT), the notices of what Reel carries from others; an ADR says that everybody brings access to Claude of their own, for now a subscription
- [x] `open-the-repository` — Open the repository — the audit of 2026-12-26 found no keys, so only what came after it is read again; the other authors' consent to MIT; the owner decides whether the history opens as it is, then opens it; protection of `main` right after (after: README and licence — it is what a stranger reads first)
- [x] `reel-names-its-programs` — Reel names what it lacks — the build and This Mac say which program Reel itself needs is missing or too old (Go, Node, Xcode's tools, git, gh or glab, Claude Code, the token) and how to get it; what a project asks for is `old-programs-are-told-before-a-run`

Before the first work project of a colleague:

- [x] `unproven-work-waits` — Unproven work waits for a person — where Reel ran no check of its own, no run is merged without a person's yes, the autopilot's too, and the page says why
- [x] `tools-in-the-home-folder` — Tools in the home folder — a person lets a project's runs read one version of Node (nvm) and of Python (pyenv) kept there, read only and by name; keys and logins stay closed. Not done: rustup, Maven and Gradle, whose packages lie beside logins
- [x] `REEL-24-what-reel-cannot-carry` — What Reel cannot carry — connecting a project says before the first run what will not work: a forge that is not supported, submodules, LFS, required signatures, no checks, a history too large (after: Connect a project — it is said there)

For the closed circle:

- [ ] `signed-release` — A signed release — a release is a ready program, signed and notarized, its notification program too, for named processors and macOS versions, in Reel's own repository, marked as a trial until the circle is through; Anthropic is asked about the token once Access to Claude is chosen and the documentation of it are there, and a release for everybody waits for the answer (after: Open the repository — people download it there; after: Stable comes from releases — it is what is signed; after: The cutover — strangers get Reel once it has led its own work)
- [ ] `update-by-button` — Update by a button — This Mac shows a new release, downloads it, checks its signature and switches as it does today; a bad release is withdrawn, and a fix goes out the same way (after: A signed release — there is nothing to download before it)
- [x] `report-a-fault` — Report a fault — a button prepares a report (versions, the step, the error; no code, task texts, keys or paths), the person reads and edits it word for word and sends it to GitHub Issues themself (after: Open the repository — anybody can report there)
- [ ] `first-run-guide` — The first run is led — the page leads from an empty Mac to a first finished task: programs, the token, a first project, the first run by hand (after: Reel names what it lacks — it shows that list; after: Connect a project — it is a step of it; after: A signed release — it starts from the download)

Later, and the circle does not wait for it:

- [ ] `REEL-29-claude-access-is-chosen` — Access to Claude is chosen — Reel asks, a subscription or an API key, when Claude is connected; the choice is a setting on This Mac, changed at any time; the secret stays in the Keychain, and Reel never goes over from one to the other by itself

For everybody, once the circle is through:

- [ ] `homebrew-tap` — Homebrew — `brew install` from a tap of Reel's own; Reel goes on updating itself (after: Update by a button, Report a fault, The first run is led — the circle tries Reel with them first)

## Waves

1. S1 CLI capabilities; S2 Jig corpus; S4 Parallel sandbox; Decisions as ADRs; CI
2. Core model
3. Claude Code executor; Observation screen; Stage instructions, T1; Queue in Reel
4. reel run, route T1; New task window
5. Settings; Knowledge in Reel; Queue order and dependencies; Control and recovery; Notifications; Dialog with the agent; Codex CLI executor; OpenCode executor; Providers
6. Parity check of what is built; Stage instructions, all classes; Task from the tracker; Limits and live executor switch; CLI drift guard; Instruction variants per executor
7. All routes and gates
8. Review rounds; Verify and consolidation; Conversation at every stage and gate
9. Tools and skills for an agent; Specs in Reel; Stable and next channels; All projects page; External stage nodes; README and licence; Reel names what it lacks; Unproven work waits for a person; Tools in the home folder
10. reel attach and detach; File tasks from a roadmap; The agent's proposals; Small fix from a conversation; Reel starts at login; Desktop app; Forge reviews and rounds; Board adapter and move policy; Stable comes from releases; Open the repository
11. The spec by words; Conversations; Connect a project; Review channel adapter; Report a fault
12. Conversations live on; Incoming review requests; What Reel cannot carry
13. The cutover; Review and board screen
14. Forks; Multi-review; Evaluators and gates; Dashboards; A signed release
15. Reference tasks and experiments; Review quality and instruction regression; Update by a button; The first run is led
16. Homebrew; Access to Claude is chosen

<!--
Rules (jig-idea §8):
- An item is a finished slice that makes the product noticeably better, never a layer.
- A dependency without a one-line reason is not a dependency.
- A `task-id` appears when the item's task is filed; `[x]` is set when that task is closed.
- `fog:` items are not split or sized; they become real items once the fog lifts.
- No dates, no point estimates: order is the priority.
- `jig spec list` counts checkbox lines only: `[x]` done, a leading backticked task id
  followed by a dash (`—` or `-`) filed, a leading `fog:` fog. Keep waves as a numbered list.
- A wave entry names an item by its title (the text before its first ` — `) or its task id,
  entries separated by `;` — `jig spec plan` reports an entry that names no item or several.
-->
