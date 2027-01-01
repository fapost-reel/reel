---
id: adr-20261223-a-raised-version-waits-for-a-person
type: adr
status: accepted
date: 2026-12-23
domains: []
paths:
  - "domain/release/**"
  - "domain/lead/**"
  - "domain/nodes/**"
  - "domain/artifacts/**"
  - "adapters/runtime/ship/**"
  - "adapters/delivery/laravel/handlers/runs/**"
  - "adapters/delivery/laravel/handlers/frame/**"
  - "adapters/delivery/laravel/handlers/autopilot/**"
  - adapters/delivery/laravel/resources/js/components/MergeAsk.vue
  - adapters/delivery/laravel/resources/js/levels.ts
  - adapters/delivery/laravel/resources/js/components/NodePanel.vue
summary: Every change that raises the project's version, a minor one too, is merged only after a person's yes; it is told from the sent commit, and not known means held.
reviewed_at: 2027-01-01
---
# A change that raises the version waits for a person

## Context

By adr-20261223-a-project-has-one-level-and-the-mode-says-who-asks the autopilot merges what it sent once the checks have
passed. A raised version is a release: whatever publishes from the default branch publishes it, and that cannot be taken back.
The autopilot takes no task that is named a release, but any task may change `VERSION` or `package.json` on the way. Jig finds
such a change in the diff, and its setting `release.merge` lets the agent merge a minor release and never a major one. The owner
decided on 2026-12-23: hold every one.

## Decision

- **A change that raises the project's version is merged only after a person's yes**, in every mode and whatever the size of the
  raise. It gets its pull request like any other. When its checks have passed the page asks, as it does for a manual run, and
  the yes is for the commit that was shown.
- **It is told from the commit.** The ship stage, which is Reel's own code, compares the version files of the commit it sends with
  those of its base and keeps the answer beside the pull request. What an agent says of the version counts for nothing.
- **What counts is Jig's rule** (`domain/release`): the root files `VERSION`, `package.json`, `composer.json`, `pyproject.toml`,
  `Cargo.toml` and `scripts/VERSION`; a version that went up, or any change of one that is not X.Y.Z. A first version, a removed
  one, a lowered one and a dependency's are no raise.
- **Not known means held.** That is a version file that is a link, JSON whose version cannot be read, a git that did not
  answer, and work that was sent before Reel looked.
- **While a person is asked, the run keeps its place in the project**, as every pull request that waits to be merged
  (adr-20261223-an-autopilot-run-starts-from-a-copy-of-main-that-reel-keeps). Either answer frees it. Since 2027-01-01 a run without stops
  keeps none while it is asked about (adr-20270101-without-stops-reel-merges-what-it-could-not-check-and-writes-it-down).

It replaces, for such a change alone, two sentences of adr-20261223-a-project-has-one-level-and-the-mode-says-who-asks: that
the autopilot goes to the level by itself, and that an autopilot with stops merges by itself too. The rest of it stands.

Differences from Jig: no `release.merge` and so no merge of a minor release by the autopilot; no draft for a major one, since the
question on the page does that work; JSON is read by its top-level `version`, `Cargo.toml` also in `[workspace.package]`,
each table of a TOML file by itself, and a version that moved between two tables across them, where Jig's reading misses a raise; and what is not known is held, which Jig's ship lets pass.

## Alternatives

- Merging minor releases by themselves, as `release.merge: agent` in Jig: rejected by the owner.
- Looking at the merge instead of at the send: the commit is not on this machine any more, and the forge would have to be asked.
- Holding every change of a version file: a dependency added to `package.json` would wait for a person each time.
- Freeing the place while a person is asked, as a run stopped in Jig does: not taken, since the owner decided that a new task waits
  for the merge of the one before. It stays open to them.

## Consequences

- With one task at a time, a release that nobody answers stops the queue of its project until it is merged or left open, but without stops.
- A version kept anywhere else, such as in source code or in a package below the root, is not seen, as in Jig. Nor is
  one that a TOML file writes with a dotted key, as `project.version = "1.0.0"`.
- Work sent by an older Reel and not yet merged at the update asks once.
