---
id: adr-20261226-a-project-conversation-lives-in-the-daemon
type: adr
status: accepted
date: 2026-12-26
domains: []
paths:
  - "adapters/delivery/laravel/terminal/**"
  - domain/lead/converse.go
  - "adapters/delivery/laravel/handlers/conversations/**"
  - adapters/delivery/laravel/resources/js/pages/Conversations.vue
  - adapters/delivery/laravel/resources/js/terminal.ts
summary: "A conversation about a project is held by the daemon and its page only attaches: up to 3 live within 4 agents, ending on a press, the agent's exit, 4 h, 1 h without a page or the daemon's stop; one cut off by a restart resumes only on Continue."
---
# A conversation about a project lives in the daemon, and its page only attaches to it

## Context

The spec `reel` ("Leading a project by conversation") asks that several conversations run at once, that one goes on when
its page is closed and can be returned to, and that one cut off by a restart of the daemon can be resumed but does not go on
by itself. adr-20261224-one-terminal-is-one-socket-and-one-agent makes a socket the agent: whatever ends the socket ends the
agent, and nothing is kept for a page that comes back. adr-20261226-a-project-conversation-acts-through-a-socket-of-its-own
keeps one live conversation a project and ends it with its page. The spec leaves open whether conversations need a share of
the subscription's limit of their own, "decided once their use is measured". Approved at the gate by the agent of an
unattended run (`conversations-live-on`, 2026-12-26), on the owner's word to the coordinator to decide alone; every choice
below was taken as the most cautious one, easiest to undo.

## Decision

**Who holds it**

- A conversation about a project is held by the daemon (`terminal.live`), not by its socket. A socket attaches to it: it is
  given the replay of what the agent wrote, then the live output, and sends typed bytes and a size as before. Only
  conversations about a project live on; the dialog about a new task and the conversation about a step still end with their
  socket.
- The live conversation reads the agent's output all the time, page or none, into a replay buffer of 1 MiB kept in memory
  and never on the disk; it goes with the conversation. A replay of a buffer that wrapped starts after its first line break.
  After the replay the window is resized away and back, so the CLI redraws.
- One page at a time: a second tab that opens it takes it over, and the first is told (`taken`). Writes to the agent are
  serialized, so there is one writer.
- A page attaches by a one-time ticket, asked for by an ordinary change behind the door and the token of the form, for a live
  conversation of the same project. Attaching starts nothing.

**When it ends**

- On the person's press (`POST /projects/{project}/conversations/{name}/end`), when the agent leaves, at 4 hours
  (`executors.ConversationLimit`, which the conversation's token is tied to), after 1 hour with no page attached, and with the
  daemon's stop — and on nothing else. The journal's `conversation.ended` says which: `closed`, `reached its limit of hours`,
  `no page for an hour`, `Reel stopped`, or `not cleaned up` as before (`projectTalk.End`).
- A page that closes, reloads or loses its network, a frame that is not a size, and more typed than the agent takes only
  detach the page. The daemon's stop waits until every live conversation is closed.

**How many**

- The daemon holds at most 4 agents, as before, but counts agents and not sockets: open terminals, live conversations about a
  project whether a page is attached or not, and unused tickets for a new agent. Of them at most 3 are live conversations about
  a project, unused tickets for one counted. A ticket to attach to a live conversation counts toward neither, so a person can
  always come back to their own.

**After a restart**

- A conversation about a project is noted open on the shelf from its start to its close. The sweep after a killed daemon stops
  its processes, then, where the project keeps conversations (`conversations: one`), takes the session it left, so its row
  offers "Continue". Under `conversations: new` nothing is on the disk, and the row says why.
- Nothing starts after a restart. "Continue" is a press, and starts a new conversation that goes on from the cut one; a
  conversation is continued once, refused for a second press at the same time and for one whose successor the journal shows
  started.
- The agent that goes on is given `before.md`, data: what the journal recorded the earlier conversations of the chain doing —
  the kind of act, the ids of the task, run and proposal, and their state now, no titles. One that looks like a secret is left
  out with a notice to the person. Its instruction says to read it and the state before acting, and the tools refuse the same
  act again (a taken id, a running task, a passed state).

**What is seen and spent**

- The page lists the live conversations first: whether a page is attached here or elsewhere, when one with no page will end,
  when the limit of hours comes, and what it has spent so far (`Conversation.Spent`, the runtime's estimate without waiting
  for the end; "no data" where it cannot say). What the agent touched is linked as before.
- Conversations get no share of the subscription's limit of their own. Their spend is shown live and for 30 days, apart from
  runs; unattended work is bounded by the hour without a page, the 4 hours and the count of 3.

It changes adr-20261224-one-terminal-is-one-socket-and-one-agent for a conversation about a project: the agent is no longer
stopped with its socket (Decision, first point), the rejected "agent that waits for its page to come back" is taken with the
limits above, "any other message ends the terminal" now detaches the page, "Nothing is left after a page is closed" becomes
"nothing is left after the conversation has ended", and what was said is kept nowhere but the replay in memory. It changes of
adr-20261226-a-project-conversation-acts-through-a-socket-of-its-own "one live conversation a project … closing the page ends
it". The rest of both stands.

## Alternatives

- The registry of live conversations in `domain/lead` — rejected for now: the life of a terminal (its limits, the daemon's
  stop, `Wait`, paste) already lives in `Terminals`, and `domain/lead` holds no streams; it starts, ends, journals, keeps and
  sweeps as before.
- The replay on the disk — rejected: what was said is kept only under `conversations: one`.
- No limit while the page is closed — rejected: work nobody watches would be unbounded. The price: a conversation left for an
  hour ends, and is continued with a press where the project keeps conversations.
- A conversation that resumes by itself after a restart — rejected by the spec: it could repeat what it started.
- A second tab refused while the first is attached — rejected: a lost tab would lock the conversation for an hour.
- A share of the subscription's limit for conversations — rejected for now: the spec waits for measured use, which this makes
  visible.

## Consequences

- A person may leave a conversation and come back within the hour; several run at once.
- A live conversation with no page stands in the way of switching the build, as an open one did, for up to an hour; the
  switch names it, and the person may end it on the page.
- A pasted image reaches a live conversation by its name whether a page is attached or not; the name is random and the door
  stands before it.
- A resumed agent can still file a new task under another id for what was already done: the tools cannot tell it from an
  intended one, so that rests on `before.md`, the instruction, and the conversation's links the person sees.
- `Conversation.Spent` is a promise of the port.
