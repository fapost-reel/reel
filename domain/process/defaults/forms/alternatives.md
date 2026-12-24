## The document

The person reads this document before anything is changed. It has to say something after its front matter, and
close every block of code in it: an empty or cut document fails the attempt.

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
