---
id: feature-stage-conversations
type: feature
status: active
domains: []
paths:
  - "domain/nodes/**"
  - "domain/lead/**"
  - "domain/executors/**"
  - "adapters/runtime/claude-code/**"
  - "adapters/delivery/laravel/terminal/**"
  - "adapters/delivery/laravel/handlers/runs/**"
  - "adapters/delivery/laravel/resources/js/**"
summary: How a conversation about a step is held, ended, remembered and carried out, and the orders of calls that must not be turned round.
reviewed_at: 2027-01-01
---
# A conversation about a step of a run

## What

"Discuss" at a node or a gate opens a terminal with an agent that knows the step. The run waits meanwhile; what the person confirms runs the
stage again as a new node. The decision is adr-20261225-a-person-talks-about-a-step-and-the-stage-runs-again.

## Why

The parts live apart on purpose. `domain/nodes/discuss.go` and `agreement.go` write what a conversation means for a run and know no process;
`domain/lead/discuss.go` starts and ends one; `domain/lead/memory.go` keeps what was said; the runtime knows the CLI's session.

## Constraints

- `Engine.Talking` is asked inside transactions, so it reads no store. It is true only after `TalkStarted` has returned and false before
  `TalkEnded` is called: the other way round a class that was held back is never decided.
- That the person meant the end is recorded by a request of its own (`talk/end`) before the agent is stopped. The socket cannot tell a press from a
  closed page.
- Whatever may lift the pause of a conversation asks first whether a manual checkout still stands on the run's base: its end, "Go on",
  dropping, confirming, and both answers of a gate.
- An agreement is owed until some node of its stage was given it. `Finish`, `stopped` and `Repeat` ask that first (`unmet`), so it outlives an
  attempt that was faster than its stop and one of unknown outcome.
- `Talker.Unfinished` stops every process under the name it is given: it gets the conversation's name, never the attempt's.
- A pull request that Reel left and is to look at again waits for the end of a conversation, and one that breaks off makes it the person's, who is told
  (adr-20270101-without-stops-reel-looks-again-at-a-pull-request-it-left).
- A hold of the merge made for a conversation carries the reason `TalkHold`. Only such a hold is let go by a conversation's end, through
  "Check again", so the wait for the checks begins anew. After a deliberate end that takes until the next turn of the loop of merges, up to 30 seconds.
  Without stops it is not let go where the level, the autopilot, the trust or files of git changed since the hold: it stays open as held, and "Check again" is the way on.
- The next conversation about a run waits until the end of the last one is written and what it held is let go of (`settled`, at most 15 seconds): two
  ends at once would settle each other's hold. `TalkStarted` writes the missing end of a lost one first. `letting` is taken before `talkMu`, and
  neither is held over a wait.
- One stop is one message on a channel, though two events may speak for it: the one that began it (`run.waiting`, a held `pull.left`) and the end of a
  conversation that broke off over it. The newer one speaks, and only where the stop was not told yet (`brokenOver`, `told` in
  `domain/nodes/notices.go`). While somebody talks, and at an end the person was there for, nothing is told; a merge the person held themself is not either.
- `held` is the end of a conversation the person ended while the run could not go on, as in a checkout that moved.
- A resumed session keeps the system prompt it began with. The instruction of each conversation is therefore a file named in its first message, and the
  system prompt holds only what is true for all.
- An agreement may come without a conversation: "Send back" at the stop before ship takes the person's own words (`SendBack`, `domain/nodes/leaveout.go`). It is owed,
  and binds, as one that was confirmed. It is refused while a conversation is open or a draft waits.
- The words of `talkQuestion` in `domain/nodes/discuss.go`, of `takeBackQuestion` in `domain/nodes/criterion.go` and of "Send the knowledge back?" in `SendBack` are matched by
  `resources/js/history.ts`.
- A press that accepts a criterion is refused while somebody talks or a draft waits: with the last one a new node of the stage begins, and a draft about the old one could never be confirmed.
- Confirming an agreement about the verification takes back the presses the person left ticked, in the same write and before the stage runs again (`takeBack`). The page and the confirmation ask one function which can be (`Revocable`).
  The page sends the list whenever it showed one, an empty one too: none at all beside a standing press is refused. A press never counts in `unmet`.

## Known limits

- Files that look like keys, such as fixtures of a test, make a session unkept once the agent has read them. The page says so.
- Why nothing was kept is told by this process alone: a restart forgets it. Of the dialog about a new task the first conversation about
  the task tells it: the dialog's page is gone by then.
- The merge a deliberate end lets go of is remembered by this process alone. A restart before the next turn of the merges leaves the pull
  request open, and "Check again" goes on.
- A run held as `discussed` is not told what changed around it, as a paused run is.
- `talks/` is closed to the agents of stages because the data directory lies in the person's home, as the database does. One placed
  elsewhere by `--data` is not closed.
- Large results of tools that the CLI keeps beside its session are not carried.
- The cost is what the CLI last told its status line; an end right after an answer may miss the last turn.
- The status line under the terminal names the project's folder and branch, not those of the copy the agent works in. The branch is the one
  checked out when the conversation began: the sandbox cannot see the project, so a later switch is not shown.
