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
  - domain/lead/roadmap.go
  - adapters/delivery/laravel/resources/js/components/FileItemForm.vue
  - adapters/delivery/laravel/resources/js/components/SentRoadmap.vue
  - adapters/delivery/laravel/resources/js/components/SentSpec.vue
  - adapters/delivery/laravel/resources/js/components/SpecDraft.vue
summary: "What the specs page shows and promises: the default branch's roadmaps counted as Jig counts them, task states from the working folder, and the roadmap edits a person sends from it with one press."
reviewed_at: 2027-01-02
---
# The specs page

## What

`/projects/{project}/specs` shows the project's specifications, each with its roadmap by phases: what is done, filed, not filed
and fog, where every item stands, and what its wave plan lets be filed or started. From it a person files a task from an item, links
an item to a task that is there, and checks an item whose task merged, and sends those edits with one press; nothing else of it
changes a file. Jig shows the
same in the terminal (`jig spec list`, `jig spec plan`); the counts, the item handles and the waves are held to Jig's by a test
that runs it (`adapters/tasks/jig/parity_test.go`).

## Why

A roadmap is where a person sees how far an idea is built and what may go next, and Reel is where the work is run.

## Constraints

- The specifications and roadmaps are the default branch's, as fetched (`Source.Specs`), never the working folder's: an edit
  nobody merged is not the plan. A silent forge leaves the branch as last seen, and the page says so.
- An `origin` of no forge Reel knows is not a silent forge: the page says so, points at the level Commit and offers nothing
  to try again. Its reading is the checkout's branch, even after a fetched one.
- A forge that falls silent leaves what it gave last, said to be old; where it never answered, the checkout's default branch.
- The task states are the working folder's and Reel's own records (`Tasks.Standing`, `Engine.Specs`). A task Reel merged counts
  at once, before Jig's files say so, so Reel's "done" can be ahead of `jig spec list` until housekeeping has run.
- A task whose last run completed and is not known to have merged reads "Not merged yet", never as work to start, unless the person gave the task back.
  A last run that was cancelled or failed leaves what Jig's files say, even over an earlier one whose pull request is open. One that took up the conflict of a pull request and
  sent nothing is passed over (`LastCounted`): the run before it speaks.
  A task whose state cannot be read is there and says why.
- At the level Commit, or with no origin, the branch is the checkout's own default branch and nothing is asked of the forge, as on the knowledge
  page; it may be behind what was fetched, and the page names its commit.
- A live message reads the tasks again over the branch already read: no git and no forge for every step of a run.
  The page asks again for the branch when the window gets the focus, 30 s or more after the last asking, when the connection
  comes back or the person presses "Try again".
- The roadmap of an open epic is current on the epic alone, so the page says where the progress is and shows no numbers.
- One specification that cannot be read hides no other.
- The text of a specification and of an item is shown as text, never as markup.

- Roadmap edits go as adr-20261226-roadmap-edits-travel-as-decisions-on-knowledge-do says: one set of one specification per press,
  each chosen item compared as it was shown. The page offers File a task on an item that names no task and is not checked, Check it on
  one whose task is known to have merged, and neither while the branch is old, a set is under way, nothing can be sent at the
  project's level or rules, the specification has an open epic or work on `spec/<id>` that the default branch lacks, or a
  set holds the item.
- A branch `spec/<id>` outlives its merge, so its name blocks nothing: each tip, here and (beyond level commit) on the
  forge, has to be in the commit the specification was read from, or be the head a pull request was merged with into the
  default branch (stricter than REEL-125's approved design, which took any merged one). A branch a working folder of the
  Mac has checked out blocks even so, as edits may wait in it. So does what cannot be asked. A reading lists `spec` once,
  and remembers a yes about a merge while Reel runs.
- The edits chosen and not sent are kept in the browser's tab, by specification; one falls when its item is gone, another text or
  held, and the page says which and why.
- A wait the roadmap's "after:" names is written only on a task of the set or one that is queued; the form says of each other one
  that the queue cannot hold the task back for it.
- Tasks of the specification that no item names — left by a press whose set was not recorded or not merged — are offered first under
  "One that is there", and the form for a new task names them.
- The text of a specification changes only by an agent's draft that the person sends from the page of the specifications
  (adr-20261226-a-specification-is-edited-by-an-agents-draft-and-a-persons-press). The page shows, under each specification, the newest
  such set with its state and its pull request, so the person sees where their press went.

## Decisions and rejected alternatives

- The counts follow Jig's line rules, apart from `jigformat.Roadmap.Items`, which edits one item and is stricter. Sharing one
  reading would have changed what either counts.
- "After X" is shown from the names an item's "(after: …)" gives, as written. It orders nothing: the wave list does.
