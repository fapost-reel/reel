---
id: adr-20261222-the-prototype-fixes-what-screens-do-not-how-they-look
type: adr
status: proposed
date: 2026-12-22
domains: []
paths:
  - "adapters/delivery/**"
summary: The prototype canvas fixes what each screen does, not how it looks; visual design and missing screens come later; the interface switches between projects.
---
# The interface is built from the prototype canvas, which fixes what each screen does, not how it looks

## Context

Reel has a local web interface of its own, in Inertia and Vue
(adr-20261221-one-repository-with-an-inertia-vue-interface), served by one daemon for many projects
(adr-20261221-macos-only-with-a-launchd-daemon). Source: spec `reel` (`.ai/specs/reel/`), decided with the
owner.

## Decision

- The interface is built from the prototype canvas "Reel — прототип интерфейса"
  (https://claude.ai/artifact/L8QghCku38VNLT3bhqky24).
- Its screens are: project overview, tasks and queue, a task's observation (and two cockpit-style
  variants), waiting for you, comparing branches, knowledge, specs, executors, process, evaluation, system,
  review and board.
- The prototype fixes what each screen does, not how it looks. The visual design is made when the interface
  work starts.
- Screens the prototype lacks (the New task window, the all-projects page) are worked out in their own
  tasks.
- The interface switches between projects, as Jig UI does.

## Alternatives

- The specification records no rejected alternative for this decision.

## Consequences

- The visual design and the screens the prototype lacks are still to be made.
