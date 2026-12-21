---
id: adr-20261221-macos-only-with-a-launchd-daemon
type: adr
status: accepted
date: 2026-12-21
domains: []
paths:
  - "domain/workspace/**"
  - "adapters/sandbox/**"
  - "adapters/secrets/**"
summary: "macOS only: one launchd daemon for many projects, stable/next channels, Keychain, Seatbelt executors, APFS-cloned trees, origin-checked localhost API, notifications."
---
# Reel targets macOS only: a launchd daemon, Keychain secrets, Seatbelt-confined executors, APFS-cloned trees

## Context

One platform makes the system services concrete, and the owner develops on a Mac. Source: spec `reel` (`.ai/specs/reel/`), decided with the owner 2026-12-19..21.

## Decision

- macOS only for now.
- One daemon per machine, a launchd service (starts at login, restarts after a crash), serving many
  projects with a shared scheduler; one CLI binary talks to it. Closing the interface never stops a run.
- A stable and a next channel: work always runs on a stable build; development uses next; switching is
  explicit and only with no run in progress.
- Provider keys live in the Keychain, never in files, arguments, logs or artifacts.
- Executors run in a Seatbelt (`sandbox-exec`) sandbox: writes only in their own tree, no push; Reel does
  the push at ship.
- Reading nodes share one tree per commit; writing nodes get their own, as APFS clones (`cp -c`) with
  linked dependencies and port offsets; a fork limit, cleanup after a pick, an orphan check at start.
- The daemon binds to localhost and checks a token and the request origin on HTTP and WebSocket.
- The daemon sends macOS notifications when a gate waits, a stage asks, or an outcome is unknown.

## Alternatives

- Linux and Windows now — rejected: more work before the idea is proven.
- Containers per node — rejected for the first version: heavy; ports are offset instead.
- One daemon per project — rejected: subscription limits and a local model's single slot are machine-wide.

## Consequences

- Porting later means replacing the launchd, Keychain, Seatbelt and APFS adapters.
