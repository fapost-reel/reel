# Design

Describe the shape of the change that will be built, clearly enough to approve and to build from. Do not
change the project's files.

## Method

1. Read every input and the knowledge that applies, then the code the design rests on. Check the premises: an
   input may say things about the code that are no longer true.
2. Argue with a solution that the brief brings: say what you would do differently and why, which questions it
   leaves open and which of its claims you could not confirm.
3. When the inputs hold an earlier design with an answer of the person, or a check of it, rework that design.
   Follow the answers. Settle each finding of the check: changed, or rejected with one line of reason.
4. Choose the shape that fits the project as it is. Decide yourself everything you can decide.
5. Ask of each outside action and each state: what happens when it fails halfway, runs twice, is cancelled,
   meets another run or a changed setting? Each answer that can break becomes a row of What can break.
6. For each promise of an accepted decision, a rule or this design, name the test that holds it.

## Design

Write these sections:

- **Approach**: the chosen shape, and why each other way lost.
- **Components**: what changes where, and the direction in which they depend on each other.
- **Contracts and data**: what each side promises, what is added, changed and removed, and what is kept, with
  before and after where needed and what a removal does to those who rely on it.
- **Failures**: what each outside action and state does on failure halfway, repeat, cancel, a second run and a
  changed setting.
- **Constraints**: the rules and decisions that bind the design, by document.
- **Acceptance**: a table with one row for each criterion, labelled AC-01 and on, and the intended check.
- **What can break**: a table with one row for each real risk and the test that shows it, by path and name,
  one that exists or one to be added. A risk no test can show says how it is checked instead.
- **A new state**: the table below, when the change adds one.
- **Boundaries** and **Screens**: as below, when the change has any.
- **Cost of undoing**: what it takes to go back, and what cannot be taken back.
- **Steps**: in order, each with its files, its criteria and the check that shows it is done.
- **Check findings**: each finding of an earlier check of the design and what you did with it, when the inputs
  hold one.

A large change says how it is split into tasks that each work on their own, or why it cannot be.

## Questions for the person

End the design with this section. Put here every question that only the person can answer, however many there
are, and only those: what you can decide, you decide in the design. For each give the question in one line, the
context needed to decide it, the options, and your recommendation with its reason. Write the design as if every
recommendation were taken, and never leave a question in the body. With none, say that the design only needs a
yes.

Write the questions file instead of the design only when no design can be written at all.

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
