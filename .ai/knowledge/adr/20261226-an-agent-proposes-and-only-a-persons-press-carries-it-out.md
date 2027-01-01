---
id: adr-20261226-an-agent-proposes-and-only-a-persons-press-carries-it-out
type: adr
status: accepted
date: 2026-12-26
domains: []
paths:
  - domain/nodes/proposal.go
  - adapters/delivery/acts/proposals.go
  - adapters/delivery/acts/waiting.go
  - adapters/delivery/tools/waiting.go
  - "adapters/delivery/laravel/handlers/waiting/**"
  - adapters/delivery/laravel/resources/js/components/ProposalRow.vue
  - adapters/delivery/laravel/resources/js/proposal.ts
  - adapters/store/sqlite/proposals.go
summary: "An agent lays a step only the person presses ready with propose, as a record that changes nothing; the person takes, edits or declines it; one list and count of what waits. Where it stands: adr-20261227-what-waits-stands-where-it-is-about."
reviewed_at: 2026-12-26
---
# An agent proposes and only a person's press carries it out

## Context

The spec gives the person, and not the agent, the press for answering a run's question, sending and merging, closing
a task, cancelling a run and switching the autopilot on (spec `reel`, "Leading a project by conversation"). An agent
that talks the work over with the person should still be able to lay such a step ready, so that the person decides
in one place without retyping it. The agent's tools
(adr-20261226-an-agent-acts-through-reels-tools-on-a-socket-of-its-own) had no way to do that. Approved at the gate by
the agent in an unattended run, 2026-12-26; the owner has not yet seen the page.

## Decision

**A proposal is a record and nothing else**

- One acting tool, `propose`, with a closed list of kinds (`nodes.ProposalKinds`): `answer` (a draft of the answers
  to a run's questions, at `question` or `circling`), `cancel_run`, `send`, `merge`, `close_task` and `autopilot`
  (switch it on, with stops or without). There is no kind for a gate, a class, a finding, a waiver, the level,
  scripts, ports, the tracker, keys or accounts.
- `Engine.Propose` writes only the proposal and its event, and refuses anyone but an agent. Nothing a proposal says
  happens until a person presses it on the page.
- Closing a task is taking a queued task with no unfinished run out of the queue (the queue's `remove`): the spec's
  "close what is not needed". Its folder stays, and it can be queued again.
- A proposal records the state it was made for: the stop of the run, the commit a merge question asks about, the
  newest run of the task, the switch at `off`. It is checked when the agent proposes and again when the person
  presses.
- A newer proposal of the same kind for the same run, task or project replaces the open one (`replaced`), so a draft
  revised in conversation takes the old one's place and proposals do not pile up.
- A reason or a draft that looks like it holds a secret is refused, without being repeated.

**The person decides in "Waiting for you"**

- Each project has a page, **Waiting for you**, with its section in the rail and the count beside it. It lists gates
  apart and first, then runs' questions, sends, merge questions, other stops and the proposals that stand alone;
  proposals whose state passed are shown apart with the reason and are not counted; the last decided ones close the
  page (`acts.SettledShown`).
- `acts.ForPerson` is the one list and the one count of what waits for the person. The page, the rail, the `projects`
  tool and the `waiting` tool read it, and the all-projects page is to read it too. It counts waiting runs but paused
  ones, finished runs whose merge is asked or whose pull request Reel stopped leading (`nodes.LeftPullOf`), and open
  proposals that stand alone.
- A gate is only linked from the list: a design is approved on its run's page, where it is read whole
  (adr-20261224-a-design-waits-for-a-yes-to-the-text-that-was-shown). A send and a merge are decided in the list on
  the same preview and question as on the run's page, so a yes still names what was shown.
- A draft answer fills the question's fields; the person edits it and sends it, or answers without one.
- The press (`acts.Take`) runs the very call of the run page's button, as the person, under the lock of the actions
  from reading the proposal to settling it, so that two presses do the work once. A cancel carries the reason "on an
  agent's proposal #<id>": the agent's words never become the person's.
- A press on a proposal whose state has passed does nothing and settles it `refused` by Reel, with the sentence the
  person is told. Another refusal (a question left out, a project that may not be driven) leaves it open. Dismissing
  one settles it `declined`, or `refused` by Reel when it no longer stands.

**Whose step it is**

- The journal has `proposal.made` and `proposal.replaced` by the agent, with its conversation and client, and
  `proposal.taken` (as proposed or edited) and `proposal.declined` by the person, or `proposal.refused` by Reel. The
  step itself is the person's decision as before. Only a person settles a proposal as taken or declined; the domain
  refuses an agent.
- A run's journal shows its proposals; those of a project (the autopilot, a task taken out) are seen in the page's
  decided list.
- Nothing that counts a person's decisions counts a proposal.

It adds to adr-20261226-an-agent-acts-through-reels-tools-on-a-socket-of-its-own the reading tool `waiting` and the
acting tool `propose`; the steps that tool left to the person's press stay theirs, now with a way to lay them ready.

## Alternatives

- Proposals as journal events alone, with no table — rejected: a draft needs a body, and the state would be read again
  from events on every page.
- A tool for each kind — rejected: one action with a kind; the server's instructions stay under 4000 characters.
- The list links to the run's page for every press — rejected: the spec has the person decide in the list; only the
  gate keeps its page.
- Proposals that expire with time — rejected: what makes one stale is the state, not the clock.
- Closing a task as closing a merged task that Reel left open — rejected: the spec means unneeded work, and Jig refuses
  to close exactly the tasks Reel leaves open.
- A refusal of any kind settles the proposal — rejected: one slip of the person would burn the agent's draft.

## Consequences

- The `projects` tool's `waiting` now counts merge questions and open proposals too, so it may exceed `unfinished`.
- A proposal of another state than the stop or the switch is noticed late: a task taken out of the queue by hand in
  Jig, or pruned, still counts until a press finds it gone, and a run the autopilot starts while the person presses
  `close_task` is not held off, as it is not for the queue page's own remove.
- A newer draft that arrives while the person presses the older one makes their press read "decided already".
- The new table is a migration (`0015_proposals`), so an older Reel refuses these records (convention-core-ports).
- `project-conversations` puts the same list beside its terminal.
