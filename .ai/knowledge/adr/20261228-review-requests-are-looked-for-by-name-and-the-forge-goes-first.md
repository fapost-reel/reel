---
id: adr-20261228-review-requests-are-looked-for-by-name-and-the-forge-goes-first
type: adr
status: accepted
date: 2026-12-28
domains: []
paths:
  - domain/external/incoming.go
  - domain/nodes/incoming.go
  - domain/lead/incoming.go
  - adapters/forge/github/asked.go
  - adapters/channel/slack/slack.go
  - adapters/delivery/laravel/handlers/runs/incoming.go
  - domain/nodes/notices.go
summary: Who asks for the person's review is looked for by their name every five minutes, on the forge and in the team's channel; the forge's word goes first, the turn follows the rounds, macOS tells each turn once, and no text of a colleague's message is kept.
reviewed_at: 2026-12-29
---
# Review requests are looked for by the person's name; the forge's word goes first, and the channel only adds

## Context

A colleague asks for a review on the forge or in the team's channel, and the person learns of it only by looking there.
adr-20261221-the-external-contour-is-ports-for-board-channel-and-forge wants such requests found in both places, each in a state, and told through macOS. Open
were a team without a channel, requests to a team the person is in, and how much of a channel may be read. Approved by the owner at the gate of
`incoming-review-requests`, 2026-12-28.

## Decision

- **Only the person's own name counts**: a reviewer asked by name on the forge, a mention of the person in the channel. A request to a team, a group, `@here` and
  `@channel` are not theirs: everybody gets those, and one answers.
- **The forge's word goes first.** A mention makes a request only where the forge never asked the account, and only until the person's first review. Reel reads
  no text, so it cannot tell "look again" from "thanks, merging". A team without a channel, or a person without a token of Slack, has the forge's requests alone.
- **Whose turn it is follows from the rounds** (`external.RoundsOf`, adr-20261227-review-rounds-are-counted-from-readings-of-the-forge): new, a follow-up, the author's, done.
  There is no second rule. What cannot be read is "no data", which takes the place of a known state only when the person reviewed again since.
- **That a search does not find a pull request says nothing.** Known ones are asked about by number, and only their reviews decide.
- **The channel is looked through every five minutes for messages that name the person.** Of a message by somebody else the adapter gives no text ever, and its link
  and the addresses in it only where it names the owner of the token. Kept are the time and the link of the first one that led to a pull request of a connected project.
- **The title and the author of a pull request are kept and shown**, as the forge gives them: in one line, cut, and cleared of known secrets and paths.
- **A request is one record**: an event of the project and of no run (`incoming.*`), by the address the forge gave and the account, with no table. Two folders of one
  repository have one.
- **The person is told once of each turn that comes to them**, by macOS alone: whose pull requests wait does not leave the Mac for Telegram. What is older than a day at the
  first look at a source is kept without a word, and so is what a disconnected folder knew already. A source has a name, the repository with the account or the channel with the
  person, and its first look is counted since the project was connected last.
- **A press leads through Reel to the forge.** The notification still opens an address of this Mac alone, and Reel leads on to the address of the record.

It changes, and leaves the rest standing:

- of adr-20261228-the-team-is-told-in-the-persons-name-after-each-yes, that of the channel only the thread of a request is read, and the channel itself only for a message that
  was lost. That no text of a colleague's message is kept or shown stays;
- of adr-20261225-reel-tells-the-person-once-through-their-own-bot-and-a-program-of-its-own, that a press opens the page of a run;
- of adr-20261226-stable-takes-only-a-release, what counts as new work: these four events do not. The end of such a message is `incoming.told` for that reason:
  as `notice.ended` it would close the way back with the first notification.

## Alternatives

- The notifications of GitHub (`review_requested`) — rejected: they know no state, are gone once read, and need another right.
- A list of all open pull requests in place of the search — rejected: in a large repository it is hundreds of reads for one look. The search may be late, which only puts a new
  request off to the next look.
- The search of Slack — rejected: it would find threads too, but needs another right and reads every channel of the person.
- Events of Slack over a socket — rejected: at once, but with a second token and a connection that is always open.
- A mention only as a hint to read the forge — rejected: teams ask in the channel without naming a reviewer on the forge, which is why the channel is read at all.
- Requests to the person's teams too — rejected for now: another word of the search, once somebody misses them.

## Consequences

- A mention in a thread, one written into a message later and one older than seven days at the start of Reel are not seen.
- More than a thousand messages between two looks are not read to the end. The record `incoming.unread` says from when.
- A request known from the channel alone is taken over by another folder of the repository once the one that keeps its record is disconnected.
- With a token of Slack saved, the default branch of every connected project that names a channel is fetched every five minutes: Reel keeps a copy of each such repository,
  whether its autopilot is on or not. Whether it names one is read from what this Mac has of the branch already. So a channel that was just described is seen only after the
  person fetches or Reel does for a run, a card or a message, with no bound and without a word; what is asked on the forge is seen all the same.
- What was asked of an account the project no longer uses stays as it was and is read no more.
- After going back to the build before, a request younger than a day may be told a second time.
- GitLab has no such requests until Reel reads its reviews.
- They stand on the page of the reviews and the board (feature-reviews-and-board-page), where a notification that was missed is found.
