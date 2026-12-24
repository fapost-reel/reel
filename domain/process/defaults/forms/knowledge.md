# Form of the result

## Title and goal

Start the result file with front matter that names the work. Reel puts it at the head of what it sends; without
it Reel sends the brief's own words.

```
---
title: "Count a run once"
goal: "A run that is started twice is counted once."
---
```

- `title`: what the task did, short. It is the heading of the sent work.
- `goal`: one or two sentences that say what is true now.

Write each on one line, in double quotes, with no double quote inside. Both are in the project's language; when
that is the brief's own language, `title` repeats the brief's heading.

## Lines that are read

- To replace a decision, one line for each under the heading `## Supersedes`: `- <old-id> | <new-id>`. The old
  one is marked superseded for you.
- For a P2 or P3 finding of a review that a document you wrote settles, a line under the heading `## Repairs`:
  `- F<n> | fixed | <path of the document and what it says>`.

Leave a heading out when you have no line for it.

## When a script of the project refused

An input `refusal`, or a `verification`, may name a script of the project with its output: a line that
begins `hooks.` and names it. Do what the output asks for, changing files under `.ai/knowledge/` only: whatever
else it asks for is not yours to change.
