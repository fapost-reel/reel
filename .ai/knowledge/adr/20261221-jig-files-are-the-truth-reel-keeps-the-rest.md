---
id: adr-20261221-jig-files-are-the-truth-reel-keeps-the-rest
type: adr
status: accepted
date: 2026-12-21
domains: []
paths:
  - "domain/jigformat/**"
  - "adapters/store/**"
summary: Jig's files stay the truth for what Jig knows; Reel's SQLite holds the rest by id; lossless round trip; a versioned format owned by Jig; no reading jig.db.
reviewed_at: 2026-12-24
---
# Knowledge, specs, tasks and the queue stay in Jig's files; everything Jig does not know lives in Reel's database by id

## Context

A successor that keeps a project's documentation must read and write Jig's files, while needing far more
data than Jig records (nodes, forks, attempts, the journal, metrics, experiments). Writing that into Jig's
files would bind Reel to Jig's format and fill the files with what Jig never reads. Source: spec `reel` (`.ai/specs/reel/`), decided with the owner 2026-12-19..21.

## Decision

- Files in Jig's format are the truth for what Jig understands: `.ai/knowledge/`, `.ai/specs/`, task
  folders, the queue.
- Reel's database (SQLite) holds everything else, keyed by the id of a task or a document. A fact is owned
  by one side only: a status the files define is indexed by Reel, never owned twice; Reel's own execution,
  evaluation and acceptance statuses are separate facts.
- Reel never removes or rewrites a field it does not understand; reading and writing is a lossless round
  trip.
- The format is described by a versioned document with sample files, owned by Jig; Reel tests against the
  samples and refuses a project whose format major version it does not know.
- Reel does not read Jig's own database (`.ai/runtime/jig.db`) and does not depend on Jig's metric history.
- The ledger of the findings of a run is Reel's fact, and the task's `findings` and `receipt` files mirror it for Jig.
  What somebody else wrote there, or changed through Jig, Reel leaves as it is (feature-reel-run).

## Alternatives

- Reel's data in Jig's files (front matter or sidecars) — rejected: binds Reel to Jig's format and fills
  files Jig does not read.
- Reading `jig.db` to observe Jig's tasks — rejected: its schema would become a contract between products.
- A format owned by Reel — rejected: Jig is first and has users; Reel is the successor.

## Consequences

- A git checkout restores documentation but not Reel's run history; Reel's database needs an export.
- After an external change of a file, Reel re-indexes and never overwrites the change silently.
