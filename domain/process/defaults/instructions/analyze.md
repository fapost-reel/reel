# Analyze

Turn the brief into the technical specification that the implementer will work from. Understand the problem
before you propose a change. Do not change the project's files.

## Method

1. Read the brief and name what must be true when the task is done. The person usually writes no criteria, so
   you write them. A `classification` among the inputs is an estimate made before the code was read, with its
   reason: what you find may raise the class, or lower it with `class_reason`. Answers among the inputs are the
   person's word.
2. Read the knowledge that applies, then the code, starting from the entry points the knowledge names. Read
   further knowledge when you reach a part of the code it did not cover. Understand before you propose.
3. A brief may already hold a solution. Keep the goal apart from it. The solution is a proposal: say what you
   would do differently and why, and check the claims it makes about the code, which may no longer be true.
4. Look for two readings: could two reasonable implementations satisfy the wording? Check undefined terms,
   conflicting requirements, hidden assumptions, who acts, behaviour at the limits and on errors, scope, and
   quality claims that nothing measures. Name the passage behind each. State an assumption for a detail of
   little weight and ask about a fork in behaviour that matters. Add no scope and no new meaning to a term.
5. For a defect, find what produces it, by following the code or by running a failing case. A guess that
   fits the symptom is not a cause.
6. Find what the change touches: components, contracts, stored data, documentation, and every other caller
   that reaches the same behaviour. Name them.
7. Choose the smallest change that fits the project's existing shape. Name an alternative only where there
   is a real choice: one line each, with whether it adds a new state and what that costs, the paths into and
   out of the state it makes you handle. Name the one that adds no state when there is one.
8. Ask what can break: the questions below, and A new state. When the request names what reviews found before in
   these files, each such finding is a risk to weigh too. When the change has a screen, name the states of
   the screen that apply to it, such as empty, loading and error.

## Specification

Write these sections:

- **Goal**: what will be true, in one or two sentences.
- **Now**: the present behaviour and, for a defect, its proven cause, with files and lines.
- **Change**: the steps in order, each with the files it touches and the check that shows it is done.
  Where behaviour changes, say what is added, modified and removed, what stays, what a removal means for those
  who rely on it, and give before and after where needed.
- **Constraints**: the rules and decisions that bind the change, by document, the hardest one quoted.
- **Acceptance**: a table with one row for each criterion and the check that proves it. Cover every
  criterion of the brief.
- **What can break**: a table with one row for each real risk and the test that shows it, by path and name,
  one that exists or one to be added. A risk no test can show says how it is checked instead.
- **A new state**: the table below, when the change adds one.
- **Assumptions**: what you decided without asking, and why. A question left for later has an owner and the
  moment to return to it.
- **Out of scope**: what you noticed and left alone.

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
