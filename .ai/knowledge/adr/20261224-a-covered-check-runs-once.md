---
id: adr-20261224-a-covered-check-runs-once
type: adr
status: accepted
date: 2026-12-24
domains: []
paths:
  - "domain/verify/**"
  - "adapters/runtime/claude-code/**"
summary: A check named by covers runs once, in the profile that covers it, but not in a change that edits that profile; whatever keeps a cover from holding is named, a covered check nobody ran is blocked, and a shell library narrows to the tests of its callers.
reviewed_at: 2026-12-24
---
# A covered check runs once, and a change takes no check away

## Context

A project's profile often runs the suite of the stock profile beside it. In Jig it says so with `covers: [laravel:tests]`: the check
runs once and the map follows the tests. Reel ran both. In Jig a person watches the run; Reel merges by itself, so the thing to
fear is a check that nobody ran.

## Decision

- **Covers are settled as in Jig**, once for a run and again for each plan of it, over the whole stack: the first profile of the
  run that covers a check takes it, a cover of a layer reaches the check down its `extends`, a chain is followed to the profile that runs the
  check, a circle is refused, and a check that a layer dropped covers nothing. The covered check is a skip,
  `scope: covered by <profile>`, in the plan and in the run. A script is told by `JIG_VERIFY_COVERED`.
- **The map of the covered tests goes with them**, behind the runner's own. A runner that narrows and reads no map does not take tests that
  have one, and no chain leads through such a cover.
- **A cover does not hold in a change that edits its runner**, a layer over it, or a profile on the way from the one `covers` names to the owner of the
  check: what the main branch says counts, and both run. `requires` is read from the base commit and only warns.
- **Whatever keeps a cover from holding is named**, and the check runs where it was. That includes a profile that is not in the run and one
  that has nothing to run, of which Jig says nothing.
- **A covered check that nobody ran is `blocked`**: every line of the runner for that role is a skip for want of a tool, or it ran nothing at
  all. A runner that ran something and names no line of the role is noted, with what it skipped. A runner names the line of the
  suite by its role, `tests` or `tests (…)`.
- **A risk test is proven by the runner first.** The covered profile is asked when no other proved it. A failure on the change
  stands, whichever of the two finds it. Where the runner saw the test pass, a covered profile that ran nothing, was refused or was killed leaves
  the runner's answer. What the sandbox refused either of them is left to CI by name where somebody waits for CI and the test was
  neither proved nor failed (adr-20261224-a-person-opens-this-macs-ports-to-the-checks).
- **A shell library narrows by function.** An edit inside top-level functions of a script with no test of its own asks for the tests of
  the scripts that name those functions, one through another. When it cannot be told what was edited, the full set is asked, which a narrowed
  run leaves to CI. When a caller may be out of sight, the tests found run and the line says that the full set is left to CI: a command that is a
  variable, a name put together of variables, a file sourced by a variable, a list of the functions, a script that does not parse,
  or a call in the library outside its functions.
- A run begun before goes on as it did: the mark is the stage's own, `Covers`.

It extends adr-20261224-reel-runs-the-projects-checks-itself.

## Alternatives

- Reading the maps from the base commit too — rejected: a task may mend the checks, and a project without `covers` would behave otherwise. A
  change of a map is named in the document.
- Jig's plan, in which a profile that does not explain itself covers nothing — rejected: the plan would name another runner than the run.
- Running a covered check at its owner after its runner turned out to have no tool — rejected: the owner's other checks would run twice, and a set-up is a person's
  to mend.
- Jig's narrowing, which takes the callers it finds for all — rejected: the line would claim more than is known.

## Consequences

- A task that changes a covering profile, or adds a cover, has the check run twice until it is merged.
- A runner whose script lies outside its folder can be weakened by a change, as any script of the checks; the document names changed
  profiles and maps alone.
- A test proven by its runner is not asked of the covered profile, which may fail it.
- Most shell projects run commands from variables somewhere, so the words about CI stand there often. That costs nothing: the tests found run.
- `detect` sees only what git keeps.
