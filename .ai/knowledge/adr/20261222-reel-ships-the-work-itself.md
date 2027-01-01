---
id: adr-20261222-reel-ships-the-work-itself
type: adr
status: accepted
date: 2026-12-22
domains: []
paths:
  - "domain/forge/**"
  - "adapters/forge/**"
  - "adapters/runtime/ship/**"
  - "domain/lead/**"
  - "domain/reach/**"
summary: "Ship is the last stage, done by Reel itself: only verified work goes out, as far as the level the person chose for the project, up to a merge after green checks."
reviewed_at: 2027-01-01
---
# Reel sends a run's work itself, as the last stage of the route, and only what was verified

## Context

A run has to end in a pull request. The agents work in a sandbox that keeps the tree's `.git` closed, and the GitHub
access must not reach them. Git run in a tree an agent wrote may run programs the agent chose. Whether something may leave
in the person's name is theirs to say, and a question at every run would be answered without reading. Jig asks it
once, as a setting (`agent.git`). Approved by the owner at the gate of the first real run, 2026-12-22, and its
addition on 2026-12-23.

## Decision

- **Ship is a stage**, the last of the route, carried out by Reel with the executor `reel`: no model, no instruction,
  one attempt. A project may leave it out of a route; it cannot change how it is done, or put a stage that changes
  the work between the last verification and it.
- **It sends what was verified** and what consolidation wrote under `.ai/knowledge/`. The commit is built from the
  artifacts in a repository of Reel's own and compared with the hashes the stages gave. Nothing is read or run in the
  tree. A new file that no verified change holds is not sent, is named in the pull request, and stays where it lies.
- **A verification that did not pass is never sent.** It is a stop of its own: the person sends the change back to
  its stage, has it verified again, or closes the run. Without stops the run is closed as failed, unless Reel ran the checks:
  then it is repaired first and waits after that (adr-20261224-reel-runs-the-projects-checks-itself).
- **Ship never repeats itself**, in no mode: a failure or an unknown outcome waits for a person. The commit has fixed
  dates and the branch belongs to the run, so a repeat finds what the first try left. A push is never forced.
  Since 2027-01-01 it does without stops, once the forge has shown what arrived (adr-20270101-without-stops-a-sending-is-made-again-once-the-forge-shows-what-arrived).
- **The account is chosen per project.** One known login is taken; several without a choice refuse the start. The
  token comes from `gh` when it is needed and is kept nowhere. The account active in `gh` is never relied on.
- **How far Reel goes is the person's choice for each project**, and that choice is their yes to acting in their name:
  a *commit* as a new branch in the project's own repository, a *branch* on the forge, a *pull request* (the default),
  or its *merge*. *Show me first* stops a run before anything leaves the machine, in every mode, shows what goes out word for word, and
  sends only that: the yes is kept with its digest. The level lies in Reel's database, since a committed one would
  decide for every colleague. A run goes as far as the nearer of the level it began with and the present one.
- **A merge** comes after the run and is no stage: it waits up to 30 minutes for the checks and merges only the commit
  that was sent, when at two looks in a row at least one check passed and none failed or is pending. It never passes by a rule of the branch,
  even for an account that could. Otherwise the pull request stays, with the reason. Merged is not accepted.
- Mentions and words that close issues are made harmless in what is sent.
- After a manual run that was sent, Reel takes its changes back out of the main checkout, unless a file of them was
  changed since or the checkout stands at another commit. At the level *commit* it adds objects and one new branch to
  the checkout's `.git`; nothing else of it is ever written.

In these points it replaces four sentences and leaves the rest of their decisions standing: of
adr-20261222-a-project-autopilot-has-two-modes, that without stops a run is closed when attempts run out (not for
ship) and that the autopilot never writes as the person (it may commit, push, open and merge as the level says); of
adr-20261221-the-external-contour-is-ports-for-board-channel-and-forge, that a message in the person's name is shown
word for word first (for a pull request the level is the yes; messages to a channel are still shown) and that tokens are in the Keychain (this one is `gh`'s).

## Alternatives

- The agent commits, or Reel's git does in the tree — rejected: a nested repository or its settings run programs.
- Shipping after the run has ended — rejected: a finished run is frozen, so a failed ship could not be shown or repeated.
- `gh pr create` — rejected: the token would stand in an environment, and the account would be the machine's active one.
- Sending unverified work with a mark on it — rejected by the owner; taken back for the mode without stops on 2027-01-01
  (adr-20270101-without-stops-reel-merges-what-it-could-not-check-and-writes-it-down).
- Taking the start of a run for the yes, or showing the text at every run — rejected: one asks too little and the
  other too often. The level lets the person say it once, and *show me first* is one of the levels.
- Merging as a stage of the route — rejected: the run would hold its slot while CI works, and the route would depend on
  a setting of one person.
- GitHub's own auto-merge — rejected: it has to be allowed in the repository, and merges whatever the branch holds later.

## Consequences

- The person's commit hooks and signature do not take part. A project that needs them leaves ship out.
- A pull request may change the project's CI, as anybody's may. Who reviews it has to look.
- The forms of `knowledge` and `pull_request` and the place of ship stay in the history of runs, so changing them is
  expensive.
