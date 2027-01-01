---
id: convention-tasks-live-in-the-tracker
type: convention
status: active
domains: []
paths:
  - "**"
summary: New work is a card in the REEL project of the tracker; the task is filed in the project only when it is started, under the card's number, and the agent moves the card each time the task moves.
---
# A task is created in the tracker, and its card moves with it

## Practice

- **New work is a card first**, in the `REEL` project of the tracker (YouTrack), in `Backlog`, with its priority,
  its "depends on" links and its assignee: a card gets one as it is created, never later. The owner, 2027-01-01: "Не забывай в
  задачах указывать исполнителя" (do not forget to name who does a task). Nothing is filed in this repository yet: no `jig task new`, no place in `jig queue`.
- **The task comes into the project when it is started.** File it under the card's number, `REEL-35-short-name`, with the
  description from the card, give it its priority in the queue, and start it at once.
- **When the task moves in the project, move its card in the same step:**

  | The task in the project | The card |
  |---|---|
  | started, resumed or taken back for a fix | `In Progress` |
  | paused | `Paused` |
  | `ready`: checked, its pull request on the way or open | `Ready` |
  | landed and closed (`consolidated`) | `Done` |
  | abandoned | `Won't fix`, with the reason in a comment |

- **Read the card before moving it.** If a person has put it somewhere this table does not expect, leave it there and ask.
- **When the tracker cannot be reached**, go on with the task, say which card was not moved, and move it later.
- **A task filed before 2026-12-30** stays in the queue under its old id, and its card is there already. When it is started,
  it is filed again under its card's number, as `AGENTS.md` says; abandoning the old id does not move the card.

## Example

The card `REEL-35` was created first. Then `jig task new REEL-35-tracker-leads-tasks` and `jig task start` followed, with
the card in `In Progress`; it goes to `Done` once the pull request is merged and the task closed.

## Rationale

The owner wants one place that shows all the work and where each piece stands. Two lists of work not started yet would drift
apart, so the tracker holds it, and the project holds only what is in work. Stated by the owner, 2026-12-30.

Jig does not move cards, so the agent does. Reel has a mover of its own
(adr-20261227-a-program-moves-the-card-and-never-twice); once it leads this project's board, it moves them instead.
