---
id: adr-20261225-stable-and-next-are-two-lines-and-a-parent-switches-the-builds
type: adr
status: accepted
date: 2026-12-25
domains: []
paths:
  - "cmd/reel/**"
  - "cmd/reel-build/**"
  - "domain/builds/**"
  - "adapters/builds/**"
  - "adapters/store/sqlite/**"
  - "adapters/delivery/daemon/**"
  - domain/nodes/inside.go
  - domain/nodes/gatekeeper.go
  - domain/nodes/other.go
summary: Stable carries the work and next is for trying Reel itself; a person switches stable to a checked build with nothing under way, a parent process brings the previous build and the records back when it does not start, and there is no way back over work done.
---
# Stable and next are two lines of one program, and a parent process switches stable between builds

## Context

Reel is to carry the work on Reel. The build that carries it was replaced by hand: `git pull`, `make build` over the running program, a
restart. A migration that failed left records nobody could open, an older build opened records of a newer one, and a build that did not
start left nobody working. The owner decided on 2026-12-25 to have it all in one task, what makes a build fit for stable, that there
is no way back over work done, and that a person starts stable in a terminal until launchd does.

## Decision

- **Two lines, one program.** *Stable* carries the work, with the data folder and port as before. *Next* (`reel serve --next`) is for trying
  Reel itself: records of its own in `Reel Next`, port 4749, the newest build. In code the word is `line`; a channel carries messages.
- **Next cannot harm stable.** It sends no message and touches no bot token, keeps its checks closed, and takes no project that stable
  has: it asks over stable's socket when a project is added, when the autopilot is switched on and before each of its runs, and takes
  nothing while stable does not answer. Stable asks next only when it adds a project, and goes on without an answer.
- **A person switches, by a press, and only with nothing under way.** A build may be switched to when the check `checks` on GitHub passed for
  exactly its commit, the tests Linux cannot run passed on this Mac, and it got ready on a copy of the records. Unknown is not passed.
- **One gate.** All work that begins passes one entry, which is shut before anybody looks who is inside. It lives in memory: only one
  process writes the records, and after a crash the gate must not stay shut.
- **A parent runs the builds** where the data folder has `builds.json`: it starts the current one as a child, and when a new one does not
  say "ready" within 60 s it returns the records and starts the previous one. Until the parent has recorded the new build and said "work",
  that build touches nothing but the database, so that returning the copy undoes everything. The two may be of different commits, so
  what they say to each other is small, only grows, and is pinned by a test.
- **The records are copied before a migration, and an older build refuses newer records.** A failed migration puts the copy back by itself.
  A change that writes what an older build would misread needs a migration, even an empty one, or the refusal does not work.
- **No way back over work done.** Going back over a migration returns the copy, which is allowed only while the journal has no new event. After
  that a fault is mended by a newer build.

It refines adr-20261221-macos-only-with-a-launchd-daemon: one Reel of a machine carries the work, and next stands beside it for trying.
It changes one consequence of adr-20261224-a-person-opens-this-macs-ports-to-the-checks: the page and Reverb of next, asked for
as a check starts, are closed to stable's open checks.

## Alternatives

- Reel replaces itself with `exec`, without a parent — rejected: a build that fails at once cannot bring the previous one back.
- launchd brings the previous build back — rejected: it starts the same failed build again.
- Next on a copy of stable's records — rejected: it would inherit switched-on autopilots and other runs' trees. The trial on a copy tests
  the migration.
- Migrations that go down — rejected: each would be written and tested twice for a rare case.
- CI builds and Reel downloads — rejected: macOS minutes are dear, and a downloaded program has to be trusted.
- Reel builds itself — rejected: it does not run a project's code outside the sandbox, and inside it `npm ci` has no network.
- Version numbers — rejected: one person would read them, and a commit is exact.
- Switching by itself when Reel is free — rejected: adr-20261221-macos-only-with-a-launchd-daemon asks for an explicit act.

## Consequences

- The proxies of next's agents stay reachable for stable's open checks: their ports come and go, and next does not tell them.
- While a next runs that does not say its ports within 2 s, stable's checks run closed.
- A build made before this decision knows neither the refusal nor `--next`. The data folder and program of before the first
  update have to be copied by hand once.
- Next asks stable for its autopilot alone. Where stable takes a project that a stopped next has already, a run a person starts in next,
  and what it began before, goes on there.
- A second clone of one repository is another project to both lines.
- Nothing tests that a change of what is written came with a migration; the review looks for it (convention-core-ports).
- A build that ends after it was confirmed stops Reel, and it does not fall back: something may have been sent already.
  *Not on a Mac that follows main: adr-20270102-a-bad-build-of-main-gives-way.*
- Starting at login is a task of its own (`reel-at-login`): launchd will run `reel serve`, and that the current build.
