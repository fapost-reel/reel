---
id: adr-20261223-an-autopilot-run-starts-from-a-copy-of-main-that-reel-keeps
type: adr
status: accepted
date: 2026-12-23
domains: []
paths:
  - "domain/lead/**"
  - "adapters/project/git/**"
  - "adapters/runtime/ship/**"
  - "cmd/reel/**"
summary: Before each autopilot run Reel fetches the default branch into a copy of its own in the data directory and starts from what the forge gave then; the person's repository is not touched, and without the network nothing starts.
reviewed_at: 2027-01-01
---
# An autopilot run starts from a copy of the main branch that Reel keeps

## Context

The autopilot merges its work and takes the next task by itself. It started from the default branch as the person's
clone had last fetched it, so the next run could lack what the last one had just merged, and end in a conflict. Jig
fetches in the clone before a task starts. Reel may not: what it writes there is one branch with finished work, at the
level commit only (adr-20261222-reel-ships-the-work-itself). Approved by the owner at the gate, 2026-12-23.

## Decision

- **Reel keeps a copy of each project's default branch** under `bases` in its data directory: that branch with its
  history, and nothing of the person's. It is fetched the way ship pushes, as the project's account, with no setting of
  the person's git and with the token in no file.
- **A run starts from what the forge gave in the same pass.** Without an answer nothing starts: what passes by itself is
  tried again after a pause, and what does not suspends the autopilot with the reason.
- **A base is looked for in the person's repository, then in the copy**, by one rule for all that read it: the process,
  the knowledge, the tree and ship.
- **A ready run whose base is gone for good is closed**, with the reason on the page, since no new task goes before it. That
  is so only when fetches that succeeded did not bring the base back.
- **At the level commit nothing changes for a new run**: nothing leaves the machine there, so Reel goes on from the default branch as
  last fetched and needs no forge and no account. Only a ready run whose base was lost makes it ask the forge there too.
- **A new task waits for the merge of the one before.** A finished autopilot run whose pull request waits to be merged
  keeps its slot from new tasks until it is merged or left open. A run that is ready after an answer does not wait for
  it: its base is chosen. The owner decided this on 2026-12-23; Jig does the same. Since 2027-01-01 a run without stops that waits for a
  person keeps no place (adr-20270101-without-stops-reel-merges-what-it-could-not-check-and-writes-it-down).
- A manual run still starts from the checkout's commit; one continued on a newer commit, or one that
  mends a breakage, starts from the default branch
  (adr-20261231-a-run-goes-on-from-a-newer-commit-with-the-same-change,
  adr-20261231-a-breakage-is-mended-beside-the-run-that-waits).

It replaces, in adr-20261223-a-project-has-one-level-and-the-mode-says-who-asks, the point that a run starts from the
default branch as it was last fetched, but for the level commit; and in adr-20261222-reel-ships-the-work-itself, that a
merge should hold no slot: it is still no stage of the route.

## Alternatives

- `git fetch` in the person's clone, as Jig does — rejected: Reel would move their refs in the background while they work,
  under their settings, and the rule about their `.git` would need an exception.
- A new download for each run — rejected: in a large project every task would wait for minutes.
- A copy that borrows the objects of the person's clone — rejected: their `git gc` could remove what a run stands on.
- Starting from the old commit when the network fails — rejected: the work could not be sent either, and the old base is
  what leads to conflicts.

## Consequences

- Each project takes the history of its default branch on the disk once more, and the first run waits for it.
- A damaged copy is made anew, and then holds only what is in the default branch now: a base that was rewritten out of it
  is lost.
- The copy is never cleaned, since runs stand on its commits, and it stays when its project is removed from Reel.
- With one slot the autopilot stands still while the checks of its last pull request run.
- A conflict is still possible when the default branch moves while a run is under way.
