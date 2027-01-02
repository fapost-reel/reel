---
id: adr-20261222-one-door-in-front-of-the-daemon
type: adr
status: accepted
date: 2026-12-22
domains: []
paths:
  - "adapters/delivery/**"
  - "cmd/reel/**"
summary: One guard before every page, file and WebSocket of the daemon; entry by a one-time code from a unix socket; Reel's own commands instead of the framework's console.
reviewed_at: 2027-01-02
---
# Everything the daemon serves stands behind one door, and Reel has commands of its own

## Context

The page drives agents, and a terminal will join it (adr-20261222-interactive-nodes-run-in-a-terminal-inside-reel),
so any web page or local program that reaches the daemon could run commands as the person. Laravel for Go checks a
WebSocket's origin by host name only, without the port, and its Reverb is a server on a port of its own. Its console
always carries a `serve` command, which would start the application without any check, and it cannot be taken out.
Approved by the owner at the gate of the observation screen, 2026-12-22.

## Decision

- One plain `net/http` handler, the door (`adapters/delivery/daemon`), stands in front of everything: pages, files,
  WebSockets. It checks the exact host, the exact origin with its port, and a token in a cookie, before the
  framework sees the request. Reverb listens inside, on a loopback port that answers only the door's proxy.
- The address is `http://reel.localhost:<port>`, held on both loopback addresses.
- The token and every key are made at each start and live only in memory. A person gets in with `reel open`: the
  command asks the daemon on a unix socket for a code that works once, for 30 seconds, and the browser swaps it for
  the cookie. After a restart of the daemon the person runs `reel open` again.
  *Under `make follow` the token is the follower's, and an open page stays signed in: adr-20261230-a-follower-keeps-next-on-main.
  Under a parent it is the parent's and lives as long as the parent does, so an open page stays signed in through a switch of builds; the other keys are
  still each build's own. It lives longer than one build and ends with the parent. Opening a new tab after each switch was the
  way before, and left one more tab each time; decided with the owner on 2027-01-01 (REEL-98).*
- The way to the socket is the data directory, which only its owner may enter. One daemon runs per data directory.
- The commands (`reel serve`, `reel open`, `reel project add`) are Reel's own, in `cmd/reel`, the one place that
  wires the adapters. In this point it replaces the console of
  adr-20261221-the-core-is-go-with-laravel-for-go-at-the-edges; the rest of that decision stands.
- The interface reads the database and is only told that there is something new. The daemon polls the journal four
  times a second, so it also sees what another process wrote.

## Alternatives

- The page and Reverb on two open ports — rejected: two checks instead of one, and the terminal would add a third.
- The address `127.0.0.1` — rejected: a cookie does not know ports, so every local server would be sent ours.
- The token in a file, or in the address — rejected: `RULES.md` forbids secrets in files, and addresses are kept in
  histories. The Keychain can remember the way in once the secrets adapter exists.
- Sending the data itself through Reverb — rejected: a second source of truth and a limit on the size of a message.
- Telling the page from the code that writes — rejected: it misses what another process writes.
- The framework's console — rejected: `serve` without the door, and some 45 commands that are not Reel's.

## Consequences

- A new page, file or channel is guarded without doing anything for it.
- The four next tasks inherit the door and the way in, so changing them later is expensive.
- Reverb comes from a beta. If it fails Reel, only `live` and the page's subscription change.
- A second socket, for an agent's tools, stands beside this one. It has no door and gives no way into the page
  (adr-20261226-an-agent-acts-through-reels-tools-on-a-socket-of-its-own).
