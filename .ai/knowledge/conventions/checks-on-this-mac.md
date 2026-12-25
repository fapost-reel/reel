---
id: convention-checks-on-this-mac
type: convention
status: active
domains: []
paths:
  - "**/*.go"
  - Makefile
  - "scripts/**"
  - ".ai/profiles/**"
  - ".claude/hooks/**"
  - .claude/settings.json
summary: "What to run while working and before shipping on this Mac, and what not to start: scripts/in-turn, make mac."
reviewed_at: 2026-12-25
---
# Checks on this Mac: narrow while working, the heavy ones once

## Practice

- While working, `.ai/scripts/jig verify --files <files>`, or `scripts/in-turn go test ./<package>/` (add `-run <Test>`
  for one test). Never a bare `go test`: it takes no turn and runs beside every other check. Run another heavy command
  through `scripts/in-turn` too.
- The heavy tests are `MAC` in the `Makefile`. Do not run them while working, but for the package you edit.
- Before shipping, `make mac` once, on the code being shipped; not for documents alone, and not in a run of Reel, whose
  sandbox these tests cannot start in. Do not run `jig verify --full`: CI runs everything.
- A new package with tests that Linux skips, or with slow ones (about 20 s on a free Mac), goes into `MAC`.
- `in-turn: waiting for the turn` means another check is running. Wait for it; do not start one around it.

## Example

After an edit in `domain/nodes`: `jig verify --files domain/nodes/access.go`. When the task is done: `make mac`, then
`jig task ship`.

## Rationale

A person works on this Mac. Every session ran every test, several at once, so the tests took longer than the code and
the Mac stopped answering (owner, 2026-12-25). The limits: a run of Reel takes no turn, as its sandbox writes no shared
file; only Claude Code has the hook that holds to this rule. Rejected: `go env -w` (a person's own setting), a profile for
the heavy tests (every plain `jig verify` would run them), `hooks.ready` and `hooks.ship` (Reel would open no pull request
for a team's file), and a lock inside the tests (their time limit would run while they wait).
