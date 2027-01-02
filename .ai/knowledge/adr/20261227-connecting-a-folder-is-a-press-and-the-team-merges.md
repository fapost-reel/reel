---
id: adr-20261227-connecting-a-folder-is-a-press-and-the-team-merges
type: adr
status: accepted
date: 2026-12-27
domains: []
paths:
  - domain/attach/connect.go
  - domain/lead/connect.go
  - adapters/delivery/acts/connect.go
  - "adapters/delivery/laravel/handlers/connect/**"
  - adapters/runtime/ship/connect.go
  - domain/nodes/connect.go
  - domain/attach/limits.go
  - domain/lead/connectlimits.go
  - adapters/project/git/limits.go
summary: The page Connect project commits only the plan a person said yes to and opens a pull request by a press; the team merges, never Reel; the folder joins the list after the merge.
reviewed_at: 2027-01-02
---
# Connecting a folder is a press on the page, and the team merges it

## Context

`reel attach` makes the commit that puts Reel in Jig's place (adr-20261226-attaching-is-a-commit-on-a-branch-of-its-own). A
person who does not work in a terminal had no way to it, and "Add project" only put a folder on the list, with Jig still in it.
The owner approved the design on 2026-12-26, with the four answers the decision below holds.

## Decision

- **A page of its own, step by step**: the folder, what changes, the merge. The command stays; both plan and commit through the
  same `attach.Folder`, which `cmd/reel` makes. No agent has a tool for it: a person connects.
- **A yes is for what was shown.** It carries the base commit, a digest of the plan and an answer for each edited file. The plan
  is made again; where it is another one, nothing is done and the new plan is shown with no answer kept.
- **Whatever can refuse is asked before the commit**, and before git starts: whether git is held off the folder by the records of
  either line, whether the other line keeps it, whether Reel is about to switch builds (`WorkConnect` is new work, refused while it drains).
- **The team merges, always.** By a separate press Reel pushes the commit of `reel/attach` as it is and opens a pull request. It
  merges it at no level, since after the merge Jig stops for everyone. A project of the list whose level is below a pull request, or whose team's
  rules forbid one, gets the command to merge by hand instead.
- **The sending is a step of its own** and not `lead.Publisher`, which builds its commits itself and lets no new or removed file
  through. It asks the forge first: is the project connected there already, does the default branch there hold the commit under the
  branch, was the pull request closed. Nothing is forced, and a repeat finds the same branch and pull request.
- **What will not work in the project is said before the yes, and bars nothing**: submodules and files of Git LFS, which an autopilot run does not get, a clone that lacks a part of its history,
  a long history, no checks Reel can run, a check profile that is missing or a map of its tests that cannot be read, an `origin` that is no forge, a rule that takes only signed commits (asked of the default branch, of the connection's and of one named as a run's would be, since a rule may name branches by a pattern), no checks on the pull requests. Each row says what happens and what to do. What
  could not be learned is said to be not known, so that on the page silence means that nothing stands in the way. The forge is asked after the folder is shown, and nothing waits for it. Three silences
  are not that: a folder whose git is held off is refused unread, one the person does not trust is not looked at though it can be added, and `reel attach` asks the forge nothing.
  A folder added without trust is looked at when the yes is given in its settings, and the same rows are shown there.
- **Reel keeps two things of a connection**: the folder's real path and the account chosen to send it, and for a folder without Jig what an agent
  proposed for it (adr-20261227-a-project-without-jig-is-connected-with-documents-a-person-accepted). All else is read from git
  and the forge each time. The folder becomes a project only when a person adds it after the merge, and takes the account along. Until then it
  stands under "Being connected", and "Forget it" takes the row away and leaves the branch.
- **"Add without changing it"** stays for every folder that could be added before, but one without a commit (adr-20261228-a-connection-is-taken-back-by-one-press). For a folder with Jig it is an exception to "Jig and Reel
  never run on one project at the same time" (adr-20261221-reel-is-a-separate-successor-of-jig), and it ends with the
  task `the-cutover`.

## Alternatives

- A window over the list, as "Add project" — rejected: a plan with differences does not fit there.
- Reel merges as far as the project's level — rejected: a new project stands at Merge, and one press would take Jig from a whole team.
- The project joins the list when its branch is made — rejected: Reel would lead and watch a folder in which Jig still works, and a connection given up would have to be disconnected.
- The state of a connection kept in the records — rejected: git and the forge change without Reel, and the record would be believed.

## Consequences

- A folder without Jig is connected as adr-20261227-a-project-without-jig-is-connected-with-documents-a-person-accepted says.
- After a closed pull request the branch has to be removed here and on the forge before connecting again: Reel deletes neither,
  but by the press of adr-20261228-a-connection-is-taken-back-by-one-press.
- An older build refuses the records once migration `0024_connections` ran.
- The list of folders being connected starts git for each, so it is read when the page opens or gets the focus, and never by the live refresh.
