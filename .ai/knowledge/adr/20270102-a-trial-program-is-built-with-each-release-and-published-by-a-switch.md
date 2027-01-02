---
id: adr-20270102-a-trial-program-is-built-with-each-release-and-published-by-a-switch
type: adr
status: accepted
date: 2027-01-02
domains: []
paths:
  - ".github/workflows/**"
  - scripts/install.sh
  - scripts/pack-program
  - cmd/reel-build/release.go
summary: CI builds, packs and tries an unsigned program with each release; it is published as a pre-release only once the owner sets REEL_TRIAL_RELEASES, and scripts/install.sh installs it without touching the records.
---
# CI builds a trial program with each release, and a person's switch publishes it

## Context

Reel could only be built from its sources, which takes Go, Node and Apple's tools. On 2027-01-01 and 02 the owner decided: build the program
and its installer now, for a narrow circle, and announce them to nobody before Anthropic has answered about the use of a subscription's token and
the access to Claude can be chosen (REEL-29). The repository is open, so a file at a release on GitHub is there for everybody, announced or not.
The specification and adr-20261226-stable-takes-only-a-release rejected an unsigned program that is downloaded; this is the trial before the signed
one. The form of it was chosen by an agent on an unattended run.

## Decision

- **Each release has its program built.** In the run that sends the tag or finds it sent meanwhile, and in the run of the tagged commit itself, `reel-build tag` tells the commit to the job `program` of `checks.yml`, which
  builds it on a Mac, packs it with `scripts/pack-program` and runs what it packed. If that fails the run is red.
- **Nothing of it leaves the job until the repository's variable `REEL_TRIAL_RELEASES` is `on`.** An artifact is not kept either: whoever is signed in to
  GitHub can download one of an open repository. The owner sets it with `gh variable set REEL_TRIAL_RELEASES --body on`; it counts from the next release.
- **With it, the job `publish` makes the release on GitHub together with its files**, marked as a pre-release and called an unsigned trial. It may
  write to the repository, so it checks nothing out and runs no code of the repository or of its packages.
- **`scripts/install.sh` installs it**, into `~/.local/bin/reel`, with no `sudo`. It compares the checksum and asks the program for its number before it
  changes anything outside its temporary folder, and puts the program in place by a rename. It never opens, moves or removes the records.
- **It refuses where the data folder has builds** (`builds.json`): `reel serve` there runs the chosen build, whichever program started it. Such a Mac
  goes on with `make stable` or `make main`. It also refuses a number below the installed one, whose records an older Reel does not open.
- **Apple Silicon and macOS 26 or newer.** `make program` builds for `least` of `install.sh`, `pack-program` holds both programs to it, and the job is
  pinned to `macos-26`, where what is packed also runs. Reel was tried on macOS 27 only.
- **The texts of all licences go into the archive**, as `THIRD-PARTY.md` asks of whoever hands Reel on.
- The README offers it to nobody.

## Alternatives

- A pre-release from the first day, as the specification has it — not taken without the owner: everybody could download it before Anthropic's answer.
- A draft release — rejected: only those who may write to the repository see it, so `install.sh` and the circle cannot reach it.
- Building only when started by hand — rejected: a release without its program would look whole.
- Building and publishing in one job — rejected: the packages of npm run their code in the build, beside a token that may write.
- Building on Linux — not possible: the sandbox is C of macOS, and the notification program is Swift.
- Installing into the builds of the data folder, which would let an installed Reel start at login — not now: the installer would write beside the records.
- An Intel program — not now: nobody here can try one.

## Consequences

- The program is signed only ad hoc, by the linker. macOS runs it when `curl` fetched it, since `curl` leaves no mark of quarantine; the same file from a browser is
  refused. Reel signs its notification program itself, with the `codesign` every Mac has.
- The checksum comes from where the program comes from: it shows a broken download, not a forged one. The signature of `signed-release` is to do that.
- A program that is missing, whatever went wrong and also for a tag sent by hand, is made by running again **the run of the commit that has the tag**, all
  its jobs. The run of a later push finds the tag on an earlier commit when it is run again, and is green without a program.
- Two runs may build one program where they meet at one tag; the second then cannot publish and is red. Better twice than never.
- An installed Reel cannot be started at login, since it has no builds.
- Switching the variable off takes nothing back: a release that is out is deleted by hand, and `install.sh` then finds the one before it.
