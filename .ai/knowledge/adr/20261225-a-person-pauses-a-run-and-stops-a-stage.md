---
id: adr-20261225-a-person-pauses-a-run-and-stops-a-stage
type: adr
status: accepted
date: 2026-12-25
domains: []
paths:
  - "domain/nodes/**"
  - "domain/lead/**"
summary: Pause, stop of one attempt and hold of a merge are recorded requests first; a pause is honoured at the next claim or before ready; nothing starts beside a lost process not proved stopped.
reviewed_at: 2027-01-01
---
# A person pauses a run between stages, stops one stage and holds a merge, and each is a request first

## Context

A person could only cancel a run. Jig pauses a task where its next stage would begin, and has nothing for a stage under way or
for a merge that waits after the route. After a crash a repeat could also start beside a process nobody had proved stopped.
Approved by the owner at the gate, 2026-12-24.

## Decision

- **Pause, resume and stop are journalled decisions of the run**, with who, when and an optional reason. Of `pause` and `resume` the
  last one stands. There is no status, column or field for them: a paused run is `waiting` with the need `paused`.
- **A pause ends nothing.** The stage under way finishes, and what the mode decides about its result is decided. It is honoured in the
  transaction that would take the next attempt, ship's before its question included, and in the one that would make the run `ready`.
  The request goes to the run that replaces this one for another class.
- **A stop names one attempt** and is recorded before the process is stopped. An attempt that was stopped or failed leaves its node
  `cancelled` and the run waiting as `stopped`. One that finished first keeps its result, and the stop becomes a pause. One of unknown
  outcome waits, and no mode repeats it. "Run it again" is a new node with all its attempts and the files as they are.
  One exception: a stop pressed in the seconds in which a start of Reel puts the files of a lost attempt back finds them at the
  stage's beginning, with the unfinished change kept in the records (adr-20261222-a-project-autopilot-has-two-modes).
- **Neither is a failure, and no mode lifts either**: `Decide` waits for both.
- **Nothing starts beside a lost process.** Before every claim the attempts of unknown outcome in the same tree, those of closed runs too, are
  proved stopped, after the sandbox showed that it can find a process. Without the proof the run waits. Closing always closes.
- **A held merge is a request too** (`pull.hold`), made by the button or by a pause that stands when the run ends. Reel stops merging, asks the
  forge how the pull request stands, and only then writes merged or left. It is read again right before a merge. "Check again" takes
  it back. A fault that does not go by itself, or a level that was lowered, ends the wait as left, and the reason says that it may have been merged.
  One that Reel left and means to look at again is held too, and is left open at once, with no question to the forge (adr-20270101-without-stops-reel-looks-again-at-a-pull-request-it-left).
- **The page tells a request from what was done.** A pause is quiet, a stopped stage waits for the person.
- **A manual run goes on only while its folder stands on the run's base commit**, from a pause, a stop or an
  unknown outcome: other commits would be sent as its change.

It extends adr-20261222-a-project-autopilot-has-two-modes: an attempt a person asked to stop is outside its repeat of an unknown outcome, and of a sending
(adr-20270101-without-stops-a-sending-is-made-again-once-the-forge-shows-what-arrived).

Differences from Jig: a run that waits for a person takes that person's pause, which holds once they have answered, but no agent's, which would stand in
the way of the answer (the owner, 2026-12-27; before that it took none); nothing is stashed; a pause in Jig's files or queue does not reach a run of
Reel; a pause holds the merge; a second pause does nothing instead of being refused.

A conversation holds a run by a second kind of pause, whose end lifts it (adr-20261225-a-person-talks-about-a-step-and-the-stage-runs-again).

An agent pauses and stops too, through Reel's tools. A person's pause is written over an agent's, and an agent lifts only
an agent's (adr-20261226-an-agent-acts-through-reels-tools-on-a-socket-of-its-own).

## Alternatives

- A status `paused` of the run: rejected. It needs the table rebuilt, and every reader of a status would have to learn it.
- A pause that breaks the stage off: rejected. Paid work is lost; that is what a stop is for.
- Counting a stop as an attempt: rejected. Two stops would leave the stage without attempts.
- Cleaning the tree before the stage runs again: rejected. In a manual run it is the person's folder.
- Refusing to close a run whose process may live: rejected. The person would be locked out of their folder.

## Consequences

- What a stage had begun to push is finished; a stop of ship ends only what comes before the first sending.
- Until a pause is honoured, an autopilot without stops may still answer a question or approve a design. Nothing begins after it.
- The proof covers processes of the sandbox. Git, which ship starts, may finish a push; the repeat sends the same commit and finds it.
- An older Reel can only close a run that is paused or stopped.
- Whoever adds a way to begin work passes the claim, or asks for the pause itself.
