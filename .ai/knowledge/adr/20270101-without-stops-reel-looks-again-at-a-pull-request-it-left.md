---
id: adr-20270101-without-stops-reel-looks-again-at-a-pull-request-it-left
type: adr
status: accepted
date: 2027-01-01
domains: []
paths:
  - "domain/nodes/**"
  - domain/lead/merge.go
  - domain/lead/resend.go
  - "adapters/delivery/acts/**"
  - domain/lead/discuss.go
summary: Without stops Reel looks again by itself, after 30 min, 1 h and 2 h, at a pull request it left for what may pass, by the same rules of a merge; a person's word since the end keeps it open; it keeps no place, and the person is told after the last look.
---
# Without stops Reel looks again at a pull request it left open for what may pass

## Context

A pull request whose checks were slow, whose forge was silent for half an hour, or whose branch fell behind once too often was left open, and nothing but
"Check again" on the page took it up, also without stops. Most of these reasons are gone an hour later.

The owner said on 2027-01-01: "на автопилоте без подтверждения рил должен все делать сам" (on the autopilot without confirmations Reel has to do everything
itself). The rules below are the coordinator's and the agent's; the owner has not read them. In Jig the agent that leads a task ships again when a merge did not go through.

## Decision

Only for a run without stops in a project without stops. Every other run behaves as before.

- **Reel presses "Check again" itself**, 30 minutes, 1 hour and 2 hours after the end: three times since a person last had it looked at; no other word of theirs begins a new count, but the end of a conversation that held the
  merge counts as that (adr-20270101-a-run-of-its-own-resolves-a-conflict-of-the-pull-request). The wait begins anew
  by the same rules, so the commit Reel sent or made, the checks of that very commit, two green looks, the level, the trust and the questions of a person are
  asked as at any merge. Another commit on the branch or a red check ends it, and a raised version is asked about.
- **Only a reason that may pass is looked at again**: the time ran out, the forge could not be asked or was still merging, or the branch fell behind again after its
  updates. A failed check, a conflict, a review the repository asks for, a closed or draft pull request and another commit are not.
- **What became the person's comes back to Reel by "Check again" alone.** Nothing else that happens, and no state that is as it was before, begins a look.
  The end of a conversation that held the merge is no press either: it lets the merge go on, but not where one of these things happened since the hold. Then the pull request stays
  open as held, with "Check again" on its page, and no message says so. Here the mode of the run alone counts, not that of the project.
- **A person's word is never looked past.** "Leave open", a hold, and a level or an autopilot that was lowered are theirs. A switch of the autopilot, a change of the level, a trust
  given or withdrawn and a disconnection since the end put it in the person's hands for good, also where it was changed back: what stands then is a new word, and it was not said of this pull
  request. So do a later run of the task and a conversation about the run that broke off, whatever came after it, and changed files of git, also once
  they were looked at. While a conversation goes on, Reel does not look, and looks once it has ended.
- **"Do not merge" is offered while Reel means to look again**, also during a conversation, and leaves it open as the person chose. Nothing is asked of the forge then: where the end before it
  left open that the merge went through, the new one says so too, and the person is told.
- **That Reel means to look again is written with the end** (`pull.looks`), and only where it may. An end of before this rule has no such event and stays the person's, who was told so.
- **It keeps no place of the autopilot**, neither between the looks nor during one, so the queue goes on.
- **The person is told once**, when the last look has failed or has found what does not pass, when a conversation broke off, when files of git changed, or when it is found merged. Meanwhile the page says when Reel looks again. Who takes the autopilot, the level or the
  trust back is not told of what they did; the page lists the pull request as theirs from then on.
- A look of Reel's own begins no new count of the conflicts that runs resolve; only a person's press does.

It replaces, for the mode without stops alone:

- of adr-20261223-a-merge-follows-the-latest-checks-on-an-up-to-date-branch, that only a person has a pull request that was left open looked at again, and that a run that is looked at again takes its place
  again: not for a look of Reel's own;
- of adr-20270101-without-stops-reel-merges-what-it-could-not-check-and-writes-it-down, that a pull request that waits for its checks keeps a place: not during such a look;
- of adr-20270101-a-run-of-its-own-resolves-a-conflict-of-the-pull-request, that the end of a conversation that held the merge counts as "Check again": not where the pull request became the person's meanwhile.

It extends
adr-20261225-a-person-pauses-a-run-and-stops-a-stage: a merge can be held while Reel means to look at it again.

## Alternatives

- A longer wait in place of looks — rejected: the run would keep its place, and the queue would stand for hours.
- Looks without an end — rejected: a check that never ends would be waited for for ever, and nobody would be told.
- A migration for the new record — left out, as for the sending of the same day: an older build writes over none of it. It would take a look of Reel's own for a person's "Check again", merge by the
  same rules, and begin no further one; a migration would close the way back.
- Every left pull request of the past too — rejected: a person may have left it open on purpose after Reel had told them that it does not look again.

## Consequences

- Up to four waits and three pauses, some five and a half hours with the usual limit, may pass before the person hears of a check that never ends.
- A branch that falls behind may be brought up to date three times more at each look.
- Switching the autopilot off during a look does not stop that merge, as at the first wait: "Do not merge" and a lower level do.
- A Mac that slept past the time looks right after it wakes.
