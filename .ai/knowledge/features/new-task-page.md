---
id: feature-new-task-page
type: feature
status: active
domains: []
paths:
  - "adapters/delivery/laravel/handlers/runs/**"
  - adapters/delivery/laravel/resources/js/pages/NewTask.vue
  - adapters/delivery/laravel/resources/js/components/TaskForm.vue
  - adapters/delivery/laravel/resources/js/draft.ts
  - domain/lead/start.go
  - "adapters/tasks/jig/**"
  - adapters/delivery/laravel/resources/js/components/IssueField.vue
  - adapters/delivery/laravel/resources/js/components/IssueChange.vue
  - adapters/delivery/laravel/resources/js/components/TrackerConsent.vue
  - adapters/delivery/laravel/resources/js/reading.ts
  - domain/process/defaults/dialog.md
summary: What the page that creates a task promises, why a refusal must leave nothing on the disk, and which traps of Jig, git and the session cookie it avoids.
reviewed_at: 2027-01-02
---
# The New task page

## What

A person describes a task in a form and starts it, or adds it to the queue. Reel writes `task.md` and `state` as Jig
reads them, and the queue file when the task waits. "Discuss with the agent" opens a terminal beside the form, and the
conversation ends in a brief that fills the same form (`TaskForm.vue` takes a draft and does not know who wrote it), as an issue
of the team's tracker does.

## Why

A task's folder cannot be taken back once it is made, and its start may be refused by git, GitHub or another run. So
everything that can be known is asked first, and a refusal leaves the form as it was and nothing on the disk.

## Constraints

- What fails after the folder is made is `ErrTaskSaved`, and the page clears the form for it: the same form sent again
  would only be told that its id is taken.
- A new id is stricter than one that is read. It names a branch, and Jig accepts `a..b`, which git refuses only when the
  work is sent, after the tokens are spent. An id Reel has runs of stays taken when its folder is gone.
- A goal that begins with a heading or a comment is refused: Jig, and the autopilot with it, reads it as no goal and
  passes the task over for ever.
- A project whose git does not ignore `.ai/workspace` and `.ai/runtime` gets no task. A manual run works in the main
  checkout and sends what git sees there, the task's own files too. The person's global ignore file does not count: the
  git of a run does not read it.
- A task that starts at once is not in Jig's queue file: Jig does not see Reel's runs and would advise it to its sessions.
- A new task's `state` carries `route_evidence`, `red_first` and `context_guard` as Jig writes them: without them Jig skips
  those checks of the task and says so only in a warning.
- The session is a cookie of 4096 bytes, and one that does not fit is dropped without an error; the page would take the
  refusal for success. So nothing of any form is flashed as old input (`DontFlash` in `bootstrap`), the page keeps what was
  typed itself, and messages are cut.
- That a task is in the queue is said by the address (`?queued=`) and checked against the queue file. A message in the
  session could be used up by a live refresh on its way.
- A hotfix is filed at priority 0 whatever was chosen, by the engine and not only by the form, since it runs alone and holds
  the queue. Judged T3 or T4, it becomes a full task, as in Jig,
  and stays one when a person then chooses a lower class.
- The page keeps an unsent draft in `sessionStorage`, because it reloads by itself when Reel restarts.
- `?breakage=<run>` fills the form for a breakage, kept under a draft of its own, so the person's unfinished task is not touched. The address
  carries the run alone, never the output (adr-20261231-a-breakage-is-mended-beside-the-run-that-waits). The id is suggested by the
  server, the title in lower case with the first free number: the title is made of the names of the checks alone, so it is the same each time.
  It does not begin with `mend-<task>` of the run that waits, for that names what a task broke. The form carries the task the run waited for
  (`mending`) and whether that task was merged when the form was filled in (`merged`): the press is refused where the task named for the red check,
  or its merge, has changed since, and the draft is kept apart by `mending`.
- `?defect=<run>&mark=<number>` fills the form to mend a defect of a merged run, also under a draft of its own, with a title
  and a goal of Reel's words and the person's after them; the address never carries the text. Depth and priority stay the
  person's. The task goes the ordinary way, started or queued, and is linked to the mark once whichever it is. The form is
  bound to what it mends only until its task is made: the next one typed into it is another task's.
  The id is suggested by the server, `mend-<task>-<n>` with the first free `n`, in lower case so that `task.issue_pattern`
  reads no card of the broken task off it. The form carries the task the mark had (`mending`): the press is refused where
  that changed, and the draft is kept apart for it, or it would send a taken id again.
- The form asks for no class and no criteria (adr-20261224-the-agent-judges-the-class-and-writes-the-criteria). A task without a class has no `class` line in `state`, as
  Jig files it.
- Enter starts nothing, since a start spends tokens. In the field of an issue it reads nothing, for the same reason.
- An issue of the tracker fills the same form (adr-20261224-an-issue-is-read-by-a-short-step). Its text is answered as JSON and
  never put into the session, for the cookie's sake too. The request takes minutes, so its route has no limit of the framework,
  and leaving the page ends the reading. The daemon waits for that end before the database is closed.
- Two lines of an issue's text are changed, because Jig would read them as its own: a heading `#` or `##` becomes `###`, and a
  line `Spec:` gets `> ` before it. The first line names the issue, since a goal may not begin with a heading.
- The agent's brief is data: `nodes.ParseDraft` and the page both check it. It goes into the form at once only when title, id and
  goal are empty; otherwise the person chooses. It never touches the route or the priority, and creates nothing.
- What the agent reads before the talk is one text, `opening` in `laravel/terminal`: now what the form holds. So an issue
  that fills the form reaches the agent with it, its comments too, as data. A comment of limited visibility does not, nor does an
  issue the person did not take or read after the talk began.
- What was read is kept beside the task as a card (`tracker.Card`), an artifact of the kind `issue`: a later reading is compared with it
  and never with the brief, which the person edits. The page carries only its digest. It is bound when its number is the one of the
  task's id, and one that cannot be bound refuses no task. The kind is not `Known`, so no process can give it to a stage. A card
  with a known kind of key is not kept; of a comment with limited visibility only the digest of its text is.
- The page of a run compares on a button only, since a reading spends tokens, and changes neither brief nor card. "Has not changed" is said
  only when title, description and every comment were word for word the tracker's both times and are equal, and a digest of all the
  tracker answered is the same. The agent has no part in that digest, so what it left out or cut in a copy cannot pass for "the same", and
  a text the tracker still gives is never told as gone. Whatever falls short of that is named, not guessed.
- The agent of the dialog leads to the brief by itself: whatever the person reports, a fault of Reel's own terminal too, is what the
  task is about. So its instruction says this first, lets it read the code but not reproduce, work round or mend anything, and
  asks for the brief as soon as the goal is clear, with what is assumed named under it. With the ban as its last line, and a list of
  things to find out before it, the agent questioned the person or tried to mend the fault. No test can hold this: after a change of the
  text, try it with a real agent (a bug, a fault of the terminal, "fix it", an unclear request).
- An id the agent chose may be taken or odd: that is told at saving, as for a typed one, and does not hold the conversation.

## Known limits

- A task that only waits in the queue has no page of a run, and the queue page does not check its issue yet; the address of the check
  goes by the task, so it can. A task made before cards were kept has nothing to compare with, and its page says so.
- A tracker whose answer holds something that moves by itself, such as a count of views, never gets "has not changed": the page says that no
  change was found and why it cannot say more. So does a reading that asked the tracker in another way. What the agent asked for
  in neither reading, such as a second page of comments, is not seen.
- How a text cut short by the CLI is told apart rests on the CLI's words. Only a text left out is not seen at all.
- A reload of the page ends the conversation (adr-20261224-one-terminal-is-one-socket-and-one-agent); the form keeps its text.
- The agent of the dialog reads the project at the checkout's commit, on the model the person chose for conversations, else on that of
  the stage `classify` (adr-20261231-a-stage-takes-the-persons-model-as-it-starts). A project cannot
  replace its instruction (`domain/process/defaults/dialog.md`).
- The page shows the routes of the checkout's commit; the autopilot goes by origin's default branch as it stands on the forge.
- A task that is saved and could not be queued has to be queued with `jig queue set`: the page has no button for it.

## Decisions and rejected alternatives

- When a task waits instead of starting: adr-20261223-a-new-task-is-started-or-queued-never-both.
- Creating first and explaining a refused start afterwards — rejected: the person would be left with a task they did not
  ask to keep and a form that no longer works.
