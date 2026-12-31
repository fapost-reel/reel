---
id: adr-20261226-a-check-red-without-the-change-is-for-a-person
type: adr
status: accepted
date: 2026-12-26
domains: []
paths:
  - "domain/verify/**"
  - "domain/artifacts/**"
  - "domain/nodes/**"
  - "domain/process/**"
  - "adapters/runtime/claude-code/**"
summary: A red go test is repeated in a copy without the change; a package red there with the same lines is blocked and waits for a person instead of spending a repair. Every doubt keeps it failed, and an author may say there is nothing to repair.
reviewed_at: 2026-12-31
---
# A check that is red without the change too is for a person, not for a repair

## Context

A run failed its checks because this Mac's Node was too old for the tests. The change had nothing to do with it, yet both repairs were
spent on it, and the person learned at the end only that the verification had not passed. A red check alone does not say whose fault it is.

## Decision

- **A run of `go test` in which a package's tests failed is repeated in a copy of the tree with every changed file put back to the base commit.** Red there for the same
  reason, it is `blocked`, "red without the change too", with the tests and the first line of each that says why: the run waits for a person in every mode, spends no repair, and goes on
  from the verification when they press "Verify again". The copy is the one adr-20261224-reel-sees-a-risk-test-fail-without-the-change makes, so the run's tree is never touched.
- **Every doubt keeps it `failed`**: one repair too many only costs time, while a fault of the change told as an old one costs a person a look at the wrong thing.
- **The person is told what was seen, not whose fault it is.** Two runs cannot prove that. The advice names the usual cause, a program of this Mac, and the way back when the change is at fault after all. Nothing passes either way.
- **The same reason is the same lines of the same tests**: each failed test, subtests among them, has to fail there too and write the same, but for the root of the tree. A package stays failed
  when it ended in another way than its tests failing (a panic, an exit, a limit), when a failed test is headed in the middle of a line, when a failed test wrote nothing, or when the change touches a `_test.go` or `testdata` of its folder. Old and new reds of
  one run are told apart, and the new ones are repaired.
- **The two runs differ by the change and by nothing else that can be known.** The very command is repeated, the packages that passed among it, since a test may need one that runs ahead of it. The tree has to be as it was before the first check:
  every file is listed with the time the system keeps of it, and a file that came, went or was touched meanwhile ends the comparison. Only Jig's `.ai/runtime` and `.ai/workspace` and the
  person's `.ai/config.local.yaml` are passed over, as Reel itself writes there during a manual run, and the copy has none of them. A test that depends on a file in those folders can so be told as red without the change when it is not: a known limit. With the ports of this Mac open nothing is compared, since a test may leave something in a service.
- **Nor is it compared where a run wrote a file git does not know**, as a build of the change or an installed package: such a file cannot be put back and would carry the change into the copy.
  It is told by the time the system keeps of each file and folder, against the start of the first run in that tree, which stands after the tree was made; a run of a raised class takes over the tree of another. What the tree was given then is older and no reason.
- **Four more are never compared**: a hotfix, which is there to mend a red of the base; a change under `.ai/profiles/` or `.ai/verify/`, since the command of the copy comes from
  the change's own table and one the change broke is red in both; a check in a container, which has no copy beside its tree; and a run begun before this, whose stage has no mark `Compares`.
- **Every other check is repaired as before**, `go vet`, the other stacks and a project's `verify.sh`. The same output twice proves nothing of them: a script may judge the list of changed files, or print a verdict and leave the reason in a log.
- **An author may say that there is nothing to repair**, in a section of the report, when a verification sent them back and no change of the tree would mend it. This is the way for those other checks. The word passes nothing: the checks run
  again, green ones lead on, and a red one waits for the person with that reason instead of the second repair. It counts only when the tree is the one that was there before. Since 2026-12-31 it counts for the red its author saw alone
  (adr-20261231-a-refusal-and-an-authors-word-excuse-only-the-red-they-are-of).

It narrows, in adr-20261224-reel-runs-the-projects-checks-itself, which red check is the change's to mend.

## Alternatives

- Comparing every check by all the lines it wrote — built and rejected at the review of 2026-12-26, which showed faults of the change told as old by a list of changed files and by a verdict alone.
- Repeating only the failed tests, or only their packages — rejected at the same review: what passed ahead of them is a part of why they pass.
- Running the base's whole set before the work — rejected: it costs every green run as much as its checks do.
- Remembering what was red at the base — rejected: after the person updates the program the record would be wrong.
- Comparing the names of failed tests alone — rejected: a test that was red for one reason may now be red for another.
- Leaving numbers and times out of the comparison — rejected: `expected 3 got 5` and `expected 3 got 4` are two faults.
- Leaving out of the copy what git does not know — rejected: a test may say the same of a missing build as of a wrong one.
- A third run, in a copy with the change, to show that the copy itself is not the cause — rejected: the first red is of the tree, and the lines have to be the same as there.
- Looking for programs that are missing or old before a run — a task of its own, `old-programs-are-told-before-a-run`.

## Consequences

- A red run of `go test` costs one more of the same, within the 30 minutes of all checks. A green check costs the reading of the base's changed files and one walk over the tree.
- What the tree was given and an agent, or a test it ran, deleted before the checks began is not seen: a test that fails for want of it is told as old.
- A project whose tests need the ports open, or whose other checks write into the tree ahead of Go's, is never compared.
- An old red whose message differs from run to run, as by a duration or the path of a temporary folder, stays failed and is repaired as before. So does a table of Go with `-v`, `-json` or `-cover`.
- An old red of another stack still costs one repair, that of an author who says there is nothing to mend.
- A test that was red already and that the change breaks in one more way under the same words is told as old, until the person mends the first. So is a new fault behind an old one where a table has `-failfast`. The run waits meanwhile, so nothing passes.
- A task that is to mend a red of the base and is no hotfix is told, while it is not done, that the red was there before; the advice says to send it back then.
- A person who cannot mend the old red has the ways on of any blocked check: a rework, another try or closing the run.
