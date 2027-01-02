---
id: adr-20270102-a-build-that-changed-the-records-gives-way-where-nothing-was-done
type: adr
status: accepted
date: 2027-01-02
domains: []
paths:
  - cmd/reel/parent.go
  - cmd/reel/fallen.go
  - "domain/builds/**"
  - "adapters/builds/**"
  - adapters/store/sqlite/switching.go
summary: On a Mac that follows main the parent puts the copy of the records and the build before back by itself after the second fall, where neither the journal nor anything beside it changed since the migration; any doubt leaves it to a person.
---
# A build that changed the records gives way by itself too, where nothing was done since

## Context

adr-20270102-a-bad-build-of-main-gives-way left a build that migrated the records and fell to a person: the same build was tried again and again until somebody typed
`reel back` on the Mac. The owner, who often has only a phone, asked on 2027-01-02 for the way back there too where no new work was done since the migration. The reason
against it was that what was written since would be lost with nobody asked; where nothing was written there is none.

## Decision

- **The second fall within an hour puts the copy of the records and the build before back**, on the way a press of "Go back" takes: `Trying` is written, the records as they are are
  kept, the copy is put in place, and the build before is confirmed only once it is ready. A kill at any step is finished by the next start.
- **Only where it is known that nothing was done.** Two questions, both asked once no build lives: the journal has no event that is work
  (`sqlite.LastWork`), and everything beside the journal is as it was (`sqlite.Settled`): a few things change without an event, as the note of a folder being connected or a message claimed to be sent, and
  going back over them would lose a person's word or send twice. The build that migrated takes the second fingerprint before "work" and says it in "ready", and the parent keeps it in `builds.json`.
- **Any doubt leaves it as it was**: no fingerprint, another one, no copy, no program, records that cannot be read, a build before that is unfit. Reel says why, pauses, and a person decides.
- **Tables and columns are left out by name, never let in**, so a new one counts by itself. Left out is only what Reel notes with nobody acting and makes again, and what is written
  beside an event.
- **A reading of the checks of a pull request (`pull.checks`) is no work**, as the other readings are not: Reel makes it with nobody acting, and the build before reads it again.
- **The copy is tried once**, until the newer build has lived an hour again. Where the build before does not start on it, the newer records are back and the pauses go on: each try keeps another copy, and the one needed would be
  pushed out of the twenty.
- **The contract is version 4.** A parent of before does not do this, and the page of a newer build asks for `reel login on` and does not promise it.

Nothing is sent or merged twice by it: the build before starts on the records the newer one began with, so it meets what that one's own next start would have met, and treats an unknown outcome
as after any crash.

## Alternatives

- The records compared with the copy — rejected: a migration that fills in data would always look like work.
- The parent takes the first fingerprint itself — rejected: it opens no database while a build lives.
- The journal alone asked, as for a press — rejected: a person who presses sees the page and decides, and here nobody does.
- Every event written at a start left out of `LastWork` — rejected: an event nobody thought of has to stop the way back, not let it pass.

## Consequences

- With an autopilot that took a task at once, or a message that went out, nothing goes back by itself: then only a newer build mends it, as before.
- What writes the records with no event and with nobody acting has to be left out of `Settled`, or this way back closes without a word of it in a test.
- `reel back` and the button still ask the journal alone, so a folder connected since is connected again by hand: Reel says so beside the command.
