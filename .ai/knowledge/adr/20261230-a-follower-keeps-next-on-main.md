---
id: adr-20261230-a-follower-keeps-next-on-main
type: adr
status: accepted
date: 2026-12-30
domains: []
paths:
  - "cmd/reel-build/**"
  - "cmd/reel/**"
  - "adapters/delivery/daemon/**"
  - "adapters/builds/**"
summary: make next runs no tests; make follow builds origin's main, asks next whether it may stop, never cuts work off, and hands each build the same page token over a pipe.
reviewed_at: 2027-01-02
---
# A follower outside Reel keeps next on main, holds the page's token and restarts next only when nothing is under way

## Context

The owner said on 2026-12-28 that next, being a build for trying Reel, is to be built fast and to restart by itself as soon as
`main` has something new. `make next` ran the tests of this Mac first, about five minutes, though next cannot harm stable. A
restart has two costs of its own: it cuts off a conversation with an agent, and it signs every open page out, since the token of
the page is made anew at each start (adr-20261222-one-door-in-front-of-the-daemon).

## Decision

- **`make next` runs no tests of this Mac**, and says so; the build's `mac` stays `unknown`. `make stable` builds and tests that
  commit before it counts, as before.
- **`make follow` keeps next on `main`.** It is a command of `cmd/reel-build`, not of `reel serve`: Reel does not build itself. It
  builds the tip of origin's `main` in a clone, into a folder of its own (`~/Library/Caches/reel-next`), never among stable's builds, and
  starts exactly that build, not the newest one of stable's folder.
- **A build that fails, does not start or ends within a minute does not take next away.** The one that runs goes on; where the new one was started
  already, the one before is started again. The follower says it in its terminal.
- **Next is asked, never cut off.** `POST /stop` on `reel.sock` shuts the one gate and looks inside: with anything under way it names it and
  goes on, else it ends. Only a next that runs under a follower answers it. An error, or a build that does not know the
  question, leaves next running. A press of Ctrl+C on the follower is the person's own, and stops both.
- **The token of the page belongs to the follower.** It is made once, when the follower starts, lives in its memory, and each next
  gets it on an inherited pipe, never in a file, an argument, the environment or a log. So an open page stays signed in. The end of
  that pipe says that the follower is gone, and next ends too.
- **A page of an earlier build loads itself anew** when a request in the background is answered by another one, but not over what a person
  typed: then it says so, with a button, and waits until that is sent or cleared.
- **What the follower did not start it does not stop**: where a Reel holds next's folder, it says so and waits, or refuses to start.

It refines two decisions, for a followed next alone: "the token is made at each start" of
adr-20261222-one-door-in-front-of-the-daemon, and "next runs the newest build of the folder" of
adr-20261226-stable-takes-only-a-release. A Reel started any other way does as before;
since 2027-01-01 a parent keeps the token of its builds the same way.

## Alternatives

- Opening the page in the browser after each restart — rejected: it takes the person's focus, and leaves one more tab, many times a day.
- The token in a file beside the records — rejected: a secret is written to no file (`RULES.md`).
- Asking next whether it is busy and then stopping it — rejected: a conversation may begin in between.
- Letting nothing new begin while the restart waits, as a switch of stable does — rejected: next would refuse work for as long as one
  conversation lasts, and nothing hurries.
- The follower's builds among stable's — rejected: each merge would write into stable's folder and push out its older builds.

## Consequences

- The follower and next may be of different commits: what they say to each other is small, only grows and is pinned by
  `adapters/builds/local/followed_test.go` and `adapters/delivery/daemon/stop_test.go`. A change of the follower itself takes effect once it is started anew.
- A build that changed how the records are kept and then does not start leaves next down: the build before refuses newer records. The copy
  made before the migration is in `backups` of next's folder, and the next commit of `main` is tried.
- A page with no live connection, as that of connecting a folder, keeps the person's answers and takes the new build at the next visit.
- What a person chose at a gate by a press, with nothing typed, is not guarded: the page loads anew and the choice is made again.
- A conversation left open holds a restart up for as long as it lives.
