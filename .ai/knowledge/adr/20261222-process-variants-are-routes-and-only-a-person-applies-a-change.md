---
id: adr-20261222-process-variants-are-routes-and-only-a-person-applies-a-change
type: adr
status: proposed
date: 2026-12-22
domains: []
paths:
  - "domain/process/**"
  - "domain/evaluation/**"
  - "adapters/delivery/**"
summary: A process variant is a different route, baselines come from runs inside Reel, and the evaluation engine only proposes changes that a person applies.
---
# A process variant is a different route, and the evaluation engine only proposes changes that a person applies

## Context

The process is a declarative file in the project repository, with its stage instructions, and only a person
changes instructions and routes
(adr-20261221-stages-exchange-only-artifacts-and-runs-are-immutable-nodes). Reel is meant to compare
executors and process variants on frozen reference tasks. Source: spec `reel` (`.ai/specs/reel/`), decided
with the owner.

## Decision

- A process variant is a different route, so "with or without the process" is an experiment over routes.
- Reel's baseline comes from controlled runs inside Reel; Reel does not rely on Jig's metric history
  (adr-20261221-jig-files-are-the-truth-reel-keeps-the-rest).
- Stage instructions start from Jig's skills, rewritten for an agent that runs one stage, so a route in Reel
  behaves as the same route does in Jig.
- The interface shows what a project changed against the default instructions.
- When Reel updates its defaults, the interface shows what changed under a project's override and never
  overwrites it.
- The evaluation engine may propose a change to instructions or routes; a person applies it.

## Alternatives

- Importing Jig's metric history as a precondition — rejected: the metrics-db epic is paused with no date.

## Consequences

- Importing Jig's metric history is set aside: only if the metrics-db epic is ever finished.
- Still open in the specification: how variants are compared under noise (runs per variant, what counts as
  "better"), and where reference tasks come from and who writes their checkers.
