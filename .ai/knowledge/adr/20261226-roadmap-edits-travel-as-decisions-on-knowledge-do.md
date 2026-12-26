---
id: adr-20261226-roadmap-edits-travel-as-decisions-on-knowledge-do
type: adr
status: accepted
date: 2026-12-26
domains: []
paths:
  - domain/lead/roadmap.go
  - domain/nodes/filechange.go
  - domain/jigformat/roadmap.go
  - "adapters/delivery/laravel/handlers/specs/**"
summary: A person's roadmap edits on the specs page (file, link, check) go out as one commit and one pull request per press, compared item by item before sending and before the merge; tasks are filed before the set is recorded.
reviewed_at: 2026-12-26
---
# Roadmap edits travel as decisions on knowledge do

## Context

A specification's roadmap says which items are filed and which are done. On the specs page a person files a task from an item,
links an item to a task that is there, and checks an item whose task merged. In Jig those edits gather on a branch `spec/<id>`
and a person ships it. In Reel the person presses a button, so the program has to write, send and merge the edit, as it already
does for the team's file and for decisions on knowledge. The roadmap differs from both in one way: other work edits other lines of
it all the time, so comparing the whole file with what the person saw would refuse almost every set. Decided by the agent under
the owner's word to decide alone (2026-12-26); the owner chose the look, the person's press for a check and one pull request per
set on 2026-12-25.

## Decision

- **A set of roadmap edits is the third kind of change Reel sends**: one commit of one `.ai/specs/<id>/roadmap.md` that is there,
  one branch and one pull request for each press, as far as the project's level. A set is of one specification. The autopilot
  never sends one.
- **What the person saw is the items chosen, not the file**: each by its handle, with its text, phase, mark and task as shown.
  They are compared with the default branch when the set is sent and again right before Reel merges; one item that is another by
  then sends or merges nothing. The rest of the roadmap may change meanwhile.
- **Tasks are filed before the set is recorded**, all in one batch that writes the queue once, under a lock of the project, so the
  roadmap never names a task of somebody else's. A dependency the roadmap's "after:" names is written only on a task of the set or
  one that is queued; the page says which it cannot hold.
- **A task that is there is linked** by adding its `Spec:` line, only to a task Jig has not started and no run has read; one
  that is outside the queue, was never queued and names this specification is queued with the set. That is also the way out of a
  set that filed tasks and was not recorded or not merged.
- **An item is checked only once its task is known to have merged**; an item that is checked already drops out, and a set with
  nothing left is not sent.
- **A set holds its items** until it is merged, its pull request is closed or its branch is gone; an item whose edit stands on the
  default branch already is held no more. **A specification with an open epic, or with Jig's edits waiting on `spec/<id>`, takes no set**, before the
  sending and before the merge.
- **The team's rules hold when it is sent and again right before the merge.** With scripts in `hooks.*` no pull request is
  opened for a set.

It extends adr-20261224-decisions-on-knowledge-travel-as-the-teams-file-does with a third kind, and
adr-20261224-the-projects-scripts-guard-three-gates with a fourth case in which the scripts hold the pull request back. The rest
of both stands.

## Alternatives

- The whole file compared, as for knowledge — rejected: any merge of another task's roadmap edit would refuse the set.
- The set recorded first and the tasks filed by the sending loop — rejected: a new state, with restart rules, for the same
  guarantee; the half-way case is closed by linking.
- Reading the roadmap of `spec/<id>` to show Jig's waiting edits — rejected for now: the page leaves that specification alone.
- Reel checking a merged item by itself — rejected by the owner, 2026-12-25: it would send what no person saw.
- A table of its own — rejected for the reasons the decisions on knowledge gave.

## Consequences

- A crash between filing the tasks and recording the set leaves tasks no item names; the page offers them under "One that is
  there".
- The commit message carries no item text: what the roadmap says can name people or close issues.
- A set merged and then reverted by hand keeps holding its items: at the level Commit or Branch until its branch is removed, at
  the levels Pull request and Merge for good, since its merged pull request answers for it. Jig can still edit those items.
- An older Reel refuses a database that holds the new kind.
