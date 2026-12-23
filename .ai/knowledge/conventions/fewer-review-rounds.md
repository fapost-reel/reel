---
id: convention-fewer-review-rounds
type: convention
status: active
domains: []
paths:
  - "**"
summary: A fresh strong reader checks a T3/T4 design before code; a defect found on the way is fixed in the same task; P2/P3 wait for a sweep; a P0/P1 is fixed at its cause; a task aims at about 1000 lines.
---
# Find defects before the code, and let only real ones cost a round

## Practice

- **A T3 or T4 design is read by a fresh agent before any code**, with a person at the gate and without one. The reader is
  `jig-reviewer` on the model of review, not the cheaper one of implement, briefed as Jig's plan check is. It asks two
  things more: what happens to each outside action and each state when it fails halfway, runs twice, is cancelled, meets
  another run or a changed setting; and which promise of an ADR, a rule, the design or Jig has no test. Each answer
  becomes a row of *What can break* with a test. The findings are settled before the gate and recorded in `plan.md`.
- **A fake is no kinder than the real thing.** Where a port has a real adapter, the case is also tested on that adapter, and
  the fake refuses what the adapter refuses.
- **P2 and P3 are not fixed on the way.** A P2 is fixed only when it takes a few lines in the same pass; a P3 is deferred.
  Deferred ones are swept in one task at the end of a phase (`jig task findings --deferred`).
- **A defect found on the way is fixed in the task that found it**, though it is outside the scope: with a test, read by the same
  review, and named in the pull request under `Found and fixed outside the scope`. It becomes a task of its own only when
  it needs the owner's decision, when it is riskier than the task (rights, money, data), or when it is as large as the task.
  Where another session is changing that place, the finding is handed to that session. A remark that names no wrong
  behaviour is a P2 or P3: neither fixed on the way nor filed as a task.
- **A P0 or P1 is fixed at its cause.** Before the fix, search the whole code for the same mistake and correct every place, or
  give them one helper. The re-review reads the fix and what it touches, nothing else.
- **A task aims at no more than about 1000 lines of code**, tests not counted. A design that needs more says how it is split into
  tasks that each work on their own, or why it cannot be.

## Example

The design of the settings said how a pull request is merged in a project without CI. The code refused it, and the test was
green, because the fake forge allowed what the GitHub adapter does not. The architecture review found it after the code.

## Rationale

On 2026-12-23 the ledgers of 13 tasks held 127 findings. 25 were P0 or P1; 20 of those were in T3 and T4 tasks, whose
designs nobody but their author and the gate read before the code, and about 17 broke a promise already written down. 89 of the
102 P2 and P3 were fixed on the way, and fixes brought defects of their own. Accepted by the owner, 2026-12-23.

A task is a full circle from the brief to the review, and a small defect does not pay for one: `count-a-run-once` went the whole
route for a change in one file. Accepted by the owner, 2026-12-23. The price is a larger pull request, in which such a fix is
harder to take back alone.

Most of this belongs in Jig. When Jig does it itself, that part is removed here.
