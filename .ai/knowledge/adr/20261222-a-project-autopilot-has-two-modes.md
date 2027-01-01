---
id: adr-20261222-a-project-autopilot-has-two-modes
type: adr
status: accepted
date: 2026-12-22
domains: []
paths:
  - "domain/nodes/**"
summary: A project's autopilot is off, with stops or without; manual runs use the main checkout outside its limit; one decision point; what suspends it and when an unknown outcome is repeated.
reviewed_at: 2027-01-01
---
# Autopilot is a switch of the project with two modes, and one point decides whether a run waits

## Context

Tasks should be worked through without a person starting each one, and a person must still be able to take any
task by hand. Jig knows two kinds of autopilot: one that stops for the person's answer and one that decides
itself; Reel needs both. An unattended queue has its own danger: one expired login would fail every task in it.
Decided with the owner at the gate of the core model.

## Decision

- A project's autopilot is **off** (the default), **with stops**, or **without stops**. The position is kept in
  Reel's database on this machine, because a committed one would switch it on for every colleague. The number of
  autopilot runs at a time is the project's setting, in its repository.
- While it is on, the autopilot takes the next task of the queue when a slot is free, and works in a tree of its
  own for each run. While it is off, the queue starts nothing. Switching it off lets started runs finish.
- A **manual run** is started by a person, for any task, in the project's main checkout: one at a time, outside
  the autopilot's limit. "Create and start" is a manual run; when the checkout is taken, the task goes to the
  queue, but for the task of a breakage (adr-20261231-a-breakage-is-mended-beside-the-run-that-waits). This changes adr-20261222-every-task-starts-with-an-immutable-brief, where it took a slot.
- A task has at most one unfinished run. A run that waits holds no slot; answered, it is ready and gets the next
  slot before a new task. Since 2027-01-01 one that cannot go on holds no new task without stops
  (adr-20270101-without-stops-reel-merges-what-it-could-not-check-and-writes-it-down).
- A run keeps the mode it started with. A person may change it for one run, as a journalled decision.
- Every place where a run needs a decision passes one point (`Decide` in `domain/nodes`). A manual run and
  autopilot with stops wait for the person. Autopilot without stops takes the recommendation that the stage
  wrote with its question, starts a new run when the class is raised, and closes the run as failed when attempts
  run out or a stage asks for the third time.
- An attempt of unknown outcome waits for a person, with one exception to
  adr-20261221-stages-exchange-only-artifacts-and-runs-are-immutable-nodes: without stops it is repeated **once**,
  when the old process is known to be stopped, the tree is as the stage found it and the stage works only in its own tree. A stage
  that acts outside (push, pull request) is never repeated by itself. Since 2027-01-01 it is repeated while the stage has attempts, and a sending after a look at
  the forge (adr-20270101-without-stops-a-sending-is-made-again-once-the-forge-shows-what-arrived).
- Where a lost attempt left the tree changed, as a power cut in the middle of the code does, Reel keeps the unfinished
  change in the records, puts the files back to where the attempt began and then repeats it (since 2027-01-01; before, such a run
  waited for a person). It does so only when that repeat is due, and only in a tree it made. A change that cannot be kept, as one with a secret,
  leaves the files as they are and the run waiting. The repeat takes an ordinary attempt of the stage, so with `max_attempts: 1` there is none.
  Since 2027-01-01 the first such attempt of a node is forgiven, so there is one (adr-20270101-without-stops-a-sending-is-made-again-once-the-forge-shows-what-arrived).
- A configuration or authentication failure waits for the person in every mode, spends no further attempt, and
  suspends the project's autopilot. Three failed autopilot runs in a row suspend it too; a run that
  waits because its attempts ran out or its outcome is unknown counts as failed, a run a person cancelled does not.
  Only a person lifts a suspension; since 2027-01-01 it passes by itself without stops, and a limit or a lost network counts as no failure there
  (adr-20270101-without-stops-a-limit-and-a-suspension-pass-by-themselves).
- The autopilot takes a task only once. After a run of any ending only a person gives the task back to it.
- In no mode does the autopilot accept a result, change instructions, routes or limits, write as the person, or
  call unverified work successful. Each decision is kept with its question, options, choice, reason and who
  made it.

## Alternatives

- Autopilot as a property of each task — rejected: the queue would not move by itself.
- Exceptions for autopilot inside each stage — rejected: a new stage could forget the mode.
- A separate agent that decides for the person — rejected for now: a run for every question, with less context
  than the stage that asked. The answer is an artifact either way, so it can be added.
- Never repeating an unknown outcome — rejected for the mode without stops: a crash at night would leave every
  started task waiting, and a repeat in a sandboxed tree costs only tokens.
- Going on in the changed tree after a crash — rejected: a power cut may leave files half written.
- Rebuilding the start from the base and the last change — rejected: it loses a start that is no recorded change, as
  after a person's "Repeat". The tree goes back to the name the attempt gave it, and that name is checked after.
- Giving the unfinished change to the next attempt — rejected: a stage gets its stage request alone.
- Answering again a question the autopilot has answered — put off until forks: a finished run is frozen, and a
  running one may have passed later stages.

## Consequences

- Several crashes of the daemon in one night can suspend the autopilot without a fault of the tasks; the person
  lifts it, or without stops a task that completes. That is the price of not going through the whole queue with a runtime that always breaks off.
- What the lost attempt cost is paid, and its work is kept and not used. An ordinary failure of the repeat closes the run.
- A change of a `.gitignore`, a check in a container while Docker is not up, and a cut before the attempt named its tree still
  wait for a person.
- Whoever probes a lost attempt must be sure that its process is stopped; not knowing means waiting.
- A new kind of stop is added to the one decision point, with its row in the tests.
- The limit is checked in the transaction that makes a run run, so the scheduler needs no lock of its own.
