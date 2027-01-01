---
id: adr-20261227-a-run-is-read-in-tabs-and-decided-on-one
type: adr
status: accepted
date: 2026-12-27
domains: []
paths:
  - adapters/delivery/laravel/resources/js/pages/Project.vue
  - "adapters/delivery/laravel/resources/js/components/Route*.vue"
  - adapters/delivery/laravel/resources/js/components/RunArtifacts.vue
  - adapters/delivery/laravel/resources/js/route.ts
  - adapters/delivery/laravel/resources/js/components/LeftDock.vue
summary: "The run's page has tabs, its route is blocks with arrows or a timeline, every file stands under Artifacts, and the decision has a tab of its own; no page of its own lists what waits. Where proposals stand: adr-20261227-what-waits-stands-where-it-is-about."
---
# A run is read in tabs, its route as blocks, and the decision has a tab of its own

## Context

The run's page grew: under the route table stood the node, the journal, the findings, the texts of a gate, the conversation, and at the
bottom the decision, all on one page that scrolled as a whole. The owner went through the pages with the agent on 2026-12-26 and 27 and corrected them
one by one. What is written here is what they decided about the run's page.

## Decision

- **Every window scrolls, the page never does.** The run's line, what it was told and the tabs stay in sight.
- **Tabs, in this order:** "Stages and journal"; "Artifacts"; "Conversation", while there is one; "Your decision" last, only while something waits for
  the person's word, or "Paused". A tab that asks for the person is marked. None but the first is opened by itself.
- **The route is blocks with arrows by default.** Each stage is one block, with its passes counted as a number and the time of all of them, and its look
  says whether it is behind, goes on, waits, failed or is to come. The table with bars on one time scale is the other view, "Timeline". Both fold
  away, the bar over them still names the step, and the browser remembers the choice.
- **Where the run is** is said in its line too, and a press leads there.
- **Artifacts hold every file of the run**: the brief, what was given to each stage and what it made, the texts of a gate, the findings. The text of
  an input opens in a window.
- **What decides is on one tab, what is read on another.** No key answers while its tab is not the one shown; what was written on a tab stays while the
  person reads another.

## Alternatives

- The timeline alone, as before — rejected by the owner: it takes the page, and most runs are looked at to see where they are.
- A block for each pass — rejected: the route changes its width with every repair.
- The decision pinned to the bottom, or after the gate's texts with a line that leads to it — replaced by the tab: with the texts beside it, both had to be
  scrolled to.
- Pages of their own for what waits and for what the autopilot decided without the person — taken away: each is seen in its run, in one place.

## Consequences

- It replaces, of adr-20261222-reel-looks-like-a-trace, the route table as the only view and the decision pinned to the bottom, and, of
  adr-20261224-the-gate-of-a-critical-task-holds-three-texts, that the decision stands after the texts. It replaces of the former too that macOS alone chooses between light and dark:
  it does until the person chooses one in the rail, and the browser remembers that. The rest of both holds: a yes is still to the texts
  whose digest was shown.
- It replaces, of adr-20261226-an-agent-proposes-and-only-a-persons-press-carries-it-out, the page "Waiting for you": a stop is decided on its run's page,
  and what has a proposal stands on the page of conversations. `acts.ForPerson` stays the one list and count: the rail
  shows its stops beside the runs and its proposals beside the conversations.
- A text at a gate is not in sight while the person decides. Tabs were rejected for that once: a text nobody opened would be approved. So "Approve" stays
  off until each text of the gate was on the screen since it came to stand there, and the decision has a button for each one left. Sending back asks for none of it.
  The page alone sees to this: the server cannot tell what was read, and holds as before that the yes names the digest that was shown.
