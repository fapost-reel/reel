---
id: adr-20261231-a-board-of-gitlab-moves-between-its-lists-with-the-token-of-glab
type: adr
status: accepted
date: 2026-12-31
domains: []
paths:
  - "adapters/board/gitlabboards/**"
  - "adapters/board/httpapi/**"
  - adapters/forge/gitlab/gitlab.go
  - domain/external/board.go
  - domain/external/boardhttp.go
  - domain/external/connector.go
  - domain/forge/forge.go
  - domain/lead/board.go
  - domain/lead/boardsetup.go
  - domain/lead/boardtoken.go
  - adapters/delivery/laravel/resources/js/components/BoardPlace.vue
  - adapters/delivery/laravel/resources/js/components/BoardSetup.vue
  - adapters/delivery/laravel/resources/js/components/BoardText.vue
summary: A board of GitLab is read by its lists and moved from the one the card was read in, with the token of glab, proven to be the account's where one is chosen; a person makes the board, and Closed closes the issue.
reviewed_at: 2026-12-31
---
# A board of GitLab moves between its lists with the token of glab, and is read as the board shows it

## Context

A board of GitLab has no column of its own on a card: a list is a label, or Open and Closed, which are the state of the issue. An issue can have the labels
of two lists at once, a label can be renamed, and Open is called by another name in another language. adr-20261230-a-board-of-github-projects-moves-with-the-token-of-gh left it out for that reason. The token `glab` holds is one for a server, whoever signed in
there last, and may write to every project of the person. Approved by the owner at the gate of `REEL-44-gitlab-board-setup`, 2026-12-31.

## Decision

- **Where a card stands is what the board says, not which labels the issue has.** One request asks every list of the board how many cards with this number it holds.
- **A column is known by its id**, `read.column_id`: whatever the list is called now, it is that column. A list outside the section goes by its name, and one that has the name of a column under another id is
  no column of the section.
- **A move names the list the card was read in**, `{from_id}`, also one outside the section, so that a person's "Move" takes it out of there. Without a reading nothing moves.
- **Where the board answered and gives the card no one place, that is said at once and nothing moves**: the card stands in several columns, or the board has no column under an id the section knows. No wait
  puts that right, only a person. A list that was not counted is a failure of GitLab and is said after a day, as before.
- **The token is that of `glab` for the server of the board**, a personal one with the scope `api`; the page sets a board up on the server of `origin` alone. It goes with the requests of a form some release of Reel
  has written and with no other, and to the server `glab` holds it for alone. Where an account is chosen for the project, the client of the board asks the server whose the token is before each card and each step of the setup, in the same queue as the other requests; one of somebody else goes nowhere.
  Where none is chosen, there is nothing to compare with: `glab` holds one login for a server, and the cards move in the name of whoever signed in there last.
- **Where the scope is missing, the page says so before anything is chosen, with the command that adds it.** A server that does not tell the rights of a token refuses nobody for that. A token with neither
  `api`, `read_api` nor `read_user` is refused already when it is asked whose it is, so that refusal gives the command too.
- **Reel makes no board in GitLab.** A new one holds Open and Closed alone, and Reel makes no lists. The page leads to the boards of the project and reads them again.
- **An event may lead a card to Closed, which closes the issue in the person's name**, and a move out of it opens the issue again. Only a person leads an event there, and the page says what it does wherever the
  section is shown before a yes. Closed therefore stands among the columns from the start.
- **Only boards of a project whose lists are labels are taken.** One with lists by person, milestone, iteration or status is refused with that reason: a card may stand in two of those at once.
- **The address a person opens the board at is made from the same parts as the requests**, so a section cannot show one board and move the cards of another.

It changes, and leaves the rest standing:

- of adr-20261224-reel-asks-a-gitlab-itself-with-the-token-glab-holds, that every call proves the token: a call for the board does so only where an account is chosen;
- of adr-20261230-a-board-of-github-projects-moves-with-the-token-of-gh, that the only program that holds a token is `gh`, and that a column of GitLab that is a label is not expressed yet;
- of adr-20261228-a-trackers-setup-writes-the-board-and-one-adapter-speaks-http, that the setup makes a place: in GitLab a person does;
- of adr-20261229-a-board-is-set-up-on-the-page-with-the-token-before-the-text, that the list of columns begins without those that close an issue: Closed is in it;
- of adr-20261227-a-program-moves-the-card-and-never-twice, that why a card is not read is said after a day: where the board answered and the place is unclear, it is said at once.

## Alternatives

- The labels of the issue in place of the lists of the board — rejected: it would repeat the rules of GitLab, and not know the id of a list, of Open or of Closed.
- A move by changing labels — rejected: it cannot take the other labels of the board away by itself, and says nothing of Open and Closed.
- The first of several columns, as other sections take it — rejected: a move would leave the card in the others.
- `{from_id}` for the columns of the section alone — rejected: a "Move" from any other list would fail each time.
- Whose the token is asked by the adapter of the forge — rejected: its requests know neither the distance nor the rest that GitLab asks the board for.
- An empty board made by a press — rejected by the owner: the person goes to GitLab for the lists anyway, and after a lost answer nobody could say whose the board is.
- Closed shown and led to by no event — rejected by the owner: every board has it, and a list Done may not be there.
- Lists by status — put off until somebody with GitLab Premium can try them.

## Consequences

- **Nothing of this was tried on a live GitLab.** What it answers is taken from its public documentation and its public source, of which the tests hold an extract of the schema
  (`adapters/board/gitlabboards/gitlabboardstest`).
- An issue closed by a move is opened again by a person, and those who follow it were told by then.
- A card costs two readings, where one of GitHub costs one.
- An older build passes over the mark `unclear` of a card and says of it that the board had not been read for a day, until the next good reading. Nothing is lost or written over by that, so there is no migration for it.
- Removing a list from the board, or making it anew, stops all cards of the section until the board is set up again. Reel says which column it is.
- A person who drags a card between a reading and the move leaves it in two columns; so does a move out of Closed when the issue kept an old label of the board. Both are said at once.
- The page lists the first hundred boards of a project: GitLab searches none, and Reel does not say that there are more.
- A board whose person hid Open or Closed has no such column, and a card there is not on the board.
- A form that was released stays in the code for good, as for GitHub. An older Reel does not take a section with `read.column_id` and moves no card by it.
