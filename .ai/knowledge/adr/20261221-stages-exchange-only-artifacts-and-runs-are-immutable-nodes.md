---
id: adr-20261221-stages-exchange-only-artifacts-and-runs-are-immutable-nodes
type: adr
status: accepted
date: 2026-12-21
domains: []
paths:
  - "domain/nodes/**"
  - "domain/artifacts/**"
  - "domain/process/**"
summary: Artifact-only exchange checked by code; immutable nodes with attempts; forks at any time; explicit cache; separate statuses; recovery asks a person on an unknown outcome.
---
# Stages exchange only artifacts, and every stage run is an immutable node that can be forked

## Context

When a coordinator retells one stage's result to the next, detail is lost or invented, a weak model gets
an imprecise input, and nothing can be compared or resumed. The owner wants to see each step, add a branch
at any time (two implementers and one reviewer, one implementer and two reviewers, a different process)
and compare. Source: spec `reel` (`.ai/specs/reel/`), decided with the owner 2026-12-19..21.

## Decision

- The process is a declarative, versioned file in the project repository: routes, stages, artifact
  schemas, default executors, and the stage instructions (what Reel tells the agent of each stage),
  rewritten from Jig's skills for one-stage agents.
- Stage instructions have three layers: Reel's defaults, a project's override (file or section,
  committed), and a variant per executor or model. Only a person changes instructions and routes; an
  agent's output never does. A node records the exact instruction version it ran.
- Stages exchange only artifacts. Code checks each artifact's form before the next stage starts. A stage
  that needs clarification writes a questions artifact and stops.
- A node is one logical stage run and is immutable: input artifact fingerprints and base commit,
  parameters, what actually ran (exact model, runtime version, instruction version, tree hash), the
  output and its events. An attempt is one physical execution inside a node. Retry, rework, replay and
  resume are distinct operations.
- A fork can be made from any node at any time; a task's result is picked explicitly. Execution,
  evaluation and acceptance have separate statuses.
- Artifacts are immutable, published atomically, with an envelope (producer, inputs, digest) and a
  movable pointer to the accepted version.
- The cache is explicit only: a fork reuses its parents' outputs; there are no automatic cache hits.
- A node is locked while it runs; after a crash state is reconciled; an unknown outcome goes to a person,
  never to an automatic retry. Control commands are idempotent; every intervention is journalled.
- The journal is append-only next to state tables (not event sourcing); it feeds the UI and the metrics.

## Alternatives

- Free-text messages between agents (as in ECC 2.0) — rejected: the retelling this decision removes.
- Automatic cache hits by fingerprint — rejected: the fingerprint cannot see everything an agent reads.
- Event sourcing as the only truth — rejected for the first version: too costly.

## Consequences

- Artifact schemas and stage instructions are versioned product content, with regression tests later.
- A stage that cannot express itself in its artifact stops instead of improvising.
