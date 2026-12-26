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
summary: What the queue page lets a person arrange, why a move over a group's edge changes the priority, and what it leaves to Jig.
reviewed_at: 2026-12-26
---
# The queue page

## What

`/projects/{project}/queue` shows a project's queue as the autopilot sees it, and lets a person arrange it: move a task, pause it, say
what it waits for, clear what is finished. Jig has no such page, only `jig queue`.

## Why

The agent that files a task gives it a priority. The person has to see why a task waits, and to put one before another without knowing
the commands or the numbers behind the order.

## Constraints

- The order is priority first and place second. So a task moved over the edge of a group takes the priority of the group it lands in, in the
  same write as its place. A second write could be refused and leave half of the move.
- P0 to P5 are always there, also empty: each is a place to put a task.
- A task of an epic stands with its epic and moves among its own, since its place is counted there.
- "Under way" is what has started, in Jig or as an unfinished run, whatever holds it now. It is past being arranged: no pause, no move.
- A pause asks through Jig's `request` and is taken back by `cancel`. A task whose `state` says `paused: true` was paused in Jig; `cancel`
  does not bring it back, so the page names `jig task resume` and has no button.
- A wait needs a reason. The page leaves out of the choice what would close a circle; the queue's own rules refuse it all the same.
- Every change carries the revision the page read. A refused one changes nothing, and the page shows the queue as it stands.
- The buttons do all that dragging does, and keep the focus on the task they moved: over the edge of a group its row is drawn anew.
- A task is known by its title and goal as well as by its id: an id alone does not say what it is about.
- A project without runs says on its runs page how many tasks wait and how many are under way, and offers the queue's next one. It takes
  them from the reading of this page, so the two cannot say different things. The queue is not in the frame: that is read again on every
  live message.
- The queue's next is advice for the autopilot. A start by hand may still be refused, so that page asks what the list "Run a task" asks,
  and beside a hotfix it offers no start.
- A folder that is gone, or is none, is said with the reason: it is no empty queue. The page of all projects takes the same reading.

## Known limits

- The page may call a task next whose class has no route in the project; the autopilot passes it over.
- A task cannot be taken out of the queue here, or a run under way be paused; both a pause and a cancel of a run are on its page.
- Reel takes no tasks of an epic yet, and the group says so.
- With an unreadable `state` anywhere in the project nothing can be cleared.

## Decisions and rejected alternatives

- A list of priorities in each row — rejected by the owner, 2026-12-24: the agent sets the priority, and the person moves the task.
- Dragging within one priority only — rejected by the owner, the same day.
- Showing empty groups only while something is dragged — rejected: the page would jump under the hand, and the buttons need them too.
