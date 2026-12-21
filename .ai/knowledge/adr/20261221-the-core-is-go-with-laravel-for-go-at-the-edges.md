---
id: adr-20261221-the-core-is-go-with-laravel-for-go-at-the-edges
type: adr
status: accepted
date: 2026-12-21
domains: []
paths:
  - "domain/**"
  - "adapters/**"
summary: Go core with domain logic in plain packages; Laravel for Go only in adapters behind ports, pinned, its docs kept in knowledge.
---
# The core is Go; Laravel for Go is used only at the edges, behind ports

## Context

The core orchestrates agent processes, reads streaming JSON, drives git and worktrees, writes SQLite and
serves HTTP and WebSocket: I/O and processes, little computation. The owner prefers Go and wants code that
reads like the owner's Laravel projects. Laravel for Go is a beta (first released 2026-12-02, 0.x, breaking changes
allowed before 1.0) that agents barely know. Source: spec `reel` (`.ai/specs/reel/`), decided with the owner 2026-12-19..21.

## Decision

- The core is Go. Domain logic lives in plain Go packages that import no framework: process, nodes,
  artifacts, journal, executors, workspace, jigformat, evaluation.
- Laravel for Go provides the edges only — HTTP and Inertia pages, console and long-running commands,
  queue workers, Reverb broadcasting, the database — through adapters behind ports. Runtimes, providers,
  the forge, the sandbox and secrets are ports too.
- The framework's version is pinned; an upgrade is a task of its own. Its key documentation pages are kept
  in `.ai/knowledge/`, bound to the adapter directories. Development starts on the beta.

## Alternatives

- TypeScript (Node 24), as Jig — rejected: the owner prefers Go.
- Rust — rejected: heavier to write and slower to compile; agents write it less reliably; its strengths
  matter little for an I/O-bound orchestrator.
- The framework throughout the domain — rejected: a beta's breaking changes would reach the domain, and
  agents do not know the framework.
- Plain `net/http` without a framework — rejected: more to build, and less familiar to the owner.

## Consequences

- A rule (`RULES.md`) forbids framework imports in domain packages, checked by an import test.
- Whether the framework's SQLite driver needs cgo is checked in phase 1.
