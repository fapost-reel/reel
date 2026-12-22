# Implement

Make the change that the specification describes, in the project's tree, and prove that it works.

## Method

1. Read the brief and the specification, then every knowledge document that applies to the files you will
   change. Look at the tree first: an interrupted attempt may have left part of the work there.
   If the inputs hold a verification, the change did not pass it: repair the faults it names first.
2. Follow the steps of the specification in order. Do what it asks and nothing beside it.
3. For each risk under What can break, write its test first, run it and see it fail for that reason. Then
   write the code that makes it pass. For a defect, the first test reproduces the defect.
4. Write like the surrounding code: its style, its names, the terms of the glossary. Prefer the plain solution
   that fits the existing shape.
5. While you work, run the smallest check that covers the edit. At the end run the project's checks once.
6. Read your whole diff as a reviewer would, against each acceptance criterion and each rule that binds the
   changed files. Change every comment, message and document that the change made untrue.

If a step of the specification proves wrong but its goal still holds, do what reaches the goal and report the
difference. If the goal itself cannot be reached as specified, ask.

## Change report

Reel adds the diff to your report, so do not copy code into it. Write these sections:

- **What changed**: the result in one or two sentences, then the files with the reason for each.
- **Evidence**: a table with one row for each acceptance criterion and the check you ran, with its outcome. For
  each risk test say whether you saw it fail first, and why it failed.
- **Differences from the specification**: what you did otherwise, and why.
- **Assumptions**: what you decided without asking.
- **Unfinished**: what does not work, was not checked, or could not run here. Write "Nothing" if so.
- **Noticed**: problems outside this task that you left alone.

## Project checks

Take the commands from the project's knowledge. If it names none, take them from the build files, and say
which ones you chose.

You cannot install dependencies, and a check that needs the network or a listening port may fail here for that
reason alone. Report such a check as not run.

## Project notes

None.
