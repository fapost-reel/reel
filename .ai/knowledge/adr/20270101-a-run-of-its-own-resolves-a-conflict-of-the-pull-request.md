---
id: adr-20270101-a-run-of-its-own-resolves-a-conflict-of-the-pull-request
type: adr
status: accepted
date: 2027-01-01
domains: []
paths:
  - "domain/nodes/**"
  - "domain/lead/**"
  - domain/artifacts/conflict.go
  - "adapters/runtime/ship/**"
  - "adapters/forge/**"
  - domain/artifacts/losses.go
summary: A run whose pull request conflicts is followed by a run that stands on the fresh default branch, resolves it, is read in every class and sends a two-parent commit into the same pull request; at most two in a row.
---
# A conflict of a pull request with the default branch is resolved by a run of its own

## Context

Two tasks of the autopilot that change the same lines could not both be merged without a person: the second pull request stayed
open with "it conflicts with its base branch". Jig has an agent resolve it. In Reel nobody but a program stands at a merge, and a
resolution is work nobody has read or checked. The owner asked for it, 2027-01-01 ("without the resolving of conflicts we cannot
move over either"), and accepted the design by a retelling of it.

## Decision

- **A conflict is taken up by another run of the same task**, `Previous` of which is the run whose pull request conflicts. It stands on
  the tip the forge named, in a tree of Reel's own that holds git's merge with its markers, and begins at the stage that wrote the
  change. The run before stays completed. Its decision `conflict`, which holds the two commits, alone says what the next run is for.
- **An ordinary update is tried first.** Only what git cannot join calls an agent. A conflict first seen in the merge call is taken up
  at the next look.
- **Only for runs that are led to the merge**, those started by hand since adr-20270102-a-conflict-of-a-manual-run-is-resolved-too. Not for a release, whose notes are written again, nor for a change
  of a shared file, or a route with no reader of repairs. For a run of the autopilot none begins while that is off or suspended: Reel looks
  again until the limit of the wait, then the pull request is the person's. One that began goes on to its end.
- **The writer gets the artifact `conflict`**: the files, what each side did to them and what was merged meanwhile. Its report answers for each file, and a
  change with a marker left or a file not answered for is refused.
- **Every resolution is read by another agent, in every class**, in its own run: what was read before it was another change. No way leads to
  ship past that reading, after a repair neither.
- **An edit of either side that Reel finds lost is not merged.** In a live trial two of three resolutions dropped an edit of the default branch, each
  time because the task quoted a line word for word, and each reader let it pass. After every writing of the change Reel counts the words of the
  files both changed: a word may stand in the result no less often than both sides together make it. What is lost is a P1 of the ledger, so it is
  repaired at most twice, then the run waits for a person with the lines named, the pull request stays open and the place is free.
  - Each lost line is judged by itself, and one in doubt makes no other doubtful. A mode that is lost is sure.
  - *Sure*: words of a side are gone and no line with words of neither side stands in their place, so the result only chose. It is `open`: no
    reader's word closes it, only another change or a person who dismisses it. Two sides that gave one value two values end here.
  - *In doubt*: new words stand where the edit would (`0044` twice became `0045`), the edit went to another file, the lines cannot be counted, or the
    resolution changed a file the task did not. It is `fixed`, on which the next reader must give a verdict.
  - A person's dismissal holds for exactly the lines that were counted then, of which the finding shows three and a digest of all, or for a file nobody can count as it was then, and in that run alone.
  - A loss the writer names under `## Lost` is in doubt, beside what Reel counts and on an unchanged tree too: nothing is merged until a reader has judged it in
    words, and the journal holds both. It was sure at first; in a live trial a writer took for lost the words its task only quoted, and a right resolution
    waited for a person. What the reader asks holds nothing: it is
    kept as a P2 and in the journal, for nobody answers it. A refusal of such a reading was tried, and ended a right resolution.
  - A reader is told that a line the task quotes word for word is no finding against the other side's edit in it.
  - A mark before a line that makes it a comment, or a list's item, is part of it where a side only put the mark there or took it away. Marks that open
    or close a comment on lines of their own count too. Of two days of `reviewed_at` the later stands for both.
  - A line the sides make that the result has only in another place or with other signs, such as an indent or quotes, is in doubt: where it stands in the
    result less often than both sides make it, after a right joining too. That costs a word of the reader.
  - Two lines with the same words that differ in signs or place, and that the result has exchanged, are not seen: each stands as often as it should. Of 60000
    random merges where lines repeat their words, both sides changing signs or one the signs and the other the words of a line, 30 to 414 were silent, and
    those looked at were such exchanges; where one side only changed signs, or words, lines and copies came or went besides, none was.
  - The count sees neither the order of words nor an edit whose words the file holds elsewhere. When it names nothing that proves nothing, the
    reader is given Reel's count of lines as a hint as before, and no text says that nothing was lost.
- **After the reading nobody writes into the resolution.** The task's first run settled its knowledge, so the knowledge stage of a resolving run starts no
  agent: Reel writes its report itself, the change as it was read, and the journal says that the knowledge was not changed. The project's scripts of
  `hooks.consolidate` and the check of the knowledge judge that very tree, which is the one that is sent. Knowledge that does not hold there, such as a link to
  a document the default branch took away, is a P1 for the writer of the resolution, and a refusal of a script goes back to that writer at once: to repeat the stage would end the same way.
- **Whoever verifies a resolution is given the conflict**: a criterion written before the other work came in is judged together with it.
- **It is sent into the pull request that is there**, as a commit with two parents, without force, and only while the branch holds the commit that was
  resolved. A commit of somebody else, or a pull request that is closed or merged, sends nothing; for the first the page names the commit and the ways out,
  and offers no repeat. Below the level Pull request the run waits.
- **The pull request is handed over in the transaction that ends ship**: the earlier runs are watched no longer, their waits outside end with no next
  one, and a merge is written for the new run alone. Before that the earlier run is watched, and a merge or a close by hand asks for
  the cancel of the resolving run in the same transaction.
- **At most two resolutions since a person last had the pull request looked at again.** The third conflict is the person's, with the names of the files.
- **A resolving run that failed or was cancelled is passed over** wherever the last run of a task says how its work stands: the merge of
  the run before it releases what waits and closes the task, and "Check again" is offered there.
- **It never turns into a run of another class or onto a newer commit**: it would lose the commit its branch holds. A raise waits for a person in every
  mode; they keep the class, or cancel and press "Check again".
- The approval of the design goes along, for its text is the same. What a person accepted as proven well enough does not: it was said of another change.
  A document they left out of what was sent stays out, and every later stage is told so.

It changes, and leaves the rest standing:

- of adr-20261223-a-merge-follows-the-latest-checks-on-an-up-to-date-branch: that a conflict leaves the pull request open, and that any later run refuses
  "Check again";
- of adr-20261231-a-run-goes-on-from-a-newer-commit-with-the-same-change: that only a person continues a run, and with the same change only. That Reel merges
  nothing inside a file stands: an agent writes it and another reads it;
- of adr-20261224-the-projects-scripts-guard-three-gates: that after a refusal at `consolidate` the consolidation tries first;
- of adr-20261222-reel-ships-the-work-itself: the commit of ship may have a second parent, the one the branch holds;
- of adr-20261225-a-merge-counts-whoever-made-it: a run that handed its pull request over is not watched;
- of adr-20261223-a-merge-releases-the-tasks-that-wait: which run is the last;
- of adr-20261223-a-route-follows-the-class-and-the-depth-of-a-task: that without stops a raise starts a run by itself, and that a route has a reader only where
  its class has one;
- of adr-20261225-an-external-stage-is-events-after-a-completed-run: that the end of one wait begins the next.

Differences from Jig: the one who reads the resolution is not the one who wrote it; the limit and a foreign commit are the program's to guard; the note on each
file is checked.

## Alternatives

- An agent called from the loop of merges, with no run — rejected: it would need its own checks, reading, records, places and recovery.
- Opening the completed run again — rejected: what is finished never changes, and its checks spoke of another base.
- Beginning the task anew on the fresh branch — rejected: the work, its approval and its pull request would be lost.
- Rebasing with a forced push — rejected: nothing is ever forced.
- Taking one side by rule, or `rerere` — rejected: it loses the other side without a word.
- Refusing any change that lacks a line of either side — rejected: an edit joined into one line leaves neither side's line whole.
- Leaving the judgement to the reader alone — tried until the trial above, rejected.
- Letting the knowledge stage write, and putting back what it changed of the resolution — built and taken out: a document put back could fail the check, and a
  script judged a tree that was not sent.
- Letting a reader excuse any loss with a reason — rejected for what Reel's count is sure of: the readers of the trial had a reason each time.

## Consequences

- On the 71 merges with conflicts in this repository's own history the count named nothing in 33, asked the reader in 18 and was sure in 20, where
  people had taken one side or rewritten both: such a resolution is now repaired, then waits for a person. Of 392 results that took one side whole it was sure in 390 and asked in 2, and of
  single lines dropped from a right result it named 97 of 100; the rest were lines like `return err`, of which the file had another.
- How the scripts of `hooks.consolidate` ended in a resolving run is told in the journal and not kept among the results of checks, and a crash of Reel while they run waits for a person.
- The knowledge is not updated in a resolving run: what the joining of two changes teaches waits for the next task that looks there.
- A conflict costs a stage of writing, a reading, a verification and the whole CI again.
- A merge by hand is noticed as late as any watched one, minutes to hours; until then the resolving run spends an agent. Its ship refuses all the same.
- A P0 or a P1 found in a resolving run that was then cancelled keeps the task open after the merge: Reel takes no finding back by itself.
- The end of a conversation that held the merge counts as "Check again", for the count of resolutions too. Without stops it does not where the pull request became
  the person's meanwhile (adr-20270101-without-stops-reel-looks-again-at-a-pull-request-it-left).
- A pull request merged by hand in the seconds while the resolution is being sent keeps that commit in a merged branch; the page says that what was merged
  does not hold it.
- An older build refuses the records: the empty migration `0044_conflict` closes the way back.
- Tried with git and a forge of the tests. On GitLab it was never tried.
