---
id: adr-20261224-one-terminal-is-one-socket-and-one-agent
type: adr
status: accepted
date: 2026-12-24
domains: []
paths:
  - "adapters/delivery/laravel/terminal/**"
  - adapters/delivery/laravel/resources/js/terminal.ts
  - "domain/executors/**"
  - "domain/lead/**"
  - "adapters/runtime/**"
summary: "One WebSocket is one terminal and one agent: opened with a one-time ticket, stopped with the socket, bound as a stage, ending in a result that is only offered to the person."
reviewed_at: 2026-12-25
---
# One terminal is one socket and one agent, and the conversation ends in what the agent wrote

## Context

adr-20261222-interactive-nodes-run-in-a-terminal-inside-reel puts a terminal into the page, on a WebSocket of its own behind
the door. It does not say who may join a running terminal, what becomes of the agent when the page goes, or when a
conversation is over. A terminal in a browser is a way to run commands on the person's computer, so these answers are its
boundary. Approved by the agent of an unattended run (`agent-dialog`, 2026-12-24), not by the owner.

## Decision

- **A socket is a terminal, and a terminal is one agent.** The agent is started for the socket and stopped with it, whatever
  ended it: the page, the network, the daemon, the limit of 4 hours. Nobody can join a running terminal, so there is no
  second writer and nothing to keep for a page that comes back.
- **A socket needs a ticket**: a name that the page asks for with an ordinary change (the door, the token of the form),
  that works once and for 30 seconds. Asking for it starts nothing.
- **The page names no program, argument, environment or folder** over the socket. It sends typed bytes and the size of its window; any other
  message ends the terminal. What the person runs from inside the agent is bounded by the sandbox, as anything of a stage is.
- **The agent has the rights of a stage and not one more**: the same limits, tools, hosts and token on a descriptor. Reel opens the
  pseudo-terminal and hands it over; `/dev/tty` and `/dev/ptmx` stay closed. It works in a copy of the project at the
  checkout's commit, thrown away afterwards. A conversation that needs more is a new decision of the owner.
- **A conversation ends when its result is written.** Reel stops the agent, reads the file again and only then believes it. A
  result it cannot take is told to the person and, in a file, to the agent, and the conversation goes on.
- **The result is an offer.** It fills an empty form; over typed text it waits for a yes. It creates and starts nothing.
- A text with a known kind of key starts no conversation, since the agent reads it from a file. What was said is kept nowhere. The project's journal says that a conversation was held and how it ended; of
  one cut off by a killed daemon it has only the beginning. Its use of tokens is not known: the CLI does not report it in a terminal.

A conversation that reads a folder being connected has no project: the folder is found when the ticket is given, the socket names none, and the journal
has its beginning and end with the folder's path (adr-20261227-a-project-without-jig-is-connected-with-documents-a-person-accepted).

Changed in four things by adr-20261225-a-person-talks-about-a-step-and-the-stage-runs-again: what a copy may hold, where the result is kept, whether
what was said is kept, and that the cost may be known.

## Alternatives

- An agent that waits a while for its page to come back — rejected: its output has to be kept, two tabs need a rule, and a
  process works with nobody looking. The price of the choice: a reload ends the conversation. The browser asks first, and the
  form keeps its text.
- Letting the agent go on after the brief — rejected: the file could change while it is read, and the glossary's interactive
  node ends with its artifact.
- The agent in the person's checkout — rejected: one edit would refuse the next manual run. The price: it does not see
  uncommitted work.
- Reverb as the channel — rejected: it speaks the Pusher protocol, and the framework keeps its WebSocket server internal.
  So `github.com/coder/websocket` (ISC) serves it and `github.com/creack/pty` (MIT) opens the terminal; neither has
  dependencies of its own.

## Consequences

- A conversation at a stage or a gate uses the same port (`executors.Talker`), socket and `terminal.ts`; none of them knows the
  form. Only what fills the opening text and what takes the result is new there.
- Nothing is left after a page is closed. What a killed daemon leaves is found by the name `dialog-` at the next start, and
  until that is done no conversation starts.
