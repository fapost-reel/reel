---
id: adr-20261229-a-board-is-set-up-on-the-page-with-the-token-before-the-text
type: adr
status: accepted
date: 2026-12-29
domains: []
paths:
  - "adapters/board/youtrack/**"
  - domain/external/connector.go
  - domain/lead/boardsetup.go
  - domain/nodes/place.go
  - domain/nodes/board.go
  - adapters/project/git/board.go
  - adapters/delivery/laravel/handlers/settings/setup.go
  - adapters/delivery/laravel/resources/js/components/BoardSetup.vue
  - adapters/delivery/laravel/resources/js/components/BoardPlace.vue
summary: In the setup of a tracker's board the token goes to the address the person typed before any text exists, one press sends the section and allows it, cards wait for the merge, and a project is created by one request.
---
# A board is set up on the page: the token before the text, the yes before the merge

## Context

A person who wants the cards of a YouTrack to follow the runs had to write the section `board` of `.reel/process.yaml` by hand and to look up the field and
its values. adr-20261228-a-trackers-setup-writes-the-board-and-one-adapter-speaks-http left that to a setup for each tracker, and this is the first. Two of the
rules in force stand in its way: the token of a tracker was taken only for a text the person had allowed, while the tracker has to be asked before there is a
text; and a yes was given to a text read from the default branch, so that a person would have to come back after the merge.
Approved by the owner at the gate of `youtrack-setup`, 2026-12-29.

## Decision

- **The token is taken for an address the person typed in the setup, before any section exists.** An address that comes from the project's file still needs a yes
  to its text first, and the setup never fills the field from that file.
- **The press that sends the section is the yes to it**, by the digest of the text as it is read back from the file that is sent. Cards move only once the
  default branch holds that very text; another text is asked about. An earlier yes ends with that press, and events count from it.
- **The section travels as the team's settings do**: one commit of `.reel/process.yaml` alone, seen whole, at the project's level. It is added at the end of the
  file; where that would change the meaning of the rest, nothing is sent and the person is given the section to put in.
- **A project of YouTrack is created by one request, with a template, and its boards are the template's.** First it is asked whether a section can be sent at
  all, for a project nothing can be connected to would stay there for good. Whether it was made after a lost answer is told by its short id, which YouTrack keeps
  unique, by its name and by its maker. Where that does not tell, the person does.
- **The columns are the values of the project's state field, found by its type and not by its name**: the kanban template calls it Stage. Which of them count,
  and in what order, the person says. The list begins without those that close an issue: with Duplicate as a column Reel would lead on a card the team has closed.

It changes, and leaves the rest standing:

- of adr-20261228-a-trackers-setup-writes-the-board-and-one-adapter-speaks-http, that the token "is taken only for the text the person allowed", and that it
  goes "to the host of the allowed section alone": in the setup it goes to the address the person typed;
- of the same ADR, that the page "knows no tracker's words": while YouTrack is the only tracker with a setup, the page speaks in its words. The setup of the second
  tracker moves them into the modules;
- of adr-20261227-a-program-moves-the-card-and-never-twice, that the yes is to a text "read from the default branch": in the setup it is to the text about to be
  sent there. That cards move only by what that branch holds stays.

## Alternatives

- A second yes after the merge — rejected: nobody would tell the person to come back, and the board would be silent.
- A board made by a second request — rejected: its loss cannot be told apart, and the templates bring boards.
- Columns taken from a board — rejected: a project has several boards or none.
- `task.issue_pattern` sent with the section where it is missing — rejected: it also says which tasks count as those of a tracker. The page names the line to add.

## Consequences

- **Nothing of this was tried on a live YouTrack.** What it answers is taken from its public documentation, and the tests ask a server written after it
  (`adapters/board/youtrack/youtracktest`). Not said there: whether a template brings its boards through the API too, whether a member who may not change a project may read
  its fields, and what a token that is no good gets. A mistake in these stops the setup with words on the page and harms nothing.
- A setup that was given up leaves the token in the Keychain. "This Mac" lists it and takes it out, also when no project uses it.
- The yes stands before its text is on the default branch, so every page that reads a yes has to tell that from a text that went away: the settings and the page of
  the reviews say that it is on its way (feature-reviews-and-board-page).
- A pull request that is closed leaves a yes to a text no branch has. It moves nothing, and the setup can be walked again.
- A project moved by a state machine is found only when an issue is tried, and nothing holds the sending back. A move fails or does nothing there, which the reading after it
  shows, and the person is asked, as after any failed move.
