---
id: adr-20261226-reel-starts-at-login-through-a-fixed-copy
type: adr
status: accepted
date: 2026-12-26
domains: []
paths:
  - "adapters/desktop/launchd/**"
  - cmd/reel/atlogin.go
  - cmd/reel/parent.go
  - adapters/delivery/laravel/handlers/settings/login.go
  - adapters/delivery/laravel/resources/js/components/StartAtLogin.vue
summary: "Off by default: a launchd agent of the person runs a fixed copy of Reel, which starts the current build, with a PATH of its own; it gives up after repeated failures, never stops a Reel that works, and the command reel login works without a page."
reviewed_at: 2027-01-02
---
# launchd starts a fixed copy of Reel, which runs the current build

## Context

adr-20261221-macos-only-with-a-launchd-daemon makes Reel a launchd service, and adr-20261225-stable-and-next-are-two-lines-and-a-parent-switches-the-builds
left it to a task of its own: launchd is to run `reel serve`, and that the current build. launchd knows neither the person's PATH nor when to stop trying, and
macOS ties what it lets an unsigned program do to its exact file. Written by an agent on an unattended run; its design was approved by the agent, not by a person.

## Decision

- **Off until a person turns it on**, on This Mac or with `reel login on`. No agent's tool, file of a repository or build turns it on. Next is never started this way.
- **The agent `com.fapost.reel` runs a copy of the program that turned it on**, in `~/Library/Application Support/Reel Login`, outside the data folder. The copy runs as the parent
  and starts the current build of the data folder. It stays the same until it is turned on again.
- **It has an environment of its own**: the folders of PATH of whoever turned it on, without temporary ones, the usual folders after them, and a few named variables. A proxy address
  that may hold a password is left out and named.
- **Turning on or off never stops a Reel that works.** Off removes the agent's file at once; a Reel that launchd started goes on, clears the rest as it ends and does not come back.
- **It gives up.** After 5 failed starts in 15 minutes, or 20 in 24 hours, it ends with 0, which launchd does not start again, until the next login. The reason is in the log, in
  `reel login` and on This Mac. A start that cannot be written down, on a full disk, is not made again either. No message is sent: a message belongs to an event of the journal.
- **A start at login makes no data folder and opens no database but through a build.** A folder that is not there is waited for and then named.
- **It opens no page.** `reel serve` does, as before; only after a switch that signed the open tabs out does the parent open it again,
  which is where one of the two builds does not take the parent's token of the page, or the port is chosen by the system (convention-daemon-and-page).
- **`reel login` stands beside `reel serve`**: on, off, stop, and alone how it stands. It has to work when Reel does not come up and there is no page.

It changes one consequence of adr-20261225-stable-and-next-are-two-lines-and-a-parent-switches-the-builds: a confirmed build that ends still stops Reel, and nothing falls back to an
earlier one, but launchd then starts the same build again. The start recovers as after any crash, so an unknown outcome waits for a person. It adds one command to those of
adr-20261222-everything-is-done-on-the-page.
*On a Mac that follows main the parent falls back by itself and does not end: adr-20270102-a-bad-build-of-main-gives-way.*

## Alternatives

- The agent on the file of a build, or on the program `make build` writes — rejected: the first is pruned, the second written over.
- A copy renewed at each switch — rejected: macOS may ask for its permissions again each time, and an older parent is allowed by the contract.
- Restarting for ever — rejected: a taken port would be tried all night with nobody told.
- `bootout` at each turning off — rejected: it would stop the work under way from the page that is pressed.
- Reading what `launchctl print` says — rejected: its manual says it is no interface. Its status and a lock of Reel's own are enough.
- launchd's own log files — rejected: nothing rotates them.
- `SMAppService` — not now: it needs an application bundle. The desktop app takes this over and has to turn this off first.

## Consequences

- The parent grows older than the builds. A change of the parent reaches a start at login only when it is turned off and on.
- A Reel started by hand is not brought back after a crash, even when starting at login is on.
- A tool that moves out of the recorded PATH is not found until `reel login on` is run in a terminal that finds it; the page and the command name it.
- A project in Documents, Desktop or Downloads is opened by `reel` and no longer by the terminal, so macOS may ask for it anew.
- Tests use a made-up home and a stand-in for `launchctl`. What the real one and macOS do was not tried before the merge.
