---
id: feature-knowledge
type: feature
status: active
domains: []
paths:
  - "domain/knowledge/**"
  - "adapters/project/git/**"
summary: How the documents of a stage are chosen, checked and decided as in Jig, what the program does in the agent's place, and where Reel differs.
reviewed_at: 2026-12-24
---
# Which knowledge a stage is given, and how it is decided

## What

`domain/knowledge` ports Jig 1.4.0: it chooses the documents of a stage (`jig context resolve --catalog`), judges them
(`jig knowledge check`) and decides about them (`proposed`, `accept`, `reject`, `supersede`, `reviewed`). The names, the
order, the reasons and the refusals are Jig's. The format is Jig's too, so Jig must accept every file these decisions write.

A stage is given whole the glossary, the architecture, the rules and each document it is required to read. Then come the
documents on offer, and the other documents in force with their paths. The journal event `knowledge.given` names the stage,
the files and the domains the choice went by, then the hash, the path and the reason of each document given whole. It is
written before the agent starts.

## Why

In Jig the agent names the files, runs `resolve` again when it reaches another one, and says what it has read. A stage
agent has no such command, so the program does these steps:

- The files are those of the change a stage is given. When there is none yet, and for a stage that writes the change, they
  are also the paths that the brief, the specification, the discovery, the design and the plan name.
- The list of other documents stands for the second `resolve`: the agent reads from the tree what matches a file it reaches.
- `knowledge.given` stands for Jig's `acknowledge` and `guard`. It is in Reel's journal, not in Jig's files
  (adr-20261221-jig-files-are-the-truth-reel-keeps-the-rest). The gate of `ready` reads it
  (adr-20261224-work-is-ready-when-its-knowledge-was-given), so a line is written and compared by one function, `givenLine`,
  and events already written have to stay readable.

The stages that are to check them, `analyze`, `discover`, `plan` and `implement`, are also told what reviews of other
tasks found in their files (`domain/nodes/past.go`), chosen as Jig chooses its `finding:` lines: P0 to P2, not dismissed,
up to 90 days old, worst and newest first, with limits for a file and for a request. They come from Reel's ledger and
from the `findings` files of the task folders, a finding in both as its file says it, and `knowledge.given` names them.

## Constraints

- Everything is read from the run's base commit, but the task's `domains` are read from `state` before each attempt, as
  Jig reads them. So the event, not the commit, says what an attempt was given.
- `Resolve` reads front matter as YAML and falls back to Jig's line reader when YAML refuses it. The check and the decisions
  use the line reader alone. YAML lives in the adapter, because the domain imports only the standard library.
- Knowledge that Jig refuses to resolve ends the attempt as a configuration failure before the agent starts, and so suspends
  the autopilot of the project: the next task would read the same documents. At the gate of `ready` it only makes the run wait.
- A text that Reel builds for a request names no Jig command and gives no order to change a document. Refusals keep Jig's
  words, because only a person reads them.
- A decision judges its whole batch first and returns all changed files at once. It writes nothing itself.
- `Check` accepts the stage names of Jig only, although a project's process may add its own: Jig has to read the file.
- The tests compare with the Jig of this repository, so they need Node, and an upgrade of Jig may turn them red.
  Then the port follows Jig, or the difference is written here.

## Differences from Jig that are not a step taken over from the agent

- A project with no knowledge document at all runs its stages without knowledge. With some, a missing global document
  is refused, as in Jig.
- A link inside `.ai/knowledge` stops the stage; Jig skips it silently. A source below a linked folder is not found.
- An edit changes one line and keeps its comment and line ending (feature-jigformat). Of a repeated field the first is
  changed and the others stay. A value that cannot be written is refused in the words of the decision.
- The words of a YAML fault are those of the Go library. A few rare forms are refused by one library and read by the other.

## Known limits

- Topics and ids can be selected by, but nothing in Reel names them yet.
- `Check` and the decisions have no caller yet: the page of proposals and the consolidation stage come later.
- A path with a blank in it is not found in a brief or a specification.
