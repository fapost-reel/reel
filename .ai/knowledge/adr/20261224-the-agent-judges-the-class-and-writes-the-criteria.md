---
id: adr-20261224-the-agent-judges-the-class-and-writes-the-criteria
type: adr
status: accepted
date: 2026-12-24
domains: []
paths:
  - "domain/process/**"
  - "domain/nodes/**"
  - "adapters/tasks/**"
  - "adapters/delivery/laravel/handlers/runs/**"
  - "domain/lead/**"
  - "domain/artifacts/**"
  - adapters/delivery/laravel/resources/js/components/TaskForm.vue
summary: A person writes only what and why. A run of a task with no class first judges it, then another run follows its route; the analysis writes the acceptance criteria.
reviewed_at: 2026-12-24
---
# The agent judges the class and writes the criteria

## Context

The New task form asked the person for a risk class and for acceptance criteria, as
adr-20261222-every-task-starts-with-an-immutable-brief had it. In Jig the agent does both: it answers three questions about
a mistake, takes the highest class that fits and names the answer that decided it, and the criteria appear in the analysis
and the plan. The person gives the goal and the bounds.

The owner, looking at the form on 2026-12-23: «я думаю это лишние поля на создании задачи, АС и класс задачи должен
проставить агент» ("I think these fields are superfluous when a task is created; the agent should set the criteria and the
class").

## Decision

- **The brief is a title, what and why, and a priority**, with the depth of the route if the person wants another than their
  setting. Criteria a person writes into the text are taken as they stand. The brief stays immutable: the class and the
  criteria are artifacts of their own.
- **A run of a task with no class has one stage, `classify`**, chosen in the same place as every route (`Process.Route`). It
  writes a `classification`: a class and the reason, both required. An answer without either is a failed attempt and
  never the lowest class. A brief too vague to judge is one question, whose recommendation is the highest class that fits.
- **The class found starts another run**, the way any other class does, and is written into the task's `state` as
  `jig task set <id> class` writes it. A task that has a class never meets the stage.
- **An autopilot run goes on by itself, with stops too. A run started by hand waits once**, and the person takes the class or
  chooses another that has a route. A choice below the agent's is told as a lowering, with the agent's reason.
- **A person's class wins.** One written into the task's file while the class is judged is taken instead of the agent's, and one
  written while the run waits is never overwritten without a word.
- **A class with no route stops the run before any work**, in every mode, with the class in `state` and its reason on the page.
- **The specification states the criteria** under `## Acceptance`, whatever its language, and on the route of T3 the design does. The page reads them there, the
  verification proves each, and the pull request carries that proof. A run without an analysis is verified against the
  brief, and against its goal when it names no criteria.
- Whether the work could be sent is asked before the class is judged, as if its route sent it.

It changes, and leaves the rest standing: of adr-20261222-every-task-starts-with-an-immutable-brief, that the brief holds
criteria and a class and that the class is proposed in the dialog or set by the person; of
adr-20261222-a-project-autopilot-has-two-modes and adr-20261223-a-route-follows-the-class-and-the-depth-of-a-task, that with
stops a person decides about every class: a first one is no raise and no lowering; of
adr-20261223-a-project-has-one-level-and-the-mode-says-who-asks, that a task of no class is passed over in the queue.

## Alternatives

- Setting the class inside the run — rejected: what a run was carried out on would no longer be pinned, and there would be two
  ways to change a class.
- Judging it in the analysis — rejected: T0 has none, and the depth of the analysis depends on the class.
- Judging it outside a run — rejected: it spends tokens and may fail or ask, so it needs a node, its attempts and the journal.
- Going on at once in a run started by hand, as Jig does — rejected: the class could then not be changed before the code.
- Refusing a specification that names no criteria — rejected for now: runs that began on older instructions were never asked for
  the heading. The page says that there are none.

## Consequences

- A new task spends one short stage more, and has two runs. The first is reached by a link and not listed.
- What fills the form later, a dialog with an agent or an issue, fills the same short form.
- A task judged T4 goes on along the route of T4 (adr-20261224-the-gate-of-a-critical-task-holds-three-texts).
