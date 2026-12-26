# Form of the result

## Result

Start the result file with front matter that names the result. Reel refuses a verification without it:

```
---
result: passed
---
```

- `passed`: every criterion is proven and no check failed because of the change. Nothing stands under Not proven, and
  no row of the Criteria table says not met or not checked.
- `failed`: something is broken. Faults names at least one thing.
- `unproven`: nothing is broken, but a criterion cannot be proven here. Not proven names at least one thing.

Reel refuses a result that nothing bears out. When you cannot tell whether something is broken or only not proven,
write `failed` with what you saw. Broken and not proven together are `failed` too.

## What bears it out

Reel reads these sections, by their headings and in these words:

- `## Faults`: one line for each fault, `- check | <the check> | <what it showed>` or
  `- criterion | <the criterion, risk or rule> | <what proves it is broken>`. Write "None" if so.
- `## Not proven`: one line for each thing, `- <what> | <why it cannot be proven here>`. Write "None" if so.
- `## Criteria`: a table with one row for each criterion, whose last cell is `met`, `not met` or `not checked`.
