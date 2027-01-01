---
id: adr-20261231-a-run-goes-on-from-a-newer-commit-with-the-same-change
type: adr
status: accepted
date: 2026-12-31
domains: []
paths:
  - domain/nodes/fresh.go
  - domain/nodes/rounds.go
  - domain/nodes/class.go
  - domain/nodes/receipt.go
  - domain/lead/fresh.go
  - domain/lead/tidy.go
  - domain/workspace/workspace.go
  - "adapters/trees/apfs/**"
  - "internal/gitpatch/**"
  - adapters/delivery/laravel/resources/js/components/Dock.vue
summary: "A person continues a run held by a red check on the newest default branch: another run takes its place in a tree of Reel's own, with the same patch, its reviews and its approval; a patch the branch touched is refused, never merged."
---
# A run held by a red check goes on from a newer commit with the same change

## Context

A finished change may stand before a check that is red for a reason outside it
(adr-20261226-a-check-red-without-the-change-is-for-a-person). Once the default branch was mended the run could not use
it: its base never changes, so the only way was to cancel the run and have an agent write, and at T3 a person approve,
the same thing again. Approved by the owner at the gate of REEL-8, 2026-12-30.

## Decision

- **A person's press, "Continue on fresh main", replaces the run by another one** on the newest commit of the default
  branch, with the same change. The old run is `superseded` and keeps its base, so runs stay unchangeable
  (adr-20261221-stages-exchange-only-artifacts-and-runs-are-immutable-nodes). The press is the decision `fresh_base` of the old
  run, and that record alone says that the next run continues it: a run replaced for another class does not.
- **It is offered where a verification did not pass and a check Reel ran is red**, never for a release. Reel says what was seen and not
  whose fault it is. It is the main button only where every red check is red without the change too, or where the author found nothing to
  repair; otherwise sending the change back is. An agent has no tool for it and is refused.
- **The new run works in a tree of Reel's own, whatever its mode** (`Run.OwnTree`, written once). The person's branch is never moved. What
  the old run wrote into the checkout is taken back as after a sending, and where a person changed one of those files since, or the
  checkout stands on another commit, nothing in it is touched and the journal says so.
- **The change is carried whole or not at all.** The default branch may not have touched any path of the patch, and the difference of the
  new tree from its commit has to be the patch byte for byte. Reel merges nothing inside a file: nobody read the result. One
  package, `internal/gitpatch`, gives the form of a patch to whoever makes or compares one.
- **The same patch on another base is the same change.** What was read of it stays read, and its author's node stands in the new run as
  done. Where the documents that bind the change are others on the new base, one reader, `re-review`, reads it once more first; a route
  without that reader goes to the verification.
- **What the person said goes along**: the class, the level, the branch, the answers, the accepted criteria, and the yes to a design, for the text and the
  change are the same. The documents the old run had are given as they are. The count of repairs begins anew, as after "Send back to
  implement". The two runs are one failure for the autopilot.
- **Everything is asked and the tree is made before the old run is touched**: a base with nothing new, or one that lacks commits the run
  began from, the team's settings, the way out. A failure leaves the run waiting as it was and removes the tree.

A run that resolves a conflict continues one too, by Reel's word and with another change (adr-20270101-a-run-of-its-own-resolves-a-conflict-of-the-pull-request).

It changes, and leaves the rest standing:

- of adr-20261224-a-design-waits-for-a-yes-to-the-text-that-was-shown, that an approval belongs to its run: it holds in the runs that continue it;
- of adr-20261226-a-small-fix-runs-in-a-tree-of-its-own-and-asks-one-yes, that a manual run in a tree of its own is a small fix or a release:
  `InCheckout()` asks `OwnTree` too;
- of adr-20261223-an-autopilot-run-starts-from-a-copy-of-main-that-reel-keeps, that a manual run starts from the checkout's commit: a
  continued one starts from the default branch.

## Alternatives

- Cancelling and starting again, as before — rejected: everything is written anew, and approved anew at T3. That was the complaint.
- Giving the run another base — rejected: its earlier checks would speak of another code.
- Merging the default branch into the change, as for a pull request that was sent — rejected: nobody read a merged file, so the reviews
  would be run again.
- Going on in the checkout — rejected: the person's branch would have to be moved.
- Asking for the yes to the design again — rejected: the question would be the same, to the same text.

## Consequences

- An older build does not open a store with these runs.
- What an agent installed into folders git ignores in the old tree does not travel; the new tree gets what every tree is given.
- A default branch that touched a file of the change ends this way on: the page names the files, and the change is sent back or
  begun again.
- Where the default branch is not mended yet the check is red again, and one repair may be spent before the run waits as before.
- Whoever reads something of "this run" asks whether the runs it continues count (`continued`), and whoever reads something of a tree does not
  look past the runs in that tree.
