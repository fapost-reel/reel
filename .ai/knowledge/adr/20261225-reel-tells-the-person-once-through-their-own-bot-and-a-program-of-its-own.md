---
id: adr-20261225-reel-tells-the-person-once-through-their-own-bot-and-a-program-of-its-own
type: adr
status: accepted
date: 2026-12-25
domains: []
paths:
  - "domain/notices/**"
  - domain/lead/notices.go
  - domain/nodes/notices.go
  - "adapters/channel/telegram/**"
  - "adapters/desktop/macos/**"
  - "domain/secrets/**"
  - "adapters/secrets/**"
summary: "Reel tells the person of a stop or an end at most once per channel: Telegram through their own bot, whose token they type on the page, and macOS through a small Swift program; no run waits for it."
---
# Reel tells the person of a stop or an end at most once, through their own Telegram bot and a macOS program of Reel's

## Context

A run can wait for a person for hours. Jig tells its person through a Telegram bot of theirs; Reel takes over which moments are told and how
they are worded, and adds the macOS notification that adr-20261221-macos-only-with-a-launchd-daemon names. A message leaves the machine and
cannot be taken back, and it needs a secret. Approved by the owner at the gate of `notifications`, 2026-12-25.

## Decision

- **An event of the journal is at most one message on a channel.** A row per event and channel is written from the records, claimed before
  the send and never sent again. A message that may have gone out and was not confirmed is "unknown"; a restart makes it so too.
- **Before the send it is asked again whether there is still something to say**: the stop still stands, the channel is on, the event is not a day old.
- **No run waits for a message.** The messages have a loop of their own and a worker per channel. A failed Telegram message is said on every page
  until the next gets through, while a chat is chosen; a macOS notification that was not shown is said beside its setting. Neither changes a run.
- **The person types the bot's token on Reel's page, and Reel writes it into the Keychain**, through a port of its own (`secrets.Keeper`)
  that takes this one secret alone. It goes to `security` on its standard input and is read back. The page never shows it, and no text of
  the HTTP client is passed on, since the token stands in the address of every request.
- **The bot is the person's.** The chat is chosen by them; another bot, or none, clears it first. Messages are plain text, with
  known secrets and absolute paths cut out.
- **A macOS notification is shown by `Reel.app`**, a program of about a hundred lines in Swift that `make build` compiles and `reel` carries inside.
  It is put into the data directory and signed there. A press opens the page of that very run.
- **macOS tells only of what waits for the person; Telegram also of ends and of what the autopilot decided.** Telegram tells of runs a person
  started only when that is turned on.

It changes, and leaves the rest standing: of adr-20261222-a-node-runs-on-a-token-of-its-own and `RULES.md`, that Reel only reads secrets. That stays
so for the token of the nodes.

## Alternatives

- The token through a command in the terminal, as for the nodes — rejected: everything is done on the page
  (adr-20261222-everything-is-done-on-the-page), and the person asked for it there.
- `osascript` for notifications — rejected: they come in the name of Script Editor, a press opens nothing, and a refusal cannot be told.
- An applet of AppleScript, or the notification of the browser — rejected: a press does not know its run; the page has to be open.
- Sending again after a failure — rejected: Telegram has no key against a double, so an unconfirmed message could arrive twice.
- Sending from the code that moves a run — rejected: a silent service would hold it.
- A channel per project — rejected: one person sits at one machine.

## Consequences

- A build needs Apple's command line tools. `go build` alone gives a Reel that says it was built without the program.
- macOS shows no notification of a program that lies in a folder for temporary files, and takes its question for permission off the
  screen when the program that asked ends. So `Reel.app` lies in the data directory, and stays up to ten minutes while the question is open.
- What macOS then did with a notification, for example in a focus mode, is not known; "sent" says that it took it.
- A message can be lost: when Telegram is away, nothing is repeated. The page says so.
- A form of a Telegram token is now one of the known secrets, so a stage whose output holds one is refused.
