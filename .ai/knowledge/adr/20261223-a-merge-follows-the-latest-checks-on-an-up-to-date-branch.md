---
id: adr-20261223-a-merge-follows-the-latest-checks-on-an-up-to-date-branch
type: adr
status: accepted
date: 2026-12-23
domains: []
paths:
  - "domain/forge/**"
  - "adapters/forge/**"
  - "domain/lead/**"
  - domain/nodes/pull.go
  - "adapters/runtime/ship/**"
  - adapters/delivery/laravel/handlers/runs/send.go
  - adapters/delivery/laravel/resources/js/components/NodePanel.vue
  - adapters/delivery/laravel/resources/js/components/MergeAsk.vue
summary: A red check holds until a later success of the same check answers for it; a branch GitHub calls behind gets a merge commit of Reel's own, recorded first, checked and asked about anew.
---
# A merge follows the latest run of each check, and Reel brings a branch that fell behind up to date

## Context

A check that failed by chance held a pull request for good, although its re-run on the same commit had passed. A branch that
fell behind the main branch, where the repository wants it up to date, stayed open for a person; Jig has its agent merge the
base there. The owner decided on 2026-12-23: the latest run counts, as in Jig, and Reel updates the branch itself. The first
place is where a red commit once could be merged, so what is not known holds.

## Decision

- **A check is one name of one app**: for GitHub Actions within the runs of one workflow at one event on one branch, for
  another app within one check suite. A run started by hand or by a dispatch, and one of several pull requests, stands for itself:
  its inputs or its base may have been others.
- **A red run holds until a success of the same check that came later answers for it.** Later is by the workflow run and its
  attempt, and the success did not start before the red one. A run that was skipped, cancelled or has not ended answers for nothing.
  While a newer run or attempt of the workflow has not ended and has not listed the check, the check is waited for, even one that passed.
- **Every attempt is read** (`filter=all`): GitHub's `latest` hides a failed attempt behind a skipped one.
- **A workflow run counts by itself too**: one that has not ended is waited for though it has listed no check yet, and one that
  ended badly without a red check that says why holds until a later run of the same workflow, event and branch answers for it. Only one in which the latest
  instance of every check, over all its attempts, passed does: a job it skipped may be the one that never ran, and a re-run of its failed
  jobs alone need not list that job again.
- **What cannot be told keeps the red**: two jobs of one name in one attempt, or a missing time. A list of runs or jobs that is closed to the
  account or cannot be read is an error, and nothing is merged.
- **A failed check ends the wait at once**, as in Jig.
- **Behind is what GitHub calls so**: a rule of the base wants its latest commits. A main branch that merely moved on holds nothing.
- **Reel makes the update itself**: a commit that joins the branch's commit with the tip of the default branch, in a repository
  of Reel's own, in the person's name, with the base's date, so that a repeat comes to the same hash. It is recorded
  before the push, and the push is never forced. A stop in between is taken up with the recorded base.
- **The checks, the two green looks and the merge are then for the new commit alone**, by its full hash. A yes was for the commit
  that was shown: a manual run, and a change that raises the version, asks again.
- **At most three updates for a run**, all within the one limit of the wait. A conflict, a commit of somebody else, a push the
  forge refuses or a fourth time leaves the pull request open with the reason, and the branch as it is. Since adr-20270101-a-run-of-its-own-resolves-a-conflict-of-the-pull-request
  a conflict of a run is taken up by another run, except that of a release.
- **An update runs none of the project's `hooks.ship`**: they judged the work before it was sent, and the update adds only what is in the
  default branch already.
- **A person may have a pull request that was left open looked at again** ("Check again" on the page, the event `pull.again`). The wait begins
  anew by the same rules: its limit and the count of updates start at the press, and a yes or a no from before answers nothing, so
  who was to be asked is asked again. The commits Reel made for the branch stay known. It is shown only beside a
  pull request, and refused when the page shows another end of the wait, when the level of the project is not Merge now or was not when the work was sent, and when the task has a later run.
  Since 2027-01-01 Reel does it by itself without stops where the reason may pass (adr-20270101-without-stops-reel-looks-again-at-a-pull-request-it-left).

It replaces, of adr-20261222-reel-ships-the-work-itself, that a merge takes only the commit that was sent (now that one, or the last
update Reel made of it), that what is pushed was all verified in the run (the default branch's part is proved by the checks
of the pull request), and, for an update alone, that Reel never repeats an outside step. The rest of it stands.

It replaces, for an update alone, of adr-20261223-a-project-has-one-level-and-the-mode-says-who-asks, that in a manual run nothing leaves the
machine before the person has seen it and said yes. They said yes to sending the work; the update adds only what is in the default branch
already, and it is merged after a yes of its own.

It replaces, for an update alone, of adr-20261224-the-projects-scripts-guard-three-gates, that the scripts of `ship` run before anything is
sent, at every level: they passed the work itself, and the checks of the pull request judge the joined commit.

Differences from Jig: the program updates the branch, not an agent, and an agent resolves a conflict in a run of its own; Jig tells the latest run by its start
time and name, where a skipped re-run hides a failure; and a run in progress holds a check it has not listed yet. In Jig a person
tells the agent to try again; here it is a button.

## Alternatives

- GitHub's "update branch" request: its commit has a hash nobody knows before it is there, so after a crash it could not be told
  from a merge somebody else made.
- Rebasing the branch: it needs a forced push.
- Updating whenever the main branch moved: every merge of a colleague would start the checks anew, and a repository that does not ask for it
  merges without.
- Waiting on after a failed check for a re-run: it would hold the project's place in the autopilot for the whole limit.
- Keeping the yes after an update: the person did not see that commit.

## Consequences

- An account that may not read the workflow runs of the repository merges nothing; the wait ends at its limit.
- A check that nobody has announced yet, neither as a check nor as a workflow run, such as one of an outside service that is slow to answer, is not
  seen. The two looks in a row are all that guards against it, as before.
- A job that was skipped is taken for one that need not run. When a job failed and the one that needs it was skipped for it, and a newer run passes
  the first and skips the second by a condition of its own, the commit is merged as after any run that skips it.
- A re-run started by a person helps by itself only when it has begun by Reel's next look, up to 30 seconds after the failure. Later it
  takes "Check again".
- "Check again" helps while the branch holds the commit Reel sent or made. A fix or a merge that somebody pushed ends the wait again.
- An autopilot run that is looked at again takes its place in the project again, also beyond the number of places, and no new
  task starts until it has ended. A look of Reel's own takes none (adr-20270101-without-stops-reel-looks-again-at-a-pull-request-it-left).
- Each look asks for the workflow runs too, and for the jobs of a run that was run again.
- git 2.38 or newer is needed for an update (`git merge-tree --write-tree`).
- A change of the team's file is not updated: it stays open, with the reason.
