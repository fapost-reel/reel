## Risk class

Name a class only when the work turned out riskier than the specification judged it: start the result file with
`class:` in front matter, `T2`, `T3` or `T4`, and still write the result. Judge the change being wrong after it
ships: what takes it back, how far the mistake reaches, and who finds it. It is T2 when the change reaches across
components, T3 when a revert restores the code but not the decision, T4 when a revert cannot undo it or nobody
notices until the harm is done.

```
---
class: T3
---
```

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
