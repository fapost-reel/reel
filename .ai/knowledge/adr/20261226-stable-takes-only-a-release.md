---
id: adr-20261226-stable-takes-only-a-release
type: adr
status: accepted
date: 2026-12-26
domains: []
paths:
  - "cmd/reel/**"
  - "cmd/reel-build/**"
  - "domain/builds/**"
  - "domain/release/**"
  - "adapters/builds/**"
  - "adapters/store/sqlite/**"
  - "adapters/delivery/daemon/**"
  - "internal/buildinfo/**"
  - domain/nodes/inside.go
  - domain/nodes/gatekeeper.go
  - domain/nodes/other.go
  - VERSION
  - CHANGELOG.md
summary: Stable takes only a release, a tag on main with its number in VERSION and notes for people, which a person makes; next goes on taking main, and a parent switches the builds as before.
reviewed_at: 2026-12-30
---
# Stable takes only a release; stable and next stay two lines, and a parent process switches the builds

## Context

adr-20261225-stable-and-next-are-two-lines-and-a-parent-switches-the-builds let stable take any commit of `main` whose checks passed, and
rejected version numbers because "one person would read them". The owner said on 2026-12-25 that this reason is wrong: Reel goes on to other
people, and stable was meant to be a version with a tag. This decision says what stable takes and repeats what stays of the earlier one, so
that it can replace it whole.

## Decision

New:

- **A release is told from origin, never from a claim**: a tag `vX.Y.Z`, on a commit that was the tip of `main` (the only commits `checks`
  runs on exactly), whose `VERSION` holds that number and whose `CHANGELOG.md` has a section `## X.Y.Z`, written for people.
- **The number stands in one place, the root file `VERSION`**, embedded into the program; `0.0.0` says that there was no release yet. A
  raise of it waits for a person by adr-20261223-a-raised-version-waits-for-a-person. A program says `X.Y.Z+<commit>`, which does not claim to
  be that release.
- **Stable takes only a release.** `make stable` builds the one with the highest number and, once it has found it to be a release, writes
  `release.json` beside the build. A build without that file is not offered and is refused with the reason. A tag that is no release is said,
  and no older one is taken in its place. Releases are ordered by number; against a stable that has none, by the time of the commit.
- **A person tags.** `make release` checks all of it, shows the notes and what was merged after the number was raised, and asks for the
  number at a terminal. It sends the tag with the access of this clone's own account. No CI and no agent tags.
  *This paragraph no longer holds: CI tags, by adr-20261226-ci-tags-the-merge-that-raised-the-version.*
- **The page names releases by number**, with what is new in them; the commit is in the details. A release is *out* for This Mac once
  `make stable` built it there.
- **An urgent fix is a task, then a release at once.** It carries everything merged since the last release.

What stays:

- **Two lines, one program.** *Stable* carries the work, with the data folder and port as before. *Next* (`reel serve --next`) is for trying
  Reel itself: records of its own in `Reel Next`, port 4749, the newest build of the folder. In code the word is `line`; a channel carries messages.
  *Under `make follow` next runs what its follower built: adr-20261230-a-follower-keeps-next-on-main.*
- **Next cannot harm stable.** It sends no message and touches no bot token, keeps its checks closed, and takes no project that stable
  has: it asks over stable's socket when a project is added, when the autopilot is switched on and before each of its runs, and takes
  nothing while stable does not answer. Stable asks next only when it adds a project, and goes on without an answer.
- **A person switches, by a press, and only with nothing under way**: to a release whose check `checks` passed on GitHub for exactly its
  commit, whose tests Linux cannot run passed on this Mac, and which got ready on a copy of the records. Unknown is not passed.
- **One gate.** All work that begins passes one entry, which is shut before anybody looks who is inside. It lives in memory: only one
  process writes the records, and after a crash the gate must not stay shut.
- **A parent runs the builds** where the data folder has `builds.json`: it starts the current one as a child, and when a new one does not
  say "ready" within 60 s it returns the records and starts the previous one. Until the parent has recorded the new build and said "work",
  that build touches nothing but the database. The two may be of different commits, so
  what they say to each other is small, only grows, and is pinned by a test.
- **The records are copied before a migration, and an older build refuses newer records.** A failed migration puts the copy back by itself.
  A change that writes what an older build would misread needs a migration, even an empty one.
- **No way back over work done.** Going back over a migration returns the copy, which is allowed only while the journal has no new event. After
  that a fault is mended by a newer build. The build that ran before may be gone back to though it is no release.

It refines adr-20261221-macos-only-with-a-launchd-daemon: one Reel of a machine carries the work, and next stands beside it for trying.
The page and Reverb of next, asked for as a check starts, are closed to stable's open checks
(adr-20261224-a-person-opens-this-macs-ports-to-the-checks).

## Alternatives

- Go's own stamp of the version — rejected: it follows tags, but falls back to a date at 2.0, since the module's path does not end in `/v2`.
- The number set by the linker for a release — rejected: a build tried in next would have to be built a second time to become the release.
- The release in `build.json` — rejected: `make next`, of an older checkout too, writes that file anew and would lose it.
- CI tags a raised number — rejected for now: Jig's autopilot may merge a minor raise, and a release would go out without a person.
  *No longer rejected: adr-20261226-ci-tags-the-merge-that-raised-the-version.*
- Notes in a GitHub release — rejected: they are not reviewed with the code, and showing them takes the network.
- A release of one fix on top of an old tag — left out: its commit has no exact check, and next could take it for the newest `main`.
- Of the earlier decision, still rejected: Reel replacing itself with `exec`, or launchd bringing the previous build back (a build that fails
  at once cannot); next on a copy of stable's records (it would inherit autopilots and trees); migrations that go down; a build made by Reel
  itself (it runs no project's code outside the sandbox); switching by itself when Reel is free.
- Builds made by CI and downloaded — rejected until a release is signed.
  *A trial program for a narrow circle is built before that; stable does not take it:
  adr-20270102-a-trial-program-is-built-with-each-release-and-published-by-a-switch.*

## Consequences

- Until the first release there is no stable build: a Reel started from `bin/reel` works without `builds.json`, as before.
- The first release becomes the current build without a press: there is nothing to switch from yet.
- A stable of an older build does not know the rule and offers a build of `main` once more; `make stable` of an older checkout makes the tip
  of `main` stable where there is no `builds.json`.
- A build made before next came knows neither the refusal of newer records nor `--next`: the data folder and program of before the first
  update have to be copied by hand once.
- A tag that was sent is not taken back: a fault is mended by the next number. A moved tag is refused where the first build of it stands.
- The proxies of next's agents stay reachable for stable's open checks. While a next runs that does not say its ports within 2 s, stable's
  checks run closed.
- Next asks stable for its autopilot alone; a run a person starts in next, and what it began before, goes on where stable has the project too.
- A second clone of one repository is another project to both lines.
- Nothing tests that a change of what is written came with a migration; the review looks for it (convention-core-ports).
- A build that ends after it was confirmed stops Reel, and it does not fall back: something may have been sent already.
  *Not on a Mac that follows main: adr-20270102-a-bad-build-of-main-gives-way.*
  Where Reel starts at login, launchd starts the same build again (adr-20261226-reel-starts-at-login-through-a-fixed-copy).
