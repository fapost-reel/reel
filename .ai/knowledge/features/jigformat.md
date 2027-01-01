---
id: feature-jigformat
type: feature
status: active
domains: []
paths:
  - "domain/jigformat/**"
summary: Why Jig's files are held as lines and edited in place, what the package refuses, and what the corpus proves
reviewed_at: 2027-01-01
---
# Reading and writing Jig's files

## What

`domain/jigformat` reads Jig's knowledge, specs, task files and queue, and changes one field at a time. A file
read and written without an edit is byte-identical; an edit changes its own line.

## Why

Moving a project from Jig to Reel and back rests on Reel never damaging a file
(adr-20261221-jig-files-are-the-truth-reel-keeps-the-rest). People edit these files by hand, and a newer Jig may
add keys and record kinds, so the safe assumption is that a file always holds something Reel does not know.

## Constraints

- An edit touches one line, with these exceptions: a line added after a last line with no line ending gives that line
  one; `Queue.Put` and `Queue.Move` change the position cells of a whole level when there is no room between two neighbours;
  `Depend` rewrites its item too when that changes the level; `Move`, `Undepend`, `Remove`, `Cancel` and `Prune` touch every line that Jig would, repeated ones included.
- `MergeLedger` mirrors Reel's findings into a task's `findings`: it rewrites each row that is a finding's and was not
  changed through Jig, and appends the new ones; every other row, and fields after the ninth, stay. `SignReceipt` writes a
  receipt anew in Jig's order, keeping the lines it does not know; over one Jig signed it moves the `findings:` line alone.
- An edit whose value would not read back the same is refused, and a refused edit changes nothing.
- Reel is stricter than Jig on writing. Jig re-sorts the queue and drops its comments, and normalises the line
  endings of `state`; copying that would break the invariant.
- Where Jig's own readers disagree, front matter is read as YAML reads it (`a#b` is a value), as `jig context`
  does.
- `Queue.Put` gives the positions Jig's `queue set` gives. An item's line stays where it stands, since Jig goes by the
  position and sorts the file at its own next write.
- A task is held by a live session of Jig by the rule of Jig's `taken.ts`. A session works in a checkout by its record in
  `.ai/runtime/working`, live for the same time. `checkout.busy_ttl` is read from
  `.ai/config.yaml` only: a person's own settings file is not Reel's to read, so a longer time set there is not seen.
- Each edit of the queue has the outcome of the same `jig queue` command, and Jig itself reads the result in
  `adapters/tasks/jig/parity_test.go`. Two differ: `Put`, and `Depend` on the same level, leave
  repeated lines, which Jig drops. `Prune` is told by the caller which waits are met; the adapter leaves out the tasks Reel works on,
  which Jig does not see (adr-20261223-a-merge-releases-the-tasks-that-wait). A move with a priority is `queue set` and `queue move` in
  one write.
- The level of a queued item comes from the brief's `Spec:` line and the roadmap's `Epic:` line, as in Jig.
- A roadmap is counted (`Roadmap.Count`, `Roadmap.Plan`) by the line rules of `jig spec list` and `jig spec plan`, on bytes:
  blanks are the six ASCII ones and a handle hashes the UTF-8 bytes. `Roadmap.Items`, which edits an item, has its own rules.
  An item with no title is shown as `-` (`Parts`) but a wave entry is compared with the title as written (`parts`), so
  no entry, `-` included, names it; only its task id can. Comparing after the stand-in made it join a wave that Jig leaves it out of.
- Jig 1.4.0 has no version of its format as a whole; only the queue names one (`# jig queue 1`), and another one
  is refused. So the major version of the Jig that wrote the project, in its manifest, stands for that of the format
  (`ParseManifest`, `KnownMajor`), and another one than 1 is refused.
- `ParseManifest` and `FindSection` read `.ai/manifest` and the marked section of `AGENTS.md` as Jig does: either line ending, blanks
  after a marker, and a hash of the section's text without carriage returns. What is done with them is `domain/attach`.
- A test that needs the program Jig, or a project with Jig installed, takes it from `domain/jigformat/jigtest`, the one copy, and never from
  this repository's `.ai/scripts`: that goes once Reel carries its own development, and the tests must go on checking the same.
  `internal/verifymap/jigcopy_test.go` refuses a test that names `.ai/scripts` and is not listed there with the reason.
- An upgrade of this repository's Jig does not reach the tests. Whoever upgrades it refreshes the copy in the same change, as
  `domain/jigformat/jigtest/testdata/README.md` says; else the tests go on comparing with the older one and stay green.

## Decisions and rejected alternatives

- A file is a list of lines with their endings, edited in place. Rejected: parsing into structures and rendering
  them back, which loses whatever the structure has no place for; a YAML library, which reformats what it writes
  and is not the standard library.
- Reading and writing back proves nothing alone, since copying bytes would pass. So the corpus test also changes
  every editable field of every file and compares lines with its own splitting, and `testdata/golden/` holds
  edits that Jig itself read back.
- The copy is the whole installed Jig and not its scripts alone: the tests that attach a project need its manifest, skills and hooks. Rejected: a Jig
  found on the machine (CI has none, and its version would move), and a download. Its folders have no leading dot, or an agent working here
  would take the skills in them for this repository's, and it lies in a package of its own, since `domain/` may import nothing of `internal/`.
- The corpus holds real files only, from public or own sources; see `domain/jigformat/testdata/README.md`.
