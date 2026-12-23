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
