---
id: adr-20261225-a-gitlab-merge-waits-for-every-pipeline-of-the-commit
type: adr
status: accepted
date: 2026-12-25
domains: []
paths:
  - "domain/forge/**"
  - "adapters/forge/**"
  - domain/lead/merge.go
summary: On GitLab every pipeline of the commit has to pass and a red one is answered only by its own job run again; only an answer that says merged with our commit is a merge.
---
# A merge on GitLab waits for every pipeline of the commit, and only an answer that says merged is a merge

## Context

GitLab merges past a running or red pipeline unless the project demands success, so whether a merge request may be merged is for Reel to find out. The rule for
GitHub counts checks by the name of an app, which GitLab does not have. The owner approved this on 2026-12-24 as part two of the design of GitLab.

## Decision

- **Every pipeline of the commit counts**: those of its hash, their children at any depth, and those of the merged result, whose commit joins the default branch with ours and is proved by its parents.
  `head_pipeline` alone, as in Jig, could hide a red one.
- **A pipeline passed** when it is `success` and one job of it is, or when it is an outside check. One whose jobs were all skipped or were allowed to fail proves nothing and counts as none.
- **A red or cancelled pipeline holds until its own job is run again and passes.** Another pipeline answers for it never: it may have left out that very job.
- **What cannot be told waits**: a word Reel does not know, a `manual` pipeline, a merged result whose commit is gone, a `head_pipeline` that is not of our commit. A list that is closed or cut short is an error.
- **Everything is read again right before the merge**, which carries the commit's hash, never asks GitLab to merge later by itself (`auto_merge`), and asks it to keep the branch.
- **The project's own way of merging is taken**, squash among it where the project has it on by default. On GitHub Reel prefers a merge commit.
- **Merged is only an answer that says so of our commit.** Any other answer of success, or none, is an unknown outcome, and the next look asks first. While GitLab is merging (`locked`, `forge.ErrMerging`) neither the limit, a
  lowered level nor a hold ends the wait; ten minutes past the limit it ends saying that it was still being merged.
- **Refused at once, before a person is asked**: a project with a merge train, and a GitLab older than 15.6, which does not say in full whether a merge is possible.

It replaces the last point of the decision of adr-20261224-reel-asks-a-gitlab-itself-with-the-token-glab-holds, that Reel does not merge on GitLab yet. For GitLab alone it replaces, of
adr-20261223-a-merge-follows-the-latest-checks-on-an-up-to-date-branch, what a check is and what answers for a red one. It also replaces, of
adr-20261225-a-person-pauses-a-run-and-stops-a-stage, that a lowered level ends the wait of a held merge, for the time the forge says it is merging: the end would be recorded wrongly. For GitLab too, the updates of a branch, the two green looks and the one limit of the wait stand as in adr-20261223-a-merge-follows-the-latest-checks-on-an-up-to-date-branch.

## Alternatives

- GitLab's own automatic merge: it takes what the branch will hold later and calls green what the project does.
- `head_pipeline` alone: an older green one could stand before a newer red one of another kind.
- A later green pipeline answers for a red one: it may have skipped the job that failed.
- Adding to a merge train: the train merges what nobody looked at together with others; it needs a decision of its own.

## Consequences

- A merged result that went red because the default branch was broken stays red after that is mended, since its jobs run again on the old joined commit; one GitLab cancelled for a second merged result holds too. The way out is a new commit.
- A push that starts no pipeline may leave the old one named as `head_pipeline`, and the wait then ends at its limit.
- A pipeline that does nothing but start one in another project counts as none: "no check ran". That a pipeline of another project is red is not seen.
- A child that was allowed to fail holds the merge: Reel does not see the permission.
- The last reading before a merge may take up to two minutes. A hold or a lowered level that comes during it is not seen, nor is a
  default branch that no longer holds what a person saw of a change of the team's file or of decisions on knowledge.
- A refusal GitLab repeats while it calls the merge request mergeable, such as a commit message a push rule does not take, is tried until the limit. The reason then stands in the daemon's log alone.
- Tried against a server that answers as GitLab's documents and source say, not against GitLab.
