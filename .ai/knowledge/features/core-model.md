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
reviewed_at: 2027-01-02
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

- History is guarded twice, by the domain and by the schema's triggers. A new table brings its own
  triggers in its migration, as `findings` does; `guards()` is part of the first one. `insert or replace` is caught only while `recursive_triggers` is on, which the adapter sets.
- The first migration may be edited only until a Reel with a database is released; after that a change is a new
  migration.
- The content file is written before the transaction that names it. A file nobody names is harmless.
- Reads take a read-only transaction on the pool, because the framework's transaction always takes the write lock.
  Do not write inside `Read`: it is thrown away without an error.
- Repeating a switch, a mode, a cancel, a pause, a resume, a stop, a held merge, a lifted suspension or a verdict that already took effect does nothing and
  writes no event; a contradicting verdict is refused. An answer, a class confirmation, a repeat, or the start or end
  of an attempt sent twice is refused, because the run has moved on.
- A person's cancel is a request first: whoever runs the process records `Cancel` before stopping it, then the
  attempt's result with its usage, and that closes the run. It is never counted as a failure. When nobody knows that
  the process has stopped, the run waits and keeps its tree; a further cancel closes it. A run is one failure at most
  however often it stops, is repeated or is continued on a newer commit; the event `run.failure_counted` marks it, in the same transaction as the
  project's count.
- Another class is written into `state` after the run was replaced, a lower one with its reason, and only over the class that run was pinned to.
  When a person changed it meanwhile, or the file cannot be written, the file stays and the journal gets a warning. An event says that this was done, so recovery finishes it after a crash.
- A run with no class has the one stage `classify` and never completes: its answer waits or starts the next run. The first node of that run is also given
  what the judging node read, or a person's answer would be lost, and the classification unless another class was taken: it would argue
  for the one that was overruled. Its depth follows the task's file, where T3 or T4 has ended a hotfix. While such a run waits, the class it found is in `state` already, marked by
  `task.class_written` on that run, so the next run may write over it. A step from no class counts as no raise.
- Nothing on a gated route is changed before the yes: `newNode` asks for it in the transaction that makes the node, so a repeat, a
  recovery and a repair pass there as well. The text at the gate is built from artifacts, so its digest is the same after a restart.
- The gate is written into Jig's files after the decision, outside the transaction, from what the journal says was shown. An event says that it was done, so recovery finishes it
  after a crash.
- A stage whose knowledge is judged publishes the artifact with what Reel filled in, and the run's tree gets the same
  documents (feature-knowledge). The judging happens before the transaction and takes none of the time the result has to
  be written in. `knowledge.settled` says what was marked and what a person decides; the pull request's notes take the
  latter from the run's last such event.
- A change sent back after a failed verification or review is a new node of its stage, given the change and the reports of
  that round, never those of an earlier one. A verification that passed is not among them: it would read as one that did not.
- The next attempt of any stage is told why its last answer was refused, with the request and not in the instruction: a run is pinned to
  the instruction it began with, so only this reaches a run that already stopped. An attempt that was cut short, or that asked a
  question, takes no refusal back.
- A refusal for a secret names the kind, the file and the line, or for a release the commit, never the string. Only `FindSecrets` over the whole content decides, or for an edit of a text that is there `AddedSecrets`: over the whole new text too, and for a key that touches a line the edit brings; the places are
  searched for afterwards and may be missing. There is no exception for tests: a sample key is put together from parts.
- A stage that is refused by the project's scripts ends with the artifact `refusal`, so a node with an output need not have done what its
  stage is for: who looks for what ship sent asks for the kind `pull_request`.
- Where a run goes after a review is decided in one place, `Engine.move`, and it asks the ledger. A stage a project puts
  between the readers, or a second one that writes a change, passes there too: `placement_test.go` drives such routes to their end.
- A change is unread when its tree differs from the one read last, or its `## Tests not seen red first` does: a reason given after the
  reviews goes to a reader once.
- A verification that passed while a record is lacking (`missing` in `ready.go`) waits as `verification` with `run.not_ready` and has no
  repair, but for a document no stage was given: that sends the change back once (`knowledgegate.go`, event `knowledge.not_given`).
  `run.proven` says that nothing is lacking; `run.ready` is another thing, an answered run that waits for a place.
- `ready` is written into Jig's file after `run.proven`, outside the transaction, and taken back by the leader's loop. Each has its event
  (`task.ready`, `task.not_ready`, `task.reopened`), so a restart finishes it. A `ready` task cannot be started: whoever adds a way
  for a run to end without a merge asks `takenBack` whether it is covered.
- A re-review gets two changes, the one read before and the present one, because the tree of an earlier attempt is gone. The
  `findings` artifact says which is which, and is written by Reel alone.
- A route without `ReReview` belongs to a run begun before the ledger: it writes no findings and stops at the first P0 or P1.
- A run that replaced another does not repeat its discovery, specification and plan, so it may start in the middle of its route. Only a release whose
  rules were corrected goes its whole route: its number was reasoned from the old ones. A
  document that argued for a lower class than the new run has is written again, and so is the short specification of a `lean`
  T1 when the new route has no plan. Every reader of a route has to know that stages before the first node were done earlier.
- A run continued on a newer commit (`fresh.go`, adr-20261231-a-run-goes-on-from-a-newer-commit-with-the-same-change) begins with the node that wrote the change,
  done and with no attempt, on the executor that wrote it (`modelOf` asks the node it came from), and is given every document as it was. `continued` gives the runs that count as one; `chain` gives those
  replaced for another class too. The base in a change is that of its own run, so a change read before is compared on the base its reader had.
- A run that resolves a conflict (`conflict.go`, adr-20270101-a-run-of-its-own-resolves-a-conflict-of-the-pull-request) follows a completed run by its decision `conflict` and begins with a node that
  has no result yet, given the artifact `conflict`. Who asks for "the last run of a task" asks `LastCounted`; who reads what was reviewed of a resolution looks at its own run alone.
  What its change lost of either side `countLosses` (`losses.go`) writes into the ledger after each writing, found by `count`. No agent runs in the knowledge stage of that run: its result is `KnowledgeOfResolution`, and `settled` (`domain/lead/settled.go`) has the scripts of its gate judge it.
- What is stored as JSON has explicit field names and a schema version, because pinned routes are read for as long as
  the history is. The number stands beside the fields, so that the build before reads the record as its own; what names none is
  of the first form, and a newer form is not guessed at (`keptForm`). What is kept by its digest is written once more after its form changed.
- A run's process is read before the write transaction, never inside it: reading runs git, and the transaction locks
  the database of every project.
- How each check of an attempt ended (`check_results`) is written with the attempt's result, not from events, which may
  be dropped, nor from a document, which checks that did not finish do not leave. No rows means "not recorded" (a run from
  before, an attempt without checks, one broken off before they ended) and never "all passed". A time is what the commands
  of a check took since the line before it: none where no command ran, `unavailable` where one command or script gave
  several lines, and never 0 for unknown.
  Each row names the source and the version of that method: a build that takes or divides the time another way raises the version. The scripts at the gate of ship are not recorded.
- What the checks of a pull request said (`pull.checks`, with the observation `ci.time`) is recorded only where Reel waits for them to merge, at the looks that
  decide something: a pull request it merely watches has no record. The names of red checks are words of others: cut to 20 of 100 characters, cleaned and redacted. Two names that only the cut makes one are counted in "N more".
  The time runs to the last end the forge names, on GitHub from the first start of a check, on GitLab from the making of the first pipeline, the wait for a runner
  included. A pause before something is run again is part of it on both. It is `estimated` while a check has not ended, and then said as "took … so far, estimated"; none is said as "time: no data". The reason is a record, which `nodes.ChecksSaid`
  puts into words. Such a reading is no move of the run. It came without a migration: an older build writes over none of it and at worst takes it for a release's last
  move, which holds the project's other merges for one more wait, while an empty migration would close the way back to that build.
- How many events of an attempt were lost is the observation `events.lost`: what the full queue of a runtime dropped and what could not be written. A
  measured 0 says that none was; no row says that nobody counted (an attempt from before, one whose end is not known).
- "Not applicable" is a value nobody could have measured, such as the tokens of an attempt that ended before its agent began (`executors.Unused`);
  `unavailable` is one that was there and is not known. Attempts from before have `unavailable` for both, or no row where Reel ended them before the start.
- Why a person sent a run back is `stage.sent_back`, beside the decision and written with it, with one word of a list (`BackCause`) that the page asks for and picks
  none of beforehand. A return by an agreement of a conversation, one from before and a repair by Reel itself have none.
  "Send back" at the stop before ship does not ask for one yet, so its returns are missing where causes are counted. A word is only added to the list, never renamed.
- The files `streams/<attempt>.jsonl` are the only source of the models, helpers, turns, context size and share of the
  subscription limit of an attempt: whoever cleans that folder reads these out first.
- Every event names the version of Reel that wrote it, or the migration. Evaluators and trust boundaries have no records
  yet; they come with the tasks that produce them.

## Known limits

- The autopilot does not see a task somebody takes up in Jig after its run began, and Jig does not see Reel's run.
- Trees and projects are compared by cleaned path: a symlink or another letter case gets past the guard. Task ids are
  matched exactly.
- A project whose stages do not fit Reel's T4 has no route for it, so there a class raised to T4 can only wait, be declined or be
  cancelled.

## Decisions and rejected alternatives

- Autopilot, slots and who decides: adr-20261222-a-project-autopilot-has-two-modes.
- Class, depth and the check of a plan: adr-20261223-a-route-follows-the-class-and-the-depth-of-a-task.
- Findings, repairs and the stop at their limit: adr-20261223-a-review-is-repaired-twice-before-a-person-is-asked.
- The proof of a risk test, and `ready`: adr-20261224-reel-sees-a-risk-test-fail-without-the-change.
- The gate of the knowledge a change binds: adr-20261224-work-is-ready-when-its-knowledge-was-given.
- The gate of a design: adr-20261224-a-design-waits-for-a-yes-to-the-text-that-was-shown.
- The project's scripts at the gates and who sets a refusal aside: adr-20261224-the-projects-scripts-guard-three-gates.
- What the ports promise: convention-core-ports.
- One table of JSON records — rejected: the database could not refuse a second attempt or a change of a finished
  record.
- The plain SQLite driver without the framework's package — rejected: it departs from
  adr-20261221-the-core-is-go-with-laravel-for-go-at-the-edges. The queries are plain SQL, so only one adapter
  would change.
