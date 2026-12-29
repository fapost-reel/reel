---
id: adr-20261228-the-team-is-told-in-the-persons-name-after-each-yes
type: adr
status: accepted
date: 2026-12-28
domains: []
paths:
  - domain/external/channel.go
  - domain/nodes/channel.go
  - domain/lead/channel.go
  - "adapters/channel/slack/**"
  - "adapters/channel/once/**"
  - adapters/project/git/channel.go
  - adapters/delivery/laravel/handlers/runs/channel.go
  - adapters/delivery/laravel/handlers/settings/slack.go
  - "domain/secrets/**"
  - "adapters/secrets/keychain/**"
summary: Reel writes to the team's Slack channel with the person's own token, one message for one yes to the exact text and place, never sends one twice, looks for a lost one, and takes the team's answers for a hint alone.
reviewed_at: 2026-12-29
---
# Reel writes to the team's channel with the person's own token, each message after a yes of its own, and never sends one twice

## Context

A pull request waits for a colleague, and the colleague learns of it from the team's channel. A run sent its pull request, and the message about it was
still the person's to write. A message in a person's name is read by the whole team, sometimes by another company, and cannot be called back. Slack has no key
against a double. Approved by the owner at the gate of `review-channel`, 2026-12-27.

## Decision

- **The message goes out as the person**, by a token of a Slack app they make themself (`xoxp-`). It is the second secret Reel writes: typed on "This Mac", kept
  in the Keychain alone, read before each use and cleared after it. Slack is asked whose it is before it is kept. A bot's token and one that runs out are refused.
- **One yes, one message.** The person sees the text, the channel, the workspace and whose name it goes out in, may change the text, and presses "Send". The
  domain refuses an agent. A project needs no consent for its section `channel` of `.reel/process.yaml`: it starts nothing.
- **What was shown is what is sent.** The channel is looked at again at the press; when it became shared or got another name, or the token is another person's,
  nothing goes and the question is put anew. One reading of the token serves the look and the message.
- **`channel.sending` is written before the one request.** Reel never sends again by itself. "Failed" is said only when the request did not leave the
  Mac or Slack gave an error of the list of those it gives before it posts; anything else is unknown.
- **An unknown message is looked for in the channel**, from a minute before the time Slack itself named, by the letters and digits of its text and the addresses in
  it, and by the token of the same person alone. Found means sent. What may as well be another message Reel knows of, or is one of two, is not found: a wrong
  match would lose the request without a word. Not found proves nothing, so the person says "It arrived" or "It did not arrive".
- **An answer goes where its request stands**, though the project's file names another channel by now.
- **Three moments**: the pull request opened, a fix pushed after a person's review, the merge. The first and the last are asked about within a day of the
  record, so that the first token brings no flood of old ones. A pull request has one open question; a newer moment takes its place.
- **What the team does under the request is a hint.** Reactions and the number of replies are shown, and something new has the reviews read at once. A
  round, a stage and a merge follow the forge alone. No text of a colleague is kept or shown.
- **Nobody is mentioned.** The text goes letter for letter, with no markup, no preview and no `@`, so a draft of the project's file cannot ring anybody.
- **The state is folded from events of the runs** (`channel.*`), by the address of the pull request, with no table of its own.

It carries out what adr-20261221-the-external-contour-is-ports-for-board-channel-and-forge says of messages under the person's name. `domain/external` names no
service: the key `slack` and the form of an id are known to `adapters/project/git`, which reads the file, and the form of the token stands beside its name in
`domain/secrets`.

It changes, and leaves the rest standing: of adr-20261225-reel-tells-the-person-once-through-their-own-bot-and-a-program-of-its-own, that `secrets.Keeper` takes
the token of the bot alone. It takes two names now, that one and the token of Slack. And of adr-20261226-stable-takes-only-a-release, that the copy from before a
migration is given back only while the journal has no new event: besides the readings, those of the channel among them, the question about a message is passed over
too, since Reel puts it again (`sqlite.LastWork`). A message on its way or sent, and any word of the person, still keep the newer records.

## Alternatives

- Reel writes the text and the person sends it by hand — rejected: Reel would know neither whether it went nor its thread, so no answer in the thread and no hint.
  It is the cheapest honest choice where a second secret is not wanted, and what a project without the section has.
- A bot's token — rejected: the message comes from an app, and the bot has to be invited into every channel.
- A server of the Model Context Protocol, as for the board — rejected: the text passes through somebody's program, so neither "letter for letter" nor "once" could
  be promised.
- An incoming webhook — rejected: from an app too, and with no number of the message, so no thread and no look after a lost answer.
- Sending again when the message is not found — rejected: a second one in the person's name is worse than a question.
- "Fixed" whenever a review is asked for again — rejected: that happens with no fix at all.
- One yes for a project — rejected: the harm of one message is in its text, which the project's yes would not have shown.

## Consequences

- The token may do more than Reel does with it: write anywhere as the person, and read every channel they see. Removing it from the Mac leaves it good in Slack, and
  the page says so.
- One token for the Mac, so one workspace.
- A workspace may ask its administrator to approve the app.
- A person whose answer "It arrived" settled a message has no thread for it, so "Fixed" is not offered there.
- An older Reel does not know the section and refuses the project's process. Its migration `0029_channel` has it refuse the records too.
- The journal of a Reel of before the reasons were told apart has two sentences with nothing behind them: "The team answered in its channel:" where a thread was read and
  held nothing new, and "The channel of the team:" where a reason is over. It misreads nothing else, so no migration keeps it from the records.
- Next has neither the token nor the adapter.
- No live Slack was asked while this was built: the adapter follows Slack's documentation and was tried on a server written for the tests. The owner chose on
  2026-12-28 to merge it so. The trial a person may make in a test channel is `TestTheKeptTokenWritesToSlack` in `adapters/secrets/keychain`.
