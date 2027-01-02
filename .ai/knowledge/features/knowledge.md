---
id: feature-knowledge
type: feature
status: active
domains: []
paths:
  - "domain/knowledge/**"
  - "adapters/project/git/**"
summary: How the documents of a stage are chosen, checked and decided as in Jig, what the program does in the agent's place, and where Reel differs.
reviewed_at: 2027-01-02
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
  use the line reader alone, but for a link: `Decide` compares both readings of it. YAML lives in the adapter, because the domain imports only the standard library.
- Knowledge that Jig refuses to resolve ends the attempt as a configuration failure before the agent starts, and so suspends
  the autopilot of the project: the next task would read the same documents. At the gate of `ready` it only makes the run wait.
- A text that Reel builds for a request names no Jig command, and gives no order to change a document but to a stage
  that writes knowledge. The refusals of the decisions keep Jig's words; those a consolidation gets name no command.
- A decision judges its whole batch first and returns all changed files at once. It writes nothing itself.
- `Check` accepts the stage names of Jig only, although a project's process may add its own: Jig has to read the file.
- The tests compare with the copy of Jig in `domain/jigformat/jigtest`, so they need Node, and a newer copy may turn them red.
  Then the port follows Jig, or the difference is written here.

## What consolidation wrote

A stage that writes knowledge (`Stage.Settles`) is judged by the program before its result is published, on what would
be sent: the change with the stage's `.ai/knowledge/`, put together in a repository of Reel's own. `Settle` marks each
changed document `reviewed_at`, writes a replacement named in the report or in `supersedes`, and refuses what only a
person may change. A refusal is a failed attempt whose reasons the next one is told; the limits of attempts and of the
same refusal end it. The artifact `knowledge` holds the finished patch, and it is what is sent. The same documents are
written into the run's tree, since the gate of a sending holds the tree to what is sent
(adr-20261224-the-projects-scripts-guard-three-gates), and a manual run's checkout is taken back with them. Where one of
those files is no longer the one judged, or is reached through a link, none is written, and the first line of
`knowledge.settled` says so. The stage is also told the lines of `jig knowledge paths`.

What is left after a person leaves documents out is judged by the same `Settle`, against the same base. `Unrelated` names the documents the page marks
"Not for this change": only `paths`, and the day of the review, was changed, and no glob that came or went matches a file of the change outside the knowledge.
It is a hint, measured on this repository alone, so nothing may be left out by it without the person's press
(adr-20270101-a-person-leaves-a-document-out-and-sends-other-work-back).

Where it differs from Jig:

- Only a failure the run's base did not have sends the stage back; Jig shows every one.
- A `status` the agent changed is refused, since Jig's commands change it and a stage has none. The fields are held
  against the run's base, so a change of them by implementation is judged the same way. A person can still make it.
- A decision is replaced only by a document the run's base did not have; Jig lets an older one replace it.
- A replacement by a proposal is no refusal: it is a line for the person, since no agent may accept the proposal.
- A P2 or P3 is closed by a line of the report that names a document the stage changed, with no new reading: Reel does
  not ask whether the receipt is still current, and Jig may call it stale (feature-reel-run, Known limits). A P0 or P1
  is not closed so.
- An edit of a linked source is refused at consolidation; Jig lets it go with a person's yes afterwards. An edit in the
  change itself is named in the pull request.
- A decision in force, a stub in force or a proposal may not be removed or given another id, or the rules above could
  be passed by; and a global document that went missing sends the stage back, or the next run would suspend the
  autopilot.
- A new document that links a source has to be a proposal. The link of one that stood is a person's to change, but for
  a file the change took away, which the stage may follow to where it went.
- The scripts of `hooks.consolidate` run before Reel has written its fields; in Jig they run after.
- `paths add` and `remove`, `new`, `adr-convention` and `stale` are not ported: the agent writes, the check judges.

## How a person's decisions are sent

A person decides on a page (feature-knowledge-page). `Decide` judges a set of accept, reject and reviewed on one commit and gives the finished files; `domain/lead` sends them as one pull
request (adr-20261224-decisions-on-knowledge-travel-as-the-teams-file-does). `Shown` names what a person saw of a document: its bytes and
the hash of the file it links. `Broken` holds a set back for what it would break in documents in force; what was broken before does not
count, but a document that comes into force by the set has to be whole. So a proposal another proposal requires can be rejected, and a
document that one in force requires cannot.

Where it differs from Jig's `decide`: each send is a pull request of its own; the document and its source are compared, not the revision
of the whole project; `reviewed` is taken only for a link in force whose file changed or was never approved; a link that YAML and the line reader read differently is not approved; and the program runs the
check, where a skill told the agent to.

An edit of a document in force is the verdict `edit` and goes the same road, alone (adr-20270102-a-person-edits-knowledge-in-force-on-its-page). `Editable`
says why a document takes none, `Head` is the one place that parts its front matter from its text, and `Name` is what a document is called where it may have no id.
Jig has no such command: there a person changes the file.

## Differences from Jig that are not a step taken over from the agent

- A project with no knowledge document at all runs its stages without knowledge. With some, a missing global document
  is refused, as in Jig.
- A link inside `.ai/knowledge` stops the stage; Jig skips it silently. A source below a linked folder is not found.
- An edit changes one line and keeps its comment and line ending (feature-jigformat). Of a repeated field the first is
  changed and the others stay. A value that cannot be written is refused in the words of the decision.
- The words of a YAML fault are those of the Go library. A few rare forms are refused by one library and read by the other.

## Known limits

- Topics and ids can be selected by, but nothing in Reel names them yet.
- When the forge does not answer, `ReadKnowledge` gives the default branch as the person's checkout has it, which may be older than Reel's
  copy or hold commits that were not pushed. It is marked `Stale`, and nothing is sent from it.
- A run that changed no file under `.ai/knowledge/` is judged too, and may be refused for what the change left there.
- A path with a blank in it is not found in a brief or a specification.
