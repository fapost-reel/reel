---
id: adr-20261227-a-program-moves-the-card-and-never-twice
type: adr
status: accepted
date: 2026-12-27
domains: []
paths:
  - "domain/external/**"
  - "adapters/board/**"
  - "domain/tracker/**"
  - domain/nodes/board.go
  - domain/lead/board.go
  - adapters/project/git/board.go
  - adapters/delivery/laravel/handlers/settings/board.go
  - adapters/delivery/laravel/handlers/runs/card.go
summary: Reel's own program, with no agent, moves the card of an issue by the one call a project wrote down, after one yes to the whole text and with a login of the board's own; it reads before and after, repeats no move by itself, and asks a person about a move that failed or a card taken back.
reviewed_at: 2026-12-29
---
# Reel's program moves the card of an issue after one yes, and never makes a move twice

## Context

A team follows its work on a board, and a card there falls behind when its task is done by an agent. A card is moved in the sight of the whole
team, in a system Reel does not own, and no revert brings it back. Trackers say nowhere what their answers look like, and the one way to them that is
the same for all is their server of the Model Context Protocol. Approved by the owner at the gate of `board-and-move-policy`, 2026-12-27.

## Decision

- **No agent takes part.** The program makes exactly the one call the project wrote down, with the number of the issue and a column of the list put in.
  Nothing of a text a stranger wrote can reach it, and a look costs no tokens. For this one field a server is called without a model, against
  adr-20261224-an-issue-is-read-by-a-short-step: the project says where in the answer the column stands.
- **The board has a server and a login of its own**, in the section `board` of `.reel/process.yaml`, never those of `.reel/tracker.md`: a login that may
  write would else be in the hands of the agent that reads strangers' texts.
- **One yes, to the whole text shown**, by its digest, read from the default branch. The columns and the moves of that text are kept with the yes, so that
  where a card belongs is known while the branch cannot be read; the server is started only by the text the branch has at that moment.
  A changed text moves nothing until the next yes. Only what happened after the first yes moves a card, and the digest is compared once more in the
  transaction before each move.
- **A card is read before a move and once more after.** `card.moving` is written before the call; that a card moved is said by a reading alone.
- **No move is made twice by itself.** One that was refused, did nothing or was cut off is asked about, wherever short of its goal the card is read then.
  After a lost answer nobody can tell "it never arrived" from "it arrived, and somebody put the card back", or put it back a part of the way. Until a person
  answers, or the card is read at that goal, where the newest event wants it, or, after a move forward, further on, no newer event moves the card either. An
  error the server gives settles nothing: servers say it of a call that did its work too.
- **A card a person took back is asked about under every policy.** By itself Reel moves a card back only from where Reel put it, and only under `free`; under
  `ask` it asks first.
- **Under `forward` an event that leads back is shown on the page and not asked about**, and so is, under every policy, a card somebody put further by
  hand. Otherwise `forward` would be `ask`.
- **An event acts once.** It is spent when the card came to its column, when the person said "Leave", or when somebody put the card there or further. It is
  known by its own number, so a changed text that has it lead elsewhere does not let it act again; and older events that lead to the same column are spent with
  it. Only a move back that Reel made itself begins the count anew: when the second task of an issue is given up, the card goes on to where the first is. What a
  person said to leave stays left even then.
- **A column that left the list is no "before" and no "after".** A card Reel put there, and that is read elsewhere since, is asked about.
- **The card stands where the slowest started task of its issue is**, and goes to `merged` only when no other task of that issue is open in this clone.
- **A board that is silent for a day is said**, and since when is kept in the records: a Mac that is shut every night has no such day in one piece.
- **The state is folded from events of the runs** (`card.*`), with no table of its own. A reading of a card is no move of its run and no work that going
  back to the previous build would lose; a move is.

It changes, of adr-20261221-the-external-contour-is-ports-for-board-channel-and-forge: the first adapter is no YouTrack one but `mcp`, for any tracker with
such a server; the login is a file the server reads, not a token in the Keychain; and "a move the policy forbids is asked about" holds for `ask` and for a
card taken back, not for `forward`. The rest of it stands.

## Alternatives

- A short step of an agent, as for reading an issue — rejected: a tool that writes beside a stranger's text, tokens for dozens of looks a day, and the
  program would have to check what the agent did all the same.
- An adapter for each tracker — rejected by the owner, 2026-12-23: each team would wait for its own.
- Only a hint on the page to move the card — rejected: that is what a project without the section has.
- The server and login of `.reel/tracker.md` — rejected, as said above.
- A file `.reel/board.yaml` — rejected: the decision above names the process file. A fault in what the section says stops no run; a fault of YAML does.
- A few tries of a failed move — rejected: the second could take a card from under a person's hand.
- No record of a move, only "is it where it should be" — rejected: Reel would drag back every card a person returned.
- A server over HTTP — put off: it needs sessions and a token in the Keychain, and the reading of an issue lacks it too. Both at once, in a task of their own.

## Consequences

- YouTrack, Jira and Linear keep their servers on HTTP; a program that passes the calls on is needed for them. A board that wants the id of a column in place
  of its name cannot be described. *Neither holds any more: a board is asked over HTTP too, and `ids` names its columns
  (adr-20261228-a-trackers-setup-writes-the-board-and-one-adapter-speaks-http).*
- Between the reading and the move there are seconds, and whoever moves the card in them is overwritten: the protocol has no conditional write.
- Tasks of the same issue in other clones are not seen, so a card may be moved on, to `merged` too, while a colleague still works on it. The yes says so.
- An older Reel does not know the section and refuses the project's process, so it starts no runs there. Its migration `0027_board` has it refuse the records too.
- No live tracker was asked while this was built: the tests run a real server process of their own in the real sandbox.
