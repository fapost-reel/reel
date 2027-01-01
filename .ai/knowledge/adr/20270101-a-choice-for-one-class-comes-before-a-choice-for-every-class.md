---
id: adr-20270101-a-choice-for-one-class-comes-before-a-choice-for-every-class
type: adr
status: accepted
date: 2027-01-01
domains: []
paths:
  - "domain/nodes/**"
  - "domain/lead/**"
  - "adapters/delivery/laravel/handlers/flow/**"
  - "adapters/delivery/laravel/handlers/runs/**"
  - "domain/process/**"
  - "adapters/store/**"
summary: A person's model for a stage in one class or in a release comes before their choice for every class; the kind of a route is not its class; the record takes form 2 only while it holds such a choice.
---
# A choice of a model for one class or for a release comes before the choice for every class

## Context

A person chose one model for a stage, and it held in every class (adr-20261231-a-stage-takes-the-persons-model-as-it-starts). The
owner wants `implement` of a critical task on another model than `implement` of a local one, and a release on a choice of its own
(2026-12-31). Approved at the gate by the coordinating agent, on the owner's general delegation of decisions to it, 2027-01-01.

## Decision

- **One layer is added on top of the order.** The first found holds: the person's choice for this stage in this kind of route, their
  choice for the stage in every class, their general one, the project's file, Reel's default. The rest of the earlier decision stands.
- **The kind of a route is a class, `T0`–`T4`, or `release`.** It is a type of its own, never read from the class of a route: the routes
  of a release carry `T2`. A run gives it by its mark of a release, else by its class; a route without a run, by its place in the process.
  Work that has no class yet has no kind, and the four lower layers hold for it.
- **The depth is not a part of the kind.** A choice for T2 holds in its full, lean and hotfix routes. A choice for a stage that is
  not in the route shown is named beside it, since a task with a depth of its own, or a run of an older commit, may take it.
- **The record is of form 2 only while it holds such a choice**, and of form 1, as before, without one. A build that knows form 1 alone
  then starts nothing, instead of running on another model unseen.

## Alternatives

- A whole copy of the choices for each class — rejected: the general choice would stop holding, and one stage could not be taken back.
- The class of the route as the key — rejected: a release would take the choice for T2.
- The depth in the key — rejected: fifteen routes to choose for instead of six, with no use today. A later form of the record can add it.
- The new field in form 1 — rejected: an older build would skip it and run on another model.

## Consequences

- Going back to an older build needs the choices for one class taken back first, in the newer one. Otherwise its stages end as a fault of
  the settings, a small fix and a release do not start, and the first choice made there replaces the whole record.
- A new reader of a person's choice has to name the kind of the route it stands in.
