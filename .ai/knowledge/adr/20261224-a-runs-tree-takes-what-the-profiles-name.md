---
id: adr-20261224-a-runs-tree-takes-what-the-profiles-name
type: adr
status: accepted
date: 2026-12-24
domains: []
paths:
  - "adapters/trees/**"
  - "domain/settings/**"
  - "domain/verify/**"
  - "domain/lead/**"
summary: A run's tree is given the folders the profiles' carry names, such as node_modules and vendor, cloned from the project's folder; never a .env, and a path that cannot be taken is told and stops nothing.
---
# A run's tree takes what the project's profiles name, and never their `.env`

## Context

A tree holds the commit alone, so the checks of a project on node or PHP had no `node_modules` or `vendor` unless its team wrote
them into `worktree.carry`, and every such run waited for a person. In Jig a profile names them itself (`carry`, `lock` and `install` in
`profile.yaml`). Jig's profile for Laravel names `.env` too, which holds secrets, and in Reel an agent reads its whole tree.

## Decision

- **After a tree is made, the paths that `carry` names in the profiles of the stack are cloned into it from the project's folder**, a
  base's included; where the stack cannot be built, those of the listed profiles. The profiles are read from the run's base commit.
- **They only fill empty places and stop no run.** A path that is missing, is a link, leads out of the project, or that git would take
  for the run's change is left out. What was left out stands in the journal (`run.left_out`) and in the pull request, with `install`
  as advice; Reel never runs it.
- It changes one point of adr-20261221-macos-only-with-a-launchd-daemon, that a tree's dependencies are linked: they are cloned.
  The rest of that decision stands.
- **`worktree.carry` goes first and stays strict**: a path of it that git does not ignore still stops the start.
- **No profile brings a `.env` or a `.env.*`**, not from inside a folder it names either. Files that packages published in a named
  `node_modules` or `vendor` stay. The team can still name `.env` in `worktree.carry`.
- **A person's own settings of Jig come along by neither way**, also those of a project below a carried folder and those a link named
  `.ai` in the tree leads to, there or in the project's folder. In the finished tree a copy is known by the file it was made from,
  whatever its name and however a link is written. An application's own file named `config.local.yaml` stays,
  and so does a file that only an `.ai` outside the tree leads to: nothing in the tree says what it is.
- **A folder is cloned whole in one call of the system** (`clonefile`), and by `cp` where that is refused, such as from another disk.
- **All copying for the profiles has 5 minutes together.** What is not there by then is left out, and never half of it. The one call
  cannot be ended before it returns, so a very large folder may end a little after the limit.
- A `lock` file that differs between the project's folder and the commit is told, and stops nothing.
- **A `vendor` that lacks a package `composer.json` or `composer.lock` asks for blocks a check whose tool is not found**: the tool may
  come with that package.

## Alternatives

- Carrying `.env` as Jig does — left to the owner: an agent could read the secrets, and `worktree.carry` already lets a team choose it.
- Links to the project's folders — rejected: a run would write into them.
- Installing packages in the tree — rejected, as in Jig: it needs the network and may run scripts of packages.
- Handing the profiles' paths to `Trees.Create` with the team's — rejected: one path that git does not ignore would stop the autopilot.
- Finding a person's settings by the text of links, or by the name of the file — rejected: a link can be written in ways that name
  no place in the tree, and an application may have a file of that name.
- Cloning file by file with `cp` alone — rejected: about 7 seconds for 11,500 files where one call took 0.2, on a busy machine. Apple advises
  against the call for folders; it makes nothing when it fails, and `cp` then does the work.
- Asking git before the copy — rejected: a folder that ignores itself, such as `.venv`, looks as if git would see it.

## Consequences

- A project on node or PHP whose packages are installed in its folder needs no setting.
- A clone takes next to no room until a file is changed; from another disk it is a full copy.
- What is carried is as old as the project's folder. Reel compares the names of PHP's packages, not their versions: tests may run on
  older ones than the lock asks for, and a tool that comes with a newer version of an installed package is still a skip where the project has no lock.
- An agent can change the packages of its tree. That is in no change that is sent, and a check after it uses them.
- The filled tree of a run checked in a container is then moved beside the project (adr-20261225-checks-run-in-the-container-a-person-allowed).
