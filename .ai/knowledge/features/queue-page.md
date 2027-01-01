---
id: feature-queue-page
type: feature
status: active
domains: []
paths:
  - "adapters/delivery/laravel/handlers/queue/**"
  - adapters/delivery/laravel/resources/js/pages/Queue.vue
  - adapters/delivery/laravel/resources/js/components/QueueRow.vue
  - adapters/delivery/laravel/resources/js/components/QueueWaits.vue
  - adapters/delivery/laravel/resources/js/queue.ts
  - adapters/delivery/laravel/resources/css/queue.css
  - domain/nodes/queue.go
  - adapters/delivery/laravel/resources/js/components/FirstRun.vue
  - adapters/delivery/laravel/resources/js/components/QueueBoard.vue
  - adapters/delivery/laravel/resources/js/components/QueueCard.vue
  - adapters/tasks/jig/parked.go
  - adapters/delivery/laravel/resources/js/starts.ts
  - adapters/delivery/laravel/resources/js/components/HeldLine.vue
  - adapters/delivery/laravel/resources/js/components/HeldSaid.vue
  - adapters/delivery/laravel/resources/js/components/PullLink.vue
summary: "What the queue page lets a person arrange, as a board or a list: what each column and a drop on it mean, why a move over a group's edge changes the priority, and what it leaves to Jig."
reviewed_at: 2027-01-01
---
# The queue page

## What

`/projects/{project}/queue` shows a project's queue as the autopilot sees it, as a board or as a list, and lets a person arrange it: move a task, pause it, start it, say
what it waits for, clear what is finished. The board opens first and the browser remembers the choice. Jig's own page has such a board; its command is `jig queue`.

The board has a column for where a task stands: "Waiting for you", "In progress", "Backlog" and "Paused", and between them "Review" and "On staging" in a project on
Jig's staging flow. Each folds, and scrolls by itself.

## Why

The agent that files a task gives it a priority. The person has to see why a task waits, and to put one before another without knowing
the commands or the numbers behind the order.

## Constraints

- The order is priority first and place second. So a task moved over the edge of a group takes the priority of the group it lands in, in the
  same write as its place. A second write could be refused and leave half of the move.
- P0 to P5 are always there, also empty: each is a place to put a task.
- A task of an epic stands with its epic and moves among its own, since its place is counted there.
- "Under way" is what has started, in Jig or as an unfinished run, whatever holds it now. It is past being arranged: it does not move. A run
  under way is paused and resumed here too, by the run's own request.
- A pause asks through Jig's `request` and is taken back by `cancel`. A task whose `state` says `paused: true` was paused in Jig; `cancel`
  does not bring it back, so the page names `jig task resume` and has no button.
- A wait needs a reason. The page leaves out of the choice what would close a circle; the queue's own rules refuse it all the same.
- Every change carries the revision the page read. A refused one changes nothing, and the page shows the queue as it stands.
- **The board holds every task that is not over**, also one with an unfinished run that no item of the queue names (`Queue.Beside`), marked "Not in the queue":
  else it and the list of runs beside it would tell two stories. The advice does not speak of those.
- A task whose stages are over while its merge or a script is ahead is under way too, and takes no pause here: one of the queue would hold neither. Of a task
  that runs again the new run speaks; the earlier one keeps its row in the list of runs.
- A task whose pull request Reel stopped leading says why in place of the promise of a merge, with a link to it. It stands in "Waiting for you"
  unless the person chose the end themself (left it open, lowered the level, held it), Reel is to look at it again by itself, which it then
  says with the time (adr-20270101-without-stops-reel-looks-again-at-a-pull-request-it-left), or a later run of the task goes on; a hold made by a
  conversation that broke off counts as nobody's choice. It goes by itself: looked at again, merged, or seen closed by the watch.
- The agent's tool `queue` says the same of it: the reason, the address ("no data" where none is known), what can be done where the person
  is waited for or Reel is to look again, and the run. A paused task keeps its hold and says that first; a task that is not in the queue comes as `leftNotQueued`.
  Its rule is `acts.LeftPulls`; unlike the page it does not look whether a later merged run still has a script or an outside stage to wait for.
- A question about the card of the task's issue, or about a message to the team, puts it in "Waiting for you" whatever its run does. After a cancelled run it
  keeps the buttons of the backlog. Where the message asks, the name of the task leads to the run it stands under, which may be an earlier one.
- One rule, `columnOf` in `queue.ts`, says the column. A pause stands before all else, then what asks the person.
- A drop means what the column says: onto "Paused" pauses, out of it resumes, onto "In progress" starts a run by hand, and within the backlog it orders. It asks
  first where the start would pass over a wait or a hotfix, or the task has no goal. A column that nothing can be dropped on takes nothing.
- A task that cannot be run by hand says why before the press, with a link to the run that holds it. The reason is the press's own
  (`lead.TaskStarts` asks what `StartManual` asks), and says "by hand": the autopilot works in trees of its own, so columns, holds
  and `standing()` do not change. The Run button and dragging stay: a press asks anew. With no answer nothing is said. The page asks
  in one request for the backlog, and again when those tasks or the unfinished runs change, not on every live message, since each
  asking starts git and may ask the forge.
- The buttons do all that dragging does, and keep the focus on the task they moved: over the edge of a group its row is drawn anew.
- A task is known by its title and goal as well as by its id: an id alone does not say what it is about.
- A project without runs says on its runs page how many tasks wait and how many are under way, and offers the queue's next one. It takes
  them from the reading of this page, so the two cannot say different things. The queue is not in the frame: that is read again on every
  live message.
- The queue's next is advice for the autopilot. A start by hand may still be refused, so that page asks what the list "Run a task" asks,
  and beside a hotfix it offers no start.
- A folder that is gone, or is none, is said with the reason: it is no empty queue. The page of all projects takes the same reading.
- The flow is read from the default branch, as every setting of the team; where a task stands on it, from Jig's own files and what Jig last heard of the pull requests.

## Known limits

- The page may call a task next whose class has no route in the project; the autopilot passes it over.
- A task cannot be taken out of the queue here, nor a run be cancelled; that is on its page.
- Reel takes no tasks of an epic yet, and the group says so.
- With an unreadable `state` anywhere in the project nothing can be cleared.

## Decisions and rejected alternatives

- The board beside the list, not in its place — the owner, 2026-12-27.
- **A person's pause is taken by a run that waits for them**, and holds once they have answered: a task is set aside at its question too. Why not an agent's:
  adr-20261225-a-person-pauses-a-run-and-stops-a-stage.
- A list of priorities in each row — rejected by the owner, 2026-12-24: the agent sets the priority, and the person moves the task.
- Dragging within one priority only — rejected by the owner, the same day.
- Showing empty groups only while something is dragged — rejected: the page would jump under the hand, and the buttons need them too.
