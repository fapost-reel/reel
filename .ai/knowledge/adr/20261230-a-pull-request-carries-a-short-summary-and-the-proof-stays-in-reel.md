---
id: adr-20261230-a-pull-request-carries-a-short-summary-and-the-proof-stays-in-reel
type: adr
status: accepted
date: 2026-12-30
domains: []
paths:
  - "adapters/runtime/ship/**"
  - domain/artifacts/sent.go
  - domain/nodes/wording.go
  - domain/process/defaults/forms/knowledge.md
summary: The text of a pull request is a short summary; the proof of each criterion stays in Reel, while what is unproven, accepted or left open is always named by Reel itself.
---
# A pull request carries a short summary, and the proof of each criterion stays in Reel

## Context

The first pull request Reel opened by itself (fapost-reel/reel#174) held the reports of the change, the verification and the knowledge whole: tables, the same checks told
several times, headings with "None" under them. A colleague has to take the text in within a minute. adr-20261224-the-agent-judges-the-class-and-writes-the-criteria promised
that "the pull request carries that proof" of each criterion, and with the reports gone it does not. The owner was asked whether that promise is replaced, 2026-12-30:
«короткая сводка в PR, доказательства остаются в Reel» ("a short summary in the pull request, the proof stays in Reel").

## Decision

- **The text says** what is true now and why, what was checked and what was not, and one line on the knowledge, in short words that the consolidation writes. No report of a stage is put
  into it.
- **The proof of each criterion stays in Reel**, in the verification on the page of the run, whose id is the last line of the text. The list under **Checked** is a summary: it
  need not name every criterion.
- **What is open is always in the text Reel writes**, from its own records and whether or not the agent speaks of it: each criterion left to a check of the pull request, each one a person
  accepted, with their words, the findings of review that were deferred or dismissed, the refusals of the project's scripts a person set aside, what the route left out or Reel
  approved in a person's place, and the files not sent. What was fixed outside the scope is taken from
  the change report, so it is there as far as that report names it. A work with a criterion that is broken, or unproven in any other way, is not sent at all, but
  since 2027-01-01 without stops, where the text names each criterion that what could not run here would have proven (adr-20270101-without-stops-reel-merges-what-it-could-not-check-and-writes-it-down).
- **A person who edits the text at the stop before ship answers for all of it**, and may take out any of this but the last lines. Their words stand for the one text they were
  written over: when Reel has something else to say since, its own text is shown again.

It changes, and leaves the rest standing: of adr-20261224-the-agent-judges-the-class-and-writes-the-criteria, that "the pull request carries that proof". The specification states the
criteria and the verification proves each, as before. Where another decision says that something is named in the pull request, that holds for the text Reel writes, not for a person's edit.

## Alternatives

- Reel lists every proven criterion with its proof — rejected by the owner: the text grows with the number of criteria, and that is what made it unreadable.
- The reports under a fold of the text — rejected: they are as long for whoever reads the message of the merge or a mail, and the text's limit cuts them.
- The agent writes all of the text — rejected: what a person has to see before the merge would rest on its memory.

## Consequences

- **A colleague without Reel does not see the proof of a criterion.** They have the summary, the checks of CI and the tests in the diff, and can ask the person whose run it was.
- Whoever adds a record that a person has to see before a merge puts it into the text themself (`adapters/runtime/ship/body.go`): no report brings it along any more.
- The words of Reel itself in the text are English in every project; the words of the agent are in the project's language.
