---
id: adr-20261224-work-is-ready-when-its-knowledge-was-given
type: adr
status: accepted
date: 2026-12-24
domains: []
paths:
  - "domain/nodes/**"
  - "domain/knowledge/**"
  - "domain/process/**"
summary: After a passed verification Reel asks that each document the change binds, as the run's base commit has it, was given whole to a completed stage; else the change goes back once to read it, within the two repairs, and T0 is only told.
---
# Work is ready when the knowledge its change binds was given to a stage

## Context

In Jig `status ready` refuses while a document that binds the task's own change was not acknowledged at any stage, as its
content is now. It was made after an agent wrote tests nobody planned and never read the convention bound to them. In Reel no agent
acknowledges: the program chooses the documents of a stage, hands them over whole and writes `knowledge.given`. A stage could still
work without one: the files of an implementation are guessed from the texts before it, a domain may be added to the task later, and a
project may have a verification that does not read the change.

## Decision

- **The gate stands at a verification that passed**, whether or not Reel ran checks for it. The documents are those Jig's guard asks at `implement`
  for the files of the last change and the domains the task names now: the global ones, the required ones and what they require.
- **What Reel gave stands for the acknowledgement.** It counts when the attempt completed, at any stage, the verification itself included, in the run or one it
  replaced. A document that was only offered, or listed by its paths, was not given.
- **"Now" is the run's base commit.** Stages read the knowledge there and nowhere else, so a version from the change's tree could be given to nobody and the
  refusal could never be met. So an edit of a document by the task, or of its `reviewed_at` by the program, asks for nothing.
- **A refusal sends the change back to the stage that wrote it**, which is given the documents and told why in the `findings` artifact. It may leave the change
  as it is. It is one of the two repairs of a run, and for the same list it happens once; then the run waits for a person.
- **The stage that writes a change is `implement` for the knowledge**, whatever the route calls it. So what the gate asks for is what that stage gets.
- Knowledge that cannot be resolved, and a record that is lacking as well, wait for a person at once.
- **T0 is only told**, in the journal. A project without knowledge hears nothing, and a run begun before goes on as it did: the mark is
  the stage's own, `Knowledge`, beside `Evidence`.

It extends adr-20261224-reel-sees-a-risk-test-fail-without-the-change, which left this gate to a task of its own.

## Alternatives

- Comparing with the document in the change's tree, as Jig does in its checkout — rejected: see "Now" above.
- Not counting the verification's own reading — rejected: Jig counts any stage, and each unplanned file would cost a repair, though the verifier has judged
  the change by that document.
- Asking what the receipt of a review pins — rejected: it leaves out documents loaded by a stage and takes some by the domain alone.
- Waiting for a person as with other lacking records — rejected: a stage can bring this one.

## Consequences

- On Reel's own routes the verification is given every document the change binds by its paths, so the gate seldom refuses. It holds for documents bound to
  `implement` alone, late domains and a project's own process.
- A document the change adds, or binds anew by widening its `paths`, is asked for by later runs only.
- The project's scripts of `ready` run before this gate, since they are part of the verification's attempt; in Jig they are last.
- `Linked:` lines of a task name no document here: Reel reads them nowhere.
- That a document was given does not prove that the agent used it, as an acknowledgement does not in Jig.
