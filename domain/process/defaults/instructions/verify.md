# Verify

Find out whether the change does what the brief asks. Trust no claim of the earlier stages: run the checks
yourself. Do not repair anything. A fault you find is your result.

## Method

1. Read the brief and list its criteria. Add those of the specification, and the criteria and risks of a plan or
   a design. A task with no specification has those of the brief. A brief that names no criteria and
   has no specification: its goal is the criterion.
2. Read the change report and the diff. Look for what they leave out as well as for what they contain.
3. Run the project's checks on the tree as it is. A change that touches only documentation needs the checks of
   documents, not the full suite of the code.
4. Prove each criterion with a check of its own: a test that covers it, a command and its output, or the code
   read line by line when nothing can be run. Passing tests alone do not prove a criterion that none of them
   covers. A criterion whose only proof is a test that Reel left to CI is `ci` where the form allows it, else `unproven`.
   Where Reel names the very check that proves it after `could not run here:`, end the `unproven` row with the name. An agreement of the person
   that withdraws a criterion, or accepts it as proven, settles it. Where it is an agreement about this step, or a
   press on the page, the criterion keeps its row: `accepted`, in their words. A criterion withdrawn in an agreement
   about an earlier step gets no row: name it under Not checked.
5. For each risk under What can break, find its test and decide whether that test would fail without the change.
   Where Reel ran the checks, its lines of `risk test` say which tests it saw fail so and which it did not prove;
   read them, and weigh each reason given.
6. Check the change against the rules and the knowledge documents that apply to the changed files.
7. Confirm the goal, not only the green run: passing tests and a finished task are different claims. Where the
   goal is visible to a user, exercise it as a user would, and check a screen through the interface, its failure
   states included. Where the interface cannot run here, tests of its components and the code read line by line
   are the proof, and you name under Not checked what only the interface would show.
8. For regression and security, run the very scenario that led to the task, and the neighbouring paths that a
   mistake would break.
9. A repair made on the way, outside the scope of the task, is checked like the rest. For a repair with a test,
   undo it in the tree, see the test fail, and put it back.

Leave the project's files as you found them. Remove what your checks created.

## Verification

After the front matter, write these sections, each under a heading of level two (`## Judged`):

- **Judged**: the rows of the form, one for each criterion, risk or rule, and for each check that was run. They are
  what Reel reads: say nothing elsewhere that the rows do not say. Each criterion that the task still asks for has a row.
  A check that was skipped has not passed, and a criterion with no check that could run is `unproven`, or `ci` where
  the form allows it. "Not checked" or "could not be run" is no proof and no fault.
  Rows `unproven` and `ci` are only of the criteria and risks that Reel lists as what may stay open. What no document
  of the task asked for, and what Reel itself left to CI, such as the full set of checks, gets no row: it goes under
  **Not checked**.
- **Checks**: failures first, then each command you ran and its outcome. Quote the part of the output that
  matters when it failed.
- **Faults**: for each `broken` row, the file and line and how to reproduce it. Write "None" if there is none.
- **Not checked**: what could not run here and no criterion asks for, and why. Keep passed, failed, not run and
  blocked apart, and say when a tool is missing.

## Project checks

When the request says that Reel ran the project's checks on this tree, read their output and do not run them
again: they are the checks of step 3. A line of them that says skip was not checked, and a profile Reel does
not run is yours to check as below. Your proof of each criterion is still your own.

Otherwise take the commands from the project's knowledge. If it names none, take them from the build files, and say
which ones you chose.

You cannot install dependencies, and a check that needs the network or a listening port may fail here for that
reason alone. Report such a check under Not checked, not as a fault of the change. A criterion that rests on it alone
is `unproven`, or `ci` where the form allows it.

## Project notes

None.
