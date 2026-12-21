---
id: adr-20261221-the-external-contour-is-ports-for-board-channel-and-forge
type: adr
status: accepted
date: 2026-12-21
domains: []
paths:
  - "domain/external/**"
  - "adapters/board/**"
  - "adapters/channel/**"
  - "adapters/forge/**"
summary: A route may hold external stages that end on a signal; Board, Channel and Forge are ports with adapters; the board's columns, mapping and move policy are the project's process file; messages under the person's name only after a yes; external review rounds are counted from the forge.
---
# A task's life outside Reel runs through three ports — Board, Channel and Forge — and external stages are nodes that end on a signal

## Context

A task does not end at the agent's last stage: it is put up for review, colleagues review it in rounds, a
board card moves through the team's columns, and review requests addressed to the person arrive from others.
Jig tracks this per team by convention text; Reel has only internal stages, so the person cannot see when a
task was sent for review, when they were tagged, or how many external rounds a change took. The first flow
the owner has in mind (a YouTrack card whose stage only moves forward, a request in a Slack channel with
reactions, GitHub pull requests) is one team's practice, and the owner wants a universal system. Source:
spec `reel` (`.ai/specs/reel/`), decided with the owner 2026-12-21.

## Decision

- A route may hold **external stages**: nodes with no executor that end on a signal from the world. Waiting
  is a state, not a failure; its time is counted apart from work. They obey the node rules of
  adr-20261221-stages-exchange-only-artifacts-and-runs-are-immutable-nodes.
- The domain (`domain/external`) knows three ports and nothing of a particular tracker, chat or code host:
  **Board** (the task's card), **Channel** (a review request put and answered), **Forge** (pull requests,
  requested reviewers, reviews, commits). The first adapters are YouTrack, Slack and GitHub, shipped as a
  profile; adding another touches an adapter, not the domain.
- The project's process file holds the board's columns, the mapping from Reel's events to board actions and
  the **move policy**: forward only; forward alone and back after asking; or free. A move the policy forbids
  is asked about, never made.
- An outbound message under the person's name goes only after their yes, shown word for word; a card move
  the policy allows may go on its own. Tokens are in the Keychain; a failed write is a journalled event.
- An **external review round** is a request, feedback, then fixes pushed, counted per reviewer and per pull
  request from the forge. The channel's signals are hints, never the only source. Internal and external
  rounds are counted apart; waiting is measured at three points (request to first review, review to fixes,
  fixes to next review).
- Review requests addressed to the person are found in the channel and on the forge and shown by state: new,
  follow-up, waiting for the author, done. Doing such a review is not part of the contour.
- Card and pull-request state is reconciled with the adapters at daemon start and on a schedule; a
  difference goes to the person, never silently overwritten.

## Alternatives

- One team's flow written into the model (YouTrack stages, Slack reactions) — rejected: it is one case of
  the mechanism, and the owner's product is for any team.
- Reading a team's convention document as configuration — rejected: prose is not a contract a daemon can
  keep, and it would tie Reel to Jig's text.
- Counting rounds from channel reactions — rejected: a reaction can be absent or removed; the forge's
  reviews and commits are the record.
- No external stages; the person watches the board and the forge by hand — rejected: it is the very gap
  (when was it sent, when was I tagged, how many rounds) the contour closes.

## Consequences

- A fourth and fifth kind of adapter (Board, Channel) with credentials and rate limits; contract tests on
  recorded responses, like the CLI adapters.
- The process file grows a section for external stages and the board mapping; the interface gets a Review
  and board page and external stages in the route graph.
- Metrics gain external rounds and waiting time, apart from internal rounds.
- The shape is proven by a second team's board; until then the first profile may hide a gap in the ports.
