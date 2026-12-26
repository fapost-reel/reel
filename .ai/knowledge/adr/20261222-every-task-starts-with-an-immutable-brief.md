---
id: adr-20261222-every-task-starts-with-an-immutable-brief
type: adr
status: accepted
date: 2026-12-22
domains: []
paths:
  - "domain/process/**"
  - "domain/nodes/**"
  - "adapters/delivery/**"
summary: Every task starts with a brief saved as task.md, immutable once a run has read it, then started or queued. Who sets the class and the criteria is in adr-20261224-the-agent-judges-the-class-and-writes-the-criteria.
reviewed_at: 2026-12-26
---
# Every task starts with a brief from one form, immutable once saved

## Context

A task's route runs as code, chosen by its risk class (T0–T4), and its stages exchange only artifacts
(adr-20261221-stages-exchange-only-artifacts-and-runs-are-immutable-nodes). The brief is the first artifact of
every task. Source: spec `reel` (`.ai/specs/reel/`), decided with the owner.

## Decision

- Every task starts with a brief. "New task" opens a form: title, what and why, acceptance criteria, risk
  class, priority (Jig's 0–5 scale).
- A "dialog with the agent" switch opens a terminal inside Reel beside the form
  (adr-20261222-interactive-nodes-run-in-a-terminal-inside-reel). The conversation ends in the brief, written
  by the agent into the form, which the person then edits by hand. Without the dialog the person fills the
  form alone.
- The brief is saved as the task's `task.md`. Once saved it is immutable: a change is a new version.
  An agent edits it in place while no run has read it (adr-20261226-an-agent-acts-through-reels-tools-on-a-socket-of-its-own).
- Saving is "create and start" or "create into the queue". The priority goes into Jig's queue file.
- "Create and start" takes a free slot (the `parallel` limit). With every slot busy the task goes into the
  queue and starts when a slot frees.
- The class in the brief is proposed by the agent in the dialog or set by the person. The analysis stage may
  only raise it, and the route changes with it.
- After the brief, analysis and plan are one stage for T1, and its artifact is the technical specification,
  the input of implementation. For higher classes they are separate stages, as in Jig.

## Alternatives

- The specification records no rejected alternative for this decision.

## Consequences

- The prototype lacks the New task window; it is worked out in its own task
  (adr-20261222-the-prototype-fixes-what-screens-do-not-how-they-look).
