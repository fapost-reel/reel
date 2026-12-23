# Form of the result

## Risk class

Start the result file with front matter that names the class of the task and why. Reel reads both, and refuses an
answer that lacks either:

```
---
class: T1
class_reason: a revert takes it back, and a test would show a mistake
---
```

`class_reason:` is one line that names the answer below that decided the class. The person reads it.

Answer three questions about this change being wrong after it ships:

1. **Reversibility.** It was wrong: what takes it back? A revert in version control is cheap. Data already
   changed, mail already sent, money already moved, another system already told: there is nothing to revert.
2. **Radius.** Does the mistake stop inside the project, or reach users, money or somebody else's system?
3. **Detectability.** Do we find the mistake, or does the person it hurt tell us? Silent corruption costs more
   than a loud outage.

The class is the highest one that fits. The examples only illustrate the test: work that appears in none of them
still has a class.

- **T0**, trivial: a revert takes it back, the mistake stays inside the project and is seen at once. One obvious
  change with no choice of design and no new behaviour, such as a typo, wording, a comment, formatting, a rename
  within one file or a fix of a document.
- **T1**, local: a revert takes it back, the mistake stays within one component and shows in a test or on the next
  run. Behaviour changes there and the shape of the change is obvious, such as a fix with a known cause, a small
  feature inside an existing module or a test for existing code. No new dependency, no change to a contract another
  component relies on, no change to the shape of data.
- **T2**, structural: a revert still takes it back, but the change reaches across components, and code you
  did not edit behaves differently, or an internal contract changes. For example a new module inside
  existing boundaries, a signature or interface that other components use, a refactor across files, a new
  command or endpoint that follows an existing pattern, or a change whose reach you cannot state without
  looking.
- **T3**, architectural: a revert restores the code but not the decision, and what was built on the new shape
  stays. For example a new domain or boundary, a changed direction of dependencies, a new external dependency or
  service, a change of persistence or of the shape of data, a change to an invariant, or a decision with real
  alternatives. A decision that others will have to live with after the revert is T3, not T2.
- **T4**, critical: a revert does not undo it (something left the machine or changed on disk), or the mistake
  reaches people who did not ask for it, or nobody notices until the harm is done. Any one is enough. For
  example authentication, authorization, secrets; destructive or irreversible operations on data; migrations of
  live data; money, billing, compliance; a repair of a security flaw with a known exploit. And, though none
  sounds dangerous: a mass send (mail, notifications, webhooks), a change of who can see what, a write into
  somebody else's system, a job that walks a whole table, a change of storage format with no way back, a
  scheduled job (its mistake repeats itself), a rebuild of an index or cache that runs for hours.

Not T4, however alarming: reading any of these; a change behind a flag that is off, or in code nothing calls
yet; a fixture, seed or local test database; a rename or wording change in a file that merely has an alarming
name. The name is not the test.

When unsure how much code it touches, take the lower class. When unsure what a mistake costs, take the higher:
a wasted review is cheaper than an unreviewed migration. Work that is trivial to write and hard to undo is not
trivial.
