---
id: adr-20261227-what-waits-stands-where-it-is-about
type: adr
status: accepted
date: 2026-12-27
domains: []
paths:
  - "adapters/delivery/laravel/handlers/proposals/**"
  - adapters/delivery/laravel/resources/js/components/Proposals.vue
  - adapters/delivery/laravel/resources/js/pages/Conversations.vue
  - adapters/delivery/acts/waiting.go
  - adapters/runtime/claude-code/firstwords.go
summary: "An agent's proposal stands on the page of its run, the queue or the specifications; the page of conversations lists the open ones, named by their tasks or the person's first words, which are kept in memory alone."
---
# What waits stands where it is about, and a conversation is known by its words

## Context

After the page "Waiting for you" was taken away, what an agent proposed stood on the page of conversations. The owner went through the
pages on 2026-12-27: a question about a task has nothing to do there, the closed conversations are in the way, a conversation has no
task when it begins and may never get one, and it has to be seen which of them waits for an answer.

## Decision

- **A proposal stands on the page of what it is about** (`acts.PlaceOf`): an answer, a cancel, a send and a merge on the run's page, a task
  to close and the autopilot's switch on the queue, a specification's edits on the specifications. The rail counts them there. None
  stands on the page of conversations, and one whose state has passed on none: the tool `waiting` alone still tells of it. `acts.ForPerson` stays the one list and count.
- **The page of conversations lists the open ones.** The closed ones are behind its menu, for as long as they are kept. Choosing an open one
  attaches at once; "Continue" is offered only on a closed one that can be gone on with.
- **A conversation is named by the tasks its agent acted on**, and until there is one by the beginning of the first message the person sent;
  a closed one without a task by the day it began.
- **Those words are written nowhere.** The CLI's hook hands the message to Reel through a named pipe that Reel holds open, and Reel keeps up to
  80 characters of it in memory while the conversation lives, with the known kinds of keys taken out. Neither the journal nor a file has them.
- **Whose turn it is comes from the CLI's hooks** (`UserPromptSubmit`, `Stop`, `Notification` of `idle_prompt`), and a row says it by the icon a run
  has for the same. No event tells it, so the page asks every 5 seconds while a conversation is open.

## Alternatives

- Proposals beside the conversations, as before — rejected by the owner: a step is decided where its subject is seen.
- A title a model writes, as Claude Code does for its own sessions — rejected: Reel's own line is the CLI's first message, so the title would be of
  that, and a call for each conversation costs the subscription.
- The first message in a file of the conversation's directory — rejected: what a person types is not written to the disk, which
  `TestTheCLITalks` holds.
- A play and a stop icon for the turn — tried and rejected by the owner: the runs have icons for both.

## Consequences

- It replaces, of adr-20261227-a-run-is-read-in-tabs-and-decided-on-one, that what has a proposal stands on the page of conversations and is counted
  beside it, of adr-20261226-an-agent-proposes-and-only-a-persons-press-carries-it-out, that proposals are listed together and outdated ones shown, and, of
  adr-20261226-a-project-conversation-acts-through-a-socket-of-its-own, "Waiting for you" beside the terminal. It narrows, of
  adr-20261226-a-project-conversation-lives-in-the-daemon, the list to the live ones at first sight. The rest of each stands.
- A turn the person broke off with Escape is seen as ended only when the CLI says a minute later that it is idle.
- A greeting makes a poor name until a task takes its place.
