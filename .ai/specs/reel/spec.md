# Reel — engineering with AI agents, run as code

Summary: Reel is a macOS application for engineers who have outgrown Jig: a Go daemon with a local web
interface that runs each task's route as code — stages that exchange only artifacts, every stage run an
immutable node that can be forked onto another executor, what happens visible live, and a built-in
evaluation engine that checks results and compares executors and processes. Knowledge, specs and tasks
stay in Jig's file format, so a project moves from Jig to Reel without losing its documentation.

Depth: deep — a new product: its boundary with Jig, its architecture and its stack are expensive to get
wrong, and nothing is built yet.

## Idea

The owner, 2026-12-19 to 2026-12-21, in the order the idea took shape (quoted, then translated):

> Если рассмотреть такой подход. Весь обмен между агентами только через артефакты.

(Consider this approach: all exchange between agents goes only through artifacts.)

> Но в данном случае мы уже можем рисовать юай, четко видеть что происходит на каждом шаге, понимать
> круг, видеть сразу затраты и это все в реальном времени

(Then we can draw a UI, see clearly what happens at each step, understand the review round, see costs
at once — all in real time.)

> Можно даже так, запуск задачи, анализ и план, и дальше развилка, два разных реализации и один
> ревьювер, или один реализатор и два разных ревьювера. Или вообще полностью разные процессы. И чтобы
> это можно было запустить в любое время

(Start a task, analysis and plan, then a fork: two implementations and one reviewer, or one implementer
and two reviewers, or entirely different processes — and add a branch at any time.)

> Джиг и риил хоть и разные харнесы, но должны в итоге создавать знания в одном формате. Риил должен
> быть как замена джигу, т.е. его наследник. […] я не хочу жестко привязываться к самому джигу. То есть
> если нам для рила нужна своя база данных, мы можем хранить ID таски или документа в базе данных и все
> мета хранить в базе данных.

(Jig and Reel are different harnesses but must produce knowledge in one format. Reel is Jig's
successor. […] I do not want to be tied to Jig itself: if Reel needs its own database, it keeps the id of
a task or a document there, and all the metadata.)

> подключая reel к проекту, мы делаем deinstall джига. И получается, что документация knowledge весь
> остается, и задачи остаются, спеки остаются, а все скрипты, скиллы джига удаляются.

(Attaching Reel to a project uninstalls Jig: knowledge, tasks and specs stay; Jig's scripts and skills
go.)

Inputs written before this conversation, outside the repository: `jig-harness-engineering.md` (local
models, model routing, the A/B/C/D experiment), `evaluation-engine-idea.md` (2026-12-17) and
`AI-Engineering-Harness-Master.md` (v0.2, 2026-12-21). What this spec took from them is in
`research.md`.

## Goal and problem

- Who is worse off without this, and how: an engineer running development with AI agents through Jig.
  Jig lives inside the agent runtime, so its process is prose the agent may skip; what an agent did and
  why, what a stage cost and how many review rounds it took are reconstructed after the fact from
  transcripts; executors and process variants cannot be compared on the same task; and local or cheaper
  models cannot be routed to stages while strong ones keep the judgement.
- What is true when the work is done: Reel runs its own development instead of Jig, in its own
  repository, on Claude Code, Codex CLI and OpenCode across several providers; every stage's cost and
  rounds are visible in the interface as they happen; executors and process variants are compared on
  frozen reference tasks; and a Jig project can attach Reel without losing its knowledge, specs or
  tasks.

## Stress test

- Hidden assumptions — "this holds only if …":
  - agent CLIs can run headless with a machine-readable event stream, usage and cancellation, and can be
    started without the project's own instructions (phase 0, S1);
  - Jig's files can be read and written round-trip without loss by a second, independent codebase (S2);
  - a framework three weeks old (Laravel for Go) can carry the edges while agents barely know it — held
    only because domain logic stays in plain Go and the framework's docs are in the project's knowledge;
  - a task's success can be decided by a checker outside the agent's tree for enough tasks to make the
    success metric mean something.
- The main trade-off: a successor that shares Jig's data format keeps the way from Jig open, and lets
  Jig's format reach into Reel; held by a versioned format document with samples, and by keeping
  everything Jig does not know in Reel's own database.
- The weakest point: scope. One person builds a daemon, a database, a live UI, a fork tree, three
  runtime adapters, several providers, an evaluation engine and Jig compatibility from scratch.
  Answered by a thin first slice that is already visible in the UI, and by Reel running its own
  development as early as phase 3.
- Failure modes — cause, what breaks, the signal that shows it (an independent failure hunt,
  2026-12-21; the full list of 25 is in `research.md`):
  - scope never converges → no release, Jig decays → phase 3 slips again and again;
  - a CLI's `-p` stream format changes → stages hang or end with no artifact, costs read zero → unknown
    event counts after a CLI update;
  - subscription limits under forks and evals → the owner's own work is blocked → rate-limit events
    cluster during eval runs;
  - cost metrics mislead (subscription has no price, local models look free) → comparisons reward the
    underpriced → rankings flip with accounting changes;
  - "artifacts only" leaks (an agent reads the whole tree) and the cache fingerprint is incomplete →
    reruns of an "identical" node diverge;
  - attaching damages a project (an edited AGENTS.md, merged hooks, teammates still on Jig) → user text
    lost, a colleague's Jig broken → reports after a merge;
  - worktrees multiply (dependencies, ports, orphans) → disk fills, parallel forks collide → "address in
    use", dozens of `git worktree list` entries;
  - checker scripts are rare → "success" falls back to the agent's word → a pass rate near 100%;
  - the external world disagrees with Reel (a card moved by hand, a reaction removed, an expired token, a
    board whose columns differ from the profile) → rounds miscounted, a card in the wrong column → a
    reconcile difference at daemon start;
  - a localhost daemon that starts agents with shell access is reachable from a browser tab → runs
    started by a foreign page → WebSocket connections from foreign origins.
- Other shapes considered, and why this one:
  - Jig extended in place (harness on Jig's core) — rejected: Jig's constraints (one task, one branch;
    route in prose; checks reconstructed from transcripts) would leak into the harness as workarounds.
  - A layer over Jig's TypeScript core — rejected for the same reason, and the core would be pulled
    towards the harness's needs.
  - Two fully independent products with no shared format — rejected: the owner wants a way to grow from
    Jig to Reel without losing documentation.
  - ECC 2.0 (affaan-m/ECC) — a session manager over many agents (TUI, worktrees, budgets, inter-session
    messages), not a process engine: no stages, no artifact exchange, no fork tree, evals fed by hand.
    Studied, partly borrowed (`research.md`).

## Scope and non-goals

- In scope: task routes run as code (classes T0–T4, gates, review rounds, verify, consolidation);
  knowledge resolution and proposals; the queue; specs read and tasks filed from roadmaps; three runtime
  adapters and several providers; forks, competitive implementation and multi-review; a live web UI; an
  evaluation engine (observing Reel's own tasks, and controlled experiments on reference tasks); the
  external contour — a task's steps that happen outside Reel (a team board, review by colleagues, QA),
  tracked through adapters, with external review rounds counted and incoming review requests seen;
  attaching to and detaching from a Jig project.
- Not doing:
  - observing ordinary Jig tasks by reading Jig's database (`jig.db`): its schema would become a contract
    between the products;
  - Linux and Windows, for now;
  - teams and a shared server, in the first version;
  - a workflow marketplace, a visual workflow editor, a distributed runtime, an agent loop of its own,
    RAG, a replacement for Git or an IDE, autonomous rewriting of its own instructions;
  - Jig's epics, releases, review of a colleague's pull request and related repositories, in the first
    version — a project that needs them stays on Jig until Reel has them. Seeing and tracking the review
    requests addressed to the person is in scope (the external contour); doing such a review in Reel is not;
  - a tracker, a chat or a code host of Reel's own: the contour reads and writes the team's existing ones.

## Decisions

Product and the boundary with Jig

- Reel is the way to grow for engineers Jig no longer serves; Jig stays a standalone tool for everyone it
  does serve, in maintenance (fixes and user pain only). No forced migration.
- Reel is written from scratch and shares no code with Jig or Jig UI; Jig UI stays Jig's alone, Reel has
  its own interface. Jig's process ideas (classes, routes, a fresh reviewer, findings that block only at
  P0/P1, consolidation into knowledge) are reused as methodology, not as code.
- What Jig already does is ported, not designed again: the same behaviour, names and defaults, with Jig's test
  cases carried over to Go; the program leads what an agent led by a skill. The owner is shown only the
  differences (2026-12-23) — rejected: a design of its own for every feature Jig has, which made the owner recall
  Jig to judge each one; Reel calling Jig's commands, which would make it a layer over Jig.
- Knowledge, specs, tasks and the queue live in files in Jig's format. Everything Jig does not know —
  nodes, forks, attempts, the journal, metrics, experiments — lives in Reel's database, keyed by the id
  of a task or a document. Reel never removes a field it does not understand from a Jig file.
- The format is described in a versioned document with sample files, owned by Jig; both products test
  against the samples. Reel refuses a project whose format major version it does not know.
- Attaching Reel uninstalls Jig's machinery from the project by its manifest (`.ai/manifest`): scripts,
  skills, hooks, the AGENTS.md section. What a person edited is shown and asked about, never removed
  silently. Data stays. Attaching is a commit, so it is the team's decision. There is no parallel use of
  Jig and Reel on one project — rejected: `jig detach` in Jig itself, because Jig is frozen for new
  features.
- A project is connected from the interface: "Connect project", the person picks the project's folder,
  Reel does the rest. A folder with Jig takes the attach path above. A folder without Jig gets Reel's own
  init: the `.ai/` skeleton in Jig's format (knowledge, queue, tasks), the process file with default
  routes, and knowledge populated by an interactive node that reads the code and proposes documents for
  the person to accept; the result is one commit, as attaching is. The way back works the same, since the
  format is Jig's — rejected: installing Jig first and attaching after, two installers for a tool that is
  removed at once and frozen.
- The way back: finished tasks are always in Jig's format; a task in progress is handed over only at a
  stage boundary, best effort. "Attach → work → detach → `jig status` clean" is a required test in Reel's
  CI.
- Reel does not rely on Jig's metric history (the metrics-db epic is paused with no date); its baseline
  comes from controlled runs inside Reel — rejected: importing Jig history as a precondition.

The model

- The process is a declarative file in the project repository: routes, stages, artifact schemas,
  default executors. A process variant is a different route, so "with or without the process" is an
  experiment over routes.
- Stages exchange only artifacts; code checks each artifact's form. A stage that needs clarification
  writes a questions artifact and stops.
- A node is one logical stage run and is immutable: inputs (artifact fingerprints, base commit),
  parameters, what actually ran (exact model, runtime version, instruction version, tree hash), output
  and events. An attempt is one physical execution inside a node. Retry, rework, replay and resume are
  different operations.
- Forks are possible at any time from any node. The cache is explicit only in the first version: a fork
  reuses its parents' outputs; there are no automatic cache hits — rejected: automatic hits, because the
  fingerprint cannot see everything an agent reads.
- Execution, evaluation and acceptance have separate statuses; a task's result is picked explicitly.
- Artifacts are immutable with a movable pointer to the accepted version, published atomically, with an
  envelope (producer, inputs, digest).
- Recovery: a lock per node and reconciliation after a crash; an unknown outcome goes to a person, never
  to an automatic retry. Control commands are idempotent; every intervention is journalled with actor,
  reason and time. Errors follow one taxonomy (configuration, authentication, provider limit, network,
  timeout, crash, permission, malformed output, missing artifact, validation, cancelled, unknown).
- Every task starts with a brief. "New task" opens a form: title, what and why, acceptance criteria, risk
  class, priority (Jig's 0–5 scale). A "dialog with the agent" switch opens a terminal inside Reel beside
  the form; the conversation ends in the brief, written by the agent into the form, which the person then
  edits by hand. Without the dialog the person fills the form alone. The brief is saved as the task's
  `task.md`; once saved it is immutable — a change is a new version.
- A brief may come from the team's tracker. The person gives an issue (`SRD-1234` or its link); Reel reads
  its summary, description and comments, suggests an id of the issue and a short name, and fills the form.
  The person reads all of it before a start, because other people wrote it: it may hold a secret, or
  instructions meant for the agent. What is saved is the brief: when the issue changes later, Reel says so
  and does not change the brief. The issue in an id is read by Jig's `task.issue_pattern` and written to
  `state` as Jig writes it; the commit and the title of the pull request start with it. Several tasks may
  share an issue. Which tracker it is does not matter to Reel (decided by the owner, 2026-12-23): a skill of the
  project names the MCP server, its reading tools and how an issue maps to the form, a short agent step reads the
  issue through them, and the program checks the answer, whose shape is one for all trackers. Only the named
  tools are open to that agent, and the login is the server's, not Reel's. Replaced: an adapter for YouTrack in
  Reel's code with a token in the Keychain. Rejected: leaving it to a convention and a
  reminder in a hook, as with Jig — the agent may skip it.
- Saving is "create and start" or "create into the queue". The priority goes into Jig's queue file.
  "Create and start" is a manual run in the project's main checkout, one at a time; when the checkout is
  taken, the task goes into the queue.
- A project's autopilot is off, with stops or without stops. While it is on, it takes tasks from the queue,
  each in a tree of its own, as many at a time as the project's setting says
  (adr-20261222-a-project-autopilot-has-two-modes).
- The class in the brief is proposed by the agent in the dialog or set by the person; the analysis stage
  may only raise it, and the route changes with it.
- After the brief, analysis and plan are one stage for T1 whose artifact is the technical specification
  (the input of implementation); for higher classes they are separate stages, as in Jig.
- The terminal is a pseudo-terminal in the daemon and xterm.js in the page, on a WebSocket channel of its
  own (Reverb stays for the journal), behind the daemon's token and origin check. The dialog agent runs
  with Reel's instructions and without the project's agent instructions, like every stage agent.
- Other interactive nodes — a conversation whose output is an artifact (a spec, an answer, a discussed
  design) — use the same terminal.
- The person can talk to an agent at every stage and every gate, in the same terminal:
  - before the start — about the task and its tracker issue; it ends in the filled form;
  - a finished stage — ask why, or ask for another result; it ends in nothing or in remarks, and with remarks
    the stage runs again as a new node beside the old one, so the two can be compared;
  - a gate — discuss, argue, ask for another variant; the person approves with a button or returns the work
    with remarks, and no conversation approves anything by itself;
  - a running stage — ask what is going on, without interrupting it; to change its course the person stops it,
    and a new node starts from the same inputs and what was agreed.
- What goes on from a conversation is its outcome, never the transcript: the agent writes down what was agreed,
  the person edits and confirms it, and it is an artifact among the inputs of the new node. The agent of a
  conversation sees the stage's inputs, output and journal and the code, and changes none of them. The journal
  records when a conversation was held and how it ended; its cost is counted apart from the work. The autopilot
  does not go past a stage that is being discussed. Rejected: typing into a working agent — nobody could tell
  afterwards from which instructions the result came; the price is the work of the stopped attempt.
- An executor is runtime × provider × model, with a budget and an attempt limit. Runtimes: Claude Code,
  Codex CLI and OpenCode, all three required; providers: subscriptions, OpenRouter, Ollama — the more,
  the better. Stage agents run without Jig's instructions; Reel gives them the project's knowledge in
  the stage brief.
- Stage instructions — what Reel tells the agent of each stage (analysis, plan, implement, review,
  verify, consolidate) — are versioned files of the process, next to the routes; the version is recorded
  in the node. They start from Jig's skills, rewritten for an agent that runs one stage rather than a
  coordinator in conversation, so a route in Reel behaves as the same route does in Jig. Reel is
  developed on Jig, so its documentation and its process converge on Jig's as it is written.
- Stage instructions come in three layers: defaults shipped with Reel; a project's override (a whole file
  or a section) in the project's process folder, committed; and a variant per executor or model — a local
  9B model needs a shorter, stricter instruction than Opus. The interface shows what a project changed
  against the default and, when Reel updates its defaults, what changed under an override, never
  overwriting it. Only a person changes instructions and routes: they are the process's control code, and
  an agent's output never changes them; the evaluation engine may propose, a person applies.
- One daemon per machine serves many projects; the interface switches between them, as Jig UI does. The
  scheduler is shared, so a subscription's limit and a local model's single slot are counted across
  projects.
- The interface is built from the prototype canvas "Reel — прототип интерфейса"
  (https://claude.ai/artifact/L8QghCku38VNLT3bhqky24): project overview, tasks and queue, a task's
  observation (and two cockpit-style variants), waiting for you, comparing branches, knowledge, specs,
  executors, process, evaluation, system, review and board. The prototype fixes what each screen does,
  not how it looks: the visual design is made when the interface work starts, and screens the prototype
  lacks (the New task window, the all-projects page) are worked out in their own tasks.
- A provider's limit (a 429, a subscription window) pauses that provider's work instead of failing nodes
  or spending attempts, and resumes after the reset. A running task can be switched to another executor
  live: the interrupted attempt's tree and inputs carry over to a new attempt on another provider, so a
  critical task can be finished on another provider without starting over.
- The daemon notifies the person through macOS notifications when a gate waits, a stage asks a question,
  or an outcome is unknown — unattended runs do not stand still unseen.
- A desktop app, after the page works: a menu bar app with no Dock icon, a native Swift shell (AppKit and
  WKWebView) around the daemon's own page, built, signed and shipped the way the notification program is.
  The page stays the only control, so there is no second interface to keep right. The daemon stays a launchd
  service the app registers as a login item (`SMAppService`); closing the window or quitting the app never
  stops a run. The app enters by a one-time code over the daemon's socket, as `reel open` does, and the
  door's checks are unchanged. App Transport Security needs an exception for `localhost` and its
  subdomains: `NSAllowsLocalNetworking` does not cover `reel.localhost`, and without it the window stays
  blank. It is not part of the cutover: Reel can move to itself from the browser. Rejected: Wails and Tauri,
  which make the daemon and the window one process, while closing the interface must not stop a run;
  Electron, a whole Chromium for one window; a Dock icon, which the owner does not want for an app open all
  day. Checked by a spike on 2026-12-25 (`research.md`).
- Adapters are guarded against CLI drift: contract tests on event streams recorded in phase 0 run in CI;
  the daemon checks each CLI's version at start and warns on a version not yet verified; a live smoke run
  on the real CLIs runs regularly, and what changed between versions is tracked and adapted to.
- A stable and a next channel, as Jig UI has: the daemon that runs work always runs a stable build;
  development happens on next; switching is explicit and only with no run in progress — Reel never
  replaces itself mid-run while it develops itself.
- A task succeeds when its checker passes — acceptance tests kept outside the agent's tree. A task with no
  checker is "not verified", never "succeeded".
- Numbers stay apart: tokens; time, including time waiting for a person; money only for API providers;
  a subscription as limit consumed. Every observation carries unit, source, availability (measured,
  estimated, unavailable, not applicable) and method version; medians and p95, numerator and denominator.
  Evals run only on an API key or with an explicit limit budget.

The external contour (`architecture.md`, ADR `adr-20261221-the-external-contour-is-ports-for-board-channel-and-forge`)

- A route may hold **external stages**: steps done by people or services outside Reel — review of the pull
  request by colleagues, the team board's columns, QA on a staging environment. An external stage is a node
  with no executor: it ends on a signal from the world, not on an agent's output; waiting is a state, not a
  failure, and the time spent waiting is counted apart from work (the numbers rule below).
- The contour is universal. The domain knows three ports — **Board** (the task tracker's card), **Channel**
  (where a request for review is put and answered) and **Forge** (pull requests, reviews, commits) — and
  nothing of one team's tracker, chat or reactions. The first adapters (YouTrack, Slack, GitHub) are the
  owner's team's flow shipped as a profile; Jira, Linear, GitLab, Teams and Telegram come as adapters later.
  The tracker is the exception: Board has one adapter, over the MCP server the project's skill names, so another
  tracker is another skill and no new code (2026-12-23).
  Rejected: the owner's team's flow written into the model — it is one case of a general mechanism.
- What a project's board looks like is the project's process file: the columns, the mapping from Reel's
  events to board actions (task started → a column; pull request opened → a column and a review request;
  fixes pushed after a review → a mark and a reply; landed on staging → a column and an announcement), and
  the **move policy** — forward only; forward alone and back after asking; or free. A move the policy
  forbids is asked about, never made. Rejected: reading a team's convention document as configuration.
- Outbound writes follow the person's rights: a card move the policy allows may go on its own; a message
  under the person's name (a review request, a reply, an announcement) goes only after their yes, shown
  word for word. A token lives in the Keychain; a failed write is a journalled event, never a silent loss.
- An **external review round** is a request for review, then feedback, then fixes pushed. Rounds are counted
  per reviewer and per pull request, from the forge (reviews and commits after them); the channel's signals
  (reactions, replies) are hints and never the only source, because a reaction can be missing or removed.
  Internal review rounds (a fresh agent reviewer, rework within an attempt limit) and external ones are
  counted apart. Waiting is measured at its three points: request → first review, review → fixes pushed,
  fixes → next review.
- **Incoming requests**: Reel finds the review requests addressed to the person — a mention in the channel,
  a requested reviewer on the forge — and shows each pull request in a state: new, follow-up (the author
  fixed after the person's review), waiting for the author, done. It notifies through macOS notifications
  as it does for gates. Doing the review stays outside Reel for now (Set aside).
- The world is read, not trusted: the state of a card and of a pull request is reconciled with the
  adapters at daemon start and on a schedule, and a difference between what Reel recorded and what the
  board shows (a card moved by hand, a token expired) goes to the person.

Platform and stack (`stack.md`, `architecture.md`)

- macOS only — rejected for now: Linux and Windows.
- Go for the core — rejected: TypeScript, because the owner prefers Go; Rust, because Go fits process
  orchestration and I/O and agents write it more reliably. Laravel for Go for the edges, so the code reads
  like the owner's Laravel projects; domain logic in plain Go packages, the framework only in adapters.
  The framework's docs go into the project's knowledge; its version is pinned; development starts on the
  beta.
- Inertia with Vue for the interface, live updates through Reverb — rejected: a separate SPA with a
  generated API contract. A schema remains only for journal events.
- One repository — rejected: separate repositories for the core and the UI, because the API changes on
  both sides at once, they ship together, and Jig has no shared knowledge across repositories.
- The daemon is a launchd service; provider keys are in the Keychain; executors run in a Seatbelt
  sandbox (writes only in their own tree, no push); the daemon checks a token and the request origin.
- Trees: reading nodes share one tree per commit, writing nodes get their own; dependencies are linked,
  trees are APFS clones, ports are offset per node; a fork limit, cleanup after a pick, an orphan check
  at daemon start.

Development

- Reel is developed with Jig until it can develop itself: Jig in this repository → Reel runs one of its
  own tasks → Reel attaches to its own repository instead of Jig (the first real migration) → Reel runs
  its own development.
- The interface shows something from the first slice: observation first, control later — rejected: the
  UI as a phase after the core.
- No epic: a new product that only the owner sees, so every task's pull request goes to `main`;
  revisited at the MVP.
- The repository (`fapost-reel/reel`) starts private, so that it holds working code and not only an idea
  when it opens; it goes public when the free plan's limits bite — Actions minutes (macOS runners count ten
  times) or branch protection, which the free plan gives public repositories only. The licence is chosen
  when it opens. Until then CI keeps macOS minutes for darwin-only code, and `main` is unprotected.

Borrowed from others (details in `research.md`)

- From ECC: multi-dimension review with deduplication by code snippet and an adversarial verifier,
  executor budgets, tool-call risk scoring, merge readiness between worktrees, the shape of an eval
  registry — rejected: free-text messages between agents and costs taken from transcripts.

## Open questions

- How each of Claude Code, Codex CLI and OpenCode exposes its event stream, usage and cancellation, and
  whether each can start without the project's hooks, skills and instruction files — the executor
  contract and the sandbox depend on it (phase 0, S1).
- The threshold at which a stage asks instead of guessing — whether unattended runs stall or ship wrong
  assumptions depends on it.
- How variants are compared under noise: how many runs per variant, and what counts as "better" — the
  experiment phase depends on it.
- Where reference tasks come from and who writes their checkers — the evaluation engine's experiments
  depend on it.
- Whether the process file's mapping (columns, events, policy) is enough for boards that differ from the
  first profile, or the board adapter needs scripting — settled by the second team's board.
- How incoming requests are found when a team has no channel: only through the forge's requested
  reviewers — decided when the first such project attaches.
- What an agent started in an attached project by hand, outside Reel (a plain Claude Code or Codex
  session), knows about the project. Attaching removes Jig's AGENTS.md section and skills, so without an
  answer such an agent sees none of the knowledge, rules or process. Options: Reel leaves nothing and such
  sessions work bare; Reel writes a short pointer to the knowledge into AGENTS.md, with no machinery;
  Reel offers these sessions a CLI or an MCP server to ask for context — what attaching writes into a
  project depends on it.

- What a stopped stage may hand to the node that replaces it (its unfinished tree, or nothing) — the price of
  changing the course of a long stage depends on it; decided in the task that builds the conversations.

## Set aside

- Teams and a shared server — after the first version; the first version is one person on one machine.
- Jig's epics, releases, pull-request review and related repositories in Reel — after the MVP. Doing a
  colleague's pull-request review in Reel waits with them; the contour only shows the request.
- More adapters: Jira, Linear, GitHub Projects, GitLab, Teams, Telegram — after the first three work.
- Importing Jig's metric history — only if the metrics-db epic is ever finished.
- Adaptive model routing and automated adaptation — after enough experiments.
- An OpenTelemetry export — optional, later.
- unexplored: distribution (Homebrew, and a Developer ID with notarization for the desktop app — until then it
  is signed ad hoc for the owner alone) and the licence, chosen when the repository goes public.
- unexplored: the migration guide for Jig users, and what to tell those who stay on Jig.
- unexplored: publications from the experiments' results.

## Assumptions left untested

- The engine observes Reel's own tasks, not Jig's — taken at deep from the owner's "the evaluation engine
  goes into Reel"; tested by the owner reading this spec.
- Laravel for Go reaches a stable 1.0 before the MVP — taken at deep; tested by its release; otherwise
  the framework edges are rewritten at the upgrade.
- Laravel for Go works with SQLite on macOS without cgo trouble — tested by phase 1.
- Agents manage the framework when its docs are in knowledge — tested by the share of review findings in
  adapter code.
- Teams come after the first version — the owner did not answer; tested by the owner.
- An agent of a conversation can explain a stage it did not run from the stage's inputs, output and journal
  alone — taken by the agent when the conversations were planned; tested by the first ones on real tasks.
- A round of external review can be counted from the forge alone (reviews and commits after them) — taken
  at the owner's description of the flow; tested by the first adapter on real pull requests.
- The first profile's flow (board columns, move rule, review request in a channel) is one case of the model
  rather than its shape — taken from the owner's "we build a universal system"; tested by the second
  team's board.
