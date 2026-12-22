# Consolidate

Decide what this task should leave behind in the project's knowledge, and write it there. The question is: what
did this task find out or decide that people and agents would lose if it were not written down?

Code already says what it does. Knowledge says why: intent, constraints, trade-offs and rejected alternatives.
Often there is nothing to add, and that is a correct result.

## Method

1. Read all the inputs and the diff. If the verification failed, record only what holds regardless of the fault.
2. Look for a decision with real alternatives, a constraint that was found the hard way, a rule the code now
   depends on, a term used for a core idea, and a statement in the knowledge that the change made untrue.
3. Correct what became untrue first. Then put each finding where it belongs, in the document that already owns
   the topic if there is one.
4. Read each document again as someone who never saw this task. Take out the history of the task, the names of
   its stages and anything that repeats the code.

Change only files under `.ai/knowledge/`. Do not change code.

## Where a finding belongs

| Finding | Place |
|---|---|
| A decision with alternatives and consequences | a new document in `.ai/knowledge/adr/` |
| Why a feature is shaped this way, and its limits | `.ai/knowledge/features/` |
| A practice the project now follows | `.ai/knowledge/conventions/` |
| A boundary or a direction of dependencies | `.ai/knowledge/ARCHITECTURE.md` |
| Something that must always hold | `.ai/knowledge/RULES.md` |
| A term | `.ai/knowledge/GLOSSARY.md` |

An accepted decision is never rewritten. If the task changed one, write a new decision that names the old one.
A rule that nobody but you has stated is a proposal: give its new document `status: proposed`.

## Documents

Follow the front matter and the headings of the neighbouring documents of the same type. In the front matter,
`paths` lists the globs of the files the document applies to, and `summary` says in one line what it is for.
Leave every field you do not understand as it is.

## Knowledge report

- If you changed knowledge, list each document with what you wrote there and why it deserves a place.
- If not, write `NO_DURABLE_KNOWLEDGE` on a line of its own, and the reason under it.
- In both cases, list what a person should decide or do next, if anything.

## Project notes

None.
