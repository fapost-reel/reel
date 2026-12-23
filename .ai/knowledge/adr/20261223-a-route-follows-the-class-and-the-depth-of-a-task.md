---
id: adr-20261223-a-route-follows-the-class-and-the-depth-of-a-task
type: adr
status: accepted
date: 2026-12-23
domains: []
paths:
  - "domain/process/**"
  - "domain/nodes/**"
  - "adapters/tasks/**"
summary: A route is chosen by class and depth; a stage may raise the class, or lower it with a reason before any raise; a plan check that fails by itself stops no run; a review with a P0 or P1 waits for a person in every mode.
---
# A route follows the class and the depth of a task, and the class may change both ways

## Context

Reel had a route for T1 alone. Jig has one for each class, three depths of it, and an agent there that decides between the
stages: it checks the plan, sends a review back, raises or lowers the class. In Reel a program leads the route and an agent
sees one stage. Gates of T3 and T4 come with the task `port-design-gate`.

## Decision

- **A route is chosen by class and depth**, in one place (`Process.Route`), and pinned in the run. The depth is `full`,
  `lean` or `hotfix`, Jig's names, and it takes stages of T2 away as Jig's table does: `lean` the plan and its check, `hotfix`
  the review too. A task's own depth wins over the person's setting. `hotfix` is a task's alone and stops at T2.
- **A stage of T2 may name another class.** The specification, the plan and the report of a change may ask for a higher
  one. Only the first two may ask for a lower one, and only with a reason. Another class is another run, for a run pins its
  route. The new run starts at the first stage whose result is not at hand and gets the document that named the class.
- **A person decides about either direction**; without stops Reel starts the new run itself. Three things are not followed and are only
  written down (`class.kept`): a lower class without a reason or from a change, one below T3 for a T3 or T4 task without
  stops, and any lower class after a raise in the same chain of runs. A class a person declined is not asked about again in
  that run.
- **A reader of a plan that fails by itself does not stop a run.** The plan is read once. What it finds goes to a new node of the stage that wrote
  the plan, which settles each finding. A reader whose attempts ran out is written down (`plan.unchecked`), told in the pull
  request, and the route goes on. One that has no access, was stopped with the daemon or whose outcome nobody knows waits as
  any stage does.
- **A review with a P0 or a P1 waits for a person in every mode**, without stops too. It holds no slot and is no failed run.
  The repairs Reel makes by itself come with `port-review-rounds`, which replaces this point.

It changes, and leaves the rest standing: of adr-20261222-every-task-starts-with-an-immutable-brief, that analysis may only raise
the class; of adr-20261222-a-project-autopilot-has-two-modes, that without stops a run never waits for a person's decision
about the work.

## Alternatives

- A route written out for each depth in the process file — rejected: a project would have to keep three lists in step, and
  Jig's depth is a subtraction.
- Switching the route inside a run — rejected: what a run was carried out on would no longer be pinned.
- Lowering at once with a reason and no question, as in Jig — rejected with stops: a raise waits for the person already.
- Closing a run without stops at a P0 or P1 — rejected: a closed run cannot be sent back, and the autopilot takes a task
  only once. Three such tasks would suspend it.
- Going on to ship with a P0 or P1 written down — rejected: at the level merge it would reach the default branch.

## Consequences

- A chain of runs ends: one series of lowerings, then only raises.
- A T2 task without stops can stand until a person looks, but the queue goes on past it.
- A project that adds a T3 route gets one without a gate until `port-design-gate`.
