---
id: adr-20261226-how-claude-is-paid-for-is-the-persons-choice
type: adr
status: accepted
date: 2026-12-26
domains: []
paths:
  - "adapters/runtime/**"
  - "adapters/secrets/**"
  - "domain/secrets/**"
summary: Reel is a harness over agents; each person brings their own access to Claude, a subscription or an API key, and Reel prefers neither. For now it takes a subscription only.
---
# How a person pays for Claude is that person's choice, not Reel's

## Context

adr-20261222-a-node-runs-on-a-token-of-its-own was written while Reel had one user, and said that Reel moves to an API key
before anybody else gets it. Colleagues now build Reel from the sources, and the repository is to open. Decided with the owner,
2026-12-26.

## Decision

- Reel is a harness over agents: it starts the person's own, unmodified Claude Code on their own Mac and leads its work. It
  sells no access to Claude and is no party to how that access is paid for.
- A person brings access of their own, a Claude subscription or an API key. Reel requires neither over the other.
- For now Reel takes a subscription only, while it is at an early stage, and the README says so.
- Later Reel asks which of the two when Claude is connected, and uses what was chosen. The choice is a setting of the machine
  that the person changes at any time; what is started after the change uses the new one.
- Whichever it is, it is handled as adr-20261222-a-node-runs-on-a-token-of-its-own says: saved by the person in their own
  Keychain, read only at the start of an attempt, kept from the agents, never handed to another person or to a server of Reel's.
- This replaces one consequence of that record, the move to an API key. Everything else there stands.

## Alternatives

- An API key for everybody but the owner — rejected: paying for each task would turn people away, and the choice is not Reel's.
- A subscription for everybody — rejected: the same choice made for the person the other way round.
- Claude started with the person's own login and settings, so that the choice made in Claude itself counts — rejected: it opens
  the Keychain and `~/.claude` to agents that run without asking for permission.

## Consequences

- The code takes only a token of `claude setup-token` and refuses an API key, until the task `claude-access-is-chosen` brings
  the choice.
- Runs on a subscription spend its limits, beside the person's other work with Claude; runs on a key cost money for each task.
- Anthropic's terms treat the two apart: they send developers of products to API keys, and do not say whether a program that
  reads the person's own subscription token on their own Mac counts as one that intermediates it. A key raises no such question.
