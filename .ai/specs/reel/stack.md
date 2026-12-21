# Stack — Reel

| Part | Choice | Why | Rejected |
|---|---|---|---|
| Platform | macOS only | One platform keeps APFS clones, launchd, the Keychain and Seatbelt as plain choices | Linux and Windows, for now |
| Core language | Go | Process orchestration and I/O are what Go is for; fast iterations; agents write it reliably | TypeScript (the owner prefers Go); Rust (heavier to write, slower to compile, harder for agents) |
| Framework | Laravel for Go, pinned | The code reads like the owner's Laravel projects; console and long-running commands, queues and workflows, `processes` with test fakes, SQLite, Reverb, Inertia, test helpers | Plain `net/http` (more to build), another Go framework (unfamiliar) |
| Interface | Inertia + Vue, Vite | Pages get server props, live updates come through Reverb; no separate API contract | A separate SPA with a generated contract; React (the framework's default, less familiar) |
| Live updates | Reverb (WebSocket) | Ships with the framework, Echo on the page | Server-sent events (not in the framework's docs) |
| Store | SQLite | One user, one machine; transactional; the framework supports it | PostgreSQL (a server to run) |
| Daemon | launchd service | Starts at login, restarts after a crash | A process the user starts by hand |
| Secrets | macOS Keychain | Keys never in files, arguments or logs | Environment variables, config files |
| Sandbox | Seatbelt (`sandbox-exec`) | Built into macOS; Claude Code uses it for its own commands | Containers (heavy), no sandbox |
| Trees | git worktrees as APFS clones (`cp -c`) | A copy costs disk only when changed | Plain worktrees with their own dependencies |

## Risks of the stack

- Laravel for Go is a beta (first released 2026-12-02, 0.x, breaking changes allowed before 1.0; a stable
  release was reported as targeted for early January, unconfirmed). Held by keeping the framework in
  adapters, pinning its version and upgrading as a task of its own.
- Agents barely know the framework. Held by putting its key documentation pages (console, processes,
  queues, database, Reverb, testing) into `.ai/knowledge/` bound to the adapter folders.
- Requirements: Go 1.27 or later, Node.js LTS for Vite.
- Whether its SQLite driver uses cgo is not documented; checked in phase 1.

Jig's `go` profile gives this repository its checks while Jig runs it.
