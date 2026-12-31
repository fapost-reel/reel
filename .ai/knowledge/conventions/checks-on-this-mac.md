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
reviewed_at: 2026-12-31
---
# Checks on this Mac: narrow while working, the heavy ones once

## Practice

- **While the code still changes, run one named test:** `scripts/in-turn go test ./<package>/ -run '<Test>'`, and
  nothing wider. Never a bare `go test`: it takes every core at full priority. Run another heavy command through
  `scripts/in-turn` too.
- **`jig verify --files` has two uses:** to show a new risk test red without the code, one risk file in a run, or Jig
  does not count it; and once at the end to show them all green, all files in one run. Do not run a test with `go test`
  and at once again with `jig verify` to have it recorded: go straight to the run that counts. To Go one test and its
  whole package are different runs, so the second starts anew.
- **Before shipping, `jig verify` once.** On a Mac it runs `go vet` of everything and the tests of the changed
  packages; what only depends on them is left to CI, which runs everything on the pull request and must be green before
  the merge. Go keeps the results, so a package that passed on this code is not run again.
- The heavy tests are `MAC` in the `Makefile`. Do not run them while working, but for the package you edit.
- Before shipping, `make mac` once, on the code being shipped; not for documents alone, and not in a run of Reel, whose
  sandbox these tests cannot start in. Do not run `jig verify --full`: CI runs everything.
- Where only test files (`*_test.go`, `*.test.ts`) changed since `make mac` passed here, run `scripts/mac-passed tests`
  in place of it: it runs the changed tests, the whole package of each Go file, and records the code they passed on.
  Code, scripts, the `Makefile`, the settings of the checks, test data and helpers of tests (`internal/prepared`,
  `nodestest`) still ask for `make mac`. The refusal names which of the two to run.
- A new package with tests that Linux skips, or with slow ones (about 20 s on a free Mac), goes into `MAC`.
- A test that starts processes stays cheap. Take a repository from `internal/prepared` (`builtWorld`, `builtRepository`,
  `noted`): built once per package run, copied per test, shared by none. One built to be copied calls `prepared.Quiet`
  right after `init` or `clone`: git's background maintenance changes files under the copy. A check of a Go module takes the build cache of
  `goCache`, which one real cold check fills and which holds no result of a test; a check of a Swift package takes the answers of `xcrunAnswers`,
  and gives the command `true` to the role it does not assert, since each `swift build` and `swift test` compiles everything anew. Wait for a page with `look`, which asks
  for the props it reads, not with `get`, which loads the whole page and starts git.
- A parallel test that writes a program and then runs it writes it while it holds `syscall.ForkLock.RLock()`. Else the child
  another test forks meanwhile holds the file open for writing, and Linux refuses to run it: "text file busy". It fails in CI
  alone, and seldom.
- A test that takes over 5 s alone on a quiet Mac says in its comment what it waits for.
- A wait for an event uses the package's one long limit (`patience`), and a limit that is itself the thing checked stays short.
- Checks of several sessions run side by side: do not wait for another one, and do not build a queue around them. A test
  that failed on its time limit while other checks ran is run again alone before it is called a defect.

## Example

While editing `domain/nodes`: `scripts/in-turn go test ./domain/nodes/ -run '<Test>'`. When the task is done:
`jig verify`, `make mac`, then `jig task ship`.

## Rationale

A person works on this Mac. Every session ran every test, several at once, so the tests took longer than the code and
the Mac stopped answering (owner, 2026-12-25). Most of that load was starts, not work: git takes about 10 ms of CPU each
time, and `cmd/reel` alone started it 14,000 times. Until 2026-12-30 `scripts/in-turn` let one check through at a time;
the owner took that off, as with several sessions a task stood in the queue longer than it was tested. The price: checks
share the cores and the memory, so each may take longer. What still leaves the person room is at most 4 processes of Go
for each check and the low priority. Only Claude Code has the hook that holds to this rule. Rejected: `go env -w` (a person's own setting), a profile for
the heavy tests (every plain `jig verify` would run them), `hooks.ready` and `hooks.ship` (Reel would open no pull request
for a team's file), and a lock inside the tests (their time limit would run while they wait).

One line fixed in one test ran all of `make mac` again, and waited for the turn each time: more than 20 minutes for an
edit of a couple (2026-12-30), so the changed tests are enough after a pass. The price, accepted by the owner,
2026-12-30: a break in tests that Linux skips, and that were not among the changed ones, is found only by the next
`make mac`.

The same code was tested up to four times: by its author after each edit, by `jig verify`, by `make mac` and by CI. A
change in `domain/notices` ran 7 packages in 3 min 05 s, `domain/lead` alone 155 s. So `jig verify` here leaves the
packages that depend on the change to CI. The price, accepted by the owner, 2026-12-30: a break in a package that
depends on the changed one is found 5-8 minutes later, by CI, and does not reach `main`.
