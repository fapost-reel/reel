---
id: feature-core-model
type: feature
status: active
domains: []
paths:
  - "domain/nodes/**"
  - "domain/artifacts/**"
  - "domain/journal/**"
  - "domain/process/**"
  - "adapters/store/**"
  - "adapters/tasks/**"
summary: How runs, nodes, attempts and the journal are kept, what guards their history, and the known limits of the core.
reviewed_at: 2026-12-23
---
# The core: runs, nodes, attempts and their history

## What

`domain/nodes` leads a task through a route: a run pins the brief, the route and the base commit; nodes and
attempts carry it out; every move writes its journal event in the same transaction. Records are in one SQLite
database for the machine, contents of artifacts in files beside it. `domain/nodes` starts no
process and does not loop: `domain/lead` and the page call it (feature-reel-run).

## Why

One database for the machine, because one daemon counts subscription limits over all projects and shows them
together. A run is an entity of its own because one task may pass a route more than once.

## Constraints

- History is guarded twice, by the domain and by the schema's triggers. A new table needs its triggers in
  `guards()`. `insert or replace` is caught only while `recursive_triggers` is on, which the adapter sets.
- The first migration may be edited only until a Reel with a database is released; after that a change is a new
  migration.
- The content file is written before the transaction that names it. A file nobody names is harmless.
- Reads take a read-only transaction on the pool, because the framework's transaction always takes the write lock.
  Do not write inside `Read`: it is thrown away without an error.
- Repeating a switch, a mode, a cancel, a lifted suspension or a verdict that already took effect does nothing and
  writes no event; a contradicting verdict is refused. An answer, a class confirmation, a repeat, or the start or end
  of an attempt sent twice is refused, because the run has moved on.
- A person's cancel is a request first: whoever runs the process records `Cancel` before stopping it, then the
  attempt's result with its usage, and that closes the run. It is never counted as a failure. When nobody knows that
  the process has stopped, the run waits and keeps its tree; a further cancel closes it. A run is one failure at most
  however often it stops and is repeated; the event `run.failure_counted` marks it, in the same transaction as the
  project's count.
- A raised class is written into `state` after the run was replaced, and only over the class that run was pinned to.
  When a person changed it meanwhile, or the file cannot be written, the file stays and the journal gets a warning. An event says that this was done, so recovery finishes it after a crash.
- A change sent back after a failed verification is a new node of its stage, given the change and that verification.
- What is stored as JSON has explicit field names and a schema version, because pinned routes are read for as long as
  the history is.
- A run's process is read before the write transaction, never inside it: reading runs git, and the transaction locks
  the database of every project.
- Every event names the version of Reel that wrote it, or the migration. Evaluators, findings and trust boundaries have no records
  yet; they come with the tasks that produce them.

## Known limits

- The autopilot does not see a task somebody takes up in Jig after its run began, and Jig does not see Reel's run.
- Trees and projects are compared by cleaned path: a symlink or another letter case gets past the guard. Task ids are
  matched exactly.
- Reel's default process has a route for T1 only, so unless a project adds one a raised class can only wait, be
  declined or be cancelled.

## Decisions and rejected alternatives

- Autopilot, slots and who decides: adr-20261222-a-project-autopilot-has-two-modes.
- What the ports promise: convention-core-ports.
- One table of JSON records — rejected: the database could not refuse a second attempt or a change of a finished
  record.
- The plain SQLite driver without the framework's package — rejected: it departs from
  adr-20261221-the-core-is-go-with-laravel-for-go-at-the-edges. The queries are plain SQL, so only one adapter
  would change.
