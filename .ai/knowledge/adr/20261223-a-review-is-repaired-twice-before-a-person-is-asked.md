---
id: adr-20261223-a-review-is-repaired-twice-before-a-person-is-asked
type: adr
status: accepted
date: 2026-12-23
domains: []
paths:
  - "domain/nodes/**"
  - "domain/process/**"
  - "domain/artifacts/**"
summary: Reel keeps a ledger of what reviews find, repairs a P0 or P1 itself twice in every mode, lets only another reader close it, and then waits for a person with nothing sent.
reviewed_at: 2026-12-24
---
# A review is repaired twice before a person is asked

## Context

A review with a P0 or a P1 stopped a run at once, in every mode, and a clean second reading wiped the finding out: only the
last report counted. In Jig the agent keeps a ledger of findings, repairs, has the repair read again, and stops after two
repairs or when it goes in circles. In Reel a program leads the route, so the program does what the agent did there.

## Decision

- **What a review finds is a record**, not only a line of its report: `F<n>`, a severity, a place, a status, who found it and
  in which round. Rows are only added, in the transaction that moves the run. The ledger belongs to a chain of runs, since they share
  their code; the numbers go on for the task.
- **The guard looks at the ledger and never at the last report.** While a P0 or a P1 is open or fixed, no stage begins after the readers
  of a written change, ship and the end of the run included. What a reader finds before the first change, or a run takes over from
  the one it replaced, goes to the stage that writes the change and is read after it.
- **A P0 or a P1 is closed by a reader of the repair alone.** The author's word makes it `fixed`, and only when the tree
  changed. A person may dismiss it, with a reason; no agent may. A P2 or a P3 the author closes on evidence or dismisses
  with a reason, and what is left is deferred when the work goes out and named in the pull request.
- **A report that cannot be read in full is a failed attempt**, never a clean review: a wrong count, a finding not in the form, a result
  that contradicts the list, no verdict on what was repaired.
- **Both readers read before one repair.** The second is not told what the first found, and a reader gets the author's
  evidence and repairs without the author's story.
- **Reel repairs twice by itself, in every mode**, a run started by hand too. The count is of recorded decisions, so a restart, a
  lost attempt or another class does not change it; a person who sends the change back starts it anew.
- **After that the run waits for a person** and nothing is sent, no draft either. It holds no slot and is no failed run.
- **The reader of repairs stands beside the route** (`re-review`): Reel adds it to every route that writes a change. After it the
  route goes on from the stage that wrote the change, so a verification runs again wherever a project put it.
- **The third refusal of a stage's output in the same words stops the run**, attempts left or not.
- A run whose pinned route has no `re-review` began before this and goes on as it did.

It replaces, in adr-20261223-a-route-follows-the-class-and-the-depth-of-a-task, that a review with a P0 or a P1 waits for a
person at once.

## Alternatives

- A draft pull request at the limit, as Jig sends — rejected: only verified work leaves the machine
  (adr-20261222-reel-ships-the-work-itself).
- Asking the person at the first P0 or P1 of a run started by hand — rejected: Jig repairs there too, and the stop at the limit stays theirs.
- "Review again" at the stop — rejected: a second reader of the same tree could only overrule the finding, which is a person's to do.
- Repair and re-review as stages of the route — rejected: a route is a line and repeats no stage, and each project would
  have to keep them in it.
- Reading the state of findings out of the reports each time — rejected: a dismissal and a deferral stand in no report.
- Merging findings by meaning — left to multi-review; two readers' findings are one when they name the same place.

## Consequences

- A run of T2 can take six more nodes before a person sees it.
- Jig reads the ledger and a receipt from the task's folder, where Reel mirrors them after the fact (feature-reel-run).
- A verification that did not pass shares these two repairs: adr-20261224-reel-runs-the-projects-checks-itself.
