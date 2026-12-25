---
id: feature-specs-page
type: feature
status: active
domains: []
paths:
  - "adapters/delivery/laravel/handlers/specs/**"
  - adapters/delivery/laravel/resources/js/pages/Specs.vue
  - adapters/delivery/laravel/resources/js/components/RoadmapItem.vue
  - adapters/delivery/laravel/resources/js/specs.ts
  - adapters/delivery/laravel/resources/css/specs.css
  - adapters/project/git/specs.go
  - domain/nodes/specs.go
  - domain/lead/specs.go
summary: "What the specs page shows and promises: the default branch's roadmaps counted as Jig counts them, task states from the working folder, and nothing that changes a file."
reviewed_at: 2026-12-25
---
# The specs page

## What

`/projects/{project}/specs` shows the project's specifications, each with its roadmap by phases: what is done, filed, not filed
and fog, where every item stands, and what its wave plan lets be filed or started. It reads and changes nothing. Jig shows the
same in the terminal (`jig spec list`, `jig spec plan`); the counts, the item handles and the waves are held to Jig's by a test
that runs it (`adapters/tasks/jig/parity_test.go`).

## Why

A roadmap is where a person sees how far an idea is built and what may go next, and Reel is where the work is run.

## Constraints

- The specifications and roadmaps are the default branch's, as fetched (`Source.Specs`), never the working folder's: an edit
  nobody merged is not the plan. A silent forge leaves the branch as last seen, and the page says so.
- A forge that falls silent leaves what it gave last, said to be old; where it never answered, the checkout's default branch.
- The task states are the working folder's and Reel's own records (`Tasks.Standing`, `Engine.Specs`). A task Reel merged counts
  at once, before Jig's files say so, so Reel's "done" can be ahead of `jig spec list` until housekeeping has run.
- A task whose last run completed and is not known to have merged reads "Not merged yet", never as work to start, unless the person gave the task back.
  A last run that was cancelled or failed leaves what Jig's files say, even over an earlier one whose pull request is open.
  A task whose state cannot be read is there and says why.
- At the level Commit, or with no origin, the branch is the checkout's own default branch and nothing is asked of the forge, as on the knowledge
  page; it may be behind what was fetched, and the page names its commit.
- A live message reads the tasks again over the branch already read: no git and no forge for every step of a run.
  The page asks again for the branch when the window gets the focus, 30 s or more after the last asking, when the connection
  comes back or the person presses "Try again".
- The roadmap of an open epic is current on the epic alone, so the page says where the progress is and shows no numbers.
- One specification that cannot be read hides no other.
- The text of a specification and of an item is shown as text, never as markup.

## Decisions and rejected alternatives

- The counts follow Jig's line rules, apart from `jigformat.Roadmap.Items`, which edits one item and is stricter. Sharing one
  reading would have changed what either counts.
- "After X" is shown from the names an item's "(after: …)" gives, as written. It orders nothing: the wave list does.
