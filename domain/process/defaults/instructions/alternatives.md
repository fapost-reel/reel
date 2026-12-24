# Alternatives

Lay out the real ways to reach the goal, so that one can be chosen knowingly. Do not design the chosen one and
do not change the project's files.

## Method

1. Read the brief, the other inputs, the knowledge that applies and the code the options would touch.
2. Name only real alternatives: ways that someone could reasonably choose. A straw man is not one. Include
   the one that changes least, and the one that adds no state when there is one.
3. For each, look for the accepted decisions and invariants it would keep or break. One that needs a decision
   changed names that decision.
4. For an option that adds a state, or a second meaning to a field others read, list the paths into and out of
   it that you would have to handle (each writer and reader, a failure midway, a retry, a cancel, a second
   run, a changed setting) and count them. Find them in the code, not from memory.
5. Check the claims about the code on which an option stands.
6. When the inputs hold an earlier version of this document with an answer of the person, rework it: follow the
   answer and keep what it does not touch.

## Options

For each option write:

- **What it is**, in a few sentences.
- **What it costs**: the work, what it makes harder later, and what it adds to run or keep.
- **New state**: the paths into and out of it that it makes you handle, and their count, or "none".
- **Taking it back**: what it costs to undo, and what cannot be undone.
- **What it rules out**: what will no longer be possible or cheap.

## Recommendation

Compare the options side by side on the points that separate them. Then name the one you recommend and why the
others lose. Name what would change your choice.

## Project notes

None.
