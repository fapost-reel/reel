---
id: adr-20270102-a-bad-build-of-main-gives-way
type: adr
status: accepted
date: 2027-01-02
domains: []
paths:
  - cmd/reel/parent.go
  - cmd/reel/fallen.go
  - "domain/builds/**"
  - "adapters/builds/**"
summary: On a Mac that follows main the parent starts a build that fell once more, then goes back to the one before by itself, names it unfit, and pauses where no build works; over a migration only where nothing was done since, else a person goes back, with reel back or go-back.sh.
---
# On a Mac that follows main a build that falls over gives way to the one before, by itself

## Context

adr-20261225-stable-and-next-are-two-lines-and-a-parent-switches-the-builds lets a confirmed build that ends stop Reel, since something may have been sent
already. On a Mac that follows `main` (adr-20270101-the-mac-reel-is-developed-on-runs-main-by-a-press) builds come often and the tests of a Mac do
not run for them, and the person, who often has only a phone, would be left without Reel until a command is typed on the Mac. The owner approved the design on 2027-01-01.
What was sent is no reason against it where the records stay: the build before reads the same journal and treats an unknown outcome
as after any crash: it waits for a person, or without stops is repeated within the limits of the rule on unknown outcomes.

## Decision

- **Where the Mac follows main, the parent does not leave over a build.** One that ends with a failure, or does not get ready, is started again at once; the second
  time the build before takes over, on the same records. A build that lived an hour is counted anew. Nothing changes on a Mac that keeps to releases.
- **Over a migration it goes back by itself only where nothing was done since**
  (adr-20270102-a-build-that-changed-the-records-gives-way-where-nothing-was-done; the first version of this left every such case to a person). Else the same build is tried again after 1, 5 and 15 minutes and then every hour, as where there is no build before, or it
  fails too. Before each pause the log says both ways a person has: `reel back`, which refuses where work would be lost, and `go-back.sh`, and what the second loses.
- **A bad build is named unfit**, in `main-parent.json`, which the parent alone writes: not in `builds.json`, from which an older parent drops what it does not
  know. Only once another build got ready, since a full disk, a taken port or a sandbox that does not work fails every build. An unfit build is not gone back to and is offered
  after every other; it never keeps the current build from being started. A person may take it, which lifts the mark once it works. A build a
  person went back from, on the page or with `reel back`, is named unfit too: it may work and still be broken, and nothing is to take it again unasked.
- **The power is not the build's doing, once.** A start of a new build that was cut off returns the one before; a second one names the build unfit. A parent that was asked to
  stop says so first, and no cut in ordinary work counts.
- **`reel back`** is the press "Go back" for where no page opens: it asks the build that runs, or becomes the parent itself. The page names it
  with the copy of the program in `last-good/`, which each press for main makes of the build that works, since builds are pruned. After a cut off switch it goes no further than that switch.
- **What the parent cannot write ends nothing**: it pauses, gives the switch up and goes on.

It changes, for such a Mac alone, one consequence of adr-20261225-stable-and-next-are-two-lines-and-a-parent-switches-the-builds,
adr-20261226-stable-takes-only-a-release and adr-20261226-reel-starts-at-login-through-a-fixed-copy: that a confirmed build that ends stops Reel and nothing falls back. Of the last it changes
"It gives up" and the rejected "Restarting for ever" too: launchd sees one start that goes on, whose pauses grow to an hour, and each is told in the log. To
adr-20261222-everything-is-done-on-the-page it adds `reel back`, a command because it is for where no page opens.

## Alternatives

- launchd brings the build before back — rejected: it knows no builds, and gives up after five starts.
- The copy of the records put back by itself over work — rejected: what was written since would be lost with nobody asked.
- A build named unfit as it falls — rejected: with a full disk both builds would be.
- The parent stops where no build works — rejected by the owner's design: nobody may be at the Mac to start it.
- `reel back` of its own way, without the parent's loop — rejected: a second switch, with a return of the records of its own.

## Consequences

- Until a newer build is looked for by itself, a build that migrated, did some work and falls is mended by a person alone: the page on which one is taken may not open.
- A run that was at a stage when its build fell takes each fall as it does any crash: without stops it is repeated within its limits, else it waits for the person.
- A parent of before version 3 of the contract does none of this, and one of version 3 nothing over a migration. Where Reel starts at login it stays until `reel login on` is run again; the page asks for it.
- A page of an older build that was gone back to says "did not start" of one that fell over: it does not know the difference.
