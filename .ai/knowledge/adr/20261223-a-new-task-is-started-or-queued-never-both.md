---
id: adr-20261223-a-new-task-is-started-or-queued-never-both
type: adr
status: proposed
date: 2026-12-23
domains: []
paths:
  - "domain/lead/**"
  - "adapters/delivery/laravel/handlers/runs/**"
  - "adapters/tasks/**"
summary: Only an unfinished manual run in the checkout sends 'create and start' to the queue; other refusals stop the creation; a started task is not in the queue file.
---
# A new task is started or queued, never both, and only a manual run sends it to the queue

## Context

adr-20261222-every-task-starts-with-an-immutable-brief says that the priority goes into Jig's queue file, and
adr-20261222-a-project-autopilot-has-two-modes that "create and start" puts the task into the queue when the checkout is
taken. Neither says what "taken" is, nor whether a task that starts at once is in the queue as well. Decided by the agent
in an unattended run of `new-task-window`, 2026-12-23; the owner has not confirmed it.

## Decision

- The checkout is **taken** when an unfinished manual run works in it. Then "create and start" adds the task to the queue
  and says so.
- Uncommitted changes, a missing route, an account that is not chosen or a refusal of GitHub do not make it taken. They
  stop the creation with what to do, and the person may still choose "Add to queue".
- A task that starts at once is not written into the queue, and its priority is not kept.

## Alternatives

- Adding the task to the queue on any refusal — rejected: with the autopilot on, a queued task may be merged without a
  question, while the person asked for a run that asks them twice.
- Writing a started task into the queue too — rejected: Jig does not see Reel's runs and would advise the same task to
  its own sessions.

## Consequences

- A person whose checkout has changes has to commit or stash them, or choose the queue.
- When a run is cancelled, its task stands in no queue. "Run a task" starts it again.
