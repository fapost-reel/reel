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

## Findings to repair

When the inputs hold `findings`, repair each P0 and P1 listed there as `open` or `fixed`, at its cause. Reel
reads the report by its headings, so write its sections as `## Repairs`, `## Evidence`, `## Noticed` and so on.

Under `## Repairs`, give one line for each P2 or P3 of the list that you repaired or found wrong:

```
## Repairs
- F3 | fixed | what shows it
- F4 | dismissed | why
```

Dismiss one only when it is wrong, or when its repair needs a person's decision, is riskier than this task or
is about as large as the task.

## Problems left alone

Under `## Noticed`, give one line for each problem of severity P2 or P3 that you leave alone, with its file:

```
## Noticed
- P3 | src/cart.go:12 | the name says another thing than the value holds
```

## When a script of the project refused

An input `refusal`, or a `verification`, may name a script of the project with its output: a line that
begins `hooks.` and names it. Do what the output asks for. The script is the project's rule, so do not change it
to make it pass unless the task is about it.
