---
id: adr-20261223-the-teams-settings-stand-in-jigs-file-and-a-persons-own-in-reel
type: adr
status: accepted
date: 2026-12-23
domains: []
paths:
  - "domain/settings/**"
  - "domain/jigformat/**"
  - "domain/nodes/**"
  - "domain/lead/**"
  - "adapters/project/**"
  - "adapters/runtime/ship/**"
  - "adapters/store/**"
  - "adapters/delivery/laravel/handlers/settings/**"
summary: The team's settings stand in .ai/config.yaml and are read from a run's commit; a person's and the machine's in Reel's database; Reel changes the file by a pull request the person saw.
reviewed_at: 2027-01-01
---
# The team's settings stand in Jig's file, a person's own in Reel's database, and Reel changes the file by pull request

## Context

Limits and levels kept being added to Reel one by one: in code, in `.reel/process.yaml`, in the database. Jig already
has an answer to most of these questions in `.ai/config.yaml`, and a project may come from Jig, go back to it, or start
in Reel with no Jig at all. Approved by the owner at the gate, 2026-12-23.

## Decision

- **What the team shares stands in `.ai/config.yaml`**, in Jig's names and format, whether Jig is there or not. A project
  without the file runs on the defaults.
- **It is read from the commit a run starts from**, never from the working folder: an agent of a manual run could
  otherwise change the rules it works under. The one exception is `checkout.busy_ttl`, which is about Jig's sessions in
  that folder and is read there, as Jig does.
- **A person's own settings of a project and those of the machine stand in Reel's database**: the level, the tasks at a
  time, the wait for checks, the account, and the limit of the whole machine. `.ai/config.local.yaml` is not opened: it
  holds a token.
- **Reel changes the team's file from the page.** The person sees the exact text and says yes once. The commit holds that
  one file and goes as far as the project's level, a merge included. Where no check runs in the repository it is merged
  all the same, since the person saw all of it; the work of agents is not. The autopilot never sends such a change.
- **A rule of the team that Reel cannot follow yet holds it back.** With `git.flow: staging` no run starts. With project
  hooks, `forge: none` or another base branch than the default one on the forge, no pull request is opened.
- **Two limits**: a project's tasks at a time, 1 unless set, and the machine's running autopilot runs, 16 unless set. A pull request
  that waits to be merged takes a place of its project and none of the machine; without stops not while a person is asked about it
  (adr-20270101-without-stops-reel-merges-what-it-could-not-check-and-writes-it-down). When the machine has fewer free places
  than projects want, the project that has gone longest without starting an autopilot run is first.
- **A run's branch is named by the team's template**, `task/{id}` unless set, with the run's number added when the name is
  taken. It is chosen once, at the start.
- **Every setting has a row in convention-settings-map**, and a test holds it to Jig's keys and Reel's settings.

It replaces, and leaves the rest standing: of adr-20261222-a-project-autopilot-has-two-modes, that the number of runs at a
time is in the repository; of adr-20261223-a-project-has-one-level-and-the-mode-says-who-asks, that the level is chosen
beside the autopilot's switch, which now links to it; of adr-20261222-reel-ships-the-work-itself, the fixed wait of 30
minutes for the checks, and for a change of the team's file alone, that a merge needs a check that passed.

## Alternatives

- A person's settings in `.ai/config.local.yaml` — rejected: a token is in it, Jig has three keys for the one level, and
  two of Reel's levels cannot be written there.
- A file of Reel's own where Jig is not used — rejected: the truth would stand in another place in each project.
- Changing the file in the person's working folder — rejected: an uncommitted change holds for nobody and blocks a manual
  run, which needs a clean checkout.
- Writing nested YAML now — rejected: Jig 1.4.0 does not see such keys. A file in that form is reported, not read as empty.
- Branches named `reel/<task>-<run>` — rejected: a task is a word of both tools. Jig removes only branches that have landed.
- Warning about staging or hooks and going on — rejected: a merge past the team's rules is hard to take back.

## Consequences

- `autopilot.parallel` in `.reel/process.yaml` is an error that says where the number stands now.
- A project with Jig's hooks gets no pull request from Reel until the task `project-hooks` is done.
- `worktree.carry` can name an ignored file with secrets, such as `.env`; an agent of the autopilot can then read it.
- An older Reel looks for the branches of started runs under the old name, so such runs are finished before going back.
- `go test` of this repository needs Node, since the test of the map asks Jig for its keys.
