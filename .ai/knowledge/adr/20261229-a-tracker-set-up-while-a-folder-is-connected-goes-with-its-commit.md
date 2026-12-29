---
id: adr-20261229-a-tracker-set-up-while-a-folder-is-connected-goes-with-its-commit
type: adr
status: accepted
date: 2026-12-29
domains: []
paths:
  - domain/lead/boardsetup.go
  - domain/lead/connect.go
  - domain/attach/connect.go
  - domain/attach/begin.go
  - domain/nodes/place.go
  - domain/nodes/disconnect.go
  - adapters/project/git/connect.go
  - adapters/store/sqlite/places.go
  - adapters/delivery/acts/connect.go
  - adapters/delivery/laravel/handlers/connect/connect.go
  - adapters/delivery/laravel/handlers/settings/setup.go
  - adapters/delivery/laravel/resources/js/pages/Connect.vue
  - adapters/delivery/laravel/resources/js/components/ConnectTracker.vue
  - adapters/delivery/laravel/resources/js/components/BoardSetup.vue
summary: A board set up on Connect project is a part of the one commit that connects the folder; its moves are allowed after the merge, and what was made in the tracker is kept by the folder.
reviewed_at: 2026-12-29
---
# A tracker set up while a folder is connected goes with the commit of the connection

## Context

A board of YouTrack was set up in the settings of a project (adr-20261229-a-board-is-set-up-on-the-page-with-the-token-before-the-text). A new project reached them
only after the team had merged its connection, so the board was a second pull request and a second wait. A person who creates the project of the tracker
while they connect a folder may also give the connection up, and what was made there stays.
Approved by the owner at the gate of `connect-with-tracker`, 2026-12-29.

## Decision

- **The setup of a board opens in "Connect project" too**, for a folder that is no project yet. A project of the list has it in its settings.
- **Its section is a part of the plan a person says yes to**, so one commit and one pull request connect the folder and describe the board. The pull request says so.
- **Nothing is made in a tracker before the forge was asked**: the folder has an origin there, is not connected there already, and its default branch describes no board.
  The folder is held from that question until the answer of the tracker is written down.
- **"Connect" allows no moves.** A person comes back after the merge to add the folder, and its settings open at the board: the yes is to the text the default branch
  holds. For a connected project the press that sends the section stays the yes to it.
- **A project that comes back after it was disconnected has no standing yes to a board**, as it has no autopilot: another section may read the same as the one that was allowed.
- **What Reel made in a tracker, or asked for, is kept by the folder and not by the project.** It outlives "Forget it", "Take it back" and the adding of the project.
- **Where Reel itself begins `.ai/config.yaml`, it writes `task.issue_pattern`** for the place that was chosen. It adds the line to no file of the team's.

It changes, and leaves the rest standing:

- of adr-20261227-connecting-a-folder-is-a-press-and-the-team-merges, that Reel "keeps two things of a connection": what was made in a tracker is remembered for the folder too;
- of adr-20261227-a-project-without-jig-is-connected-with-documents-a-person-accepted, that `.reel/process.yaml` begins "with nothing but its schema" and that a file
  the project has "is never written over": with a board the section stands in that file, at its end where the project has one;
- of adr-20261229-a-board-is-set-up-on-the-page-with-the-token-before-the-text, two rejections. `task.issue_pattern` is written where Reel begins the config, and a second
  yes after the merge is asked for while connecting, since the person comes back then anyway. And where the section cannot stand at the end of the file, a folder is connected
  without a board and with the reason: the section to put in by hand is given in the settings of the project alone.

## Alternatives

- The setup opened by itself once the folder was added — rejected: a second pull request and a second wait for the team in every new project.
- A second commit on `reel/attach` — rejected: "Take it back" knows the branch by its one commit.
- The yes given with "Connect" — rejected: it would be a yes for a project that is not there yet, to be kept, handed over, replaced and taken back on six paths, for one press less.
- The place kept in the row of a connection — rejected: "Forget it" deletes the row just when the place matters.
- A step of its own that asks everyone for their tracker — rejected: who has none would have to pass it. The block on "What changes" asks nothing of them.
- The choices kept in the records — rejected: they age as the columns of the tracker change. They are lost with the page.

## Consequences

- The first cards of a new project follow only after the merge, the adding of the folder and the yes. What happened before is not made up for.
- A folder with a YouTrack project of its own and no connection is on no list. Whoever opens the folder again is shown the place.
- The section is planned with the commit, so a default branch that moved meanwhile shows the plan anew, and one that got a board of its own is connected without this one, with the
  reason on the page.
- An older build refuses the records once migration `0033_tracker_places` ran.
- As the setup in the settings, this was not tried on a live YouTrack.
