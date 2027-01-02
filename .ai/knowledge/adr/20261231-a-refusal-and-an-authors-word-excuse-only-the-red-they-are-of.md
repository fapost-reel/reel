---
id: adr-20261231-a-refusal-and-an-authors-word-excuse-only-the-red-they-are-of
type: adr
status: accepted
date: 2026-12-31
domains: []
paths:
  - domain/verify/report.go
  - domain/verify/verify.go
  - domain/nodes/rounds.go
  - domain/artifacts/grounds.go
  - domain/artifacts/checks.go
  - domain/artifacts/failednames.go
summary: In the output of a project's verify.sh a refusal or a busy port excuses only the check it was printed for, and an author's word that there is nothing to repair only the red they were sent back with; any other red is repaired, and a stop says what is red now.
reviewed_at: 2027-01-02
---
# A refusal and an author's word excuse only the red they are of

## Context

The trial run REEL-47 of 2026-12-31 went wrong in two places, and both hid a fault the change had. A project's `verify.sh` ran three checks: the sandbox
refused one, another failed with an error of the types that it printed, and both were told as left to CI, since Reel knew the refusal of the whole output only. Then
the author had said that there was nothing to repair, which was true of the red they saw. The next verification found another fault, and the run waited for a person with that old word.

## Decision

- **In the output of a project's `verify.sh` a refusal, or a busy port, is of the check it stands before the line of.** Jig's library writes what a check prints and then its line, so Reel reads the script line by line as it runs. A failed check that met
  neither stays `fail`, and the verdict is `failed`. So does one that printed nothing, but for the next rule.
- **Lines one after another are all of what stands before the first of them**, as in a script that prints its verdicts at the end: a refusal there is of each, of one
  that printed nothing too.
- **Where the order does not tell, no check is taken for a fault**, as before: a refusal after the last line, a script that writes its line ahead of the output, which is told by a check whose line
  has nothing before it and by words after the last line, a refusal no line shows. So it is for a run begun before the mark `Access`.
- **The lines of the checks are those the script wrote, not those that were kept.** Of a long output the middle is left out, and a red line there was lost. The first
  1000 of each state are kept, those that met a refusal or a busy port counted apart, so that a fault is not lost behind them.
- **The word "nothing to repair" counts for the red its author was sent back with.** Another red goes to be repaired, within the same limit of two: a line of a failed check that was not there, compared whole with its note and its numbers, a package
  or a file that its output calls failed and did not before (`artifacts.FailedOrAside`, which reads go, jest, vitest and pytest), a red that Reel cannot read, or a criterion the agent judged broken. An output that is cut now and was not then is another red too.
- **Each test and what it wrote are not compared**, but for pytest, whose line names the test with the file. Another test that fails in the same package or file, or in the same check of a runner whose names Reel does not read, waits for the person as the same red. The reason says that it may be another one, and they send it back.
- **The same red waits for a person, and the reason ends with what is red now.** Where the checks are blocked now, the person is told what blocks them and not the word about a red that is gone.
- **An author who left the tree alone and said why gets no sign that a repair missed**: there was none.

It narrows three decisions. In adr-20261224-a-person-opens-this-macs-ports-to-the-checks and adr-20261224-reel-runs-the-projects-checks-itself a refusal no longer covers the script's other checks. In
adr-20261226-a-check-red-without-the-change-is-for-a-person an author's word no longer covers a red they did not see. In Jig neither question comes up: it runs the checks without a sandbox, so nothing is refused, takes
each line of a script as it stands, and has no such word of an author.

It holds at once for a run that began before it. The instruction such a run keeps still tells the author that any red waits for a person; at the worst they are sent back once more than it says.

## Alternatives

- Judging the whole script failed where any check failed beside a refusal — rejected: an agent would "repair" the refused one by skipping its test.
- Asking the script to say in its line that it was refused — rejected: the scripts are the projects' and Jig's, and every one would have to change.
- Leaving a check that printed nothing to CI whenever another was refused — rejected: `jp_fail` of Jig's library prints its reason in the line alone, as for packages that are not there.
- Comparing the names of the checks alone — rejected: the types were red both times, for two reasons.
- Comparing the names of the failed tests — built and rejected on 2026-12-31: each runner has its own way to write them.
- Comparing all that the checks wrote, without what a runner writes anew — built and rejected by a person on 2026-12-31. The list of what is anew has no end: after two repairs of it vitest still made every red another one, and a rule wide enough
  for a thread of cargo took two faults for one. A person who looks once costs less.
- Leaving numbers out of the comparison — rejected, as adr-20261226-a-check-red-without-the-change-is-for-a-person rejected it.

## Consequences

- A script that runs its checks side by side mixes their output, and one that prints a heading between its lines at the end parts them. A refused check may then be told as failed and be sent to be repaired. No profile of Jig does either.
- A refusal in the set-up of a script is of the first check alone. A later one that is red because of it is failed and sent to be repaired.
- A check that fails without a word right after a refused one, and any fault in a script that begins with a check that wrote nothing and ends with a word of its own, is still left to CI.
- A real fault beside a refusal inside one check is still left to CI, and the person is asked before the merge.
- Two faults that leave the same line and name no other file, such as two errors of `vue-tsc` or another test of PHPUnit, minitest, cargo or Swift, are the same red to Reel. So is a package that Reel had set aside with no line naming it, behind "and N more" or past the end of a cut line, and now calls failed. Nothing passes by it: the run waits, red.
- A criterion that an agent words anew is another red and may cost one repair. So may a package set aside that a line named before and names no more, or that was green.
