---
id: adr-20270102-a-conflict-of-a-manual-run-is-resolved-too
type: adr
status: accepted
date: 2027-01-02
domains: []
paths:
  - "domain/nodes/**"
  - "domain/lead/**"
  - "adapters/delivery/laravel/handlers/runs/**"
  - adapters/delivery/laravel/resources/js/components/MergeAsk.vue
  - adapters/delivery/laravel/resources/js/components/SendPreview.vue
summary: A conflict of a manual run's pull request is resolved by a manual run in a copy of its own, with no second Send and also while the autopilot is off; the merge is asked about again, and the question names the conflict.
---
# A conflict of a manual run is resolved by a run of its own too, and its merge is still asked about

## Context

Only the autopilot's pull requests had a conflict resolved (adr-20270101-a-run-of-its-own-resolves-a-conflict-of-the-pull-request). That of a run started by hand
stopped with "it conflicts with its base branch", and the person took the conflict out themselves. The owner said on 2027-01-02: "Он должен сам разрешать
конфликты в любом случае. Шип ему подтвердили" (it has to resolve conflicts itself in any case; the ship was confirmed to it). The rest is the coordinator's and the agent's.

## Decision

- **The run that resolves a conflict of a manual run is that of the earlier decision**, with its copy, its reader, its count of lost edits and its limit of two. It stays
  manual: it takes no place of the autopilot, goes on while that is off or suspended, and every stop in it waits for the person.
- **The yes to sending covers the resolution**, which goes only into the pull request that was sent, so no second one is asked for at the level Merge. Under any other level it is
  shown before it is sent, or not sent at all. The page says so before the press.
- **The merge is asked about, whatever was said before.** A yes to the merge, "Send and merge" of a small fix included, was for the commit that was shown. The question and the message
  name the conflict, and the question what is left of each side in each file, in the words of the one who resolved it.
- **While the question about a merge waits, the forge is not asked**, as for the autopilot. A conflict that arises meanwhile is found after the person's "Merge", resolved, and asked about again.
- **Runs that were sent before this are no exception** while they wait to be merged. One that was left open stays so until "Check again".

It changes, of adr-20270101-a-run-of-its-own-resolves-a-conflict-of-the-pull-request, that only the autopilot's runs are resolved, and, of
adr-20261223-a-project-has-one-level-and-the-mode-says-who-asks, that everything a manual run sends was shown first. Of
adr-20261226-a-small-fix-runs-in-a-tree-of-its-own-and-asks-one-yes it changes that a yes to sending a small fix is to its merge too: in a run that resolves, it never is. Of
adr-20261222-a-project-autopilot-has-two-modes and adr-20261223-an-autopilot-run-starts-from-a-copy-of-main-that-reel-keeps it changes that a manual run is started by a person, in the
main checkout and from its commit: this one Reel starts, in a tree of its own, from the tip of the default branch. A release stays as it was, and so does a change of a shared file.

## Alternatives

- To make the resolving run one of the autopilot — rejected: it would wait for a place and behind a hotfix, stop with the autopilot, and could merge with no question.
- To show the resolution before it is sent — rejected by the owner's words; the question about the merge shows what became of the conflict.
- To look for a conflict while the question waits — left out: the forge would be asked for as long as a person does not answer, and the autopilot does not do so either.

## Consequences

- The person's checkout is not used: another manual run may hold it meanwhile.
- A daemon that stops in the middle leaves the resolving run waiting for the person, as any manual run.
- An older build asks for a second "Send" in such a run and sends nothing without it.
