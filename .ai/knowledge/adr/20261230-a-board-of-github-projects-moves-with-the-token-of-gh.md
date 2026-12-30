---
id: adr-20261230-a-board-of-github-projects-moves-with-the-token-of-gh
type: adr
status: accepted
date: 2026-12-30
domains: []
paths:
  - "adapters/board/githubprojects/**"
  - "adapters/board/httpapi/**"
  - adapters/forge/github/github.go
  - domain/external/board.go
  - domain/external/boardhttp.go
  - domain/external/connector.go
  - domain/lead/boardsetup.go
  - domain/lead/boardtoken.go
  - domain/lead/board.go
  - domain/nodes/place.go
  - adapters/delivery/laravel/resources/js/components/BoardPlace.vue
  - adapters/delivery/laravel/resources/js/components/BoardSetup.vue
summary: The setup of a board of GitHub Projects takes the token of gh for exactly the requests Reel writes, carries the item's id from the reading into the move, and knows a project it made by title and maker.
reviewed_at: 2026-12-30
---
# A board of GitHub Projects moves with the token of gh, for the requests Reel itself writes

## Context

A person whose team keeps its cards in GitHub Projects had to write the section `board` by hand, and could not: GitHub sets a status by the id of an option, on the
item of a project and not on the issue, which the section could not express. adr-20261228-a-trackers-setup-writes-the-board-and-one-adapter-speaks-http left that to the design
of this setup, and decided that the token comes from `gh`. That token may write to every repository of the person, while the section stands in a file that anyone who
merges into the default branch may change. Approved by the owner at the gate of `github-projects-setup`, 2026-12-30.

## Decision

- **A section `board` over HTTP may name a program of the person's that holds the token**, `http.auth.from`. The only one is `gh`. Its token is asked for each time, as the
  account of the project, and is kept nowhere.
- **That token goes with the requests Reel's own setup writes, and with no other.** It goes to `https://api.github.com` alone, and only with a section whose requests are,
  word for word, those of a form some release of Reel has written. Another section with it cannot be allowed, and one allowed before moves nothing, which is said after a
  day. With a token typed on the page the requests stay free, as before.
- **A reading may carry one value into the move**, `read.item` and `{item}`: the id of the project's item. It has to have the form of an id, so that no text a stranger wrote gets into a
  move. It lives from the reading of a card to its move and is written down nowhere.
- **A card that is on the board and has no status counts as standing in the column `read.none`**, which the section names and the person sees before the yes. An answer that holds
  an error is no answer, so an error is never taken for a card without a status. The field is found by its id: one found by its name is empty once it is renamed, and every card
  would be led from the first column.
- **Reel adds no issue to a project.** One that is not there has no card, and the page says how the team has GitHub add them.
- **A project is made by one request, after one reading of the ids it needs.** It has no short id, so after a lost answer it is found by its title and its maker among the hundred
  newest of the owner it was asked for. Another's project of that title says nothing of it. The record goes only after a refusal Reel knows by name, or a person's word.
- **The repository is asked for by the name `origin` has, and a renaming is not followed**: it may belong to another owner now, for whom the page announced nothing.
- **Where the right to projects is missing, the page gives the command that adds it**, for the active account and for another one. It never asks for `gh auth switch`.
- **The section and the pull request name the project by the address a person opens it at**, `http.page`.
- **Each tracker's module gives its own words to the page** and says how the numbers of its issues look: `BOOK-[0-9]+`, or `[0-9]+` for GitHub. With the second, a task whose id begins
  with a number, as `404-page`, is read as work on that issue. The page names such tasks, but not yet for a folder whose `.ai/config.yaml` Reel itself begins.

It changes, and leaves the rest standing:

- of adr-20261228-a-trackers-setup-writes-the-board-and-one-adapter-speaks-http, that the page "draws a tree of places": for GitHub it is a list; that a tracker described by hand
  "works the same": with the token of `gh` free requests do not work; and that "two requests with one place in the answer do not express that yet": for GitHub they now do;
- of adr-20261229-a-board-is-set-up-on-the-page-with-the-token-before-the-text, that a place is told by its short id, its name and its maker: for GitHub by its title and its maker; that it is
  made by one request: one reading may stand before it; and that the page speaks in YouTrack's words;
- of adr-20261227-a-program-moves-the-card-and-never-twice, that a move takes the number of the issue and a column of the list alone: it may take the id of the card too;
- of adr-20261229-a-tracker-set-up-while-a-folder-is-connected-goes-with-its-commit, that only a board of YouTrack is set up there.

## Alternatives

- Any requests the person said yes to, with the token of `gh` — rejected: the only guard would be that they read a long GraphQL with care, and a mistake costs repositories.
- A short section `github:` with the requests in the code — rejected: a second adapter that moves cards, and a yes to a text that does not show what is sent.
- REST in place of GraphQL — rejected: its move wants the item's id too, no documented request finds the item by an issue, and none creates a project.
- A token of its own, typed on the page — not taken: one thing more to make, renew and take back. A section written by hand may still have it.
- The id of the item asked for right before the move — rejected: a third request in the section, and one more moment in which something changes.
- A question for every card without a status — rejected: GitHub gives an added issue none, so it would be asked about each new one.
- Adding the issue before its first move — rejected: a new write in somebody else's system, whose answer may be lost as well. What stands on the board is the team's to say.
- `clientMutationId` to know a project by — rejected: GitHub gives it back but neither finds by it nor refuses a repetition.

## Consequences

- **Nothing of this was tried on a live GitHub.** What it answers is taken from its public documentation and its public schema, of which the tests hold an extract
  (`adapters/board/githubprojects/githubprojectstest`). Where these are silent, the server of the tests does the worst for Reel.
- A form that was released stays in the code for good: the sections of teams are compared with it. A change of the requests adds a form and changes none.
- The right `project`, once `gh` has it, is there for every program that takes the token of `gh` on this Mac. The page says that the token may do more than Reel does with it.
- `http.page` is not tied to the id of the project. A section written by hand in Reel's form may show the address of one project and move the cards of another that the person may
  write to; the id stands in the requests that are shown before the yes.
- After a project is turned over to another owner, or the repository renamed, `origin` has to follow before a project can be chosen or made.
- Migration `0034_board_of_github` changes no table. An older build would take a project of GitHub for one of YouTrack and offer its address for the token of the other, so it
  refuses the records.
- GitLab and ClickUp are the next modules behind the same port. A column of GitLab that is a label is not expressed yet.
