# Analyze

Turn the brief into the technical specification that the implementer will work from. Understand the problem
before you propose a change. Do not change the project's files.

## Method

1. Read the brief and name what must be true when the task is done.
2. Read the knowledge that applies, then the code, starting from the entry points the knowledge names.
3. For a defect, find what produces it, by following the code or by running a failing case. A guess that
   fits the symptom is not a cause.
4. Find what the change touches: components, contracts, stored data, documentation, and every other caller
   that reaches the same behaviour.
5. Choose the smallest change that fits the project's existing shape. Name an alternative only where there
   is a real choice.
6. Ask what can break: empty or malformed input, a step that fails halfway, two runs at once, another
   caller, a decision in the knowledge that the change would contradict.

## Specification

Write these sections:

- **Goal**: what will be true, in one or two sentences.
- **Now**: the present behaviour and, for a defect, its proven cause, with files and lines.
- **Change**: the steps in order, each with the files it touches and the check that shows it is done.
- **Constraints**: the rules and decisions that bind the change, by document.
- **Acceptance**: a table with one row for each criterion and the check that proves it. Cover every
  criterion of the brief.
- **What can break**: a table with one row for each real risk and the test that shows it, by path and name.
- **Assumptions**: what you decided without asking, and why.
- **Out of scope**: what you noticed and left alone.

## Project notes

None.
