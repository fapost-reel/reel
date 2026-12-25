---
id: adr-20261225-checks-run-in-the-container-a-person-allowed
type: adr
status: accepted
date: 2026-12-25
domains: []
paths:
  - "adapters/container/**"
  - "domain/workspace/**"
  - "domain/lead/**"
  - "domain/nodes/**"
  - "domain/verify/**"
  - "adapters/runtime/claude-code/**"
  - "adapters/trees/**"
  - "adapters/sandbox/**"
summary: A project's checks run in its Devilbox container only once a person allowed exactly what they were shown; Reel calls docker itself, refuses before the start where checks have nowhere to run, and holds git off a project whose git files a check changed.
---
# Checks run in the container a person allowed, called by Reel, and nowhere behind their back

## Context

A project that lives in a container cannot pass its checks on this Mac: its PHP, its database and its services are there. Jig
runs them in the container without asking. Reel closes its checks in a sandbox, and Docker gives whoever reaches it almost all
of the machine, so the code an agent has just written must not reach Docker, and running it in a container has to be a choice of
the machine's owner. A container of Devilbox mounts every project of its data folder, often `~/.ssh`, and has the network.
Approved by the owner at the gate of `port-container-checks`, 2026-12-25, and again after the trials changed how left processes
are searched for.

## Decision

- **Reel calls `docker exec` itself** (`workspace.Containers`, `adapters/container/docker`), by the container's full id, with a
  command, a user and a folder it builds. The code of a project never reaches Docker; a container that holds Docker's socket runs
  no check. Reel runs no compose, ddev, lando, devcontainer or sail, which read the project's files on this Mac, and starts,
  stops and changes no container. Docker's client is taken from fixed places, its context has to be a local socket, and it runs
  with the attempt's mark through a start of the sandbox that starts Docker's client alone.
- **A person allows it for each project**, on the settings page, and what they allow is what they were shown: name, user and
  mounts. Kept in Reel's database; the repository cannot ask for it. Three choices: nothing (the default), this container, this
  Mac. "This Mac" asks Docker nothing.
- **The order of the decision** (`domain/lead/place.go`), asked before a run starts and at each attempt: "this Mac"; then the
  signs of another kind of container in the commit (a compose file that mounts the project or whose service `.env` names as
  `DB_HOST`, `.devcontainer`, DDEV, Lando), which are refused; then the Devilbox that Docker shows. Found and not allowed,
  changed, stopped or holding the socket is refused, and so is an allowed project with no container. A Docker that does not answer
  refuses a project that is allowed or lies in the folder Devilbox was last seen to share, and leaves the others on this Mac; so does
  a Docker that answers, or is not installed any more, while no container shares that folder.
  A refusal before the start suspends the autopilot and refuses a run by hand.
- **A run's tree lies beside its project**, `<project>.worktrees/reel-runs/<run>/tree`, filled in Reel's data folder first and
  moved there. Its record stays in the data folder, which the container does not see.
- **Only checks of the profiles go there.** Agents, git, the scripts of `hooks.*` and after a merge stay on this Mac. Reel's
  secrets are not handed over.
- **What is believed**: an exit code only when the wrapper inside wrote it down and the container did not start again since; a
  service that does not answer is `blocked` and never left to CI. No green result is carried over. A project's own `verify.sh` is
  `blocked` there, and risk tests are "not proved".
- **Tests that could empty the development database run nothing**: a project on Laravel, or a package for it, with a `.env` in the tree
  or in its own folder, or a variable of the container, that may name one, and no database of the tests' own in `phpunit.xml` or
  `.env.testing`. It is asked of every such project, whatever its tests do: a search for tests that rebuild a database missed some in
  three reviews, as their text does not tell. A run's tree has no `.env` as a rule, so the tests are held against the project's too, of
  which nothing is kept (both approved by the owner on 2026-12-25, after the gate). It is their own only when its name is
  known and other than every name `.env` may mean: a variable, a link, a cached config of Laravel, and a `.env.testing` that
  `phpunit.xml` does not have read, prove nothing. No setting proves it alone, as which ones are read depends on versions: Laravel up
  to 10 reads `DATABASE_URL` and from 11 `DB_URL`, and PHPUnit before 10 knows no `phpunit.dist.xml`. So `DB_DATABASE` has to name
  another one, and each address another one or none. A connection that is not Laravel's own is refused, and so is a container that itself
  sets one of these variables, which goes before the files; Docker is asked for their names, not their values (approved by the owner on 2026-12-25, after the gate). The server is not
  compared, and a project's own `config/database.php` that reads other variables is not seen, nor another folder
  or cached config that the container itself names with `APP_BASE_PATH` or `APP_CONFIG_CACHE`.
- **What the container can change on this Mac is compared.** Before the first and after the last command Reel reads, with no git,
  `.git/{config,config.worktree,commondir,hooks,info,objects/info/alternates}`, the files those configs include, and `.reel` of the tree and
  of the project. A difference is
  `blocked`, and nothing of Reel's starts git in the project outside a sandbox until a person has looked, after a restart too.
  How they stood is written down before the first command, so a Reel that died compares at its next start.
- **Docker's client is a second start without limits**, beside `workspace.Scripts`: `StartDocker` starts one fixed program with
  arguments Reel built, and the runtime reaches it through `Containers` alone.
- **One check at a time in a container**, as its projects share databases.
- **Processes are ended by the attempt's mark**, and, for a tree Reel placed, by the run's folder: as the container's user and
  then as root, by folder alone. A stop is reported only when that search answered that none is left, or the container is gone,
  stopped or started later.
- A run begun before this goes on as it did (the stage's mark `Place`).

## Alternatives

- Giving the checks Docker's socket — rejected: all of this Mac for code nobody has read.
- Keeping trees in the data folder and refusing — rejected: the autopilot would check nothing of such a project.
- Mounting Reel's data folder into Devilbox — rejected: a task would see the trees and records of every project, and it is set up
  by hand.
- A throwaway container of Reel's own from the same image — safer, and not where the project lives: its variables and start-up are
  missing, and nobody has tried it. A task of its own, `container-of-its-own`.
- The consent in the team's file — rejected: the repository would grant itself the right.
- Off means this Mac — rejected: a silent check in the wrong place.
- Refusing while `~/.ssh` is mounted, and a mere warning about the database — both put to the owner at the gate.

## Consequences

- The code of a task can read `~/.ssh` if the container has it, read and change every project of the shared folder, their `.env`,
  Jig's task files and `.git`, reach the internet and the programs of this Mac that listen on `127.0.0.1`, and empty any database
  of the container. The settings page says so beside the switch.
- From trials on 2026-12-25: killing the `docker` client leaves the command running; `docker exec` ends with 1 for a paused, a
  stopped or a missing container and for no Docker; `sudo` drops the mark, and root in a container cannot read the environment of
  another user's process. So a process raised by `sudo` that left the run's folder is not found, and in the project's own folder,
  where nothing is ended by folder, any process that dropped the mark stays.
- A free autopilot may repeat a verification of unknown outcome once, though it can write outside the tree in a container: it sends nothing,
  the processes are proved gone first, and tests make their database anew.
- The comparison of git's files cannot tell who changed them: a person's `git push -u` during a check holds git as well, and the words say so.
- The comparison of git's files notices a change and does not prevent it, and reads no neighbour project and no `.ai/workspace`,
  which Jig writes meanwhile. A person's own git may run what was planted before they look.
- A Laravel test that needs the application key needs it in `phpunit.xml`, or `.env` in `worktree.carry`, which an agent then reads.
- While Reel has never seen Devilbox and Docker is off, an unchosen project starts and is checked on this Mac.
- A second Reel, and `jig verify` beside it, do not wait for each other in the container.
- The line next (adr-20261225-stable-and-next-are-two-lines-and-a-parent-switches-the-builds) runs no checks in a container and takes no
  yes to one: it would share the databases and projects of stable's. A project that lives there is checked by next on this Mac or not at all.
- A build that its parent may still take back compares git's files only once it is told to work: the record it ends lies outside the
  database, and a returned copy would lose what was found.
- Not ported yet: Sail, a compose service, Lando, devcontainer and DDEV (`port-container-detectors`), risk tests in a container
  (`container-risk-tests`), Herd and `run.path` (`port-herd-and-host-runtime`).

It changes, and leaves the rest standing: adr-20261222-a-node-runs-on-a-token-of-its-own,
adr-20261224-reel-runs-the-projects-checks-itself, adr-20261224-a-person-opens-this-macs-ports-to-the-checks,
adr-20261224-reel-sees-a-risk-test-fail-without-the-change, adr-20261224-a-green-result-is-carried-over-documents,
adr-20261224-a-runs-tree-takes-what-the-profiles-name and, that no start but a script's is unconfined and given to the leader alone,
adr-20261225-a-projects-scripts-run-after-a-merge-once-allowed.
