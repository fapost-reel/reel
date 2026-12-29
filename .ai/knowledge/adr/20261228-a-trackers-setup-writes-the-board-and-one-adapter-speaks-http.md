---
id: adr-20261228-a-trackers-setup-writes-the-board-and-one-adapter-speaks-http
type: adr
status: accepted
date: 2026-12-28
domains: []
paths:
  - "domain/external/**"
  - "adapters/board/**"
  - "domain/secrets/**"
  - "adapters/secrets/keychain/**"
  - "domain/attach/**"
  - domain/lead/boardtoken.go
  - domain/nodes/trackers.go
  - domain/tracker/server.go
  - adapters/delivery/laravel/handlers/settings/trackers.go
summary: One general adapter moves cards over a tracker's HTTP API by two requests a project wrote down; a small module for each tracker only sets it up, creates a place by a person's press, and the token stays in the Keychain.
reviewed_at: 2026-12-29
---
# A tracker's setup writes the section `board`, and one adapter moves cards over HTTP

## Context

Reel moves the cards of a team's board through a server of the Model Context Protocol on stdio
(adr-20261227-a-program-moves-the-card-and-never-twice). YouTrack, Jira and Linear keep theirs on HTTP, so a team needs a program that passes the calls
on, and writes the section `board` of `.reel/process.yaml` by hand. The owner asked on 2026-12-28 for connectors over the trackers' own APIs, asked about
when a project is connected, with the creation of the project or list there from the start, for YouTrack, ClickUp, GitHub and GitLab. On 2026-12-23 they
had turned down an adapter for each tracker, since each team would wait for its own. Source: spec `tracker-connectors` (`.ai/specs/tracker-connectors/`).
Approved by the owner at the gate of `board-over-http`, 2026-12-29. That task built the adapter and the token; the setups are tasks of their own.

## Decision

- **The work is one general adapter over HTTP**, behind the port `external.Board`, beside `mcp`. The project writes down two requests, one that reads a card
  and one that moves it, and where in the answer the column stands; a third says whose a token is. A tracker that takes no name of a column gets its id from the
  list `ids`. The section `board` holds exactly one of `server` and `http`.
- **The setup is a module for each tracker, and it only writes that section.** It says who is asking, what is inside a place, which columns are there, and
  creates a place. The page draws a tree of places and knows no tracker's words. A tracker without a module is described by hand and works the same.
- **What holds for a card holds here too**: one yes to the whole text by its digest, the policy, a reading before a move and after it, no move made twice.
- **Reel creates a place in a tracker by a person's press alone**, after they saw what appears and where. No agent has a tool for it. "Creating" is written
  down before the request; after a lost answer Reel looks for the place, never repeats the request by itself, and asks where it cannot tell.
- **Reel removes nothing in a tracker and creates no columns.** What was created stays when a connection is taken back, and the page says so.
- **The token of a tracker is typed on the page and kept in the Keychain alone**, one for an address of a tracker on this Mac. The tracker is asked whose it
  is before it is kept, and it is taken only for the text the person allowed. Reel's records have its address and that name, for the Keychain is never searched.
  Another token for the same address serves every project there. No agent gets it, nor the step that reads an issue, nor next, which moves no card over HTTP.
  For GitHub and GitLab it comes from `gh` and `glab` and is kept nowhere.
- **The client holds its limits itself**, for it runs in Reel's own process and outside a sandbox: https alone, no redirect, the token to the host of the
  allowed section alone, a limit on size and time, a distance between two requests, a wait after 429, no word of the server in an error.

It changes, and leaves the rest standing:

- of adr-20261221-the-external-contour-is-ports-for-board-channel-and-forge and the spec `reel`, that the board has one adapter;
- of adr-20261227-a-program-moves-the-card-and-never-twice, that the first way to a tracker is its server alone, that the login is a file the server reads, and
  that the server over HTTP waits for a task of its own: requests to the tracker itself take its place;
- of adr-20261228-the-team-is-told-in-the-persons-name-after-each-yes and `RULES.md`, that Reel writes two secrets: the tokens of trackers join them;
- of `RULES.md`, the list of what Reel sends to a repository, if the setup of a connected project sends its section.

The reading of an issue (adr-20261224-an-issue-is-read-by-a-short-step) stays as it is.

## Alternatives

- An adapter for each tracker that does the work too — rejected: every team would wait for its own, as the owner said on 2026-12-23.
- The project's OpenAPI document as the description — rejected: it says neither which request moves a card nor where the team's column stands, and nobody can
  read it before a yes.
- Setup by hand alone — rejected: a person would look up ids of lists and fields, and a new project would have to be created elsewhere first.
- A server of the Model Context Protocol over HTTP — rejected for this: it needs sessions and a sign-in of its own, and creates no place in one way for all.
- An agent that sets the tracker up — rejected: it would hold a token that writes, beside texts of strangers.

## Consequences

- Code for trackers comes back, for the setup alone, and follows their APIs as they change.
- GitHub Projects sets a status by the id of an option on the item of a project, and a column of a GitLab board is a label or a status. Two requests with one
  place in the answer do not express that yet: the design of those two setups has to widen the section.
- A YouTrack project whose State follows a state machine cannot be moved by the name of a column.
- The token may do more than Reel does with it, and the page says so.
- A Reel from 0.3.0 on that does not know `http` says so in the project's settings and moves no card; its runs go on, since it reads `board` apart from the
  process. One before 0.3.0 refuses the whole file, as it does any `board`. The migration `0031_trackers` has an older build refuse the records: it would leave a
  token where nobody sees it.
- A yes given before stays good: the digest of a section without the new fields is what it was.
- A tracker that wants more than one request for a reading or a move, or a header beside the one of the token, cannot be described.
- Nothing was tried on a live tracker: what the APIs do is taken from their documentation (`.ai/specs/tracker-connectors/research.md`), and the tests ask a server
  of their own over TLS. The setup of YouTrack will be the first to meet a real one.
