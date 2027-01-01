---
id: adr-20261226-what-cannot-be-proven-here-is-no-fault
type: adr
status: proposed
date: 2026-12-26
domains: []
paths:
  - "domain/artifacts/**"
  - "domain/nodes/**"
  - "domain/verify/**"
  - "domain/process/**"
  - "domain/lead/**"
  - "domain/forge/**"
  - "adapters/forge/**"
  - "adapters/runtime/ship/**"
summary: A verification says in fields what is proven, broken, left to a named check of CI or unproven; unproven waits for a person, a CI row is sent and merged only once that check passed there.
---
# What cannot be proven here is no fault of the change, and the verification says so in fields

## Context

Two runs stopped on 2026-12-26 with `failed` and nothing to repair. In one a new test needed a port that this Mac does not give the
checks; in the other a criterion could not be shown here at all. The form of a verification told the agent to write `failed` for "a criterion you
could not check", so a repair was spent and the person read "the author says there is nothing to repair". A first version told what was proven
from the words of the report, "None" and "but" among them, and three reviews in a row found another sentence it misread.

## Decision

- **A verification has a third result, `unproven`**: nothing is broken, but a criterion cannot be proven here. It spends no repair.
- **What the result rests on stands in fields.** Under `## Judged` each criterion, risk, rule or check has one row that begins with one of five words,
  `proven`, `accepted`, `broken`, `ci` or `unproven`, and `judged` in the front matter counts the rows. Text beside a field is shown to the person and never
  interpreted. An empty or unknown field, a wrong count, no row, or a result that does not follow from the rows is refused, and the next attempt is shown the form.
- **`broken` makes it `failed`, else `ci` or `unproven` makes it `unproven`, else it is `passed`.** Red checks that Reel ran itself outrank every field; a document
  Reel wrote alone, for checks that were red or that the sandbox refused, has no rows and needs none.
- **`accepted` is what the person agreed in a conversation about the step** (adr-20261225-a-person-talks-about-a-step-and-the-stage-runs-again), in their words. It is refused
  where the stage was given no agreement, and the pull request shows it.
- **A row `unproven` waits for a person at once, in every mode**, and nothing of the run is sent, its `ci` rows included. The person opens the ports, accepts or
  withdraws the criterion, sends the work back or cancels. Since 2027-01-01 not without stops: there a row that names what Reel says could not run here goes on, and another is sent back
  first while the verification has attempts (adr-20270101-without-stops-reel-merges-what-it-could-not-check-and-writes-it-down).
- **Where nothing but rows `ci` is open the work is sent**, past the same last gates as work that passed: open findings, the review, the gate, the knowledge given. Such a row names a check that Reel left to CI, in Reel's words, and the check of the pull request that
  runs it, one of the names Reel saw on the project's newest pull requests and gave to the stage; any other is refused. The proof is that check, by its exact name, run for the commit
  that is to be merged, its latest run a success, and every one of that name where there are several. It is looked at once more right before the merge. Skipped, cancelled, neutral and
  unfinished are none, and neither is a green CI without it. Until then Reel does not merge, whatever a person answers to its question. That
  question is asked as before.
- **Where nobody waits for CI there is no such row.** At the levels Commit and Branch a check the sandbox refused is `blocked` and stops the run, as before. With no CI seen, and where Reel runs no check of
  its own, the criterion is `unproven`. Both wait before anything is sent. At the level Pull request the text of the pull request names the criterion and its check, and Reel merges
  nothing. A level lowered below it after the verification has the run wait at its verification again, and no yes sends it. This stop is no failure of the autopilot.
- **A verification refused until no attempt is left waits for a person without stops too**, since nobody showed a fault and a closed run cannot go on.
- **Reel says what the person can do about a port, not the agent**, and only where one of its own checks was refused a port of this Mac and opening it would help.
- A run begun before goes on as it did: the mark is the stage's own, `Grounds`.

It replaces, of adr-20261222-reel-ships-the-work-itself and for a verification whose only open rows are `ci`, that one that did not pass is never sent. It
replaces, there and in adr-20261222-a-project-autopilot-has-two-modes and for a verification that is unproven or refused so, that without stops the run is closed. The rest of both
stands. It replaces, for a run with rows `ci`, one sentence of adr-20261224-a-person-opens-this-macs-ports-to-the-checks: that a level lowered after the verification has the person asked before anything is sent.
The rest of it stands and is added to: a check left to CI still lets the run reach its pull request and is
still asked about before the merge, and where a criterion rests on it the named check has to have passed there too. In
adr-20261226-work-reel-did-not-check-waits-for-a-person a green CI does not count as Reel's own check, and that stays so: here it proves one criterion, not that Reel checked the work.

It extends adr-20261223-a-merge-follows-the-latest-checks-on-an-up-to-date-branch with a check that is required by its name, adr-20261225-a-gitlab-merge-waits-for-every-pipeline-of-the-commit with the
jobs of the pipelines counted there, where one that may fail counts only as a success, and adr-20261224-work-is-ready-when-its-knowledge-was-given, whose gate now stands after a verification with only `ci` open too.

## Alternatives

- Reading "not proven" from the text, with one more exception for each sentence misread: rejected, each one opened the next.
- A name the agent found in the files of CI: rejected, the forge often shows another, and that is seen only after the work was sent.
- Any green CI as the proof: rejected, it does not say what it ran.
- Holding back work whose criterion only CI can prove: rejected by the owner.
- Looking for the test in the log of CI: rejected, every language and service writes another one, and it is reading text again.
- A button that sends unproven work with a mark on it: the owner rejected that in adr-20261222-reel-ships-the-work-itself.
- Letting the agent name the setting of the ports: rejected, it does not know the access and would name one that does not help.

## Consequences

- A stop on `unproven` counts as a failure of the autopilot, as every stop at a verification does.
- The fields are the agent's word: Reel does not judge a proof, and does not see a criterion that has no row.
- A named check that passed may have skipped the test, as one on Linux skips a test for macOS. The question before the merge is what guards that.
- A project without a pull request on which checks ran has no names, so its first such task waits for a person.
- A named check that no longer runs leaves the pull request open. A person merges it on the forge, or runs the task again.
- Of GitLab the jobs of a pipeline are read by name, not the pipeline alone.
- An older build reads `unproven` as no failure, so an empty migration keeps it from the records.
