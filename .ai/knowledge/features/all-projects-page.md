---
id: feature-all-projects-page
type: feature
status: active
domains: []
paths:
  - adapters/delivery/laravel/handlers/projects/overview.go
  - adapters/delivery/laravel/resources/js/pages/Projects.vue
  - adapters/delivery/laravel/resources/js/components/ProjectList.vue
  - adapters/delivery/laravel/resources/css/projects.css
  - adapters/delivery/acts/ahead.go
summary: Where each number on the card of a project comes from, how a project is added and disconnected there, what a dead folder does, and what keeps it fast.
reviewed_at: 2026-12-29
---
# The page of all projects

## What

`/` shows a card for each project of this Mac, two in a row, with three numbers: what waits for the person, what is under way, what is in the queue.
Each leads to its place, and "Open" to the project. "Connect project" stands in its head and leads to the page that connects or adds a folder; above the
projects stand the folders that are being connected and are no projects yet. A project is disconnected here
(feature-disconnect-a-project). The Reel logo in the rail, or in the title in a narrow window, leads back here from any page. With no project it is the page that leads to connecting the first one.

## Why

Before it `/` opened one project, and what another one needed was seen only by going there.

## Constraints

- It counts nothing itself. What waits is `acts.ForPerson`, what goes on is the unfinished rows of the list of runs (`frame.Unfinished`), a queue
  is `queue.Read`, and `queued` and `underWay` in `resources/js/queue.ts` count it for this page and the queue's own. So a number here and on
  the project's page cannot differ, but for a change between two visits.
- It says **how much** waits and where. What it is and the decision are in the project: there is no question's text, no reason and no draft here.
- A fault of one project stays in its card. A folder that is gone, cannot be read or does not answer within 3 s is named where the queue
  would be, and its runs, which are in Reel's records, are still shown. A reading of a hanging folder cannot be called off, so the folder is not asked
  again until that one ends: else each refresh would leave one more behind.
- A finished run must not cost a query. `acts.Ahead` reads the events all lists ask for once, for every run, and answers from
  memory; a family of events it does not hold goes to the store as before. Whoever has `ForPerson` or `standingOf` read another family adds it
  there, or the page slows down with every finished run. `TestFinishedRunsCostNoQuery` in `overview_test.go` holds it.
- The queues are read at every refresh, unlike in the frame of a project's pages: a run that starts changes its queue too. The page therefore refreshes
  once a second at the most (`pause`).
- A folder an agent has read stands under "Being connected" before it has a branch, since its documents wait there. So does one the person answered about, with the answer where it is not a yes.
- Adding a folder leads to its settings, and to the board there where the default branch describes one: its moves wait for a yes
  (adr-20261229-a-tracker-set-up-while-a-folder-is-connected-goes-with-its-commit).
- "Being connected" (`BeingConnected.vue`, `GET /connect/rows`) starts git for each folder, so it is read when the page opens and when the
  window gets the focus, never with the refresh.
- The whole look is in `ProjectList.vue` and `projects.css`.

## Known limits

- A stage outside Reel that ends with the person's word, and a script after a merge that waits for them, are not counted under what waits. A question about a
  card of the team's board or a message to the team is, and its run counts under what goes on as well: it waits for nothing.
- A task that Jig's own autopilot stopped for the person counts under "under way in Jig" and not under what waits: `acts.ForPerson` knows Reel's runs alone.
  The queue's page says that it waits.
- The page of one project whose folder does not answer still hangs with it, as before.
- Jig's own changes of a queue leave no event: they show at the next refresh or when the window gets the focus.
- Ten projects of 300 runs of 40 events each, with 60 tasks in each queue, open in about 0.2 s on the owner's Mac (2026-12-26). Without
  `acts.Ahead` the lists alone took 1 s.

## Decisions and rejected alternatives

- Opening the last project at `/`, as before — rejected: it hides what waits elsewhere.
- Counts kept in a table of their own — rejected: a second count, which could disagree.
- A list of all that waits over the projects, and the runs in each card — taken away by the owner, 2026-12-26: it is seen in the project, and the numbers
  say where to go.
- A whole card that is pressed — rejected: it was not clear what opens a project, so "Open" is a button.
- Groups of projects are left out. The list is flat, and a group may become a heading over its cards.
