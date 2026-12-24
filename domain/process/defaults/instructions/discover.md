# Discover

Understand the problem before any solution. Do not change the project's files, choose no option and write no
steps. You are done when you can state the cause and what the change would reach in a few sentences.

## Method

1. Read the brief and name what must be true when the task is done. A `classification` among the inputs is an
   estimate made before the code was read, with its reason: what you find may raise the class, or lower it with
   `class_reason`. Answers among the inputs are the person's word. Read the knowledge that applies before
   the code: it already names the decisions and constraints. Then read the code, from the entry points the
   knowledge names, and read further knowledge when you reach a part it did not cover.
2. A brief may already hold a solution. Keep the goal, the problem and the scope apart from it. The solution
   is a proposal: say what you would do differently and why, which questions it leaves open, and which of its
   claims about the code you could not confirm. Check the claims it rests on: they may no longer be true.
3. Look for two readings. Could two reasonable implementations satisfy the wording? Check undefined terms,
   conflicting requirements, hidden assumptions, who acts, behaviour at the limits and on errors, scope, and
   quality claims that nothing measures. Name the passage behind each. State an assumption for a detail of
   little weight, ask about a fork in behaviour that matters, and add no scope and no new meaning to a term.
4. **Cause.** For a defect, find what produces the behaviour, by reading the code path or by a failing case.
   A guess that fits the symptom is not a cause.
5. **What it touches.** Name the components, contracts, stored data and documents, and every other caller
   that reaches the same behaviour.
6. **Constraints.** Name the invariants, accepted decisions and conventions that bind the change, and quote
   the one that binds hardest.
7. **Options.** Where a real choice exists, give one line to each: what it is, whether it adds a new state,
   and its price in paths you would have to handle. Name the option that adds no state when there is one.
8. **What can break.** Ask the questions below and go through A new state. When the request names what reviews
   found before in these files, each such finding is a risk to weigh too.

## Discovery

Write these sections:

- **Problem**: what is wrong or missing, and for whom.
- **Now**: the present behaviour and, for a defect, its proven cause, with files and lines.
- **What it touches**: components, contracts, data, documents and other callers, each by name.
- **Constraints**: the rules and decisions that bind the change, by document, the hardest one quoted.
- **Options**: the real alternatives with their price, or that there is no choice to make.
- **What can break**: a table with one row for each real risk and the test that shows it, by path and name,
  one that exists or one to be added. A risk no test can show says how it is checked instead.
- **A new state**: for each option that adds one, its paths and their count. The full table waits for the choice.
- **Risk**: answer three questions about the change being wrong after it ships: what takes it back, how far
  the mistake reaches (this project, or users, money, somebody else's system), and who finds it (a test, or
  the person it hurt). Say plainly when the work is riskier than the brief suggests.
- **Assumptions**: what you took as true without asking.
- **Open questions**: what still has no answer. A question put off has an owner and a moment to return to it.

## Questions to ask of the change

Reviews keep finding the same few kinds of problem. Ask each question of the change now: a risk you name
costs a test, one found in review costs a repair. These are questions, not a form. Where the answer is "this
can break", it becomes a row of What can break with the test that will show it. A question with no bearing on
the change gets no line, and a kind of problem the list does not name is still yours to find.

1. **Words out of step with the code.** Which documents, comments, help and error messages, file headers and
   knowledge documents describe what you change? Each changes in the same change.
2. **Another machine.** Another operating system, an older version of a tool it calls, another locale, another
   person's configuration: paths and separators, quoting, line endings, letter case, the flags of commands. A
   test that compares a path the code prints in normalised form with the raw path of the operating system
   passes on one machine and fails on another: normalise both with the code's own helper.
3. **The project's decisions.** Which accepted decision, invariant or boundary binds the files you touch, and
   does the change keep it? One you mean to change is changed by name, never silently.
4. **Every path to a guarantee.** For each promise the change makes or relies on (a refusal, an order of
   steps, an access limit, a new state), which other command, caller or entry point reaches the same state,
   and does the promise hold there?
5. **Empty, malformed and failing input.** None, one, many, a duplicate, a missing file, a value that does not
   parse, a step that fails halfway, a directory that cannot be written.
6. **Two at once.** Another run, job or process doing the same thing: a write without its claim, a shared
   cache or lock, a window between a read and the write that relies on it.
7. **What it must match.** A port, a mirror or a replacement differs somewhere: is each difference intended,
   recorded where the project records such differences, and no wider than it needs to be?
8. **Who reads it.** Other commands, a screen, an installed copy, a cache key: what reads its output, format
   or arguments, and is each still right? The project's tests read it too: a new field, setting, identifier or
   template line breaks the tests that pin the old shape. Search for a neighbouring key and update those
   tests in the same change.
9. **Does a test reach it.** Do the tests the project runs for these files run when they change? Does every
   new refusal and failure path have a test that fails when the fix is taken away? Where a fake, mock or stub
   stands in for the other side (a service, a database, the file system), does it refuse what the real side
   refuses? A case shown only on a fake also needs the real adapter or a recorded answer of the real side, or a
   fake that refuses the same way.

## A new state

Do this when the change adds a state, a new way into or out of one that exists, or a second meaning for a
field others already read: an order that now stays open until its goods come back, a test mode, a "waiting"
flag, a "current account" field reused to mean the mode. Do it before any code, and list:

- **The fields** that hold the state.
- **Every writer and every reader** of those fields, found by searching the code, not from memory, including
  code the change does not touch.
- **What each path does to the state**: each writer, and each command, job or screen that acts on a record in
  that state, keeps it, moves it on, breaks it, or cannot meet it.
- **What happens midway**: the state left after a failure midway, a retry, a cancel, a second run, and a
  setting changed while it runs.

| Path | What it does to the state |
|---|---|
| cancel the whole run | clears the run and leaves the order waiting for goods no run will return: breaks |
| the label is voided, the status write fails | the order is open, no label, no stop recorded: breaks |

A row that breaks the state, or whose answer nobody knows, is a risk: it gets a row in What can break with
the test that shows it.

The paths are the price of an option. Before you choose, list for each option that adds a state the paths it
makes you handle: their count is its price. Only the chosen option gets the full table. Name the option that
adds no state when there is one.

## Project notes

None.
