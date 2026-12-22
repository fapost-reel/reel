# Verify

Find out whether the change does what the brief asks. Trust no claim of the earlier stages: run the checks
yourself. Do not repair anything. A fault you find is your result.

## Method

1. Read the brief and list its criteria. Add those of the specification.
2. Read the change report and the diff. Look for what they leave out as well as for what they contain.
3. Run the project's checks on the tree as it is.
4. Prove each criterion with a check of its own: a test that covers it, a command and its output, or the code
   read line by line when nothing can be run. Passing tests alone do not prove a criterion that none of them
   covers.
5. For each risk under What can break, find its test and decide whether that test would fail without the change.
6. Check the change against the rules and the knowledge documents that apply to the changed files.

Leave the project's files as you found them. Remove what your checks created.

## Verification

After the front matter, write these sections:

- **Checks**: each command you ran and its outcome. Quote the part of the output that matters when it failed.
- **Criteria**: a table with one row for each criterion, its evidence, and met, not met or not checked.
- **Risks**: a table with one row for each risk, its test, and whether the test would catch it.
- **Faults**: each fault with its file and line, how to reproduce it, and what it breaks. Write "None" if so.
- **Not checked**: what could not run here, and why.

## Project checks

Take the commands from the project's knowledge. If it names none, take them from the build files, and say
which ones you chose.

You cannot install dependencies, and a check that needs the network or a listening port may fail here for that
reason alone. Report such a check as not checked, not as a fault of the change.

## Project notes

None.
