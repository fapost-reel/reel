---
id: feature-release-page
type: feature
status: active
domains: []
paths:
  - "adapters/delivery/laravel/handlers/release/**"
  - adapters/delivery/laravel/resources/js/pages/Release.vue
  - adapters/delivery/laravel/resources/js/release.ts
  - adapters/delivery/laravel/resources/css/release.css
  - domain/lead/release.go
  - domain/lead/plan.go
  - domain/lead/release_run.go
summary: "What the release page shows and promises: what is merged since the last release as the forge has it now, the plan in the queue, the number, the notes and the one yes, with every press asking anew."
---
# The release page

## What

`/projects/{project}/release` leads a release from the first task chosen to the merge: what the default branch holds since the
last release, what the release still waits for, the number, the notes, and the yes. Its decisions are in
adr-20261226-a-release-is-a-queued-task-whose-notes-reach-the-tip-of-main.

## Why

A person asks "what goes out, and may it go now?" in one place. The answer changes with every merge, so the page reads it from
git and the queue and keeps nothing of its own.

## Constraints

- The branch and the tags are the forge's at the moment of the reading. A silent forge leaves the branch as last seen, says so, and
  nothing is prepared or sent. A live message reads the queue and the tasks again over the branch already read.
- The last release is the nearer to the tip of the greatest tag `X.Y.Z` and the last merged release, by Reel's record or by a commit
  with `Release-Notes-Through:`. Tags of several prefixes are several things released apart: the rules' `Tag:` line picks one, or the
  person does on the page; a release that is merged and not tagged is then not recognised, and its changes are listed again.
- A release that ended without a merge is not a dead end: the page says how it ended and offers "Prepare it anew" or "Drop the plan",
  and asks to close the old request. Reel closes no request.
- The task of a merged release is no plan any more: a new one may be made, and "Drop the plan" does not give up what shipped. A merge the
  branch shows and Reel did not make is recorded when the page is read.
- What was merged between the notes and the release is not known unless something says how far the notes went, and the page says that.
- One open release task a project. Further ones are named, never touched. A task begun in Jig is shown and left to Jig.
- "Take out" ends only the wait. "Drop the plan" takes the task out of the queue and gives it up in Jig; if the second half fails,
  the page keeps showing the task with that one button.
- Every press asks anew what it relies on. What the page showed is never the ground of a start or a merge.
- The rules' document `convention-releases` has the lines `Number:`, `Notes:` and `Tag:`, each once and whole. Half-read rules are
  asked again and never guessed. They are written through Reel's own text, shown before the yes.
- A project whose number is in the tag only and which keeps no notes cannot be prepared yet: a release would change no file.

## Decisions and rejected alternatives

- A build of Reel is released by `make release`, which sets a tag at a terminal; this page knows nothing of it.
- The number and the notes also wait under "Waiting for you", as every stop of a run does; there is no second list of stops.
