---
id: adr-20261222-what-reel-borrows-from-ecc
type: adr
status: proposed
date: 2026-12-22
domains: []
paths:
  - "domain/evaluation/**"
  - "domain/executors/**"
  - "domain/workspace/**"
summary: From ECC, Reel borrows review by dimension, budgets, risk scoring, merge readiness and the eval registry shape, not free-text messages or transcript costs.
---
# Reel borrows review, budget, risk, merge-readiness and eval-registry ideas from ECC, not its messages or costs

## Context

ECC 2.0 (affaan-m/ECC) is a session manager over many agents, not a process engine: it has no stages, no
artifact exchange and no fork tree, and its evals are fed by hand. It was studied and partly borrowed; what
was read in its code is in `.ai/specs/reel/research.md`. Source: spec `reel` (`.ai/specs/reel/`), decided
with the owner.

## Decision

Reel borrows from ECC:

- multi-dimension review with deduplication by code snippet and an adversarial verifier;
- executor budgets (adr-20261221-an-executor-is-runtime-provider-and-model);
- tool-call risk scoring;
- merge readiness between worktrees;
- the shape of an eval registry.

Reel does not take from ECC free-text messages between agents, or costs taken from transcripts.

## Alternatives

- Free-text messages between agents — rejected; see
  adr-20261221-stages-exchange-only-artifacts-and-runs-are-immutable-nodes.
- Costs taken from transcripts — rejected.

## Consequences

- The specification states no further consequence of this decision.
