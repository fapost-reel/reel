---
id: adr-20261223-a-merge-releases-the-tasks-that-wait
type: adr
status: accepted
date: 2026-12-23
domains: []
paths:
  - "domain/nodes/**"
  - "domain/lead/**"
  - "adapters/tasks/**"
summary: A task that waits is free once the one it depends on is merged, by Reel's own record or Jig's; it need not be closed.
---
# A merge releases the tasks that wait for it

## Context

By adr-20261223-a-project-has-one-level-and-the-mode-says-who-asks a task waited until the one it depends on was closed in
Jig's files. Reel merges by itself and closes nothing there, so the autopilot stood still until a person closed each task by
hand. Jig takes a merge for enough. The owner decided on 2026-12-23: a merge is enough in Reel too.

## Decision

- **A dependency is met when its work is merged**, closed or not: by Reel's own record of the merge (`pull.merged`), by the last
  housekeeping of Jig for the tasks Jig carried out, or by a task that is `consolidated`.
- Of Reel's runs of a task the last one says whether its work is in, passing over one that took up a conflict and sent nothing
  (adr-20270101-a-run-of-its-own-resolves-a-conflict-of-the-pull-request). While that one is unfinished, or the task was given back
  to the autopilot, Reel's record does not meet the wait; an unfinished run holds it also when Jig's files show it as met. A task
  given up in Jig meets none.
- At the level commit Reel's own record does not count: a run starts there from what was fetched last, which may lack the merge.
  The task then waits for what Jig's files say.
- `jig queue prune` and Reel's take out the same waits, those Jig's files show as met, but for one: Reel's leaves the line of a task it
  has an unfinished run of, and every wait on it, since such a run holds what waits for it (corrected 2026-12-24).

It replaces, and leaves the rest standing: of adr-20261223-a-project-has-one-level-and-the-mode-says-who-asks, that a task which
waits for one that is not closed is left, and that a task waiting for one Reel finished is taken only once that one is closed.

## Alternatives

- Waiting for the close, as before — rejected by the owner: it needs a person after every merge.
- Closing the task in Jig's files right after the merge — a task of its own (`port-verify-and-consolidation`): Jig asks for the
  receipt of a review and the decision about knowledge first.

## Consequences

- A chain of tasks goes through without a person. Above the level commit a run starts from
  the default branch fetched just before, so it has the merged work.
- A fix that would have come between the merge and the close no longer holds the next task back.
- Reel does not see that a person merged a pull request it had left open, and Jig's housekeeping does not either, since Reel writes no
  branch into a task's `state`. What depends on such a task waits until a person closes it in Jig.
