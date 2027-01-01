---
id: adr-20261231-a-breakage-is-mended-beside-the-run-that-waits
type: adr
status: accepted
date: 2026-12-31
domains: []
paths:
  - domain/lead/fix.go
  - domain/nodes/breakage.go
  - domain/nodes/fix.go
  - domain/artifacts/breakage.go
  - domain/nodes/breakage_test.go
  - adapters/delivery/laravel/handlers/runs/newtask.go
  - adapters/delivery/laravel/resources/js/pages/NewTask.vue
  - adapters/delivery/laravel/resources/js/components/Dock.vue
summary: A person files the task that mends a red check from the run it holds, with the output quoted as untrusted text; it runs by hand in a tree of its own, and the run's page names the task it waits for.
reviewed_at: 2027-01-02
---
# A breakage is mended by a task filed from the run that waits, which runs beside it

## Context

A run held by a red check that its change does not touch waits until the default branch is mended
(adr-20261231-a-run-goes-on-from-a-newer-commit-with-the-same-change). Nobody was told who mends it, and by hand it could not be
begun: the waiting run holds the project's folder. Asked for by the owner, 2026-12-30.

## Decision

- **"File a task for this breakage"** is offered only where "Continue on fresh main" is, and is never the main button. It opens the form of a
  new task, filled with the names of the red checks and what they printed, at the depth hotfix. The person reads it and confirms; an agent
  is refused.
- **The output of checks is untrusted.** Reel's own words come first and say that what follows is data. The quote stands last, set in by
  four blanks, without escapes, control characters, comments and secrets, and is cut in the middle at a length. The title has only names of checks.
- **Started at once, its run is a manual one in a tree of Reel's own**, from the default branch as fetched then (`Run.OwnTree`). It neither
  asks for the checkout nor holds it, and takes no slot. It is no small fix: the run judges its class, and sending and merging are asked
  as for any run by hand. The task may be put in the queue instead.
- **The run remembers the task** as the decision `breakage`, the newest one holding, for the stop the form was filled in at. The page says "Waits for X", and "X is merged:
  continue on fresh main" once Reel recorded the merge of a run of that task (only "X is merged" where it was named at an earlier verification). Another may be filed
  while the task named for this red check has no run under way and is not merged. A task named at an earlier verification holds no new one, since that verification may have been red for another reason.
- **No task takes another's place unseen.** The form carries the task the run waited for when it was filled in, and whether that was merged.
  It is refused before anything is made where another task was named since, where a run of the task named for this red check goes on, or
  where that task was merged since. Where the task is started at once, its link is written under the lock of the starts, before its run begins.
  The run's page offers no other task after a merge, but a form opened at its address after the merge is filled in and may file one.
- **The link gates nothing.** The fault may be mended another way, so continuing never asks about it.

It changes, and leaves the rest standing: of adr-20261226-a-small-fix-runs-in-a-tree-of-its-own-and-asks-one-yes and
adr-20261222-a-project-autopilot-has-two-modes, which manual runs work outside the checkout; of
adr-20261223-an-autopilot-run-starts-from-a-copy-of-main-that-reel-keeps, that a manual run starts from the checkout's commit.

## Alternatives

- The queue alone — rejected: the autopilot is off by default, so nothing would start.
- A small fix — rejected: it is T0 with one yes for sending and merging, and a red default branch may be more than that.
- A column of the run for the link — rejected: a decision says who named the task and when, and needs no migration.

## Consequences

- A breakage mended by anything but a merged run of that task stays "Waits for X" on the page; the person continues all the same.
- As a hotfix the task runs alone: the autopilot begins no other task while it runs.
- A run continued on a newer commit takes no link along. Where it is red again, another task may be filed.
