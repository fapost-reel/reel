---
id: adr-20261221-reel-is-a-separate-successor-of-jig
type: adr
status: accepted
date: 2026-12-21
domains: []
paths:
  - "domain/jigformat/**"
summary: "Reel is an independent product, Jig's successor for engineers: no shared code, Jig's data format, attaching removes Jig's machinery and keeps the data."
---
# Reel is a separate product written from scratch, Jig's successor for engineers, sharing Jig's data format and no code

## Context

Jig runs inside an agent runtime: its process is prose the agent may skip, and what an agent did, what a
stage cost and how many review rounds it took are reconstructed from transcripts. Engineers who outgrow
it need the process run as code, visible and measurable. Jig is in maintenance (fixes and user pain
only). The owner wants a way to grow from Jig to Reel without losing a project's documentation, and
does not want Reel tied to Jig. Source: spec `reel` (`.ai/specs/reel/`), decided with the owner 2026-12-19..21.

## Decision

- Reel is an independent application with its own core. It shares no code with Jig or Jig UI; Jig UI
  stays Jig's alone.
- Reel is the way to grow for engineers Jig no longer serves; Jig stays standalone for everyone it serves.
  No forced migration.
- Jig's process ideas (risk classes, routes, a fresh reviewer, P0/P1 findings block, consolidation into
  knowledge) are reused as methodology, not as code.
- Attaching Reel to a project removes Jig's machinery (scripts, skills, hooks, the AGENTS.md section) by
  Jig's manifest `.ai/manifest`; data (knowledge, specs, tasks, queue) stays. A file a person edited is
  shown and asked about, never removed silently. Attaching is a commit. Jig and Reel never run on one
  project at the same time.
- Detaching leaves a valid Jig project: finished tasks are always in Jig's format; a task in progress is
  handed over only at a stage boundary, best effort.

## Alternatives

- A harness inside Jig or as a layer over Jig's TypeScript core — rejected: Jig's constraints (one task,
  one branch; the route in prose; checks reconstructed from transcripts) would leak into Reel as
  workarounds, and Jig's core would be pulled towards Reel's needs.
- Two fully independent products with no shared format — rejected: no way to grow from Jig without
  losing documentation.
- A `jig detach` command in Jig — rejected: Jig is frozen for new features; Reel removes Jig itself.
- Running both tools on one project — rejected: two owners of the same task files.

## Consequences

- Reel must provide, before attaching to a Jig project, what work in it needs: knowledge resolution,
  proposals and acceptance, the queue, every class's route with gates, specs and filing tasks.
- "attach → work → detach → `jig status` clean" is a required test in Reel's CI.
- Jig's format can still reach Reel; see adr-20261221-jig-files-are-the-truth-reel-keeps-the-rest.
