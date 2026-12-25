# Research — Reel

## Inputs written before the spec (outside the repository, in `~/Projects/jig/`)

- `jig-harness-engineering.md` — a maturity model (assisted → agentic → context → harness → AI-native
  SDLC); a workflow for local models (atomic tasks, minimal context, deterministic checks, a retry
  budget, escalation); a first routing hypothesis (cloud for architecture and specs, local for DTOs,
  migrations, small services, unit tests); the A/B/C/D experiment (cloud/local × with/without the
  process; a pilot of 3–5 tasks, the full one 20 tasks × 4 = 80 runs); a local stack (Ollama, OpenCode,
  PhpStorm; a 7–9B model on 16 GB).
- `evaluation-engine-idea.md` (2026-12-17) — an evaluation product with two jobs: observing ordinary work
  and controlled experiments; why an experiment must be measured outside the process under test; what
  Jig lacked for it (acceptance results, runtime on usage, local costs, interventions, "succeeded" as a
  fact). Reel keeps both jobs, observing its own tasks instead of reading Jig's database.
- `AI-Engineering-Harness-Master.md` (v0.2, 2026-12-21) — the consolidated architecture this spec agrees
  with in principle (independent core, compatible artifacts, programmatic orchestration, artifact
  exchange, profiles, UI as the control plane, an embedded evaluation engine, hybrid storage, bootstrap
  through Jig). Taken into `spec.md`: attempts inside nodes, retry/rework/replay/resume, the error
  taxonomy, separate statuses, recovery and idempotent commands, the artifact envelope, metric
  semantics, security rules, acceptance scenarios M1–M7, what to keep from day one (its §31.1) and what
  not to build (its §31.3).

## Acceptance scenarios (from the master document, §14.2)

- M1 — change of execution mechanism: open a repository with Jig's files without Jig, run implement →
  review → test gate, get artifacts without data loss.
- M2 — competitive: two models from one base revision in isolated trees, both visible, a reviewer sees
  both, accept A, B or neither; both candidates and the decision kept.
- M3 — multi-review: two reviewers of one snapshot, findings with provenance, disagreement kept, a
  blocking finding leads to rework or a person.
- M4 — recovery: interrupt the engine mid-run; reconciliation without a hidden double run or an
  incomplete published artifact; an unknown outcome asks a person.
- M5 — observability: from the dashboard to a slow or costly task, its attempts, artifacts and usage;
  unavailable usage shows as unavailable, not zero; competitive branches' costs apart.
- M6 — human control: pause scheduling and cancel from the UI, see the confirmed status, retry only the
  node needed; all in the history.
- M7 — compatibility: Jig's documents before and after; allowed fields changed, unknown fields and content
  kept; supported formats and versions documented.
- M8 — external contour (added 2026-12-21): a pull request is sent for review, a reviewer's request is put in
  the channel after the person's yes, the board's card follows the task by the project's policy and never
  moves back unasked; a reviewer's feedback and the author's fixes make rounds counted per reviewer from the
  forge; a request addressed to the person appears as new, follow-up or waiting for the author; a card moved
  by hand shows up as a difference, not a silent overwrite.

## What to keep from day one (master document §31.1)

Stable task/run/node/attempt/artifact ids and links; versions of the workflow, profile, stage instructions
and evaluator; event and evidence references; the base revision and candidate identity; execution,
evaluation and acceptance statuses apart; source, unit, availability and method of usage; criteria,
findings and decision links; retries and the costs of all branches; which harness produced a record;
user rights, execution profiles and trust boundaries.

## Evaluation engine catalogue (master document, part II) — for phases 6 and 7

- Levels: telemetry → analytics → evaluation → intelligence; nothing claims causation from correlation.
- Evidence hierarchy: format, static analysis, behaviour tests, business invariants, acceptance criteria,
  review, production feedback; requirement-to-evidence traceability; an independent verifier.
- Evidence store and decision records; human-oversight metrics instead of one "autonomy" number.
- Evaluating the evaluators: review precision and recall on labelled fixtures, escaped known defects,
  unique confirmed yield, false positives; LLM-judge calibration; regression tests of stage instructions
  and reviewer profiles.
- Economics: cost per accepted task, by phase, first-pass, rework, retry, cost of quality, rejected
  candidates, human active time, cost attribution coverage; the "harness tax".
- Harness evaluation: hold model + task + criteria, vary the harness; context pipeline; agent experience
  (structured output, typed errors, non-interactive mode, capability discovery).
- Process evaluation: signals per stage, root-cause classification of returns, evidence-linked insights.
- Experiments: an experiment registry; examples — Jig vs Reel, local vs cloud implementer, one vs several
  reviewers, competitive vs single, instruction v1 vs v2, context v1 vs v2, fallback strategy.
- Strategy profiles: Economy, Balanced, Critical, Competitive, Local, Hybrid.
- Tools to study before choosing evaluator tooling: Harbor, Inspect AI, SWE-bench, OpenAI Evals,
  Promptfoo, OpenTelemetry GenAI conventions.

## Others who solve part of this (looked up 2026-12-21)

- ECC (github.com/affaan-m/ECC), read in code at commit `6dbeeef`. ECC 1.x is a large catalogue of
  skills, agents, commands, rules and hooks for many runtimes; its process (`orch-pipeline`: size tiers,
  phases, two human gates) is prose, like Jig's; its cost tracking reads transcripts in a Stop hook.
  ECC 2.0 (`ecc2/`, Rust, alpha, ~70k lines): a TUI over SQLite; sessions as `claude --print` processes in
  worktrees with profiles (model, tools, permission mode, dollar and token budgets); a tool-call log with
  risk scoring; inter-session messages (handoff, query, completed, conflict); merge readiness and conflict
  preview; orchestration templates whose steps start in parallel; `harness-eval`, a registry of candidate
  configurations by SHA-256 promoted by paired seeds and thresholds — with scores supplied by the operator,
  never run. Its `orch-review.workflow.js` reviews by dimension in parallel, deduplicates findings by code
  snippet, and has an adversarial verifier refute each CRITICAL/HIGH (11 raw findings → 4 unique in their
  test). Borrowed: that review, budgets, risk scoring, merge readiness, the registry's shape. Not borrowed:
  free-text agent messages, costs from transcripts, monolith files.
- Composio agent-orchestrator — a board of parallel agents with pull-request and CI tracking.
- Orc — phases Investigate → Plan → Decompose → Dispatch → Setup → Build → Review → Deliver, each
  configurable.
- Kandev — a different agent per pipeline step.
- OpenBench — compares agent harnesses on one model; a task is graded by a checker script, never by the
  harness's claim.
- Papers (2026): results depend on model and harness together ("Same Model, Different Harness"); identical
  runs differ on open-weight models — several runs per variant are needed.

## Independent failure hunt (2026-12-21), ranked by likelihood × cost

1 scope never converges · 2 a CLI's stream format changes · 3 subscription limits under forks and evals ·
4 cost metrics mislead · 5 "artifacts only" leaks · 6 the cache serves stale results · 7 Jig format drift
loses data on the way back · 8 attaching damages projects · 9 worktrees multiply · 10 interactive nodes
are fragile · 11 strict schemas cause repair loops · 12 questions artifacts stall work · 13 checkers are
rare · 14 hidden tests leak · 15 evals are noise or unaffordable · 16 picking a branch becomes the
bottleneck · 17 the daemon's lifecycle on a desktop · 18 SQLite and files diverge · 19 the localhost daemon
is an attack surface · 20 headless agent permissions · 21 provider parity is illusory · 22 the audience
splits · 23 the successor strands Jig's users · 24 knowledge stays but the process keeping it disappears ·
25 base-commit drift in long-lived trees.

## Laravel for Go (read 2026-12-21)

Beta since 2026-12-02 (Taylor Otwell), docs "0.x", breaking changes allowed before 1.0. Console commands
including long-running ones; `laravel dev`; queues and durable workflows; PostgreSQL by default, SQLite,
MySQL, MariaDB; migrations as Go functions; models as structs with a typed query builder; Reverb
(WebSocket, Pusher protocol) and Echo; a `processes` package (run, start, chunks, stop with a grace period,
signals) with `processtest` fakes; `tests.New` with fakes and a controllable clock; Inertia for React, Vue
and Svelte; a single binary; Go 1.27+. Sources: laravel.com/blog/introducing-laravel-for-go,
laravel.com/go/docs.

## Desktop app spike (2026-12-25)

A throwaway Swift app (AppKit, WKWebView, about 200 lines, kept outside the repository) against a demo daemon:
it asked the daemon for a one-time link with `POST /open` on `reel.sock` and loaded it. Held: entering through
the door unchanged, live updates over the WebSocket (a run moved from analyze to verify while watched),
navigation between pages, a menu bar item that reopens the window, the daemon running on after the window
closed. Found: App Transport Security blocks plain HTTP to `reel.localhost` despite `NSAllowsLocalNetworking`
(which covers `.local` and dotless names only); an exception domain `localhost` with subdomains and insecure
loads allowed fixed it. Not checked: the agent's terminal (xterm.js on its own WebSocket), the folder picker
behind "Add project", a press on a notification leading into the window, registering the daemon with
`SMAppService`, signing for anyone but the owner.

## Leading a project by conversation (2026-12-25)

What the owner does by words, read from their messages to a coordinating agent session, 2026-12-22 to 2026-12-25:
starting the next task or several, filing tasks out of a discussion, accepting a set of decisions, approving a design,
changing the mode and the level, asking why something stands or takes long and what to expect today, arguing about the
product itself. That list became the eight things that work before the cutover.

An independent failure hunt of the idea, ranked by likelihood × cost: 1 "only the person's press" has nothing behind it
outside Reel's sandbox (the socket's `/open` gives a full way in) · 2 the journal cannot tell the agent from the person ·
3 the autopilot takes a task before the rest of its batch is filed · 4 text by others steers an agent with writing tools ·
5 one conversation resumes what the person paused in another · 6 a small fix is neither small nor at once (a manual run
needs a clean, free checkout and two presses) · 7 the insurance becomes the main path · 8 a conversation does not
survive the daemon · 9 conversations and runs drain one subscription · 10 "Waiting for you" becomes a pile of blind
presses. Checked in the code: the actors in `domain/journal/journal.go`, `ready` in `domain/lead/start.go`, the CLI's
flags `--strict-mcp-config` and `--disable-slash-commands` in `adapters/runtime/claude-code/command.go`.

Facts about the clients: Claude Code shows a tool marked `anthropic/requiresUserInteraction` to the person at every
call, in every permission mode; it cuts a server's instructions at 4,096 characters; messages pushed into a session
(channels) are a research preview for an allowed list of plugins, so Reel does not rest on them
(https://code.claude.com/docs/en/mcp.md, https://code.claude.com/docs/en/channels.md). Codex takes MCP servers and a
mode of approval per tool from a project's `.codex/config.toml` (https://developers.openai.com/codex/config-reference);
whether such a server runs outside its sandbox is not documented.
