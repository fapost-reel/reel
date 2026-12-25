---
id: adr-20261225-an-external-stage-is-events-after-a-completed-run
type: adr
status: accepted
date: 2026-12-25
domains: []
paths:
  - "domain/external/**"
  - domain/nodes/external.go
  - "domain/process/**"
summary: An external stage stands in the route after ship and its waiting is events of the completed run, never a node; the person ends it by the number of its event, and no merge waits for it.
reviewed_at: 2026-12-25
---
# An external stage is events after a completed run, not a node

## Context

adr-20261221-the-external-contour-is-ports-for-board-channel-and-forge says that external stages are nodes with no executor that end on a
signal. Since then a run ends with ship, and what follows it, the merge and the project's scripts, is kept as events of the completed run. A team's
review or a check by hand takes days, while a run that is not finished holds its task and its checkout. Approved by the
owner at the gate of `external-stage-nodes`, 2026-12-25.

## Decision

- **An external stage stands in the route and never in `nodes`.** The process file gives it by one field, `signal`, and it comes after ship. The
  route keeps such stages apart (`Route.External`), so nothing that goes through `Route.Stages` meets a stage nobody runs.
- **Its waiting is events of the run**: `external.waiting` and `external.ended`. The first stage begins in the transaction that completes a run
  whose pull request was opened; the next one begins in the transaction that ends the one before.
- **The run is `completed` all the while.** The wait takes no place of the autopilot, no task and no checkout, and its time is in neither the work
  nor the waiting for the person: it is a third figure.
- **A wait is ended by the number of its event** (`Engine.EndExternal`), so a second press, an old page or a late signal cannot end the next stage.
- **The one signal is `person`**: the person says on the page that it is over. That says nothing of whether the work was good.
- **A merge does not wait for an external stage, and an external stage does not look at a merge.** Reel cannot tell from a merge whether what it
  waits for outside is over.

It changes, and leaves the rest standing:

- of adr-20261221-the-external-contour-is-ports-for-board-channel-and-forge, that external stages are nodes and obey the rules of nodes;
- of adr-20261222-reel-ships-the-work-itself, that ship is the last stage of the route: it is the last that Reel carries out, and the run still ends with it;
- of adr-20261222-reel-looks-like-a-trace, that every row carries a bar on the common time scale: the row of an external stage says its time in words.

## Alternatives

- Rows in `nodes` — rejected: a completed run would hold a node that is not finished, with no executor, and its state would stand in two places.
- A run that does not complete until the signal — rejected: it would hold the task and the checkout for days.
- A table of waits — rejected: the journal is enough, as for merges and scripts.
- An external stage before ship — rejected for now: there is nothing outside to look at before the pull request.
- A merge that waits for the external stages — rejected by the owner: the forge's own rules say what a merge needs.

## Consequences

- A run with an external stage and no pull request, at the levels below Pull request, begins none; the page says so.
- When the outcome of ship was unknown and the person repeats it, the wait counts from the end of the repeat, not from the opening of the pull request.
- An older Reel refuses a process file with `signal`, a field it does not know.
- Whoever brings the first signal of a machine (the forge, the board or the channel) adds its name to `domain/external`, and to `EndExternal` the signal and the
  time of what happened outside. What it may do is in convention-core-ports.
- A wait nobody ends stays open for good, and nothing reminds of it.
