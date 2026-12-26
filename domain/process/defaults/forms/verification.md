# Form of the result

## Result

Start the result file with front matter that names the result and counts the rows of `## Judged`. Reel refuses a
verification without them:

```
---
result: passed
judged: 3
---
```

## The rows

The rows under `## Judged` are the one thing Reel reads. Write one for each criterion, risk, rule or check. A row is
one line that begins with `- `, and its first field is one of five words:

```
## Judged

- proven | <what> | <what proves it>
- broken | <what> | <what showed it>
- accepted | <what> | <the person's words>
- unproven | <what> | <why it cannot be proven here>
- ci | <what> | <the name left to CI, as Reel wrote it> | <the check that proves it>
```

`judged` is the number of rows. No field is empty, and `|` stands in no field of a `ci` row.

The result follows from the rows, and Reel refuses another:

- any `broken`: `failed`;
- else any `unproven` or `ci`: `unproven`;
- else: `passed`.

When you cannot tell whether something is broken or only not proven, write `broken`.

`accepted` is only for what a person agreed about this step, in their words. Without such an agreement among what you
were given, Reel refuses the row.

`ci` is for a criterion that only a check of CI proves. Write it only when all of this holds:

- Reel left a test of it to CI, and you copy its name from the line `name left to CI:` of what Reel wrote;
- the check is one of those Reel lists as `check seen in CI:`;
- you read in the files of CI that this very test runs in that check, on the system it is written for too.

Otherwise write `unproven`.

The other sections are for people: Reel shows them and reads nothing into them.
