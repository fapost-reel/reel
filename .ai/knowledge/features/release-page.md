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
  - adapters/delivery/laravel/resources/js/components/ReleaseSteps.vue
  - adapters/delivery/laravel/resources/js/components/ReleaseWay.vue
  - domain/lead/release_rules.go
  - domain/lead/prepare.go
  - adapters/delivery/laravel/resources/js/components/ReleaseChoices.vue
summary: "What the release page shows and promises: what is merged since the last release as the forge has it now, the plan in the queue, the number, the notes and the one yes, with every press asking anew."
reviewed_at: 2027-01-01
---
# The release page

## What

`/projects/{project}/release` leads a release from the first task chosen to the merge: what the default branch holds since the
last release, what the release still waits for, the number, the notes, and the yes. Its decisions are in
adr-20261226-a-release-is-a-queued-task-whose-notes-reach-the-tip-of-main.

## Why

A person asks "what goes out, and may it go now?" in one place. The answer changes with every merge, so the page reads it from
git and the queue and keeps nothing of its own.

The page is four steps, one after another: what goes in, the number, the notes, the merge. The step that is on stands open with its one button, those behind say what
they came to and those ahead what they wait for. As one long page of lists it told the owner nothing (2026-12-27).

## Constraints

- The branch and the tags are the forge's at the moment of the reading. A silent forge leaves the branch as last seen, says so, and
  nothing is prepared or sent. A live message reads the queue and the tasks again over the branch already read.
- The last release is the nearer to the tip of the greatest tag `X.Y.Z` and the last merged release, by Reel's record or by a commit
  with `Release-Notes-Through:`. A tag on a later commit than the release it is of says only that it is tagged, as in a project that tags
  the tip: what was merged between the two is listed.
- Tags of several prefixes are several things released apart: the rules' `Tag:` line picks one, or the person does on the page. A
  release that is merged and not tagged is then not recognised, and its changes are listed again. A `Release-Notes-Through:` line names no
  prefix: where such lines stand between two tags of one prefix, and no other prefix's tag stands
  on them, the list goes from the furthest commit any of them names. It may be long.
- A release that ended without a merge is not a dead end: the page says how it ended and offers "Prepare it anew" or "Drop the plan",
  and asks to close the old request. Reel closes no request.
- Where Reel does not know whether a release was merged, the page says so and offers no second one; "Drop the plan" stays, and warns.
- The task of a merged release is no plan any more: a new one may be made, and "Drop the plan" does not give up what shipped. A merge the
  branch shows and Reel did not make is recorded when the page is read.
- What was merged between the notes and the release is not known unless something says how far the notes went, and the page says that.
- One open release task a project. Further ones are named, never touched. A task begun in Jig is shown and left to Jig.
- "Take out" ends only the wait. "Drop the plan" takes the task out of the queue and gives it up in Jig; if the second half fails,
  the page keeps showing the task with that one button.
- Every press asks anew what it relies on. What the page showed is never the ground of a start or a merge.
- Where no run is under way and a press could start one, the page asks what that press would refuse and says it in place of the step,
  with "Check again". One check in `domain/lead` serves both and writes nothing, so the two lists cannot drift. The button waits for the
  first answer; where Reel does not answer it is left open and the press asks by itself. An answer to an earlier question is dropped.
- A run that stopped says why on this page, in the sentences of the run's page, and a run that failed is named while its task is the plan.
- The rules' document `convention-releases` has the lines `Number:`, `Notes:` and `Tag:`, each once and whole. A document that cannot
  be followed holds the release until it is fixed on the default branch; only "Add them to the notes" goes on with the text its run was told. Without one Reel finds the rules in the project's files; what
  stays unclear is chosen on the page, nothing is typed, and they stand beside the number. The document is Reel's own text, shown before
  the yes.
- A project whose number is in the tag only and which keeps no notes cannot be prepared yet: a release would change no file.

## States

| The page | Comes from | Goes to |
|---|---|---|
| Next release | no plan, or the last release is tagged | planned, by "Plan the release" |
| Planned | a task chosen or the plan pressed | preparing, by "Go to the number"; next release, by "Drop the plan" |
| Cannot start | the check of a start refuses; also a plan not yet made | planned, by what mends it and "Check again" |
| Number asked | the changes were read; rules Reel found stand beside it | writing, by a person's number; planned, by a cancel |
| Stopped | the run waits for something else | its own page, by "Open the run"; planned, by a cancel |
| Writing | the number, or "Add them to the notes" | ready; planned, by "Cancel the run" or when the run fails |
| Ready | the notes passed the check | sent, by the one yes; moved, by a commit after the notes; planned, by a cancel |
| Moved | the branch passed the notes, before or after the yes | writing, by "Add them to the notes" |
| Sent | the yes | merged; moved; ended |
| Ended | the run is over and not merged | preparing, by "Prepare it anew"; writing, by "Add them" where the branch moved; next release, by "Drop the plan" |
| Not known | the run is over and Reel does not know whether its request was merged | merged, by the branch's proof or the forge's answer; ended, when the request was closed; next release, by "Drop the plan", which warns |
| Merged | Reel's merge, the branch's proof, or the forge's answer | next release, once tagged; at once where the project has no tags |

## Decisions and rejected alternatives

- A build of Reel is released by CI, which tags the merge that raised `VERSION`
  (adr-20261226-ci-tags-the-merge-that-raised-the-version); this page knows nothing of it.
- The number and the notes also wait on the run's own page, as every stop of a run does; there is no second list of stops.
