---
id: adr-20261221-success-is-a-checker-and-numbers-stay-apart
type: adr
status: accepted
date: 2026-12-21
domains: []
paths:
  - "domain/evaluation/**"
  - "domain/journal/**"
summary: Success only from a checker outside the agent's tree; tokens, time, money and limits kept apart with availability; never zero for missing data.
---
# A task succeeds when its checker passes, and numbers are kept apart with their availability

## Context

An agent's or a CLI's claim of success proves nothing, and costs from subscriptions, API keys and local
models are not comparable. Without honest numbers, comparing executors rewards whatever is underpriced.
Source: spec `reel` (`.ai/specs/reel/`), decided with the owner 2026-12-19..21.

## Decision

- A task succeeds when its checker — acceptance tests kept outside the agent's tree — passes. A task with
  no checker is "not verified", never "succeeded".
- Tokens; time, including waiting for a person; money only for API providers; a subscription as limit
  consumed. Every observation carries unit, source, availability (measured, estimated, unavailable, not
  applicable) and method version. Missing data is never zero. Shares show numerator and denominator;
  durations show median and p95.
- Evals run only on an API key or with an explicit limit budget.
- The evaluation engine is part of Reel: it observes Reel's own tasks and runs controlled experiments on
  reference tasks; a verdict is the input of a policy, not a command.

## Alternatives

- Success from the agent's or reviewer's word — rejected: not evidence.
- One cost number — rejected: hides what is underpriced.

## Consequences

- The success metric covers only tasks with a checker; their share is shown next to it.
