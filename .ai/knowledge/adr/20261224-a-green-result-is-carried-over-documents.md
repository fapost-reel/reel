---
id: adr-20261224-a-green-result-is-carried-over-documents
type: adr
status: accepted
date: 2026-12-24
domains: []
paths:
  - "domain/verify/**"
  - "adapters/runtime/claude-code/**"
  - "domain/process/**"
summary: Reel records a green run of the checks in its data folder and does not run them again while only documents no check reads differ, the tree is otherwise the same byte for byte and nothing that runs the checks changed.
reviewed_at: 2026-12-24
---
# A green result is carried over an edit of documents

## Context

A verification is repeated when the CLI crashed or ran out of time, when a person runs it again, and after an agent's `failed` or a
refused script of `ready`. Each time the checks ran anew, up to 30 minutes. Jig keeps a record of a green run and carries it over an
edit of markdown and of comment lines (its `verify/carry.ts`). Jig keeps that record in the checkout. In Reel the agent writes the
checkout and the state directory, so it could plant a green result there. Reel also merges by itself, so a green result that was not
earned is the worst thing its verification can give.

## Decision

- **Reel writes the record, where no node can write**: `green/` in its data folder, one file for each tree. A check, the agent and a
  script of the project run in the sandbox, which closes it.
- **Only a whole green run is recorded**: the verdict passed, no line but `pass` and `skip (scope: …)`, no line left to CI, no
  unknown profile, no missing tool, no profile whose every check was dropped, and a check of a profile passed. Under `verify.full_run: ci` a narrowed green run is carried
  with its note. A change no check reads and a carried result are no record.
- **The record is taken before any check** and put back only when the checks did not run and passed, or written anew after green
  ones. Both ask that the tree read before the checks and after them is the same byte for byte, ignored files too, so the record
  holds what the checks began and ended with. A red, cancelled or lost run leaves none. A record that cannot be removed fails the
  attempt.
- **What runs the checks has to be the same**: the running Reel (how it was built and the hash of its program), the base commit, the
  tree's path, the profiles, `verify.full_run`, the access, the marks of the stage, the scripts of the gates, and every program on the
  `PATH` of a check's shell: its name, where it leads, size, time and mode.
- **The tree is compared by its bytes on disk**, not by git's hashes, what git ignores included, so `vendor` and `node_modules` too.
  Only `.git` and `.ai/config.local.yaml`, which the sandbox hides from the checks, are not read.
  A link that leads out of the tree, into `.git` or nowhere, anything that is no file, folder or link, and more than 2 GiB carry nothing.
- **Only documents may differ**, those the snapshot holds, outside `vendor` and `node_modules`, with the same mode. Each of them has to
  pass the whole proof of adr-20261224-a-change-of-documents-no-check-reads-passes, asked of what differs since the green run. A change
  that touches what decides the checks is carried over no document.
- **The result is one line**, `verify: carried the green run of <time>: …`, and `checks: passed`. The risk tests, a hotfix's bug test
  and the scripts of `ready` follow as after checks that ran: the proof of the risk tests stays "made anew at every verification".
- adr-20261221-stages-exchange-only-artifacts-and-runs-are-immutable-nodes ("there are no automatic cache hits") stands: the node
  of the verification runs and publishes its own artifact each time; what is not repeated are commands inside it.
- A run begun before goes on as it did: the mark is the stage's own, `Carries`.

It changes one sentence of adr-20261224-reel-runs-the-projects-checks-itself, "Nothing green is reused: a repeated verification runs
the checks again.", and leaves the rest of it standing.

## Alternatives

- A row in Reel's database — rejected: it needs a migration and a table for what one file holds, and removing the file is enough to
  forget it.
- The record in the tree, as Jig does — rejected: the agent writes there.
- Telling a file unchanged by its size and time — rejected: an agent can set both.
- git's hashes of the files — rejected: with `text=auto` a file rewritten with CRLF has the same blob, and git sees no ignored file.
- Carrying comment lines too, as Jig does — rejected after an analysis: a line that moves changes what a test of line numbers sees, tests
  read sources as text, phpstan, pint and eslint read comments, and no list of the comments that are directives is complete. What is
  left is almost nothing, and where Reel merges by itself a miss is a merge.
- Carrying the proof of the risk tests — rejected: it costs two runs of a test, and an old proof could count for a test whose reason
  or table was edited since.

## Consequences

- A project whose code names its documents, such as `.md` files, rarely carries. Reel itself is one.
- A retry after an agent that left anything in the tree, such as the caches of its own test runs, runs the checks.
- Checks that change anything in the tree, ignored caches included, leave no record, so a project whose test runner writes a cache
  into it (PHPUnit's result cache, `node_modules/.vite`) does not carry.
- Not seen: an ignored file or an installed package that reads a document, as in the proof used here, the content of Go's module
  cache, and the developer tools behind `/usr/bin` after `xcode-select`.
- What a check asked of a service of this Mac, with the access Open, and what a tool reads of its settings in the home folder or in a
  `php.ini` are not seen, as in Jig.
- Every verification reads every file of the tree and every folder of the `PATH` before its checks, and the tree once more after a green
  or a carried result.
- There is no `--rerun`. Removing `green/` in Reel's data folder, or any change, runs the checks.
- No green result of checks in a container is kept or carried (adr-20261225-checks-run-in-the-container-a-person-allowed).
