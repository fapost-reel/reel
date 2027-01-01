---
id: adr-20270101-a-person-leaves-a-document-out-and-sends-other-work-back
type: adr
status: accepted
date: 2027-01-01
domains: []
paths:
  - domain/nodes/leaveout.go
  - domain/knowledge/related.go
  - domain/artifacts/sent.go
  - adapters/runtime/ship/leaveout.go
  - adapters/runtime/ship/look.go
  - adapters/delivery/laravel/handlers/runs/send.go
  - adapters/delivery/laravel/resources/js/components/SendPreview.vue
summary: At the stop before ship a person sees the changed lines, leaves out a document the knowledge stage alone wrote, or sends the work back with their words; what is left is judged again and asked again.
reviewed_at: 2027-01-01
---
# A person leaves a document out by a press, and sends all other work back with their words

## Context

At the stop before ship a person saw the names of the files and not what was changed in them. The trial of REEL-47 showed what that costs: the stage that writes
knowledge had changed the `paths` of four decisions the task had nothing to do with, after the checks and the review. The page named them, and the only
ways out were to send them too, to cancel the run, or to open a conversation about a step. Approved by the owner, 2027-01-01.

## Decision

- **The changed lines of every file are shown at that stop**, read from the commit that would be sent, with known kinds of keys hidden. A binary file and one that is too long are
  said to be so, never cut in silence.
- **"Leave out" takes a document back to the base commit, and only a document that the knowledge stage alone wrote.** No check and no reader judged it with the change, so the
  work without it is still the work that was proven. What the verified change touched, code or document, is never left out by a press: without it
  another work would be sent. It goes back to its stage.
- **What is left is judged as the stage's own work was**: a decision that replaces another and the other one leave together or not at all, and a link to what is gone is a
  refusal. The documents are put back in the run's tree as well, since the project's scripts judge that tree and what is judged is what is sent
  (adr-20261224-the-projects-scripts-guard-three-gates). Where the project has scripts of `hooks.consolidate`, which judged the knowledge whole, nothing is left out.
- **The knowledge without the documents is a node of its own**, put together by Reel with no attempt, with the inputs of the node before it, which does not change. The run
  always asks again before it sends, whatever its level is by then.
- **What a person left out is told to every later stage**, and after it their later words, which may ask for the document after all. No record lifts it, since Reel would have to
  guess that from the words. What is told of it goes by what is really sent. The pull request's text names what was left out and takes nothing else of it from the agent's report:
  an item, a row or a part that names such a document goes whole. A minor finding that only such a document had settled is deferred again.
- **"Send back" has the stage of the change, or of the knowledge, run again with the person's words.** They are an agreement without a conversation and bind whom an agreement
  binds. The count of repairs begins anew.
- **A document is marked "Not for this change" only where nothing but its `paths`, and the day of its review, was changed, and no glob that came or went matches a file of the
  change.** The mark ticks it for leaving out; the press stays the person's.
- Both are refused to an agent, while a conversation is open or what it agreed waits, after ship began, for a release, and where the person's checkout
  stands on another commit.

It changes, and leaves the rest standing: of adr-20261222-reel-ships-the-work-itself, that what consolidation wrote under `.ai/knowledge/` is sent, but for what the person left out; of
adr-20261225-a-person-talks-about-a-step-and-the-stage-runs-again, that what goes on is a draft an agent wrote and a person confirmed: at this stop the person writes it themself.

## Alternatives

- Mark every file the analysis did not name — rejected after a measurement on 15 merged tasks: 341 of 747 files of code would be marked, and a mark on half of them says nothing.
- Mark every document whose `paths` match no file of the change — rejected: in 99 merged pull requests it marked 22 of 539, in every sixth or seventh of them, and all had been
  merged on purpose. The rule taken marks none of those 539 and all four of the trial.
- Leave the document out of the commit alone — rejected: the run's tree would hold what is not sent, and the scripts before ship would judge it.
- Have the agent take the document back — kept as "Send back", rejected as the only way: it costs a run of the stage, and it may change something else.
- Leave out a file of code — rejected: the checks passed with it.
- Let the words of "Send back" lift what was left out, where they name the document — built and taken out in review: "Leave a.md as it is" lifted it in the person's name, as
  adr-20261230-a-row-left-open-names-what-the-task-asked-and-a-press-accepts-it had found before.

## Consequences

- A document that is not for the change and whose text was changed is not marked. The person sees its lines and can leave it out all the same.
- After "Send back" to the code, the documents of the knowledge stage that stood in the tree become part of the change that is verified, and a press leaves them out no more.
- There is no button that brings a document back: its text stands in the knowledge artifact before, and the agent writes it again where the person's words ask for it.
- An item of the agent's report that speaks of a left out document without its name, its path or its id stays in the text. The person reads the text before it is sent and can edit it.
- A stage is given what a person said in the order they said it, agreements, presses and documents left out alike, so the later word holds.
- An older build does not know what was left out and could send it, so the empty migration `0043_leave_out` keeps it from the records.
- The mark was measured on one repository and has one real case. It is a hint, so a wrong one costs an untick.
