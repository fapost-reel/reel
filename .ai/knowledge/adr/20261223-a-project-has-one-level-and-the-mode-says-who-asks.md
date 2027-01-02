---
id: adr-20261223-a-project-has-one-level-and-the-mode-says-who-asks
type: adr
status: accepted
date: 2026-12-23
domains: []
paths:
  - "domain/lead/**"
  - "domain/nodes/**"
  - "domain/reach/**"
  - "adapters/tasks/**"
  - "adapters/runtime/ship/**"
  - "adapters/store/**"
  - "adapters/delivery/laravel/handlers/autopilot/**"
  - "adapters/delivery/laravel/handlers/runs/**"
summary: A project has one level, a merge by default; the autopilot goes there by itself and a manual run asks before it sends and before it merges; which queued task is taken, and what suspends it.
reviewed_at: 2027-01-01
---
# A project has one level, and the mode of a run says who is asked

## Context

The autopilot now takes tasks by itself. adr-20261222-reel-ships-the-work-itself has a pull request as the default level,
lets every run send without a question, and asks for a second yes when Merge is chosen. An autopilot that stops at a pull
request leaves the person a pile of them, while a task they start by hand is one they want to look at. Jig keeps the two
questions apart: `agent.git` and `autopilot.git` say how far, `autopilot.unattended` says whether anybody is asked. The
owner decided on 2026-12-23: the level belongs to the project, the autopilot merges without them, and in manual mode Reel
waits for the person at every gate.

## Decision

- **A project has one level**, a *merge* by default, chosen on the page beside the autopilot's switch. A run still goes as
  far as the nearer of the one it began with and the present one.
- **The mode of the run says who is asked.** The autopilot goes to the level by itself: switching it on is the yes. A
  manual run waits for the person's yes before anything leaves the machine, having shown it, and at the level merge once
  more when the checks have passed. Since adr-20270102-a-conflict-of-a-manual-run-is-resolved-too that first yes covers the resolution of a later conflict. A task the person starts is manual also while the autopilot is on.
- **The yes to a merge is for the commit that was seen.** The run has ended and holds no slot while it waits. After the
  yes the checks are looked at again. How a merge is done, after green checks and past no rule of the branch, stays.
- **It takes the most urgent task that Jig would advise.** One that waits for a task that is not closed is left, and so
  is one that is paused, was started in Jig, is held by a live session of Jig, has no goal, stands on an epic or is a release. A class with no route is
  passed over. The scheduler never writes the queue.
- **A run starts from the default branch of origin as it was last fetched** on this machine, or from the checkout's commit
  when there is none: what a person has checked out must not decide.
- **Nothing that fails before a run repeats itself for ever.** What only a person can mend suspends the autopilot with
  the reason: a refusal to send that a repeat does not change, a process or a queue that cannot be read, no commit, a tree that
  cannot be made. The network or a busy database is tried again after a pause. A task whose start is refused is left alone
  for a while, and the others go on. Since 2027-01-01 the suspension is tried again by itself without stops
  (adr-20270101-without-stops-a-limit-and-a-suspension-pass-by-themselves).

It replaces, and leaves the rest standing: of adr-20261222-reel-ships-the-work-itself, that a pull
request is the default level, and that the level itself is the yes to sending and to merging a manual run; of adr-20261222-a-project-autopilot-has-two-modes, that only a failed attempt or three failed
runs suspend the autopilot. Its switch now also says yes to the level: an autopilot with stops sends and merges by itself
too, and asks only where the run needs a decision.

## Alternatives

- A level for manual runs and another for the autopilot, as Jig can have — rejected by the owner: the mode already says
  who decides, and two levels are one more thing to keep in mind.
- A merge by default with no question to anybody — rejected: the tasks a person starts would merge without being read.
- Keeping a manual run open until its merge — rejected: it would hold the checkout while the checks run.
- Ignoring dependencies until Reel can edit them — rejected: work without its base would be merged by itself.
- Fetching before each start, as Jig does — put off: Reel may not write the person's `.git`, and everything it reads at a
  commit is read there. Until then the next run may start without what the last one merged.
- Trying every failure again — rejected: an account that is not chosen stays so all night, and nobody sees why.

## Consequences

- With the autopilot on, work reaches the main branch, and whatever deploys from it, without anybody reading it. The checks
  of the repository are what stands before it.
- A run on an old base may end in a conflict; its pull request is then left open with the reason, or the conflict is resolved by another run
  (adr-20270102-a-conflict-of-a-manual-run-is-resolved-too).
- A task that waits for one Reel finished is taken only once that one is closed in Jig's files.
- An autopilot switched on before this decision was switched off once by the update: that was no yes to a merge. A project that stood
  at the old default, a pull request, without a person having chosen it, stands at a merge since; its manual runs ask first.
- Reel works beside Jig in one project, which adr-20261221-reel-is-a-separate-successor-of-jig did not foresee before
  attach exists: Reel leaves what a session of Jig holds, but Jig does not see what Reel runs.
