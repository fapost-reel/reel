---
id: adr-20270101-the-mac-reel-is-developed-on-runs-main-by-a-press
type: adr
status: accepted
date: 2027-01-01
domains: []
paths:
  - "cmd/reel/**"
  - "cmd/reel-build/**"
  - "domain/builds/**"
  - "adapters/builds/**"
summary: "Where Reel is developed a person moves it to main by a press: make main builds the newest checked commit, the release and records are copied first, and the way back is a later release."
---
# The Mac Reel is developed on runs main on its real records, by a person's press

## Context

adr-20261226-stable-takes-only-a-release keeps a Reel that carries work on releases, and next beside it with records of its own. The owner
said on 2027-01-01 that next, having other projects, hinders trying what was built: where Reel is developed there is to be one Reel, on
fresh `main`, and releases are for every other Mac. The design was approved by the owner at the gate the same day. It comes in parts; this is the first.

## Decision

- **A person moves a Mac to `main` by a press** on "This Mac". Until then, and on every Mac where nobody presses, stable takes only a release, as before.
- **`make main` builds the newest commit of `main` whose check `checks` passed**, only from Reel's own repository and only on main's first-parent line: the
  last commit of a pull request has a green check too, but of another tree. The commit has to hold the build that runs. A red, running or unknown check is
  passed over for an older green one; a rewritten `main` is refused. It switches nothing.
- **The tests of this Mac are not run for it, and the page says so.** A build known to have failed them is not taken.
- **The switch is the one there is**: a trial on a copy of the records, nothing under way, and a parent that brings the build and the records before back
  when the new one does not start.
- **Before a release is left, its program and the records are copied** to `before-main/` of the data folder, with a script that brings them back. Nothing
  of Reel's removes that copy. Without it nothing is switched.
- **The way back needs no Reel that works.** The page says one command before the press and while main runs, `sh '<data>/before-main/go-back.sh'`. The script takes
  the locks of the data folder, or refuses while a Reel holds them, sets aside what is there, the trees of runs
  begun since too, which the release would remove as unknown, puts the copy back and starts the release. While it
  works `builds.json` is a text no Reel can read, so that none starts on half of it, also after a power cut; a second run finishes.
- **The press is written in `main.json`** of the data folder, by the build that runs alone: a database that is put back would forget it, and an older parent
  drops from `builds.json` what it does not know.
- **Releases stay on offer until a build of `main` runs**, so that one that does not start leaves nobody without the next release. "Back to releases" switches
  nothing: the build goes on until a release made after it is taken.

It refines adr-20261226-stable-takes-only-a-release, for such a Mac alone: "stable takes only a release". The rest of it stands, and next and its follower stay
for now.

## Alternatives

- `make follow` on the real records — rejected: a second switcher, with no trial and no way back for the records.
- The tip of `main` alone — rejected: with merges close together its check is nearly always still running.
- The address of the clone's origin — rejected: a changed setting of a clone would choose whose code takes over the records.
- A clone of Reel as the sign of its development — rejected: `make stable` needs one too.
- Migrations that go down, for the way back to a release — rejected already by adr-20261225-stable-and-next-are-two-lines-and-a-parent-switches-the-builds.

## Consequences

- Whoever may merge into `main` has their code run on that Mac with the person's rights, once the person presses. The owner took this on, 2027-01-01.
- A build of `main` that migrated the records and worked can only be mended by a newer one. The release before it comes back from `before-main/`, without
  what Reel wrote since.
- A build that serves and then falls over has no page to press on: the parent takes the build before by itself, or a person with `reel back`
  (adr-20270102-a-bad-build-of-main-gives-way); after a migration and work only `go-back.sh`, typed on the Mac itself, helps.
- After `go-back.sh` the records are older than the world: a run that was not finished at the move, or a task with no run then, may have been
  sent since, and a person may have left open a pull request whose merge was awaited. So in the copy every project a person trusted is not trusted (adr-20270101-a-person-says-once-whether-they-trust-a-project),
  which switches its autopilot off and holds its merges and scripts, and every unfinished run is paused. The person says yes to each project again and lets each go on. Scripts after a merge that is found only then may run once more.
- `make stable` on such a Mac puts a release among the builds, and the page does not show it while `main` runs.
- The developers no longer live on releases, so a move from one release to the next has to be tried before it is shipped.
- 20 copies of the records from before migrations stay instead of 5, since `main` brings them more often.
