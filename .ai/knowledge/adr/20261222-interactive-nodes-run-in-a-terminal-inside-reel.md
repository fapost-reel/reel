---
id: adr-20261222-interactive-nodes-run-in-a-terminal-inside-reel
type: adr
status: accepted
date: 2026-12-22
domains: []
paths:
  - "adapters/delivery/**"
  - "domain/nodes/**"
summary: "Interactive nodes use a terminal inside Reel: a daemon pseudo-terminal and xterm.js on its own WebSocket channel, behind the token and origin check."
---
# Interactive nodes run in a terminal inside Reel: a pseudo-terminal in the daemon, xterm.js in the page

## Context

An interactive node is a node whose stage is a conversation with the person in an agent session. One such
conversation is the dialog that ends in a task's brief
(adr-20261222-every-task-starts-with-an-immutable-brief). Source: spec `reel` (`.ai/specs/reel/`), decided
with the owner.

## Decision

- The terminal is a pseudo-terminal in the daemon and xterm.js in the page.
- It runs on a WebSocket channel of its own; Reverb stays for the journal
  (adr-20261221-one-repository-with-an-inertia-vue-interface).
- The channel is behind the daemon's token and origin check
  (adr-20261221-macos-only-with-a-launchd-daemon).
- The dialog agent runs with Reel's instructions and, like every stage agent, without the project's agent
  instructions (adr-20261221-an-executor-is-runtime-provider-and-model).
- Other interactive nodes use the same terminal: a conversation whose output is an artifact, such as a spec,
  an answer or a discussed design.

## Alternatives

- The specification records no rejected alternative for this decision.

## Consequences

- The specification states no further consequence of this decision.
