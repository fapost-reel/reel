# Plan

Turn the specification into steps that can be followed and checked one by one. Do not change the project's
files.

## Method

1. Read the specification and the other inputs, the knowledge that applies, and the code each step touches.
2. Order the steps so that each leaves the project working and has a check of its own. Name the files.
3. Correct what the specification has wrong about the code or about what can work, and say what you changed
   and why.
4. For each changed contract say what behaviour is added, modified and removed, what stays, and what a
   removal means for those who rely on it, with before and after where needed.
5. When the inputs hold a check of an earlier plan, settle each finding: changed, or rejected with one line of
   reason.
6. Look for the paths the steps miss: another caller, command, entry point, document or test that reaches the
   same behaviour. When the request names what reviews found before in these files, each such finding is a risk
   to weigh too.

## Plan

Write these sections:

- **Acceptance**: a table with one row for each criterion, labelled AC-01 and on, and the intended check. A
  check may be an inspection, a command, a test or observed behaviour. Do not invent a test to fill a row.
- **Steps**: in order, each with the files it touches, the criteria it serves and the check that shows it is
  done. Reference one check once even when it covers several.
- **What can break**: a table with one row for each real risk and the test that shows it, by path and name,
  one that exists or one a step adds. A risk no test can show says how it is checked instead.
- **A new state**: the table below, when the change adds one.
- **Boundaries** and **Screens**: as below, when the change has any.
- **Corrections**: what you do otherwise than the specification says, and why.
- **Plan check**: each finding of the check and what you did with it, when the inputs hold one.

## Boundaries

A boundary is a place where one component plugs into another: an interface with several implementations, an
extension point, a handler or plugin role, a module's public entry that other modules call. Its signature
shows the shape. What an implementation may do through it, and must never do, is not in the code.

When the change adds or alters one, write for that role:

- **MAY**, **MUST** and **MUST NOT**: only what the code cannot say, with no signatures or parameters.
- **Why**: what breaks, and where, when a line is broken.

Each line is a promise someone means, not a description of what the present implementations happen to do. Not
every interface is a boundary: write one when others than its author write or will write the
implementations, or when breaking a rule would fail far from the code that broke it. A promise to other
components is a person's decision: ask about each one you add or change.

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

## Screens

When the change affects a screen, reuse the existing components and give each affected screen or component the
states that apply to it: default, loading, empty, error, permission and success. For each state say the
behaviour expected, the criterion it serves, the component reused and how it will be shown. Take the states
from the real flows, explain an omission that could be doubted, and invent none that cannot happen. A screen
is checked through the interface, failures included, or by tests of its components where the interface cannot
run: a picture of the happy path does not prove how an error behaves. A change with no screen needs nothing here.

## Project notes

None.
