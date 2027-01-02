---
id: adr-20261226-work-reel-did-not-check-waits-for-a-person
type: adr
status: accepted
date: 2026-12-26
domains: []
paths:
  - "domain/lead/**"
  - "domain/nodes/**"
  - "domain/artifacts/**"
  - "adapters/delivery/laravel/handlers/runs/**"
  - adapters/delivery/laravel/resources/js/components/MergeAsk.vue
  - adapters/delivery/laravel/resources/js/components/NodePanel.vue
  - adapters/delivery/laravel/resources/js/levels.ts
summary: Where Reel ran no check of the project itself, or does not run one of its profiles, nothing is merged without a person's yes, but by a run without stops, which records it; a green CI does not count as Reel's, and not known means held.
reviewed_at: 2027-01-01
---
# Work Reel did not check itself waits for a person before the merge

## Context

By adr-20261223-a-project-has-one-level-and-the-mode-says-who-asks the autopilot merges what it sent once the checks of the pull
request have passed. In a project whose team's file names only the profile `generic`, or one Reel does not run, Reel checks nothing: there is the
word of an agent and whatever the repository's CI happens to look at. Reel is about to be used in projects its owner has never seen, and
its roadmap (Phase 9) asks that nothing be merged there without a person.

## Decision

- **Reel merges by itself only a change it checked itself**, as the change was when it was verified: what an update of the branch adds from the
  default branch is still proved by the checks of the pull request
  (adr-20261223-a-merge-follows-the-latest-checks-on-an-up-to-date-branch). A run in which Reel ran no check of the project gets its pull request like any other.
  When the checks of the pull request have passed the page asks, as it does for a manual run, and the yes is for the commit that was shown.
- **The checks of GitHub or GitLab do not count as Reel's.** A green CI does not say what it ran. They are waited for all the same, and a red one
  is not asked about.
- **A profile that Reel does not run holds the merge too**, beside others that passed: the report leaves its checks to the person. The question names it.
- **What counts as checked** is written down with each verification, as `checks.ran` in the journal, and the last one decides. Reel had asked the
  stage for the checks of a profile beside `generic`, and its own section of the verification shows a check that passed, or a change of documents
  alone that gave the checks nothing to do. Code that no check looked at, because a map leaves it to CI with `-` or no check knows it, a full set that was left to CI, a check
  that a layer dropped, a script of `hooks.*`, a risk test and a bug test are none.
  The front matter counts for nothing: without checks of Reel's the agent writes it.
- **Not known means held**: a run whose verification was written before Reel kept this, a word this Reel does not know, and a route with no
  verification.
- **While a person is asked, the run keeps its place in the project**, as every pull request that waits to be merged.
- **Since 2027-01-01 a run without stops is not asked**: it merges on a green CI with a record of what Reel did not check
  (adr-20270101-without-stops-reel-merges-what-it-could-not-check-and-writes-it-down). This decision holds for a run with stops.
- **Where no check at all runs on the pull request nothing changes**: it is left open with that reason, and a person merges it on the forge. A yes
  there would have Reel merge what it did not merge before.

In a project all of whose profiles Reel runs nothing changes where a check passed or only documents changed: a change of documents no check reads,
one that gave the checks of `verify.full_run: ci` nothing to do and a carried green result are merged as before, and what the sandbox left to CI is asked about as
before. Where code changed under `verify.full_run: ci` and nothing ran here, as for `go.mod`, for code a map leaves to CI and for every change of code
in `swift`, the person is asked now.

It replaces, for such a run alone and for its merge alone:

- of adr-20261223-a-project-has-one-level-and-the-mode-says-who-asks, that the autopilot goes to the level by itself, that an autopilot with stops
  merges by itself too, and that work reaches the main branch without anybody reading it, with the repository's checks alone before it;
- of adr-20261224-reel-runs-the-projects-checks-itself, that a project whose only profile is `generic`, and a run with `checks: none`, go on as they
  did. They still go on to the pull request.

The rest of both stands.

Difference from Jig: `jig verify` passes with `generic` alone, and `jig task ship` then merges on a green CI.

## Alternatives

- Taking a green CI for a check: rejected, since nobody knows what it ran, as for a check left to CI
  (adr-20261224-a-person-opens-this-macs-ports-to-the-checks).
- Merging where a known profile passed beside an unknown one: rejected, since part of the project was not looked at.
- A nearer level for such projects: the question on the page would be lost, and a profile added later would need the level changed by hand.
- Reading the profiles at the merge: an unknown profile and a set left to CI would pass, and git would be asked at every look.
- A setting that lets such work merge: nobody asked for it.

## Consequences

- With one task at a time, the autopilot of a project without checks stops after each task until its pull request is merged or left open.
- Work of a project with checks that was verified by an older Reel and not yet merged at the update asks once.
- A project ends the waiting by naming a profile Reel runs, or one with a `verify.sh` of its own, whose folder is in `.ai/profiles`: a name without its folder ends each run at its checks.
- What is a document is told by the name, `.txt` among them. So `requirements.txt` that a map leaves to CI is merged unasked, as before.
- Under `verify.full_run: ci` some changes of documents ask too: a picture, and a document that a file of the project names where a layer
  drops a check.
