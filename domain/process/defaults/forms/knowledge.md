# Form of the result

## Title and goal

Reel writes the text that goes with the change from your result: a few paragraphs a reader takes in in a minute. No
report of a stage is put into it. Start the file with front matter; without it Reel sends the brief's own words.

```
---
title: "Count a run once"
goal: "A run that is started twice is counted once."
why: "Two presses made two runs, and the second was never ended."
knowledge: "The rule is written in features/runs.md."
---
```

- `title`: what the task did, short. It is the heading of the sent work.
- `goal`: one or two sentences that say what is true now.
- `why`: one or two sentences on why it was needed. Leave it out when the goal says it.
- `knowledge`: one line on what the documents say now. Leave it out when you changed none.

Write each on one line, in double quotes, with no double quote inside. All are in the project's language: a
brief in another language is named anew, not repeated.

## What a reader is told

Under the heading `## Checked`, one `- ` line for each thing the inputs show was checked, and how. Under
`## Not checked`, one `- ` line for each thing nobody checked. A line is a short sentence; only the first
twelve of each are sent. Reel adds by itself the criteria left to CI and those a person accepted, the findings
of review that stayed, the refusals a person set aside, what was not sent or not run, and what the change report
says was found and fixed outside the scope.

Leave a heading out when you have nothing for it.

## Lines that are read

- To replace a decision, one line for each under the heading `## Supersedes`: `- <old-id> | <new-id>`. The old
  one is marked superseded for you.
- For a P2 or P3 finding of a review that a document you wrote settles, a line under the heading `## Repairs`:
  `- F<n> | fixed | <path of the document and what it says>`.

Leave a heading out when you have no line for it.

## The last section of the report

Under `## Left for a person`, what a person should decide or do next, sent as you write it: write there in full
the text of a change of the documents that you may not make yourself, its own headings as they are. It is the last
section of the report: all that follows its heading is read as part of it, up to a heading of level two that this form
names.

## When a script of the project refused

An input `refusal`, or a `verification`, may name a script of the project with its output: a line that
begins `hooks.` and names it. Do what the output asks for, changing files under `.ai/knowledge/` only: whatever
else it asks for is not yours to change.
