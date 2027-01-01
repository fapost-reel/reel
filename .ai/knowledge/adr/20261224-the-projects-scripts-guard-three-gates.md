---
id: adr-20261224-the-projects-scripts-guard-three-gates
type: adr
status: accepted
date: 2026-12-24
domains: []
paths:
  - "domain/verify/**"
  - "domain/nodes/**"
  - "domain/lead/**"
  - "domain/settings/**"
  - "adapters/runtime/**"
summary: Reel runs the project's hooks.ready, hooks.consolidate and hooks.ship in the sandbox before a task counts as ready or consolidated and before it is sent; a refusal is repaired or waits for a person, who alone can set it aside.
reviewed_at: 2026-12-24
---
# The project's scripts guard three gates, and a refusal is repaired or waits for a person

## Context

A team can name scripts of its own in Jig's file (`hooks.ready`, `hooks.consolidate`, `hooks.ship`) that must let a task pass
before it counts as ready, as consolidated, and before it is sent. In Jig the script `jig` runs them and the agent acts on a
refusal. Reel ran none, so a project with such scripts got no pull request from it. In Reel a program leads the route, so the
program runs them and decides what a refusal means.

## Decision

- **Where.** `ready` runs in the attempt of the verification, after green checks and before the agent: the tree is then exactly
  the change. `consolidate` runs in its attempt after the agent and before its report is published. `ship` runs when
  everything is prepared and nothing is written or sent, at every level. A branch that holds the very commit has passed already and
  is not asked again, or a repeat after a lost answer could be refused for good.
- **How.** As the project's checks: in the sandbox of an attempt, without network and without the token, with the
  output cleared of secrets, every process stopped after it. Ship gets this through the port `executors.Gates`. The limit
  (`hooks.timeout`) is each script's own and takes nothing from the time of the checks, the agent or the sending.
- **The lists and the limit are the base commit's, the scripts are the tree's**, for the reason profiles are: a task cannot take
  itself off a gate, but may mend a script. The verification names every changed script.
- **The exit code decides.** `failed` is what the task can mend. `blocked` is what it cannot: a refusal of the sandbox, a
  script that did not start, was killed or ran out of time, a path that leaves the project or was never there. A blocked
  script costs no repair and waits for a person.
- **What is judged is what is sent.** Before `consolidate` and `ship` the tree has to be the change and the knowledge, else the gate
  is blocked, and a stage whose process gives it no change runs no script and fails. A script only checks: files it changed refuse the gate, and no one can set that aside.
- **A refusal is an artifact, `refusal`**, in the place of the stage's output; at `ready` it stands in the verification. A stop on it is
  a failure of the autopilot, which would else run through the whole queue.
- **Repairs share the one limit of two.** After `ready` the change goes back. After `consolidate` the consolidation tries first,
  since a record in the knowledge is what is most often missing, and after a second refusal the change goes back. In a run that resolves a
  conflict nobody writes at `consolidate`, so the change goes back at once
  (adr-20270101-a-run-of-its-own-resolves-a-conflict-of-the-pull-request). After `ship`
  nothing is repaired: a program cannot tell "not done" from "not today", and would send finished work back.
- **Only a person sets a refusal aside**, on the page, while the run waits on it, for one script at one gate and with a reason. It holds
  for the task's chain of runs. The script still runs, and the commit and the pull request name what was set aside.
- **Where no gate is passed, the scripts still hold the pull request back** (`Team.Ungated`): in a run begun before this, whose stages
  have no mark `Hooks`, and for a change of the team's file from the page and for the branch that connects a project, which are no runs.

It replaces, and leaves the rest standing: of adr-20261222-reel-ships-the-work-itself, that nothing is read or run in the tree at ship:
the scripts run there first, and the commit is built from artifacts alone as before; of
adr-20261223-the-teams-settings-stand-in-jigs-file-and-a-persons-own-in-reel, that a project with hooks gets no pull
request, which now holds for the three cases above only.

adr-20261224-reel-runs-the-projects-checks-itself rejected a stage of the runtime `reel` with processes, since none could be found after a
restart. These carry the mark of ship's attempt, so the recovery stops them. That proves nothing about the sending, whose
outcome stays unknown.

## Alternatives

- `ready` after the agent's verdict, as in Jig — rejected: the agent could leave a file that turns the script green and is never sent.
- `ship` at the end of the consolidation — rejected: a person's yes may come a night later, and a repeat would pay for the agent again.
- Running the scripts outside the sandbox, as Jig does — rejected: a task may have written them.
- Reading Jig's file `waivers` — rejected: an agent of a manual run could write it.
- Letting a change of the team's file from the page pass — rejected: it could remove the scripts without passing them.

## Consequences

- The scripts of `consolidate` run before Reel writes `reviewed_at`, `status` and `supersedes`, so what they judge
  differs from what is sent in these fields alone.
- A script that needs the network, a port or the home folder is blocked in Reel though it passes in Jig (the
  setting of adr-20261224-a-person-opens-this-macs-ports-to-the-checks is for the checks alone). A person sets it aside for each task.
- A file of a person's in the main checkout blocks `consolidate` and `ship` of a manual run in a project with such scripts.
- What git ignores is in no comparison: a script of any gate, as a check, may be green by an ignored file, such as a build, that is never sent.
- A changed `hooks.timeout` or list holds for the runs that start after it.
- `ready` and `consolidate` spend up to two repairs on a refusal no work can mend, such as "not today".
