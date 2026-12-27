---
id: adr-20261227-review-rounds-are-counted-from-readings-of-the-forge
type: adr
status: accepted
date: 2026-12-27
domains: []
paths:
  - "domain/external/**"
  - "domain/forge/**"
  - domain/nodes/reviews.go
  - domain/lead/reviews.go
  - "adapters/forge/**"
  - adapters/store/sqlite/switching.go
  - cmd/reel/parent.go
  - cmd/reel/switcher.go
  - domain/builds/builds.go
summary: Reel reads the reviews of every pull request it sent as events with a snapshot, counts rounds per commit and reviewer as Jig does with bots apart, says 'no data' instead of a guess, and lets the forge's approval end the one external stage of a route that waits for it.
reviewed_at: 2026-12-27
---
# Review rounds are counted from readings of the forge, and its approval ends an external stage

## Context

After ship a pull request waits for people, often longer than the run worked, and Reel knew only that somebody pressed "End the wait". The
specification asks for external review rounds per reviewer, for three waits (request to review, review to fixes, fixes to the next review) and for
external stages that the forge ends. Jig counts such rounds already, once, after a task is closed. Approved by the owner at the gate of
`forge-reviews-and-rounds`, 2026-12-27.

## Decision

- **A round is Jig's**: the reviews of one commit. A review of another commit than the one before begins the next; the author's own are none. Beside
  the rounds of the pull request Reel counts those of each reviewer by the same rule. A commit by which Reel itself brought the branch up to date
  counts as the commit it was made on.
- **Bots are counted apart.** They have rows of their own and are in no round of the pull request.
- **What is not known has no number.** A reviewer nobody asked by name has no wait for the first review, and without the pushes there is no wait for
  fixes: the page says "no data" and why, never 0. The time of a push is never taken from the date of a commit.
- **A second signal, `approved`, ends an external stage.** The adapter says since when the pull request is approved, by the rules of its forge: on
  GitHub its own decision, or, where it gives none, the last words of the people who may write, a bot's left out. One stage of a route may wait for it. A person may end such
  a stage too, and it is theirs alone once the pull request is over or its reviews are not read; Reel tells them so once.
- **A reading is an event with a snapshot.** What was read goes into the content store, and `pull.reviews` names its digest, only when something
  changed. `pull.reviews_unread` says why nothing is read. The rounds are counted when they are shown, so a better rule counts old runs anew.
- **The stage ends in the transaction of the reading**, with the time of the approval, no earlier than the stage began. No number of an event is
  needed there: the stage is found by its signal, and a route has one.
- **A loop of its own reads**, beside the watch for merges and with its times, every pull request a run sent, until its end was read once.
- **A reading is no move of the run.** Whoever asks what last happened to a run passes over it (`nodes.LastMove`), or a comment of a bot would hold
  the merges of a project longer.
- **A reading is no work either.** Going back to the build before asks for the last event that is no reading (`sqlite.LastWork`): the first reading
  comes right after an update and would close the way back, while what goes with the copy is read again. The end of a stage counts as work.
- **An empty migration, `0026_reviews`**, has an older build refuse the records, since it would count a merge question and the hold of a release from
  the last reading.

It changes, and leaves the rest standing, of adr-20261225-an-external-stage-is-events-after-a-completed-run: that the one signal is `person`, and that
a wait is always ended by the number of its event. Of adr-20261226-stable-takes-only-a-release it changes that the copy may be put back only while
the journal has no new event: readings of reviews are passed over. The owner approved both this and the migration on 2026-12-27.

## Alternatives

- The rounds in a table, or in `observations` — rejected for now: they follow from the reading, and nobody else asks for them yet.
- One reading after the end, as Jig does — rejected: a stage would end days late.
- Rounds that count bots — rejected by the owner: a bot gave five rounds where a person gave one.
- The end of a stage by any approval — rejected by the owner: the forge knows how many are needed and whose.
- A webhook — rejected: Reel runs on a person's machine, which nothing outside can reach.
- No migration, as an older build overwrites nothing — rejected: it would misread two times, and the rule asks for a migration then.

## Consequences

- Reviews on GitLab are not read yet (`forge.ErrNoReviews`): the page says so, and a stage with `approved` is the person's to end there.
- GitHub names no hidden team, and closes its list of pushes to some tokens: both are said, not guessed.
- An approval that was taken back before Reel looked ends nothing, and a stage that has ended does not begin again.
- A pull request that is opened again after its last reading is not read any more.
- An older Reel refuses a process file with `approved`.
- A parent of an older program knows only the old rule: the page offers to go back, the parent refuses with its reason and starts the current build
  again. The one started at login is renewed only when that start is turned off and on.
- After the update every pull request that Reel ever sent is read once.
