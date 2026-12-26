---
id: adr-20261226-an-old-program-stops-a-run-before-it-starts
type: adr
status: accepted
date: 2026-12-26
domains: []
paths:
  - domain/verify/programs.go
  - domain/lead/programs.go
  - "domain/workspace/**"
  - adapters/runtime/claude-code/programs.go
  - adapters/project/git/programs.go
summary: "Before a run starts Reel compares the Node, PHP and Python the project's files ask for with those its checks would find: no Node or PHP, or an older one, refuses the start and suspends the autopilot where a check is certain to need it; another one that may do, and any Python, is only told."
---
# A run that an old or missing Node or PHP would fail is not started

## Context

A stage finds the programs of this Mac on a `PATH` of its own and does not read the home folder, so it may find another Node than
the person's shell, or none. A project often names the version it needs. A run found out at its verification, after the stage that
writes the code was paid for. The owner answered on 2026-12-26 that a project on npm alone is refused where the full set is left to CI, and that
the Node a person allowed from their home folder counts. The rest was chosen by the agent of an unattended run
(`old-programs-are-told-before-a-run`); proposed until the owner accepts it.

## Decision

- **Before a run starts Reel compares** what the run's base commit asks for (`engines.node` of the root `package.json`, `.nvmrc`,
  `.node-version`) with what the sandbox finds. The version is asked in the sandbox, by the shell and the `PATH` of a check, with the tools of the home folder
  that a person allowed for the project (adr-20261226-a-person-lets-runs-read-one-tool-of-the-home-folder): the Node allowed there is the project's. A project that names
  nothing has the sandbox asked nothing.
- **PHP and Python are compared too** (`port-herd-and-host-runtime`): `require.php` of the root `composer.json` by Composer's own grammar, and
  `.python-version`, a pin that stands for its minor version from there on. Each program a project names is asked once, and a doubt about one says nothing of another.
- **A run that cannot pass is not started**: a check of the profile `node`, itself or below a layer, starts Node for certain, and there is none or one
  older than anything any of the files asks for. A start by hand and a small fix are refused before a new task's folder is made; the autopilot is suspended before a tree is
  made, as where the checks have nowhere to run (adr-20261225-checks-run-in-the-container-a-person-allowed). Both versions, the file
  and what mends it are told: installing a newer one, or allowing one of nvm's in the project's settings. Where one is allowed already, another
  choice there is named, since the allowed one goes before any installed.
- **For PHP the same holds** where the profile `php` runs phpunit or pest, phpstan or larastan, or pint, which `composer.json` names; a command of the
  project's own counts where it begins with `php`, as Laravel's `php artisan test` does, and no other one. Where the full set is left to CI PHP is only told. The PHP of
  Herd's that a person allowed is the project's.
- **Another Python is only told**: the checks run on the project's own environment, not on the `python3` that is found.
- **A run that may pass starts and says so**, as `run.programs` in the journal, written with the run itself: the version is newer than
  asked, one of the files takes it, the full set is left to CI (`verify.full_run: ci`) and the change may reach no check that
  starts Node, the checks run in a container, or no check here is certain to start Node: package.json has no
  `test`, `lint` or `typecheck` script, a layer drops the check, another profile may cover it, a script or a command of the project's own or Bun runs it.
- **With the full set left to CI only a project on npm is refused, and only for want of any Node.** npm comes with Node, so without it npm is as a rule
  missing too and every check is blocked; pnpm and yarn may be there without one, and an older Node may be started by nothing.
- **A pinned version (`.nvmrc`, `.node-version`) stands for its major version** from there on: people pin a patch and work with the next one.
- **A doubt holds nobody**: a condition Reel does not understand, such as `lts/*`, with whatever another file
  names beside it; a link, files that cannot be read, a program that does not answer in 10 seconds. That there is no Node at all is no doubt.
- **There is no way round the refusal** but installing Node, allowing one from the home folder or changing the project's file.
- **Finding a version knows nothing of the requirement** (`workspace.Programs`), so that whatever else has to know a program's version can ask it.

## Alternatives

- Warning alone — rejected: nobody reads it in an unattended run, and the tokens are spent all the same.
- Refusing every other version, a newer one too — rejected: `brew` gives the newest Node, and most projects pass with it.
- "Start anyway", or a setting for it — left until somebody needs it: `brew install node` or a version allowed in the settings mends every case that is refused.
- Asking the person's shell, or looking for the file on the `PATH` — rejected: neither says what a check will start.
- Other stacks — not now. Go finds or fetches the toolchain its module names; Ruby, Rust and Swift wait for a person already when their
  program is missing.
- A second reader for Composer's conditions — rejected: they differ from npm's in a few signs, and one reader holds both.
- Reading `requires-python` of `pyproject.toml` — left: Jig does not, and it is a third grammar for what is only told.

## Consequences

- A project that passes with an older Node than it asks for starts no run any more until one of the two is changed.
- A start asks up to three programs one after another, each bounded by 10 seconds.
- What a change will touch is not known yet: a task that would change documents alone, for which no check runs, is held too.
- `engines` of a package below the root, `devEngines`, Volta and the versions of npm, pnpm and yarn are not read.
- What no file of the project says, such as the Node that Jig itself needs, is not caught here. A red check that was red without
  the change too still goes to a person after the fact.
- A Node or a PHP that Homebrew keeps unlinked, as `node@22` or `php@8.3`, is not found until it is linked.
