---
id: adr-20261226-an-old-program-stops-a-run-before-it-starts
type: adr
status: accepted
date: 2026-12-26
domains: []
paths:
  - domain/verify/programs.go
  - "domain/lead/**"
  - adapters/runtime/claude-code/programs.go
  - adapters/project/git/programs.go
  - "domain/workspace/**"
summary: "Before a run starts Reel compares the Node the project's files ask for with the one the sandbox finds: none or an older one refuses the start and suspends the autopilot, another one that may do is only told."
---
# A run that an old or missing Node would fail is not started

## Context

A stage finds the programs of this Mac on a `PATH` of its own and does not read the home folder, so it may find another Node than
the person's shell, or none. A project often names the version it needs. A run found out at its verification, after the stage that
writes the code was paid for. Approved by the agent of an unattended run (`old-programs-are-told-before-a-run`), not by the owner.

## Decision

- **Before a run starts Reel compares** what the run's base commit asks for (`engines.node` of the root `package.json`, `.nvmrc`,
  `.node-version`) with what the sandbox finds. The version is asked in the sandbox, by the shell and the `PATH` of a check. A project that names
  nothing has the sandbox asked nothing.
- **A run that cannot pass is not started**: a check of the profile `node`, itself or below a layer, starts Node for certain, and there is none or one
  older than anything any of the files asks for. A start by hand is refused before a new task's folder is made; the autopilot is suspended before a tree is
  made, as where the checks have nowhere to run (adr-20261225-checks-run-in-the-container-a-person-allowed). Both versions, the file
  and how to install a newer one are told.
- **A run that may pass starts and says so**, as `run.programs` in the journal, written with the run itself: the version is newer than
  asked, one of the files takes it, an older Node stands where the full set is left to CI (`verify.full_run: ci`) and the change
  may reach no check that starts it, the checks run in a container, or no check here is certain to start Node: package.json has no
  `test`, `lint` or `typecheck` script, a layer drops the check, another profile may cover it, a script or a command of the project's own or Bun runs it.
- **A pinned version (`.nvmrc`, `.node-version`) stands for its major version** from there on: people pin a patch and work with the next one.
- **A doubt holds nobody**: a condition Reel does not understand, such as `lts/*`, with whatever another file
  names beside it; a link, files that cannot be read, a program that does not answer in 10 seconds. That there is no Node at all is no doubt.
- **There is no way round the refusal** but installing Node or changing the project's file.
- **Finding a version knows nothing of the requirement** (`workspace.Programs`), so that whatever else has to know a program's version can ask it.

## Alternatives

- Warning alone — rejected: nobody reads it in an unattended run, and the tokens are spent all the same.
- Refusing every other version, a newer one too — rejected: `brew` gives the newest Node, and most projects pass with it.
- "Start anyway", or a setting for it — left until somebody needs it: `brew install node` mends every case that is refused.
- Asking the person's shell, or looking for the file on the `PATH` — rejected: neither says what a check will start.
- Other stacks — not now. Go finds or fetches the toolchain its module names; Python's tools come from the project's environment; Ruby,
  Rust and Swift wait for a person already when their program is missing; Composer's conditions are another language.

## Consequences

- A project that passes with an older Node than it asks for starts no run any more until one of the two is changed.
- What a change will touch is not known yet: a task that would change documents alone, for which no check runs, is held too.
- `engines` of a package below the root, `devEngines`, Volta and the versions of npm, pnpm and yarn are not read.
- What no file of the project says, such as the Node that Jig itself needs, is not caught here. A red check that was red without
  the change too still goes to a person after the fact.
- A Node that Homebrew keeps unlinked, as `node@22`, is not found until it is linked.
