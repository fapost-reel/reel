---
id: adr-20261222-reel-is-developed-with-jig-until-it-develops-itself
type: adr
status: accepted
date: 2026-12-22
domains: []
paths: []
summary: Reel is developed with Jig until it develops itself; no epic, pull requests go to a protected main; the repository is open under MIT.
---
# Reel is developed with Jig until it can develop itself, with every task going to main of an open repository

## Context

Reel was a new product that only the owner saw. The work is done when Reel runs its own development instead
of Jig, in its own repository. Source: spec `reel` (`.ai/specs/reel/`), decided with the owner.

## Decision

- Reel is developed with Jig until it can develop itself, in four steps:
  1. Jig in this repository;
  2. Reel runs one of its own tasks;
  3. Reel attaches to its own repository instead of Jig (the first real migration);
  4. Reel runs its own development.
- Because Reel is developed on Jig, its documentation and its process converge on Jig's as it is written.
- There is no epic: every task's pull request goes to `main`. This is revisited at the MVP.
- The repository (`fapost-reel/reel`) started private, so that it held working code and not only an idea when it opened.
- It is open under MIT, as Jig is, with its whole history as it was written. Each author agreed (the owner, 2026-12-26;
  before that it was to open when the free plan's limits bite).
- `main` is protected: a change comes by a pull request whose `checks` passed, from the owner too, and nobody pushes with
  force. No approval is asked for, since most changes are merged by an agent after the owner's yes.

## Alternatives

- To rewrite the history before the opening, so that the authors' addresses are not seen — rejected: every open branch and
  working copy would break, and nothing in it is secret.
- Other licences — rejected in the spec `reel`, "Reel for other people".

## Consequences

- Once Reel develops itself, it never replaces itself mid-run (stable and next channels,
  adr-20261221-macos-only-with-a-launchd-daemon).
