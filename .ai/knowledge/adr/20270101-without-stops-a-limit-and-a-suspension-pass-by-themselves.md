---
id: adr-20270101-without-stops-a-limit-and-a-suspension-pass-by-themselves
type: adr
status: accepted
date: 2027-01-01
domains: []
paths:
  - "domain/nodes/**"
  - "domain/lead/**"
  - "adapters/runtime/claude-code/**"
summary: Without stops a provider's limit and a lost network use up no attempt and no task, and a suspension is tried again after 30 min, 1, 2 and 4 h with the run or the look that failed; the times stand in the journal, and files of git that changed still wait for a person.
reviewed_at: 2027-01-02
---
# Without stops a limit of the provider, a lost network and a suspension pass by themselves

## Context

A limit of the subscription or a network that is down was counted as a failure of the task: two attempts 30 s apart, then the run was closed, and after three
runs the autopilot was suspended until a person pressed "Lift". A test with a fake agent showed it for three tasks in a row, within minutes. An expired login
suspended it too. So one evening without the network ended the night's work and used up three tasks. Jig has no answer to take over: its run lives in a
session of the person's CLI and stands still with it.

The owner said on 2027-01-01: "на автопилоте без подтверждения рил должен все делать сам" (on the autopilot without confirmations Reel has to do everything
itself). The coordinator approved the design on their behalf; the owner has not read it.

## Decision

Only without stops. A run with stops, a manual one and their project behave as before.

- **An attempt that met the provider's limit or no network is not one of the stage's attempts.** The run stays running, keeps its place and waits: the limit is
  everybody's, so another task would only meet it too. The next attempt comes at the reset the provider named, else after 30 s, doubled up to 30 min.
- **Claude Code names the reset** in `rate_limit_event`; it is taken only while the newest status of the whole is `rejected`, no paid use goes on past
  the limit, and the turn failed.
- **Five such attempts of a stage are forgiven where the provider had answered**: work that is cut again and again spends tokens each time. Those that got no
  answer have no limit.
- **A suspension is tried again after 30 min, 1 h, 2 h and then every 4 h**, one thing at a time and never beside a running run of that autopilot. The project
  stays suspended until the try has worked:
  - what a look at the queue met: the same look again, which spends no token; it is lifted when a task starts;
  - a configuration or a login the agent was refused for: the same waiting run is repeated, and no new task is taken. Once an attempt of it completes, the
    suspension is lifted and the other runs that waited so are repeated. While such a run waits that Reel may not repeat, by the next point or because a
    person paused it, nothing is tried and the suspension is a person's to lift;
  - three failures in a row: one new task, and only its success, or that of a run under way, lifts the suspension. While a run that was refused
    access waits too, the point above holds.
- **Both times stand in the journal** (`run.postponed`, `autopilot.tried`) and are compared with the wall clock, so neither a restart nor the sleep of the Mac loses them.
- **A stage that acts outside is never repeated by itself**, as adr-20261222-reel-ships-the-work-itself says, whatever it reports. A refusal there keeps the
  project suspended, since every next task would be worked up to the same refusal. Replaced the same day: it is made again after a look at the forge
  (adr-20270101-without-stops-a-sending-is-made-again-once-the-forge-shows-what-arrived).
- **Files that git runs, changed by a check in a container, still wait for a person**, also after "I have looked".
- **The person is told once**, of the suspension and of the stop, and not of each try. The same reason within a day is not told again.
- **A person can end either wait at once**, by one button on every page of the project, which says the reason and the time.

It replaces, for the mode without stops alone: of adr-20261222-a-project-autopilot-has-two-modes, "Only a person lifts a suspension" and that a configuration or
authentication failure spends no further attempt; of adr-20261223-a-project-has-one-level-and-the-mode-says-who-asks, that what only a person can mend suspends until they come.

## Alternatives

- Lifting the suspension by a timer — rejected: with a broken login each try would use up a new task.
- A status "postponed" of the run that gives its place away — rejected: the next task would meet the same limit, and every reader of a status would have to learn it.
- Reading the time of the reset from the words of the message — rejected: they change with the version and the language.
- Trying the limit every half hour although the reset is known — rejected: each try starts the CLI for nothing.
- A migration for the two events, as convention-core-ports asks where an older build would not understand a record — left out: an older build rewrites
  neither and damages nothing. It counts the attempts as it always did, so a run that waits may be tried at once or closed there, and a suspension waits for a
  person. An empty migration would close the way back to it for that alone.
- Repeating a sending that says nothing was sent — rejected: it rests on words of a message, and that decision is the owner's.

## Consequences

- A weekly limit can hold a run, and its place, for days. A switch of builds that waits does not wait for such a run, which has no attempt under way: its time stands in the journal. A switch asked for at once still names it as under way.
- A fault that has no status of HTTP is taken for a lost network. If it never goes, the run waits with a try every half hour, which the page shows.
- A configuration that is broken for one run alone, as in the commit it began with, keeps the project suspended until a person cancels that run.
- What a real subscription limit prints was not recorded: the form of the event is that of a recorded success and of the CLI's own description (2.1.358).
