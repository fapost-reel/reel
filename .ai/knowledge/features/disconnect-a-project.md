---
id: feature-disconnect-a-project
type: feature
status: active
domains: []
paths:
  - domain/nodes/disconnect.go
  - domain/nodes/engine.go
  - adapters/delivery/laravel/handlers/projects/projects.go
  - adapters/store/sqlite/records.go
summary: "How a project is taken out of Reel and brought back: nothing is deleted, the store finds it no more, and when it is refused."
reviewed_at: 2027-01-02
---
# Taking a project out of Reel

## What

The card of a project on the page of all projects has a button that disconnects it, with a question first, which names what
does not come back: the autopilot, the trust and the yes to a board. Reel then neither shows, leads nor watches it.
The same folder added again is the same project, with its tasks and runs.

## Why

A project added by mistake, or done with, stayed in the list, in the count of what waits and under the watch for good.

## Constraints

- Nothing is deleted and nothing in the project's folder is touched. The record stays with `Disconnected`, and so do its runs, its journal and what was
  said in it. The history of a project is why a later run is understood, and the store deletes no history anyway.
- `Tx.Project` and `Tx.Projects` know the connected projects alone. So every page, tool, loop and write that begins with the project is held off at one place, and no
  caller has to remember it. `Tx.Disconnected` is for the few that must know the others: connecting again, holding git off a tampered folder, and
  keeping what was said.
- A write that begins with a run or with a change of a file does not read the project first, and a page may still stand open. So `change.AppendEvent`, through which
  every move of the core is written, refuses an event of a disconnected project, and the whole write with it.
- What goes over **runs** of every project asks `connectedRuns`, or passes over a project that is not found. A new loop over runs has to do the same, or it writes into
  the folder of a project the person took out.
- It is refused while a run is ready, runs or waits, while anything of the project has entered the gate of work, while a script after a merge is due or runs, while
  Reel is to merge a pull request or asks whether to, while a change of the project's files is on its way, and while a project is being made for it in a tracker. The refusal says which.
  A project of a tracker that was made stays there, and so does one nobody knows the end of. Reel remembers it for the folder, so it is known again when the project is back.
- It comes back as the account it had, or as the one chosen while its folder was being connected again (`change.connect`).
- The answer whether the person trusts it goes with it: it is asked again when the project is back (adr-20270101-a-person-says-once-whether-they-trust-a-project).
- The autopilot goes off with it and is off when the project is back: a return must not start work or a merge by itself.
- The yes to a board goes when the project comes back: its team may have described another one meanwhile that reads the same as the one that was allowed. The journal says so.
- An older build would lead such a project on, so the migration that adds it makes such a build refuse the records.

## Known limits

- A pull request that waits for somebody else's merge is watched no more. Merged meanwhile, it is recorded once the project is back.
- There is no list of the disconnected projects: the way back is the folder.
- A message about the project that has not gone out by then is not sent.

## Decisions and rejected alternatives

- Deleting the records — rejected: it cannot be taken back, and the store refuses it.
- Cancelling what runs with the same press — rejected: a run may hold work the person has not seen.
