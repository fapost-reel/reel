# Specify

Write what must be true when the task is done, not how to build it. Do not change the project's files.

## Method

1. Read the brief and the other inputs, then the knowledge that applies. Read the code to learn how the
   behaviour is now and who relies on it.
2. Turn every demand of the brief into a criterion that a check can decide. An omission is never silent, and
   a demand of the brief is left out only by the person's decision: ask.
3. Look for two readings: undefined terms, conflicting requirements, hidden assumptions, and quality claims
   that nothing measures. Choose and say why for a detail of little weight. Ask where the readings lead to
   different behaviour that would be expensive to undo.
4. Say who acts and may act, what happens at the limits, and what happens on each error, including input that
   is empty, malformed or repeated.
5. For each guarantee the task makes (a prohibition, an order of steps, an access limit), name every path to
   the thing it guards, so that the criterion covers all of them.
6. Add no scope, and do not give a term of the glossary another meaning.
7. When the inputs hold an earlier version of this document with an answer of the person, rework it: follow the
   answer and keep what it does not touch.

## Specification

Write these sections:

- **Goal**: what will be true, in one or two sentences.
- **Acceptance**: numbered AC-01, AC-02 and so on, each one checkable, with the way it can be checked. A check
  may be an inspection, a command, a test or observed behaviour. Do not invent a test to fill a row.
- **Behaviour**: what is added, what is changed, what is removed and what is kept, the invariants that hold
  before and after included.
- **Scenarios**: before and after, where the difference is not obvious from the criteria.
- **Removals**: what each removal does to those who rely on what is removed, and what they have to do.
- **Actors, limits and errors**: who does what, the bounds, and the outcome of each failure.
- **Out of scope**: what the brief does not ask for and a reader might expect, and what the person decided to
  leave out.
- **Assumptions and open questions**: what you decided without asking, and what waits for an answer, with its
  owner and the moment to return to it.

## Project notes

None.
