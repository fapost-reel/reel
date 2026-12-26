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
summary: Where each number of the page of all projects comes from, how it divides the work with Waiting for you, what a dead folder does, and what keeps it fast.
reviewed_at: 2026-12-26
---
# The page of all projects

## What

`/` shows every project of this Mac: what waits for the person in all of them, first, and then a row for each project with what goes on and
its queue. A press on what waits leads to the place where it is decided. The Reel logo in the rail leads back here from any page. With no
project it is the page that leads to connecting the first one. "Connect project" stands in its head, and above the lists the folders
that are being connected and are no projects yet.

## Why

Before it `/` opened one project, and what another one needed was seen only by going there.

## Constraints

- It counts nothing itself. What waits is `acts.ForPerson`, what goes on is the unfinished rows of the list of runs (`frame.Unfinished`), a queue
  is `queue.Read`, and `queued` and `underWay` in `resources/js/queue.ts` count it for this page and the queue's own. So a number here and on
  the project's page cannot differ, but for a change between two visits.
- It says **where** something waits, and "Waiting for you" says **what** and takes the decision. So there is no question's text, no
  reason, no draft and no button here. A design and a stop lead to the run's page; a question, a send, a merge and a proposal that stands alone to
  their place on "Waiting for you" (`#waits-<run>`, `#proposal-<id>`).
- What waits is not told again in the project's row, but for its count. A run that goes on while an agent proposes something about it is told in both:
  the run itself waits for nobody.
- A fault of one project stays in its row. A folder that is gone, cannot be read or does not answer within 3 s is named where the queue
  would be, and its runs, which are in Reel's records, are still shown. A reading of a hanging folder cannot be called off, so the folder is not asked
  again until that one ends: else each refresh would leave one more behind.
- A finished run must not cost a query. `acts.Ahead` reads the events all lists ask for once, for every run, and answers from
  memory; a family of events it does not hold goes to the store as before. Whoever has `ForPerson` or `standingOf` read another family adds it
  there, or the page slows down with every finished run. `TestFinishedRunsCostNoQuery` in `overview_test.go` holds it.
- The queues are read at every refresh, unlike in the frame of a project's pages: a run that starts changes its queue too. The page therefore refreshes
  once a second at the most (`pause`).
- "Being connected" (`BeingConnected.vue`, `GET /connect/rows`) starts git for each folder, so it is read when the page opens and when the
  window gets the focus, never with the refresh.
- The whole look is in `ProjectList.vue` and `projects.css`.

## Known limits

- A stage outside Reel that ends with the person's word, and a script after a merge that waits for them, are not under what waits, as on
  "Waiting for you". The run is in the project's row, a script with its mark and never cut.
- A task that Jig's own autopilot stopped for the person counts under "under way in Jig" and not under what waits: `acts.ForPerson` knows Reel's runs alone.
  The queue's page says that it waits.
- The page of one project whose folder does not answer still hangs with it, as before.
- Jig's own changes of a queue leave no event: they show at the next refresh or when the window gets the focus.
- Ten projects of 300 runs of 40 events each, with 60 tasks in each queue, open in about 0.2 s on the owner's Mac (2026-12-26). Without
  `acts.Ahead` the lists alone took 1 s.

## Decisions and rejected alternatives

- Opening the last project at `/`, as before — rejected: it hides what waits elsewhere.
- Counts kept in a table of their own — rejected: a second count, which could disagree.
- Deciding here, as on "Waiting for you" — rejected: the same list twice.
- Groups of projects are left out. The list is flat, and a group may become a heading over its rows.
- The look was chosen by the agent of an unattended run from the rows and marks the pages have; the owner has not confirmed it.
