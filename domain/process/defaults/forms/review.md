# Form of the result

## Result and number

Start the result file with front matter that names the result and how many findings you list. Reel refuses a
review without them:

```
---
result: failed
findings: 1
---
```

- `failed`: you list a P0 or a P1, or a repaired finding is not repaired.
- `passed`: anything else.

## The list of findings

Write `## Findings` even when it is empty: say "None" there then, and nothing else. Each finding is one line of three parts, the
severity, the file with its line, and what is wrong. What breaks it and the fix stand below the line, indented:

```
## Findings
- P1 | src/cart.go:42 | two items with one id keep only the last
  Input: two items with the id 7. Fix: keep a list for each id.
```

The place is a file of the project, or `-` when there is none. Put the most important first and give each
problem once. Of P2 and P3 together list the five most important. A finding against a rule in a file named
`*.local.md` goes in the text, outside this list, and is not counted: such a file is one person's own.

## Verdicts

When the inputs hold `findings`, judge every P0 and P1 marked `fixed` there, one line each under
`## Each repaired finding`, with the evidence:

```
## Each repaired finding
- F1 | repaired | the test of the cart fails without the repair
- F2 | not repaired | the same input still loses an item
```

Each line has three parts: the number of one finding, then `repaired` or `not repaired` and nothing else, then the evidence.
Reel goes by the second part alone; the evidence is for the person. A repair that holds only in part is `not repaired`. One marked `open` was not repaired: do not judge it.

## Severity

| | Means |
|---|---|
| P0 | Breaks data or security, or violates an invariant or an accepted decision |
| P1 | A wrong result or a broken path that will be hit |
| P2 | Worth fixing; the code is correct without it |
| P3 | A nit |

State the concrete input that breaks it, or it is not a P0 or a P1. When unsure between two levels, take the
higher. A broken invariant or accepted decision is a P0, and a broken MUST NOT of a boundary blocks like one,
however small the change looks.
