---
id: adr-20261224-the-gate-of-a-critical-task-holds-three-texts
type: adr
status: accepted
date: 2026-12-24
domains: []
paths:
  - "domain/nodes/**"
  - "domain/process/**"
  - "domain/artifacts/**"
  - "domain/jigformat/**"
  - "adapters/tasks/**"
  - "adapters/delivery/laravel/handlers/runs/**"
summary: At T4 one yes covers the specification, the alternatives and the design; a remark names the text to write again; Reel's own T4 never costs a project its other classes.
reviewed_at: 2026-12-24
---
# The gate of a critical task holds three texts

## Context

At T4 Jig writes down what must be true and which ways there are before it designs, and one approval covers `spec.md`,
`alternatives.md` and `design.md`: its hash is taken of all three. An agent decided there which of them an answer of the person
changes. Reel had a gate of one text (adr-20261224-a-design-waits-for-a-yes-to-the-text-that-was-shown) and no route for T4.
Approved by the agent of an unattended run (`port-t4-route`, 2026-12-24). The owner read a summary of its main choices the
same day, not the whole design, and agreed to finish and merge it.

## Decision

- **Reel's T4 route is Jig's**: discover, specify, alternatives, design, plan-check, implement, two independent readers, verify,
  consolidate, ship. No depth takes a stage away. A route of T4 that lacks one of the three texts before its first change, or whose
  change does not read the design, is not started, and the page says why.
- **One yes covers the specification, the alternatives and the design with the report of its check.** It names one digest of all
  three. Any new text of them brings the gate back.
- **A remark names the text it is about**, the design unless the person says otherwise. That text and those after it are written
  again, each with the answers and its own last version; the design settles the findings of its check again.
- **The three are kept as one JSON record.** The gate of T3, and of a T4 route that writes no alternatives, keeps the bytes of the
  design alone, so the digests of runs begun before stay true.
- **Jig's three files are a copy.** A file of these names that Reel did not show is not written over, and then none is.
- **A T4 task is closed only with a receipt of its review that pins the three texts as they are**, whatever `route_evidence` says.
- **Reel's own T4 never costs a project its other classes.** What T4 reads more than other classes stands in the code
  (`ofT4`), not in the default file. Where a project's stages do not fit Reel's T4, the project has no T4. Where none of its routes from
  T0 to T3 ships, Reel's T4 does not either: one route that ships has the forge asked for every task without a class. A
  project's own stage `specify` or `alternatives` that gives an output and no inputs reads nothing in the project's routes.
  A T4 route the project wrote is taken as written, and refused as anything of its file is.
- **On the page the decision stands after the texts**, and one line at the bottom leads to it. Digits choose an option only while the
  focus is in the decision, for it may be out of sight.

It changes, and leaves the rest standing: of adr-20261224-a-design-waits-for-a-yes-to-the-text-that-was-shown, that the shown text is
the design alone, that an answer goes to the design, and that the copy in Jig's files is `design.md` alone; of
adr-20261224-reel-runs-the-projects-checks-itself, that a T4 stays open after its merge; of
adr-20261224-the-agent-judges-the-class-and-writes-the-criteria, that a task judged T4 stops there.

## Alternatives

- One text glued of three — rejected: its content could forge the border between them, and Jig needs three files.
- Three approvals — rejected: Jig approves all at once, and a part of a yes is a new state.
- Tabs for the texts — rejected: a text nobody opened would be approved.
- Always starting again from the specification — rejected: two stages more to choose another way.
- Checking the default file with a project's stages as before and refusing the whole file — rejected: three reviews found
  project files that worked before T4 came and stopped working whole.

## Consequences

- The autopilot takes T4 tasks from the queue. Without stops Reel approves the three texts itself, recorded as Reel's, and at the
  level merge it merges, as Jig does.
- A run raised from T3 writes its three texts again. Its first stage reads the earlier design and the person's answers beside
  its inputs. Its readers see the findings of the run before, as in Jig, but not the reports.
- The pull request says when Reel gave the yes and when a review ran on the model of the implementation.
- An older Reel cannot read a T4 run that waits at its gate: such a run is cancelled before going back.
- A T4 route that a project wrote before, without one of the three texts, started then and no longer does.
- Whoever adds a stage to the default file for one class checks that a file of a project that builds without it still builds, with
  the same versions of its other routes and the same answer of `Ships`. A project that uses Reel's text of `specify` or
  `alternatives` in another route gets the new text, and so another version of that route, as with any change of a default text.
