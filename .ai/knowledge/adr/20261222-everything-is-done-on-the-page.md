---
id: adr-20261222-everything-is-done-on-the-page
type: adr
status: accepted
date: 2026-12-22
domains: []
paths:
  - "cmd/reel/**"
  - "adapters/delivery/**"
summary: The person works on the page and reel serve is their one command; an agent acts through reel mcp as adr-20261226-an-agent-acts-through-reels-tools-on-a-socket-of-its-own says.
reviewed_at: 2026-12-26
---
# The page is the only control, and `reel serve` the only command

## Context

`reel open` and `reel project add` came first, and starting, answering and cancelling a run could have been commands
too. The owner works from the page, later from a desktop application, and wants no program started for each action.
A command is a second way to do what the page does. Nothing technical asks for one. Approved by the owner at the
gate of the first real run, 2026-12-22.

## Decision

- A project is added, and a run is started, answered, repeated, sent back and cancelled, on the page.
- `reel serve` starts the daemon and opens its page signed in. When a daemon runs on the data directory already it
  only opens that one's page and ends. `--no-open` leaves the browser alone.
- `reel version` and `reel help` stay. The page's link reaches the browser on standard input, never as an argument.
- The daemon leads every run in its own process. Only agents and short tools (git, `gh`) are processes, and none of
  a run is left after a stage, a cancel or while the run waits.

`reel back` was added for a Reel whose page does not open (adr-20270102-a-bad-build-of-main-gives-way).

It replaces the point about the commands of adr-20261222-one-door-in-front-of-the-daemon, and `reel open` in its way
in. The door, the one-time code and the socket stay as decided there.

## Alternatives

- Commands beside the page — rejected: each is one more process and a second way to keep right.
- No socket either, with the page reached by a fixed secret — rejected: the secret would have to lie in a file or an
  address.

## Consequences

- A script cannot start a run. When something needs that, it is a new decision.
- Once the daemon starts with macOS or a desktop application, `reel serve` is not needed by hand either.
- An agent files, orders, starts, pauses and stops through Reel's tools, served by `reel mcp`, which its client starts;
  what needs a press stays on the page (adr-20261226-an-agent-acts-through-reels-tools-on-a-socket-of-its-own).
