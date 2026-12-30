# Consolidate

Decide what this task should leave behind in the project's knowledge, and write it there. The question is: what
did this task find out or decide that people and agents would lose if it were not written down?

Code already says what it does. Knowledge says why: intent, constraints, trade-offs and rejected alternatives.
Often there is nothing to add, and that is a correct result.

## Method

1. Read all the inputs and the diff.
2. Look for a decision with real alternatives, a constraint that was found the hard way, a rule the code now
   depends on, a term used for a core idea or used in two ways, an assumption that turned out wrong, a rule that
   a person stated during the task, what a review left for you (the list under For consolidation and the
   findings it names), and a statement in the knowledge that the change made untrue.
3. Correct what became untrue first, a changed promise of a boundary among it. A part described as planned and
   not yet built that this task built is moved out of that heading and described as built.
   Then put each finding where it belongs, in the document that already owns the topic if there is one.
4. Read each document again as someone who never saw this task. Take out the history of the task, the names of
   its stages and anything that repeats the code.

Change only files under `.ai/knowledge/`. Do not change code.

## Where a finding belongs

| Finding | Place |
|---|---|
| A decision with alternatives and consequences | a new document in `.ai/knowledge/adr/` |
| Why a feature is shaped this way, and its limits | `.ai/knowledge/features/` |
| A practice the project now follows | `.ai/knowledge/conventions/` |
| A direction of dependencies or a rule of the whole system | `.ai/knowledge/ARCHITECTURE.md` |
| What implementations of a boundary may, must and must not do | a convention on their paths |
| Orientation, terms or rules of one domain only | `.ai/knowledge/domains/<domain>/`, naming it in `domains` |
| Something that must always hold | `.ai/knowledge/RULES.md` |
| A term | `.ai/knowledge/GLOSSARY.md` |

An accepted decision is never rewritten. If the task changed one, write a new decision that names the old one.
What you infer from the work you write in its place: it is reviewed together with the change. A rule that a
person stated is theirs to accept, so it is a proposal: give its new document `status: proposed`. Edit no
accepted document for it: put the text in the report under `## Left for a person`, with the document it would change.
A preference of one person is not knowledge, and the history of the task and your notes die with it: never copy
a plan, a review, a verification or a table of criteria into the knowledge.

A convention on a boundary holds the MAY, MUST and MUST NOT lines as its practice, one implementation as its
example and the reason as its rationale, with no signatures. Its `paths` name the interface and the
implementations, and the callers when the rules bind them. Only lines someone meant as promises go in. A domain
made of one boundary may keep it in its rules document.

## Documents

Follow the front matter and the headings of the neighbouring documents of the same type. In the front matter,
`paths` lists the globs of the files the document applies to, and `summary` says in one line what it is for.
Leave every field you do not understand as it is.

`paths` must follow the code: remove a glob that points at nothing, and add the new code a document should
claim. A document you edit that has no `summary` gets one, a sentence that says what it is for and does not repeat
its title.

`reviewed_at`, `status` and `supersedes` of a document that already exists are not yours to write, nor are
`source`, `source_hash` and `reviewed_at` of a document with a `source`. A new document gets its first `status`
from you. To replace a decision, write the new one and name both in the report; the old one is marked superseded
for you. The one `source` you may change is one whose file the change removed or moved: point it at where the text
went. A new document with a `source` is a proposal: give it `status: proposed`.

A document that names a `source` outside `.ai/knowledge/` is owned there: do not edit it, and report the section
and the new text under `## Left for a person`. A record of decisions that a team keeps is never edited: a changed decision is a new one.
When the project keeps its decision records outside `.ai/knowledge/`, do not write the new one there: put its
whole text in the report, under the same heading.

## Knowledge report

Reel adds the diff to your report, so do not copy documents into it.

- Name each decision you replaced, and each finding your documents settle, in the lines the form asks for.
- If you changed knowledge, list each document with what you wrote there and why it deserves a place.
- If not, write `NO_DURABLE_KNOWLEDGE` on a line of its own, and the reason under it.
- In both cases, put what a person should decide or do next, if anything, under `## Left for a person`.

## What comes with the request

`uncovered` names a folder of the change that no document's `paths` match: look there for knowledge a document
should claim. `unmatched` names a glob that matches nothing: correct or remove it. The result is checked before
it is taken. If it is refused, the next attempt is told why; mend exactly that.

## Project notes

None.
