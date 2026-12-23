# Architecture — Reel

## Chosen: modules by domain, with ports at the edges

Domain logic is plain Go packages that import no framework:

| Module | Owns |
|---|---|
| process | route definitions (the declarative process file), classes, stages, artifact schemas |
| nodes | tasks, nodes, attempts, forks, picks; separate execution / evaluation / acceptance statuses |
| artifacts | the artifact envelope, immutability, the accepted-version pointer, atomic publication |
| journal | append-only events next to state tables; the cursor the UI follows |
| executors | the executor contract (capabilities, validate, start, observe, cancel, result), budgets, attempt limits, the error taxonomy |
| workspace | trees: shared reading trees, writing trees as APFS clones, linked dependencies, port offsets, cleanup |
| jigformat | reading and writing Jig's files round-trip, unknown fields kept, the format version check, attach and detach |
| evaluation | evaluators, verdicts, evidence, checkers, experiments |
| external | external stages (nodes that end on a signal), review rounds per reviewer and pull request, incoming review requests, the board's move policy and event mapping |

Ports, each with adapters behind it:

| Port | Adapters |
|---|---|
| Runtime | Claude Code, Codex CLI, OpenCode, script |
| Provider | Anthropic and OpenAI subscriptions, OpenRouter, Ollama |
| Forge | GitHub (`gh`) first: pull requests, requested reviewers, reviews, commits |
| Board | Any tracker, through the MCP server the project's skill names |
| Channel | Slack first; Teams, Telegram, none later |
| Sandbox | Seatbelt (`sandbox-exec`) |
| Secrets | macOS Keychain |
| Store | SQLite |
| Delivery | Laravel for Go: HTTP and Inertia pages, console commands, queue workers, Reverb broadcasting |

The framework lives only in Delivery and Store adapters, so a breaking change in its beta reaches the
edges, not the domain, and agents write the domain in plain Go they know.

The journal is not event sourcing: state tables are the truth for the current state; the journal is the
truth for what happened and feeds the UI and the metrics.

The process: one daemon (a launchd service) and one CLI binary; the CLI talks to the daemon; closing the
UI never stops a run.

## Rejected

- **Plain layers** (CLI and daemon → services → SQLite). The lightest, but runtimes, providers, the forge
  and the sandbox would spread through the services, and the second and third adapter would touch the
  core.
- **Event sourcing** (the journal as the only truth, state as a projection). Good for replay and a
  projected UI, too costly and complex for the first version.
- **Framework throughout** (domain logic in Laravel for Go models and services). Familiar to read, but a
  beta's breaking changes would reach the domain, and agents do not know the framework yet.
