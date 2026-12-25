---
id: adr-20261225-a-merge-counts-whoever-made-it
type: adr
status: accepted
date: 2026-12-25
domains: []
paths:
  - "domain/lead/**"
  - "domain/nodes/**"
  - "domain/forge/**"
  - "domain/hooks/**"
  - "adapters/forge/**"
summary: Reel watches the pull requests it does not merge and records a merge by anyone once the run's commit is proved to be in it; opened is a second moment for scripts, and an upgrade starts none.
reviewed_at: 2026-12-25
---
# A merge counts whoever made it, once it is proved to hold the run's work

## Context

Reel knew of a merge only when it made it. A run of the level Pull request, one left open and one whose person was asked about the
merge were watched by nobody: a merge by a person started no script, released no waiting task and closed none. The owner asked for
that, and for a second moment, at the gate of `project-hooks`, 2026-12-24.

## Decision

- **A merge is one event, `pull.merged`**, whoever made it, written once for a run. Scripts, waiting tasks and the closing of a task
  follow from it alone.
- **Reel asks; nothing is pushed to it.** What the wait for a merge does not look at is watched on a loop of its own (`domain/lead/watch.go`)
  until it is merged or closed: one look at a time, the rarer the older the pull request. It holds no merge, run or place, and a
  failure says nothing but in the debug log.
- **Merged is written only when it is proved**: the forge says so, the commits of the pull request hold the commit the run sent, and it
  went into the default branch. A squash and a rebase by the forge's button leave those commits as they were, and a commit added on top
  is a person's own business. All else that was merged is unknown: the watch ends, the page says it may have been merged, nothing follows. The wait
  for a merge holds what it finds merged to the same proof.
- **The time is the forge's** (`OccurredAt`), or the end of ship where it says none. A merge from before the yes to the scripts, or
  from before Reel first watched (`pull.watching`), starts none, so an upgrade fires nothing. The day after which a script waits for a person counts from
  that time.
  `REEL_AT` stays when Reel recorded it, as the owner approved it.
- **"Do not merge" holds Reel, not the person.** Closed without a merge ends the watch and starts nothing.
- **`opened` is the second moment of `.reel/hooks.yaml`**, on the same records. Its event, `pull.opened`, is written in the transaction that ends
  ship, once for a run. A yes to a list of `merged` alone stands: such a list keeps its digest.

It changes, and leaves the rest standing:

- of adr-20261225-a-projects-scripts-run-after-a-merge-once-allowed: that the one moment is a merge by Reel, and that the day counts from Reel's record;
- of adr-20261223-a-merge-releases-the-tasks-that-wait: that Reel does not see a merge a person made.

Jig tells a landing from the branch in the task's `state`: its commits or their patch in the base branch, or the pull request of that branch.
Reel writes no branch there, so it asks for the pull request its run sent, and for the commit in it, since scripts with a person's rights follow.

## Alternatives

- A webhook of the forge: rejected, a Mac behind a router cannot be reached, and it needs rights on the repository.
- `State` of the port for the watch: rejected, it reads every check, and a fault there says nothing of a merge.
- Proof by the last commit alone: rejected, a colleague's fix or the forge's "Update branch" would hide the merge.
- Taking a rebased or force-pushed branch for the run's work: rejected, nothing shows that it still is.
- Looking for the commit in the default branch: rejected, a squash leaves none there.

## Consequences

- A merge is noticed up to 5 minutes later for a new pull request, up to a day later for an old one.
- A branch that was rebased, also by GitLab's own Rebase button, is unknown. A person closes such a task and runs its scripts by hand.
- A pull request at the level Pull request that was closed, reopened and merged is not seen. At the level Merge "Check again" looks once more.
- An older Reel does not take a list with `opened`, and says so at the merge.
