---
id: adr-20261221-an-executor-is-runtime-provider-and-model
type: adr
status: accepted
date: 2026-12-21
domains: []
paths:
  - "domain/executors/**"
  - "adapters/runtime/**"
  - "adapters/provider/**"
summary: Executor = runtime x provider x model with budget and attempt limit; Claude Code, Codex CLI and OpenCode required; no Jig instructions for stage agents; limits pause and switch; drift guarded.
---
# An executor is a runtime, a provider and a model; three agent CLIs are required and stage agents run without Jig's instructions

## Context

The owner wants different models for different stages — strong cloud models for judgement, cheaper or
local ones for implementation — and as many providers as possible; agent CLIs change often. Source: spec `reel` (`.ai/specs/reel/`), decided with the owner 2026-12-19..21.

## Decision

- An executor is runtime × provider × model, with a budget and an attempt limit.
- Runtimes: Claude Code, Codex CLI and OpenCode, all required; a script runtime for deterministic steps.
  Providers: subscriptions, OpenRouter, Ollama — more over time.
- The runtime adapter contract: capabilities, validate, start, observe, cancel, result; errors follow one
  taxonomy (configuration, authentication, provider limit, network, timeout, crash, permission, malformed
  output, missing artifact, validation, cancelled, unknown).
- Stage agents run without Jig's (or the project's) agent instructions; Reel puts the project's knowledge
  into the stage brief.
- A provider's limit pauses that provider's work and resumes after the reset; a running task can be moved
  to another executor, carrying the interrupted attempt's tree and inputs.
- Adapters are guarded against CLI drift: contract tests on recorded event streams, a version check at
  daemon start, a regular live smoke run.

## Alternatives

- Claude Code only — rejected: the owner wants several vendors and local models.
- An agent loop of Reel's own — rejected: the CLIs already provide one.
- Letting stage agents read Jig's skills and AGENTS.md — rejected: they would run Jig's lifecycle
  commands around Reel.

## Consequences

- How each CLI exposes events, usage, cancellation and starting without project instructions is checked
  first (phase 0).
