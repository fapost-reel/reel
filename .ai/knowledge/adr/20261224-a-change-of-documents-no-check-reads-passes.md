---
id: adr-20261224-a-change-of-documents-no-check-reads-passes
type: adr
status: accepted
date: 2026-12-24
domains: []
paths:
  - "domain/verify/**"
  - "adapters/runtime/claude-code/**"
  - "domain/process/**"
summary: Reel passes a change of documents alone with one line when two plans of the checks prove that none reads it and nothing in the tree names, embeds or keeps it as data; stricter than Jig. The plan is told before the checks run.
reviewed_at: 2026-12-24
---
# A change of documents that no check reads passes with one line

## Context

Under `verify.full_run: local` an edit of one page ran the whole set of checks before its verification. Jig passes such a change
in one line: two plans of its profiles, one narrowed to the change and one not, show that the scope alone skips every check. Jig's
profiles call every `*.md`, `docs/` and `.ai/` documentation, and leave the front end of a PHP project and assets out, so what a test
reads all the same is missed there unless a map names it. Reel merges by itself, and a green result where a check was needed is the
worst thing its verification can give.

## Decision

- **Jig's proof is taken over.** The plan of the checks narrowed to the change starts nothing, leaves nothing to CI and lacks no tool; the
  plan of the full set names the same checks and would start one. A profile Reel does not know, a `verify.sh` that does not explain itself, a
  check that would be blocked or a broken map proves nothing, and the checks run.
- **Only a change of documents alone** (`.md`, `.mdx`, `.rst`, `.txt`, no link) can pass so, and never one that decides the checks: the team's
  file, a profile, a map, a script of a gate, the setup of a tool.
- **A document that something may read runs the checks.** It lies in a folder of data (`testdata`, `fixtures`, `views` and the like) or beside
  Go code that embeds; a file of the tree that is no document itself names it, a folder above it or its extension, as a word in letters of any case; the tree has a link;
  or, where the profile `node` runs, `package.json` has a script `lint`, or a `test` that is more than plain jest or vitest, those around them (`pre`,
  `post`) included. What Jig, the agents and CI are told, files whose name begins with a dot, locks and installed packages are not asked. When in doubt the checks run.
- **A `-` in a map lifts none of it**: in Reel it is also how a project leaves a check to CI.
- **The result is one line**, `verify: no check reads what changed: …`, and `checks: passed`. The risk tests, a hotfix's bug test and the scripts of
  `ready` follow as after checks that ran.
- **The plan of a run is told before the checks**, as `plan: …` lines in the journal: each check with `full`, `filtered`, `conditional` or `skip`,
  `blocked` or `fail` where it would end so at once, and `unknown` for a script that does not explain itself. Where a document may be read, the
  reason comes first. It selects by the run's own code and starts no tool of the project; a `verify.sh` is asked with
  `JIG_VERIFY_EXPLAIN=1` when its `scope` lists `changed` and `explain`.
- A run begun before goes on as it did: the mark is the stage's own, `Inert`.

It extends adr-20261224-reel-runs-the-projects-checks-itself.

## Alternatives

- Jig's rule as it is, where the profiles and the map alone say what is documentation — rejected: an embedded, golden or tested page would pass unread, and
  the owner asked for no false green.
- Letting a map's `-` lift a document — rejected after a review: one profile's map spoke for another, and `-` has two meanings.
- Taking a plain `eslint` for no reader of documents — rejected: a plugin brings its own pattern for markdown, and no file of the project says so.
- Carrying a green result over an edit, as Jig does beside this — not here: adr-20261224-a-green-result-is-carried-over-documents, with its record where no node writes.

## Consequences

- An edit of a README or of a page passes at once in a project whose code does not name it. A project of node with a lint script, or with links, runs
  its checks as before, and so does Reel itself, whose code names such files.
- A check that walks the whole tree and names no folder, name or extension is not seen, as in Jig. A line of a map that names a test for the
  document has the checks run.
- A run asks the shell which tools are there once more for its plan, and starts a `verify.sh` that explains up to three times.
- A verification with this line ran no check: nothing later may take it for a green run.
