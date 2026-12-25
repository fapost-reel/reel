---
id: adr-20261225-a-person-talks-about-a-step-and-the-stage-runs-again
type: adr
status: accepted
date: 2026-12-25
domains: []
paths:
  - "domain/nodes/**"
  - "domain/lead/**"
  - "domain/executors/**"
  - "adapters/runtime/**"
  - "adapters/delivery/laravel/terminal/**"
summary: A conversation about a step holds the run by a pause of its own; only the text a person confirms goes on, into a new node; one session for the whole task is a setting of the project.
reviewed_at: 2026-12-25
---
# A person talks about a step, the run waits, and only what they confirm runs the stage again

## Context

A person who doubts a step could answer at a gate, stop a stage or cancel, but could not ask why. adr-20261224-one-terminal-is-one-socket-and-one-agent
built the terminal for the dialog about a new task and left stages and gates open. Open were: what holds the run, what comes of the talk, what
the agent may see, and what it remembers. Approved by the owner at the gate, 2026-12-25.

## Decision

- **A conversation asks the run to wait, as a pause of its own that names it.** The stage under way finishes and none begins. The run
  waits with the need `discussed`, which every list shows as waiting for the person; `paused` stays quiet. Its end lifts its own
  pause and never a person's.
- **Only the person's "End the conversation" lets the run go on by itself.** One that broke off, whatever broke it, keeps the run waiting
  until "Go on".
  An agent that never started lifts the hold of its own conversation, for nothing was said in it, and never that of an earlier one that broke off.
- **What goes on is the agreement alone.** The agent writes a draft of at most 4000 characters, the person edits and confirms it, and it
  becomes an artifact of the kind `answers`, whose author is a person. A new node of that stage runs with it; the old node and its artifact
  stay as they were. An attempt at work is stopped first, in the same transaction. At a gate the draft fills the remark of "Send back to
  design": a conversation approves nothing.
- **An agreement binds every later node of its stage and every reader of the change**: review, verification and consolidation would
  otherwise hold it against the plan.
- **The agent sees files and a copy, and changes nothing.** It gets the step's inputs, output, instruction, knowledge and journal, and a
  copy of the base commit with the change as of the step, or with a snapshot of the unfinished files. The rights are those of a stage; the copy is
  thrown away.
- **Who talks is not who worked.** No session of a stage is gone on with. A person's setting of the project, `conversations`, says whether
  one session is the partner for the whole task, from the dialog that made it on (`one`, the default), or each conversation starts anew (`new`).
- **What was said is on the disk only for `one`**: one file of the task in Reel's data directory, until the run is merged, ends without a merge or is
  cancelled, or the setting changes. A session with a known kind of key is not kept.
- **"Somebody talks" is a conversation alive in this process**, never a record without an end, so a lost record locks nothing.
- What it cost is counted apart from the run, as an estimate, and "no data" where the CLI did not say.

It changes adr-20261224-one-terminal-is-one-socket-and-one-agent in four things: the copy may hold the change of a run; the result is kept by
Reel until it is decided; what was said is kept where the project asks for it; and the cost is known when the CLI tells it. It adds a second kind of
pause to adr-20261225-a-person-pauses-a-run-and-stops-a-stage.

## Alternatives

- Typing into the working agent: rejected in the specification. Nobody could tell what the result was made from.
- Going on with the session of the stage's agent: rejected by the owner. Work and talk would mix, and every step would have another partner.
- A plain pause with no need of its own: rejected. A draft or a break would look like a quiet pause, and the run would stand unnoticed.
- An artifact kind `agreement`: rejected. A run pinned to older instructions would take it for mere data; `answers` it already follows.
- The run's own tree, read only: rejected. In a manual run it is the person's folder with their ignored files.
- After a break the run goes on by itself: rejected by the owner. An extra press costs less than a merge of what was in doubt.

## Consequences

- Running an early stage again runs what stands after it again, and costs that much.
- A class change waits until the conversation has ended and its draft is decided.
- The session file belongs to Claude Code. A version that does not take it starts anew, and what was agreed is not lost.
- A person can type a key of a kind Reel does not know; with `one` it stays in the file until the task is over.
- An older Reel can only close a run that waits as `discussed`.
