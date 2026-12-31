---
id: adr-20261231-a-stage-takes-the-persons-model-as-it-starts
type: adr
status: accepted
date: 2026-12-31
domains: []
paths:
  - "domain/nodes/**"
  - "domain/lead/**"
  - "domain/process/**"
  - "domain/executors/**"
  - "adapters/runtime/**"
  - "adapters/store/**"
  - "adapters/delivery/laravel/handlers/flow/**"
summary: A person's choice of models lies over the process in Reel's database; a node takes its executor at its first claim; the route and its version stay; only a person changes it.
---
# A stage takes the model a person chose at the moment it starts, and the route of its run stays as it was

## Context

Every stage ran on `sonnet` unless the project committed another executor in `.reel/process.yaml`. The owner wants the model of
each stage chosen in the interface, for one person on one Mac, with no commit and no trace in the repository, and read fresh at
each stage of a run that goes on (2026-12-30). A run holds the route it started with, and a node's parameters were written once,
when the node was made. Approved by the owner at the gate, 2026-12-31.

## Decision

- **A person's choice is a layer over the process**, kept in Reel's database for each project (`Project.Models`): a general executor,
  one for a stage by its name, and one for the conversations about no stage. The first found holds: the stage's choice, the general
  one, the project's file, Reel's default. So the general choice holds even over an executor the project names for one stage.
- **Only the executor is fresh.** The route, the instructions and the project's file are those of the run's commit. The choice is never
  laid over the route a run stores, so its version says nothing of it, and taking the choice back gives the template at once.
  `Engine.Process` gives the process with the choice over it, for showing and for what begins outside a run; a run is started from
  `Source.Process`.
- **A node takes its executor in the transaction of its first claim.** Until then it holds the route's. After that it never changes, and
  a trigger of the database refuses it. A repeat by itself keeps the node and its model; a new round of a stage is a new node.
- **"Repeat" of an agent's stage always makes a new node**, attempts left or not, and so takes the choice of now, with all its attempts.
  Reel's own stage goes on with its node as before.
- **A person alone changes the choice.** The engine refuses an agent, no tool of an agent has it, and no file is read for it. The stage
  `ship` has no model, and a choice for it is refused.
- **A conversation about the project or a new task** runs on the model of conversations, else on what `classify` runs on. One about a step
  stays on the model of its node, unless no model ever answered there.
- **The providers and their models stand in one list** (`executors.Catalog`), by the short names of the CLI. Any other name can be typed; it
  is checked by its form alone, since a real check spends tokens, and it is offered while a project of this Mac uses it.
- **A model the person cannot use ends the attempt as a fault of the settings**, which sends them to the page "Flow", and the CLI is told not to
  swap it for another (`CLAUDE_CODE_DISABLE_MODEL_ACCESS_FALLBACK`). What ran is the model named in its answers: the CLI's first line
  only repeats the name that was asked for.
- **A record of the choice that cannot be read starts nothing**: another model than the one chosen would run unseen.

It replaces, and leaves the rest standing: of adr-20261221-stages-exchange-only-artifacts-and-runs-are-immutable-nodes, that a node's
executor is written when the node is made; of adr-20261226-a-project-conversation-acts-through-a-socket-of-its-own, that a conversation
about a project always has the executor of the classify stage.

## Alternatives

- The choice laid over the route as a run starts — rejected: a change would not reach a run that goes on, and the version of the route
  would differ from person to person.
- The executor chosen as the node is made — rejected: a node that waits through a pause or a restart would start on an old choice.
- The choice kept in the attempt alone — rejected: every reader of a node would show the model of the template.
- A YAML file on the Mac, or Jig's `.ai/config.local.yaml` — rejected: the owner wants no file to edit, and the second holds a token.
- A kept list of the names a person typed — rejected: it would have to be tidied by hand.

## Consequences

- Runs with one version of a route may have run on different models. Whoever compares routes reads the model of each attempt.
- An older build does not open the records after this migration.
- Another provider adds itself to the list, and the page does not change.
