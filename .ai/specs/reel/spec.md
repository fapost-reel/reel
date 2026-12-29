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

The owner, 2026-12-25, on leading a project from an agent's session:

> рил сможет как джиг создавать задачи и обновлять спеки в ходе обсуждения? […] В риле все меняется, я сейчас
> боюсь потерять гибкость и управляемость

(Will Reel create tasks and update specs in the course of a discussion, as Jig does? Everything changes in Reel,
and I am afraid of losing flexibility and control.)

> я хочу сделать систему так, чтобы из рила выходить в крайних случаях. Скилы и тулы это как страховка на
> переходный период. Возможно есть смысл сделать работу в терминале в риле как отдельным окном, со списком
> сессий, полное подобие текущих агентов, и перенаправлять оттуда на нужную задачу или спеку

(I want to leave Reel only in extreme cases. The skills and tools are insurance for the transition. Perhaps the
work in a terminal should be a window of its own in Reel, with a list of sessions, just like today's agents, and
lead from there to the task or the spec.)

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
- Leading a project by conversation has failure modes of its own (an independent failure hunt, 2026-12-25; the full
  list is in `research.md`):
  - an agent outside Reel with a shell acts as the person → an approval nobody made → the journal says "person" at a
    time nobody was at the page;
  - text written by others (an issue, a finding) steers an agent that may file tasks → the autopilot merges work
    nobody asked for → a merged pull request whose brief matches no conversation;
  - conversations and runs spend one subscription → talking about the work stalls it → limit events across
    unrelated runs;
  - the agent's proposals pile up → the press stops being a review → seconds between presses, stale drafts sent.
- Reaching other people has failure modes of its own (an independent failure hunt, 2026-12-26; the full list is in
  `research.md`):
  - a project without checks Reel knows → only the agent's word stands before a merge → a verification that names no check
    run by Reel, then a broken `main`;
  - the person's tools live in the home folder, closed to the sandbox → runs fail after the tokens are spent → "not
    found in $PATH";
  - every Mac, toolchain and forge is a case of its own and one person answers → Reel stops growing → a report that needs
    three questions back, a circle member with no run for a week;
  - a bad release works for a day → there is no way back over work done → people wait for the next release;
  - Claude Code changes how it takes the token → every person stops on one day → 401 on fresh tokens after its update.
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
- Proposed on 2026-12-27, for the design of the roadmap's "Providers" to confirm or change: **what a provider is
  stands in a YAML file, as the process does**. Today `process.yaml` only names one (`runtime`, `provider`, `model`),
  and the adapter takes nothing but `claude-code` with `subscription`. A description holds the address, where the key
  comes from, the runtimes that can work with it, and its models with the size of the context and the price:

  ```yaml
  schema: 1
  providers:
    openrouter:
      url: https://openrouter.ai/api/v1
      key: keychain              # never the key itself
      runtimes: [opencode]
      models:
        some-model: {context: 200000, price: {in: 1.0, out: 5.0}}
    ollama:
      url: http://localhost:11434
      key: none
      runtimes: [opencode]
  ```

  The names, numbers and runtimes above only show the form. Reel ships a list of its own, and a person adds providers
  and models on their Mac. A repository only names a provider, in `.reel/process.yaml`, and never describes one: an
  address taken from a repository could send the person's key to a stranger's server. A name this Mac does not know is
  refused before the run, with what to add. The preflight, the budgets and the choice of the agent in a conversation
  read the same list. Open: the unit of the price and how it is kept current, where a price is unknown, and whether the
  person's part is edited in the file, on the page or both.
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

Leading a project by conversation (decided with the owner, 2026-12-25)

- The person leads the whole project by free conversation, and the program leads the stages, the gates and the merges.
  Before the cutover these work by words, as they do with Jig today: file several tasks at once; edit the spec and the
  roadmap; change priorities and dependencies and close what is not needed; start the next task or a named one; ask
  what goes on, why it takes long and what to expect; answer a run's question and decide; discuss an idea before it is
  a task; stop, put off, change the mode. Releases, the review of a colleague's pull request and handing tasks to
  colleagues may come later. After the cutover a colleague needs Reel too, since Jig and Reel never run on one project.
- The main place is **Conversations**, a section of Reel's page: a list of sessions, and a terminal with the real
  Claude Code, later Codex. Several run at once; one goes on when its page is closed and can be returned to. After a
  restart of the daemon it can be resumed, but does not go on by itself. Links lead from it to the task, the spec or
  the gate it touched. Rejected: a chat of Reel's own instead of the CLI; a full copy of an agent's application (its
  side panels, answers from the phone), a race with somebody else's product.
- The agent works through **Reel's tools**, an MCP server in the `reel` binary, and a few short skills that say which
  tool to take and do not teach the process. The same ones serve an ordinary Claude Code or Codex session outside
  Reel, which is the insurance for the transition and not the main place. Attaching puts the skills and the connection
  into the project where Jig's skills were, committed. Rejected: commands in a terminal, because rights are hard to
  divide by action and the skills would have to teach commands again; both at once, two ways to keep right — commands
  may come when a script needs them.
- The tools go through the same checks as the page's buttons. They enter through the daemon's local socket by an entry
  of their own, narrower than the one that opens the page: it gives no way in to the page. The journal names the agent
  and its conversation as the actor, never the person.
- Rights follow the price of a mistake:
  - **the agent alone**: reads everything (the queue, runs, the spec, costs, why something stands); files tasks, edits
    those not started, changes priorities and dependencies; starts a task; pauses a run and resumes one, unless the
    person paused it; stops a stage; prepares edits of the spec;
  - **only by the person's press on Reel's page**: approving a gate, the answer to a run's question, sending the
    spec's edits, closing a task, cancelling a run, sending and merging a run, switching the autopilot on;
  - **closed to the agent**: raising the project's level, waiving a review finding, allowing the project's scripts,
    ports and tracker, keys and accounts.
  Rejected: approving by words in the chat, because Reel cannot tell them from the agent's own; a confirmation in the
  window of the agent's client, no longer needed once the page stands beside the conversation. An agent outside Reel
  gives a link to the page.
- Several tasks are filed in one step with their priorities and dependencies, so the autopilot never takes the first
  before the rest is known. That a task filed by the agent may reach `main` under the autopilot without the person
  reading it is accepted: switching the autopilot on is the yes.
- A live list **Waiting for you** stands beside the terminal, one for all conversations: runs' questions, gates, and
  what the agent proposes, ready for a press. The person may answer in the list, or think the answer over with the
  agent, who writes a draft; the person edits and sends it. A proposal made for a state that has passed is refused.
  What matters (a gate) stands apart from small things. Reel follows the runs, not the agent. Rejected: the agent
  sends an answer by the person's words — one misunderstood shows only in the result.
- The agent of a conversation reads the code and never changes it; code changes by a task alone. A small fix becomes a
  T0 task that starts at once in a tree of its own, leaves the person's checkout alone, and asks for one yes: to the
  change, for sending it and merging it after green checks. It never slips into the queue unasked. This changes, for
  such a run, the two questions of adr-20261223-a-project-has-one-level-and-the-mode-says-who-asks. Rejected: merging
  without the person, who would see the change only in `main`; the way of today, which needs a clean and free
  checkout and two presses, so that small things would be edited past Reel. An agent outside Reel edits files as it
  likes; the skill advises a task.
- The cutover waits for all of this, Conversations included. Rejected: moving after the tools, the proposals and the
  spec by words alone — the person would get used to sitting in somebody else's application.
- These accepted decisions change with the tasks that build it, each at its own gate, and stand until then:
  adr-20261222-everything-is-done-on-the-page (an agent's tool starts a run),
  adr-20261222-one-door-in-front-of-the-daemon (a second entry on the socket),
  adr-20261224-one-terminal-is-one-socket-and-one-agent (a conversation outlives its page and ends in no single
  artifact), adr-20261223-a-project-has-one-level-and-the-mode-says-who-asks (one yes for a small fix).

Reel for other people (decided with the owner, 2026-12-25 and 2026-12-26)

- Reel reaches people in three steps: those who build it from the sources, now; a closed circle of three to five
  engineers on Macs, after the cutover, with a ready program; everybody, with the same program, once the circle works
  without the owner's help. Rejected: the ready program for everybody at once — the first faults in full view and one
  person to answer; colleagues only — nobody would learn whether Reel works on a stranger's project.
- Colleagues develop Reel first; it moves onto work projects gradually, one at a time.
- The code opens at the first step, once the README is written and the other authors agree, and does not wait for the
  circle: open code is read and built, a ready program is promised (the owner, 2026-12-26; before that it was the
  third step). It opens under MIT, as Jig and Jig UI are. Rejected: FSL, which keeps a business open; AGPL, which many
  companies forbid; closed code, which asks for trust in a program that starts agents. This replaces "public when the
  free plan's limits bite".
- Everybody brings access to Claude of their own, on their own Mac, with the unmodified Claude Code: Reel is a harness over
  agents, and how that access is paid for is the person's choice. For now Reel takes a subscription only; later it asks,
  a subscription or an API key, when Claude is connected, and the choice can be changed at any time (the owner, 2026-12-26).
  Rejected: an API key for everybody but the owner, as adr-20261222-a-node-runs-on-a-token-of-its-own has it — paying for
  each task would turn people away. Keys of other providers stay in phase 5.
- Reel sends nothing out about its use. A fault is reported by a button: the person reads the report and sends it.
  Rejected: automatic crash reports — a server, rules for keeping data, and less trust.
- Releases lie in the same repository, marked as a trial until the circle is through: anybody can download one, and the
  README offers it to nobody before that. Rejected: a second repository for releases — needed only while the code is
  closed.
- An Apple Developer account (99 USD a year, in the owner's legal name, opened by the owner only) is needed for the
  closed circle and not before. Rejected: an unsigned program — people would have to go around their Mac's protection.
- No epic: each step gives people something by itself.
- These accepted decisions change with the tasks that build it, each at its own gate, and stand until then:
  adr-20261222-a-node-runs-on-a-token-of-its-own (whose token), adr-20261222-reel-is-developed-with-jig-until-it-develops-itself
  (when the repository opens, the licence), adr-20261225-stable-and-next-are-two-lines-and-a-parent-switches-the-builds
  (Reel downloads a release), adr-20261223-a-project-has-one-level-and-the-mode-says-who-asks (work without checks waits).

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
  A second one asks a tracker over its own HTTP API, by requests the project writes down, so that needs no new code
  either (adr-20261228-a-trackers-setup-writes-the-board-and-one-adapter-speaks-http).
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
  its own development. The move does not wait for Codex CLI and OpenCode: Reel leads itself on Claude Code, and they
  join when phase 5 brings them (the owner, 2026-12-26).
- The interface shows something from the first slice: observation first, control later — rejected: the
  UI as a phase after the core.
- No epic: a new product that only the owner saw, so every task's pull request goes to `main`;
  revisited at the MVP.
- The repository (`fapost-reel/reel`) started private, so that it held working code and not only an idea
  when it opened. It is open since 2026-12-27, under MIT ("Reel for other people"), and `main` takes only
  pull requests whose checks passed.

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
- Whether the conversations need a share of the subscription's limit of their own, so that talking never stalls the
  runs — decided once their use is measured.

- What a stopped stage may hand to the node that replaces it (its unfinished tree, or nothing) — the price of
  changing the course of a long stage depends on it; decided in the task that builds the conversations.
- Whether Anthropic counts a program that reads the person's own token on their own Mac as one that stores or
  intermediates it; its page allows signing in to the unmodified Claude Code with one's own subscription. Asked before
  the first ready program, not before the repository opens: until then people build Reel themselves.
- What the owner promises in support, and who answers when they cannot — decided with the closed circle.

## Set aside

- Teams and a shared server — after the first version; the first version is one person on one machine.
- Jig's epics, releases, pull-request review and related repositories in Reel — after the MVP. Doing a
  colleague's pull-request review in Reel waits with them; the contour only shows the request.
- More adapters: Jira, Linear, GitHub Projects, GitLab, Teams, Telegram — after the first three work.
- The agent of a conversation edits code in a copy of its own and Reel takes the change as a task — back to it if
  small tasks prove too slow.
- Commands in a terminal beside the tools — when a script needs them.
- unexplored: answering a conversation or a run from the phone.
- unexplored: one conversation about several projects (the idea of a project group touches it).
- unexplored: handing tasks to colleagues after the cutover.
- Importing Jig's metric history — only if the metrics-db epic is ever finished.
- Adaptive model routing and automated adaptation — after enough experiments.
- An OpenTelemetry export — optional, later.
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
- A press on Reel's page is the person's: held for an agent inside Reel by the sandbox; outside it guards against a
  mistake only, not against an agent with a shell — tested by the design of the tools' entry.
- The real CLI can carry Reel's tools and skills inside the sandbox, though today's conversation starts it without
  either — tested by the first conversation with tools.
- Codex can ask before a tool and read the same skills as Claude Code does — taken from its documentation; tested by
  the task that builds the tools.
- macOS stays the only system in this phase — taken by the agent; tested by who asks to join.
- Three people with five tasks each are enough to offer the ready program to everybody — taken by the agent; tested by
  the circle.
- The first work project comes after the cutover, and a person merges in it — taken by the agent from "gradually".
- Open code before the cutover brings no more questions than the owner can answer — taken by the agent; tested by the
  first weeks after it opens.
