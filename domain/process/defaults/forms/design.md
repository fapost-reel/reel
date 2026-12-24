## Acceptance criteria

State the criteria of the task under the exact heading `## Acceptance`, whatever the language of the rest: a table
whose first column is the criterion. Reel shows it to the person, and the work is verified against it. Criteria the
brief states, in whatever place and words, are taken as they stand, and none is dropped. What is missing you write
yourself.

## What can break

Name what can go wrong with this change in a table headed exactly `What can break`, in English whatever the language
of the rest: one row for each real risk, with the test that shows it by its path in backticks. In the table only test
files stand in backticks; other names stand without. Reel reads it: at T2 and above it runs each named test the change
adds or edits by itself, on the change and in a copy without its code, where the test has to fail.

```
| What can break | Test that shows it |
| --- | --- |
| A total is rounded twice | `cart/total_test.go` |
```

## Gate questions

End the design with this section. Put here every question that only the person can answer, however many there
are, and only those: what you can decide, you decide in the design. Write the design as if every
recommendation were taken, and never leave a question in the body. Write the heading and the word
`Recommended:` in English, and the rest in the language of the brief.

```
## Gate questions

### The question, in one line
The context needed to decide it.
- One option
- Another option
Recommended: the choice and why
```

Each question differs from the others and has its `Recommended:` line. The context and the options may be left
out. With no question keep the heading and write `None.` under it: the design then needs only a yes. Before the
section stands the design, and close every block of code.

## Design check

When the inputs hold a `plan_check`, the check of this design, add after the questions a section
`## Design check` with one line for each of its findings, numbered from 1 in the order of the report: `changed`
and what you changed, or `rejected` and why.

```
## Design check
- 1 | changed | what you changed
- 2 | rejected | why the finding does not hold
```

Do not copy the report into the design. Nothing else follows the questions.

## Risk class

Name a class only when the work turned out of another class than the task has: start the result file with
`class:` in front matter and `class_reason:` in one line, and still write the result. Judge the change being
wrong after it ships: what takes it back, how far the mistake reaches, and who finds it. It is T2 when the
change reaches across components, T3 when a revert restores the code but not the decision, T4 when a revert
cannot undo it or nobody notices until the harm is done.

```
---
class: T4
class_reason: why the change reaches further than the task's class says
---
```
