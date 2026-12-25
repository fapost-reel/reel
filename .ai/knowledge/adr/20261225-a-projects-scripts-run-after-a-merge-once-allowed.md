---
id: adr-20261225-a-projects-scripts-run-after-a-merge-once-allowed
type: adr
status: accepted
date: 2026-12-25
domains: []
paths:
  - "domain/hooks/**"
  - "domain/lead/**"
  - "domain/nodes/**"
  - "domain/workspace/**"
  - "adapters/sandbox/**"
summary: Reel runs the scripts of .reel/hooks.yaml after it merges a run, with the person's rights, once the person allowed their exact text; at most once by itself, never a stage, and beside Docker's client no other start is unconfined.
---
# A project's scripts run after a merge with the person's rights, once their text is allowed

## Context

A team wants its own process to start at a moment of the work, above all after a merge, without a change of Reel: a mark in a
channel, a deploy. Such a script needs the network, the Keychain, `gh`, ssh or docker, which the sandbox of the gates closes by
design. Approved by the owner at the gate of `project-hooks`, 2026-12-24.

## Decision

- **`.reel/hooks.yaml` lists the scripts**, under `after.merged`, each a file in `.reel/hooks/`. It is no part of the process: a
  fault in it stops no run. The one moment is that Reel recorded a run's pull request as merged.
- **A script has the person's rights.** It runs outside the limits of a node, carries the mark of its start, so that Reel finds
  and stops what it left, and gets a few variables and none of Reel's secrets.
- **Only an allowed text runs.** The person sees the list and every file of the folder and allows their digest, kept with the
  project in Reel's database. It is compared again in the transaction that claims a start, and what runs is written into the
  tree from what was read, not as the checkout made it. Merges count from the first yes; turning off and allowing again count
  from then.
- **At most once by itself.** What runs for a merge is decided once, on the freshest default branch, and recorded in the
  journal with each start and end. A start with no end is unknown, and Reel never repeats it. Nothing starts by itself a day
  after the merge was recorded, nor an entry with `ask: true`.
- **One script at a time in a project**, in a clean tree of its own, on a loop of its own: it holds no run, no merge, no queue
  and no place, and its failure is no failed run.
- **The unconfined start is a type of its own** (`workspace.Scripts`), made beside the sandbox and given to the leader alone.
  A second one starts Docker's client alone, for checks in a container a person allowed (adr-20261225-checks-run-in-the-container-a-person-allowed).

It changes, and leaves the rest standing:

- of the approved design of `settings`, that a project names any event of the journal: it chooses from a short list of moments;
- of adr-20261224-the-projects-scripts-guard-three-gates, that running scripts outside the sandbox was rejected: it stays so for the
  scripts of the gates, whose text a task may have written;
- of convention-core-ports, `domain/workspace` and feature-seatbelt-sandbox, that nothing runs without the limits and nothing is
  given the Keychain: true of agents and checks, not of an allowed script;
- of `RULES.md`, that only sandboxed checks run from a tree and no process of a run is left after a stage: an allowed script after a
  merge is no part of the run, and has its own limit and stop;
- of adr-20261221-the-external-contour-is-ports-for-board-channel-and-forge, that a message in the person's name is shown word for
  word first: for a script the yes to its text is that yes, and `ask: true` asks at every start.

## Alternatives

- Any event of the journal by its name — rejected: the names are internal and change, and a team's scripts would break in silence.
- A sandbox where the project lists hosts and token files — rejected: `gh`, ssh, docker and the Keychain would not work.
- The list in `.ai/config.yaml` beside `hooks.*` — rejected: Jig knows no such keys, and the rights differ.
- Running in the person's folder — rejected: it may stand on another branch with unfinished work.
- Repeating a failed script by itself — rejected: a message or a deploy would go out twice.
- A table of starts — rejected: the journal is enough, as for the closing of a task.

## Consequences

- A script that starts code of the project, such as `npm run deploy`, gives the person's rights to whatever was merged, by the
  autopilot too. The digest covers `.reel/hooks/` alone.
- What a script hands to another program (`open`, `launchctl`, a docker container) carries no mark: Stop does not reach it.
- Merges Reel did not make run no script; that, and a moment "pull request opened", is a task of its own.
- The day counts from Reel's record of the merge, since the forge is not asked when it happened.
- An older Reel refuses to run a project with `.reel/hooks.yaml`, a file it does not know.
- Release rules, when they come, add a moment here and no runner of their own.
