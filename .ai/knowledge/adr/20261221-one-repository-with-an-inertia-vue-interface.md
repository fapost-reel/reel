---
id: adr-20261221-one-repository-with-an-inertia-vue-interface
type: adr
status: accepted
date: 2026-12-21
domains: []
paths:
  - "adapters/delivery/**"
  - "domain/journal/**"
summary: One repository for core and interface; Inertia + Vue + Vite, live through Reverb; knowledge bound by paths.
---
# One repository holds the core and the interface; the interface is Inertia with Vue, updated live through Reverb

## Context

The interface is a projection of the core's state and journal; the owner wants to see something from the
first slice. Knowledge must reach both sides, and Jig has no knowledge shared across repositories. Source: spec `reel` (`.ai/specs/reel/`), decided with the owner 2026-12-19..21.

## Decision

- One repository for the core and the interface; they are built and released together, and the daemon
  serves the interface.
- The interface is Inertia with Vue and Vite: pages receive server props; live updates come through
  Reverb. A schema is kept only for journal events the interface listens to.
- Knowledge is bound to directories with `paths`, so interface rules reach interface work and core rules
  reach core work.

## Alternatives

- Separate repositories for the core and the interface — rejected: every API change would be two
  coordinated pull requests; they ship together; no shared knowledge across repositories.
- A separate SPA with a contract generated from a schema — rejected: Inertia removes the separate API.
- React, the framework's default — rejected: Vue is familiar from Jig UI.

## Consequences

- The UI is built with the first slice: observation first, control later.
