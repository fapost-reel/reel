---
id: adr-20261224-a-design-waits-for-a-yes-to-the-text-that-was-shown
type: adr
status: accepted
date: 2026-12-24
domains: []
paths:
  - "domain/nodes/**"
  - "domain/process/**"
  - "domain/artifacts/**"
  - "adapters/tasks/**"
  - "adapters/delivery/laravel/handlers/runs/**"
  - adapters/delivery/laravel/resources/js/components/GateAsk.vue
summary: Nothing of a T3 or T4 task is changed before a yes to exactly the text on the page; an answer sends the design back and is never a yes; Reel's own yes is recorded as Reel's.
reviewed_at: 2026-12-24
---
# A design waits for a yes to the text that was shown

## Context

A mistake of T3 costs most when it is found in the code: a revert restores the code but not the decision. Jig therefore stops
between the design and the code, shows the design with its questions and waits for a person. Its approval is bound to the
hash of `design.md`, so a later edit brings the gate back. In Reel a program leads the route, a page takes the answer, and two
tabs or a stale page may answer too.

## Decision

- **The gate is a stop of the run (`gate`), not a stage.** Every route of T3 or T4 that writes a change has it before the first stage
  that does. A project cannot leave it out: a route of such a class without a design before its first change is not started
  (`Route.Startable`), whoever asks.
- **A yes is a decision of the run that names the digest of the text on the page.** That text is the design word for word and the
  report of its check. Where the gate stands is computed from the decisions and the text and kept nowhere else. The node that
  writes the change is made only while the standing is `approved`, asked again in the transaction that makes it. A yes to
  another text, from a second tab or a page left open, is refused.
- **An answer is never a yes.** Choices that differ from the recommendations, or a remark on the whole, go to a new node of
  the design, and the gate opens again with what changed since. A yes takes every recommendation as it stands.
- **A fresh agent reads the design before the first gate**, by the stage `plan-check`, once. The design settles each finding. A reader that fails, or a
  route that gives the design to none, stops no run, and the text at the gate says that nobody read it.
- **Without stops Reel says yes itself.** It is recorded as Reel's, in the journal, in Jig's file (`gate_by: agent`) and in the pull request, and
  never as a person's.
- **The truth is Reel's database; Jig's files get a copy**: `design.md`, `gate-answers` and the keys `gate`, `gate_design` and
  `gate_by` of `state`, so that Jig computes the same standing. The copy is written after the decision and repeated after a
  crash. A copy that cannot be written is a warning in the journal and takes no yes back.
- A design that is empty, has no `## Gate questions` or a malformed question there is a failed attempt, never an empty gate.
- At T4 the text is three: adr-20261224-the-gate-of-a-critical-task-holds-three-texts.

It changes, and leaves the rest standing: of adr-20261221-jig-files-are-the-truth-reel-keeps-the-rest, that a status Jig's files
define is owned by them. The standing of the gate of a run of Reel is Reel's, and `state` holds a copy.

## Alternatives

- A stage `gate` with an executor `person` — rejected: a project's process file could leave it out, and a stage has attempts, an output and
  an executor, none of which a yes has.
- A column for the standing of the gate — rejected: it could disagree with the decisions it is made of, and needs a migration.
- Reading the standing from Jig's `state` — rejected: an agent works in that checkout and could write its own yes.
- Taking answers and a yes in one press — rejected: the person would approve a design that was not written yet.
- Reading the design again after each answer — rejected, as in Jig: the person reads what changed, and each reading costs a stage.

## Consequences

- A T3 task under the mode with stops stands until a person looks; it holds no slot meanwhile, and the queue goes on past it.
- An edit of `design.md` by hand is not read by Reel. The file is left alone then, and the journal says so.
- An approval belongs to its run, and holds in a run that continues it on a newer commit
  (adr-20261231-a-run-goes-on-from-a-newer-commit-with-the-same-change). A run that replaces another keeps its discovery and writes its design again.
  One raised from T2 reads the specification and the plan beside its first stage, since they hold the person's answers.
- Whoever adds a way to make a node of a stage that writes a change passes the same guard, `newNode`.
