---
id: adr-20261224-reel-runs-the-projects-checks-itself
type: adr
status: accepted
date: 2026-12-24
domains: []
paths:
  - "domain/verify/**"
  - "adapters/runtime/claude-code/**"
  - "domain/nodes/**"
  - "adapters/tasks/jig/**"
  - "domain/process/**"
reviewed_at: 2027-01-02
summary: "Reel runs the project's checks in the stage's sandbox before the agent of a verification, repairs a red one within the limit of review, waits for a person at a blocked one, and closes in Jig what it merged: T0, T1, and T2 and T3 with the receipt their class asks for."
---
# Reel runs the project's checks itself, repairs a red one and closes the task after the merge

## Context

The agent of the verification ran the checks and its word was the result. A red check stopped or closed the run, and a merged
task stayed open in Jig's files. In Jig a script runs the checks, a red one is repaired by the agent within the limit of two,
and the agent closes the task. In Reel a program leads the route, so the program does all three.

## Decision

- **The checks run inside the attempt that writes the verification, before its agent.** They are Jig's profiles, its map and
  `verify.full_run`. The mark of the attempt covers a cancel, a lost daemon and the processes left. An attempt that is lost
  has an unknown outcome and is never green.
- **They run in the sandbox of the stage, with its environment, without network and without the token**, but for this
  machine's ports where a person opened them (adr-20261224-a-person-opens-this-macs-ports-to-the-checks), one after another, and
  every process is stopped before the next one and before the agent. 30 minutes bound them all.
- **The exit code is believed for these commands alone.** Of an agent it still proves nothing.
- **The document is Reel's.** Its front matter says `result` and `checks`. The agent runs only after checks that did not fail, and its
  "passed" never overrides them.
- **Three things are told apart.** `failed` is the change's to mend. `blocked` is a check that the sandbox, the closed network or
  the set-up refused, or a package of Go that is red without the change too (adr-20261226-a-check-red-without-the-change-is-for-a-person): no repair mends that, so the run waits for a person in every mode. A check that was killed or ran out
  of time judges nothing, and the attempt is repeated.
- **Files that the checks change fail them.** What is sent is what was checked, so the change has to hold what they write. A tree
  that differs from the change before the checks, as after an attempt that was broken off, is `blocked`: a person looks.
- **A change of documents that no check reads runs none**, and the plan of the checks is told before them
  (adr-20261224-a-change-of-documents-no-check-reads-passes).
- **What one check leaves in the state directory is gone before the next**, but for Go's build cache. No result of a test is taken
  from that cache (`GOFLAGS=-count=1`); a compiled package that a script planted there would be.
- **Jig's `go`, `node`, `php`, `python`, `ruby`, `rust`, `shell` and `swift` run without a script of the project's, and layers (`extends`) are resolved as Jig does**, so
  `laravel` runs php's tests through artisan. A stack or a layer that cannot work runs nothing.
- **A check installs nothing.** Packages the project names and the tree has not, `node_modules` or a tool of `vendor/bin`, block the
  check with the reason, where Jig skips it or lets it fail: a repair cannot bring them; a run takes them from
  the project's folder when it starts (adr-20261224-a-runs-tree-takes-what-the-profiles-name). So does the
  package manager of a declared script of node that the sandbox does not see. `composer`, `shellcheck` and a tool the project does
  not name are a skip when they are missing, as in Jig; where all of `vendor` or a package the project asks for is missing, nobody
  knows which tools come with it, and each check of a tool that is not there blocks.
- **The tools of `python` come from `.venv` or `venv` of the tree and nowhere else.** One that the project's files name and the environment
  lacks blocks its check, mypy only where it is configured; one that nothing names is a skip, as in Jig. An environment whose Python does not start in the sandbox counts as refused by it.
  One that holds an editable package from a folder outside the tree blocks mypy and pytest: they would read other code than the change's.
  What the scope gives nothing to do is a skip before any tool is looked for.
- **`ruby` goes through `bundle`, `rust` through `cargo`, and one of them that a check does not see blocks**, where Jig skips: a green profile beside
  it would hide that nothing ran. rustfmt and clippy are a skip when they are missing, as in Jig, unless the project has a file of their settings; what `rust-toolchain.toml` lists is not read. What
  bundler or cargo says of a gem, a crate, a toolchain or a library that is not there blocks too, told from its words; a failed test never becomes a skip by what it printed.
- **A stack joins when an ordinary project of it can pass in the sandbox as it is.** What its tools write outside is first moved into the state directory by
  their own variables; one that could still only block is left out until the owner opens more: `dart`, `dotnet` and `jvm` (feature-seatbelt-sandbox).
- **`swift` runs with nothing of the sandbox opened** (accepted by the owner, 2026-12-25). A script of the check moves the person's temporary folder of macOS and
  the caches into a folder of the command, and wraps the tools of the toolchain, since Swift's build system starts them without the variables. The folder holds nothing but the
  answers of `xcrun`, which Reel asks for itself before any code of the project runs and copies anew for each command (feature-seatbelt-sandbox). Each command builds from
  nothing; of the project's `.build` it takes what SwiftPM fetched, binary artifacts among it, and never what the project built. A Swift that a check does not find, or that does not start, blocks, where Jig skips.
- **The commands of `node`, `php`, `python`, `ruby`, `rust`, `shell` and `swift` have an empty home folder** in the state directory. The person's is closed, and pnpm, yarn and
  composer break on that or make every red test look refused.
- **Where nothing passed and Reel does not know a profile, the document says `checks: none`**, never `passed`. The run goes on, and the
  last gate asks the records as after checks that passed.
- **The list of profiles and `verify.full_run` are the base commit's; profiles, maps and scripts are the tree's**, since a task may
  mend the checks. The document names a change of them.
- **A verification that did not pass is repaired as a P0 or a P1 is**: the same count, the same limit of two, the same sign when the
  same checks are red again, but for an author who left the tree as it was and says there is nothing to repair
  (adr-20261226-a-check-red-without-the-change-is-for-a-person), and for the red they saw alone
  (adr-20261231-a-refusal-and-an-authors-word-excuse-only-the-red-they-are-of). After that the run waits for a person in every mode. It still counts as a failed run.
- **After a proven merge Reel closes the task**, since adr-20270102-a-merge-closes-the-task-of-a-manual-run-too of a run started by hand too, with the knowledge decision, in one write under Jig's
  revision, and prunes the queue. A T4 is closed by the records of its route
  (adr-20261224-the-gate-of-a-critical-task-holds-three-texts). It stays open without them, and the journal says why. So does a T2 or a T3 filed with `route_evidence: required`, as every new one is, whose receipt does not name the review of
  its class, but for a hotfix of T2, whose route has no review, a T3 without a yes to its `design.md` as it is, and any task with a P0 or a P1 open or fixed in its `findings`. Until 2026-12-24 Reel wrote no receipt, and
  every such T2 and T3 stayed open (feature-reel-run).
- A run begun before this goes on as it did, and so does a project whose only profile is `generic`. The profiles beyond `go`, the layers and
  `none` have a mark of the stage of their own, `Stacks`.

It replaces, in adr-20261222-reel-ships-the-work-itself, that a run without stops is closed when its verification did not pass,
where Reel ran the checks.

## Alternatives

- A stage of its own with the runtime `reel` — rejected: that runtime has no process to find after a restart.
- Running the checks outside the sandbox, as Jig does — rejected: they are the code an agent has just written.
- Taking a check the sandbox refused for a failed one — rejected: an agent would "repair" it by skipping the test.
- Taking it for "not checked" and going on — left to the owner then. Since adr-20261224-a-person-opens-this-macs-ports-to-the-checks
  it is left to CI, where somebody waits for CI, and a person is asked before the merge.
- Opening the names that Swift writes in the person's temporary folder — rejected: `TemporaryItems` and `TemporaryDirectory.*` are other programs' too. A folder of Reel's own there works,
  but one that macOS makes in it cannot be deleted.
- `--build-system native` for Swift, which needs no wrapper — rejected: Swift calls it deprecated, and it is not what the person builds with.
- Refusing a project with a profile Reel cannot run yet — rejected: the document names it, and its checks are the agent's
  as before.
- Writing a receipt of review to close T2 — rejected: it would claim a review Jig did not see. Since 2026-12-24 Reel writes
  the receipt of the review its own route ran (feature-reel-run), and of nothing else.

## Consequences

- A Go project finds its modules in the home folder's cache, which a node reads. One whose tests open a port needs Open, or its check is
  left to CI or blocked (adr-20261224-a-person-opens-this-macs-ports-to-the-checks).
- A repeated verification runs the checks again, unless only documents none of them reads differ from a green run Reel saw
  (adr-20261224-a-green-result-is-carried-over-documents, which changes what stood here: nothing green was reused).
- A project on node or php whose packages are not installed in its folder waits for a person.
- A run's tree has no `.venv`: a virtual environment does not work in another folder, so Jig's profile carries none. A project on Python that names
  its tools, or has no check beside them, waits for a person at every verification of an autopilot whose change they check. One made with `uv venv --relocatable`, on a Python outside the home folder, does
  move and can be named in `worktree.carry`. A manual run in the project's own folder uses the one there.
- The poetry environment and `$VIRTUAL_ENV`, where Jig looks too, are not used: the first lies in the closed home folder, the second is of a person's shell.
- A new package that the change asks for and nobody installed blocks a check of Python, as for node and php. So does a plugin, or another version
  of pytest or ruff. It is told from the words of the tools, read in their sources on 2026-12-25; an unknown option of pytest counts as a missing plugin
  when the change edits the packages, so a mistyped one asks a person too. With `--tb=no` pytest cuts the name short, and the check fails instead.
- With mypy configured, a change of documents alone never passes as one no check reads, as in Jig. A project with an ordinary `.venv` never carries a green result:
  the link to its interpreter leads out of the tree.
- The caches of ruff, mypy and Python's byte code lie in empty folders outside the tree. pytest's `.pytest_cache` stays in it: switching that plugin off
  breaks a project whose `addopts` hold `--lf` or `--ff`.
- `python` was tried on stubs of ruff, mypy and pytest and a real Python, not on the real tools.
- `python`, `ruby`, `rust` and `swift` came later and have no mark of their own: a run already begun with `Stacks`, which means every module of Reel's, gets them at its next verification.
- A project on Ruby passes with a Ruby that a check finds, the system's or one that Homebrew links, and gems beside it or in the tree. One whose Ruby rbenv, asdf or mise
  keeps in the home folder waits for a person; so does one with gems in `vendor/bundle`, until `worktree.carry` names it and `.bundle`.
- A project on Rust passes with a `cargo` from Homebrew and no crates but its own, or those `cargo vendor` put into it. The usual one, with rustup and `~/.cargo`, waits for a person.
  A `.cargo/config.toml` of the home folder is in the way too: cargo looks for one above the project and cannot read it.
- With a `Gemfile.lock` in the tree bundler runs frozen. Otherwise it writes this Mac's platform into the lock, and an untouched project fails for files that the checks changed.
  Cargo.lock names no platform and is rewritten only when the change left it behind, which the change has to hold.
- `PARALLEL_WORKERS=1` and `DISABLE_SPRING=1`: Rails splits its tests over a unix socket and Spring listens on one, and the sandbox closes both.
- Each command of cargo builds into an empty folder outside the tree, so clippy and the tests build from nothing, and nobody plants a result.
- cargo is asked which crates the root workspace holds: a changed crate outside it, as of a fuzz folder, is left to CI by name and the others are checked.
- Risk tests of Ruby, Rust and Swift are "not proved", as Python's.
- `ruby` was tried with the system's bundler, rake and minitest; rubocop, rspec and Rails never ran. `rust` was tried on a stub of cargo with the real C compiler; the words of
  cargo and of bundler 4 were read in their sources on 2026-12-25.
- A project on Swift with packages from outside waits for a person in an autopilot until `worktree.carry` names `.build`. A manual run in the project's own folder uses the one there.
- `DIRHELPER_USER_DIR_SUFFIX` and `xcrun_db`, which move the folders, are not documented by Apple. On a macOS that ignores them the check is `blocked`, and a test in the real sandbox turns red.
- A `Package.resolved` that was not there before is removed after a check of Swift; one that the change left behind is rewritten, which the change has to hold.
- `swift` was tried with Xcode's Swift 6.4.4, a small package, a package from outside, a binary one, targets of C, C++, Objective-C and assembler, resources, a macro, a release build, and a plugin of the build. A package of a registry was tried only as one that is not there. A plugin's generator that writes a file "atomically" is refused, as the build system starts it without the variables too, and the check is `blocked`. With the Command Line Tools alone there is no XCTest, and it blocks. `xcodebuild` and simulators are not used, as in Jig.
- A project's own `verify.sh` keeps the person's closed home folder: a red test of pnpm in it may be told as `blocked`.
- `.env` comes into an autopilot's tree only when `worktree.carry` names it, never by a profile, and then an agent can read it. Without it a Laravel test
  that needs the key of the application is `blocked`; a key for the tests in `phpunit.xml` mends that.
- `covers` of a profile hands a check over, but not in a change that edits it, and `requires` warns (adr-20261224-a-covered-check-runs-once).
- "The checks run in the sandbox of the stage" has one exception since: a container a person allowed
  (adr-20261225-checks-run-in-the-container-a-person-allowed).
