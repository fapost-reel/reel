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

The rows under `## Judged` are the one thing Reel reads. Write one for each criterion, risk or rule, and for each
check that was run; each criterion that the task still asks for has one. A row is
one line that begins with `- `, and its first field is one of five words:

```
## Judged

- proven | <what> | <what proves it>
- broken | <what> | <what showed it>
- accepted | <what> | <the person's words>
- unproven | <what> | <why it cannot be proven here> | <what could not run here, as Reel wrote it>
- ci | <what> | <the name left to CI, as Reel wrote it> | <the check that proves it>
```

`judged` is the number of rows. No field is empty, and `|` stands in no field of a `ci` row.

The result follows from the rows, and Reel refuses another:

- any `broken`: `failed`;
- else any `unproven` or `ci`: `unproven`;
- else: `passed`.

A row `unproven` or `ci` is only of a criterion or a risk that the documents of the task named: take its name, or its
label such as `AC-02`, from the list Reel gives as what may stay open. When you cannot tell whether such a one is broken
or only not proven, write `broken`. Anything else that was not checked, and what Reel itself left to CI, gets no row at
all, `broken` included unless you show a fault: write it under `## Not checked`.

`accepted` is only for what a person agreed about this step, or accepted on the page, in their words. A criterion they
accepted or withdrew so keeps its row: it says `accepted`, never `proven`, and is not left out. What they agreed about
an earlier step gives no `accepted` row: a criterion it withdrew has no row and is named under `## Not checked`.
Without such an agreement or press among what you were given, Reel refuses the row.

`ci` is for a criterion that only a check of CI proves. Write it only when all of this holds:

- Reel left a test of it to CI, and you copy its name from the line `name left to CI:` of what Reel wrote;
- the check is one of those Reel lists as `check seen in CI:`;
- you read in the files of CI that this very test runs in that check, on the system it is written for too.

Otherwise write `unproven`.

The last field of an `unproven` row is optional. Where `ci` is allowed, write `ci`. Add the field only where Reel names
the very check that proves this criterion after `could not run here:`, for want of its program; leave it out otherwise.
Without it the row may be sent back to you. It is no way round a check that can run, or a fault you saw: that is `broken`.

The other sections are for people: Reel shows them and reads nothing into them.
