---
id: adr-20261222-reel-is-developed-with-jig-until-it-develops-itself
type: adr
status: accepted
date: 2026-12-22
domains: []
paths: []
summary: Reel is developed with Jig until it develops itself; no epic, pull requests go to main; the repository stays private until free-plan limits bite.
---
# Reel is developed with Jig until it can develop itself, from a private repository with every task going to main

## Context

Reel is a new product that only the owner sees. The work is done when Reel runs its own development instead
of Jig, in its own repository. Source: spec `reel` (`.ai/specs/reel/`), decided with the owner.

## Decision

- Reel is developed with Jig until it can develop itself, in four steps:
  1. Jig in this repository;
  2. Reel runs one of its own tasks;
  3. Reel attaches to its own repository instead of Jig (the first real migration);
  4. Reel runs its own development.
- Because Reel is developed on Jig, its documentation and its process converge on Jig's as it is written.
- There is no epic: every task's pull request goes to `main`. This is revisited at the MVP.
- The repository (`fapost-reel/reel`) starts private, so that it holds working code and not only an idea
  when it opens.
- It goes public when the free plan's limits bite: Actions minutes (macOS runners count ten times) or branch
  protection, which the free plan gives public repositories only.
- The licence is chosen when the repository opens.
- Until then CI keeps macOS minutes for darwin-only code, and `main` is unprotected.

## Alternatives

- The specification records no rejected alternative for this decision.

## Consequences

- Once Reel develops itself, it never replaces itself mid-run (stable and next channels,
  adr-20261221-macos-only-with-a-launchd-daemon).
