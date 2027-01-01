---
id: feature-run-list
type: feature
status: active
domains: []
paths:
  - "adapters/delivery/laravel/handlers/frame/**"
  - adapters/delivery/laravel/resources/js/components/RunList.vue
  - adapters/delivery/laravel/resources/js/components/RunRow.vue
  - adapters/delivery/laravel/resources/js/components/TaskRuns.vue
summary: "What the list of runs shows: one row per task, when a run counts as finished, and which runs are never hidden."
reviewed_at: 2027-01-01
---
# The list of runs

## What

The list beside every page of a project has one row for a task: its last run, with the class before its steps. What goes on or waits is on top, the rest is folded under
"Finished" with a count. The earlier runs of a task open from "2 runs" on the page of any of them. Nothing is deleted: a cancelled run
is often what explains the next one.

## Constraints

- The server says whether a run is finished (`finished`, `standingOf` in `handlers/frame/frame.go`); its status does not. A completed run
  is still going while its pull request is neither merged nor closed as far as Reel knows, also when a person left it open; while a
  stage outside Reel is open; while a script of the project is due, runs, failed, is unknown or waits; and while the card of its issue or a message to the team is asked
  about, also when the run was cancelled.
- A run that is not finished is never hidden. So a task has more rows than one where an earlier run of it goes on, as with an open or left pull request, a stage outside or
  a script of the project, and was not called off; a run that was called off keeps its row only while it asks about the card of its issue or a message to the team.
- Every task is in the list, with no limit: the count would be wrong without the old ones, and they could not be reached. The list is read
  again at every live message, so what is read for a finished run is paid each time.
- A run about which an agent proposes a step says "An agent asks for your yes" in its row. The rail counts apart what waits on the runs, the queue and the
  specifications (`Frame.Waiting`).
- The open run is seen though its group is folded. An earlier run has no row: that of its task is marked for it.
- A run that only judged the class has no row, and is one of the runs on the page.

## Known limits

- A run that is on top only for its pull request or for a stage outside has the grey mark "Completed" there; its page says what is open. Where
  Reel stopped leading the pull request and the person is waited for, it says "Waiting for you".
- With a forge that cannot be asked, a pull request that was merged long ago keeps its run on top.
- Between the merge and the moment Reel has planned the project's scripts, the run stands under Finished for that short while; longer when
  the forge cannot be asked.
- "2 runs" on an open page is as old as the page's last reading of its own run: what became of another run of the task since, its status
  too, shows in the list at once, and there after the next visit.
- 300 finished tasks take about 120 ms to read on the owner's Mac (2026-12-26), 40 ms more than when 50 runs were listed.
- The page of all projects shows the unfinished rows of this list (`Unfinished`), read by the same loop.

## Decisions and rejected alternatives

- Grouping in the browser — rejected: it would need every run sent to it.
- The last 50 runs only, as before — rejected: a finished run past them could be opened by its address alone.
- A mark in the row for why it is on top — left out: the row was to stay as it is until the owner has seen the list.
