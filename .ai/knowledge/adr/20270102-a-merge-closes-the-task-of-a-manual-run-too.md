---
id: adr-20270102-a-merge-closes-the-task-of-a-manual-run-too
type: adr
status: accepted
date: 2027-01-02
domains: []
paths:
  - domain/nodes/close.go
  - domain/nodes/pull.go
  - "adapters/delivery/laravel/handlers/runs/**"
  - adapters/delivery/laravel/resources/js/components/NodePanel.vue
summary: The merge of a run started by hand closes its task as an autopilot's does, a small fix included; runs merged before this are left alone, and the page says why a task stays open.
---
# A merge closes the task of a run started by hand too, unless it was merged before this

## Context

Reel closed in Jig only the tasks of its autopilot (adr-20261224-reel-runs-the-projects-checks-itself). On the trial of 2027-01-02 the pull request of a manual run was merged, the page said
"Merged", and the task stayed active and in the queue. Nothing said that it waited for the person, Reel has no press for it, and once Reel leads its own project nobody runs Jig beside it.
The plan `task-to-the-merge` had agreed on 2026-12-31 that the merge closes such a task, but not that of a small fix. The task of this change is the later word and names the small fix too;
what is not in it was decided by the agent in an unattended run.

## Decision

- **A merged manual run closes its task as an autopilot run does**, by the same code with the same refusals, and the queue is pruned. A small fix, a release, and a run that resolved a
  conflict are no exception. The notes of a release that are written again have no stage of the knowledge, so no report of it is asked there.
- **The merge itself says so**: `task.to_close` is written in the transaction of `pull.merged`, for manual runs alone. So a stop of Reel between the merge and the closing loses nothing.
- **A manual run whose merge an earlier version recorded has no such event, and Reel leaves it alone**: it closes nothing and writes nothing, since the person may have closed that task already. They
  close it in Jig, as before. A merge that this version is the first to see closes the task, however old it is: the person was told nothing of it yet.
- **Whoever merged counts as in adr-20261225-a-merge-counts-whoever-made-it.** With a commit of somebody else on top of Reel's work the task is closed. Where the merge is not proved to hold
  that work, as after a rebase, there is no `pull.merged`: the task stays open and the page says that it may have been merged.
- **Without trust, or while files of git were changed by a check, no task is closed**, in any mode, and nothing is written. It is asked about again at each turn, as while a session of Jig
  holds the task. Until now an autopilot run was closed all the same.
- **The page says it beside "Merged"**: that the closing waits, and for what, or that the task stays open, why, and what to do. What was left open is final: Reel does not try again.
- **The autopilot does not take a merged task again**, closed or not, unless a person gives it back. That held before: any run of a task keeps it from being taken.

It changes, of adr-20261224-reel-runs-the-projects-checks-itself, that only the tasks of autopilot runs are closed, of
adr-20261224-reel-sees-a-risk-test-fail-without-the-change, that every task Reel will close is marked `ready` first, and of
adr-20261226-a-small-fix-runs-in-a-tree-of-its-own-and-asks-one-yes, that the task of a merged fix stays open.

## Alternatives

- One mark for the whole journal since when manual runs close, as `pull.watching` is — rejected: two loops write merges, and one written just before the mark would stay open for ever.
- To write "left open" for what was merged before — rejected: false where the person has closed the task.
- To close those too — rejected: old tasks would be closed without a word, all at once, after an update.
- A press that closes the task — rejected: the person said yes to the merge already.

## Consequences

- A manual run with a later run of the same task leaves it open for good, also when the later one is cancelled, as the autopilot's does.
- A manual run is not marked `ready` in Jig before the merge; only an autopilot run is.
