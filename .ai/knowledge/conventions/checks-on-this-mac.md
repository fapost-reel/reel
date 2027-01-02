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
reviewed_at: 2027-01-02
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
- **Run `jig verify`, then `make mac`**, not both at once: `make mac` takes from Go's cache what `jig verify` has already
  passed. Checks of one checkout take turns by themselves: the second says that it waits, and after 15 min goes on beside
  the first. Checks of different checkouts never wait for each other: do not build a queue around them. A check that
  starts beside others gets its share of the processor (`GOMAXPROCS`; one set by the person holds). A test that failed
  on its time limit while other checks ran is run again alone before it is called a defect.
- The heavy tests are `MAC` in the `Makefile`. Do not run them while working, but for the package you edit.
- Before shipping, `make mac` once, on the code being shipped; not for documents alone, and not in a run of Reel, whose
  sandbox these tests cannot start in. Do not run `jig verify --full`: CI runs everything.
- Documents, for `scripts/mac-passed`, are the `*.md` at the top and in the agents' folders, and in `docs/` the
  `*.md`, `*.mdx`, `docs.json` and `undescribed.txt`: of the tests `internal/verifymap` alone reads those, and CI runs it.
- `make mac` runs, of `MAC`, the packages the change against `origin/main` reaches, and of those only what CI cannot
  check: the tests Linux does not build, plus `MAC_TESTS` (tests Linux skips or takes another way). `BY_CI` are the
  packages whose every test CI runs. `MAC_READS` names a test that reads a package it does not import.
- A package of `MAC` whose own file changed (the nearest package above the file) runs whole, by the command `jig verify`
  runs it with, but for one of `BY_CI` with no tests of the Mac, which stays left to CI.
- A changed file belongs to the package of its folder or of one above it, and reaches every package of `MAC` that
  imports that one, by its code or its tests. A test file reaches only its own package; a page of the interface, nothing.
- A change of code of macOS (a `*_darwin.go` file, a `darwin` build line or `GOOS`, before or after the change) in a
  package Linux also builds runs everything it reaches whole, `BY_CI` included.
- What cannot be told needs the Mac tests of all of `MAC` outside `BY_CI`: a file in no package (scripts, the `Makefile`,
  `go.mod`, the settings of the checks), no `origin/main`, or a listing that fails or takes over 40 s.
  Where the packages themselves cannot be listed, those of `MAC` outside `BY_CI` run whole, and all of `MAC` where code
  of macOS changed too.
- `scripts/mac-passed run` says what it runs, what is left to CI and why. Where nothing is needed, ship without `make mac`.
- `make mac ALL=1` runs every package of `MAC` whole; `make stable` does that. Run it once before a release is
  shipped too, on the code being released, since neither CI nor the ordinary `make mac` runs the tests the way
  `make stable` does.
- **MUST run `make rehearse-release` on the release's branch before it is merged,** after `git fetch --tags`. On temporary
  records it starts the last release, switches it to this tree as a person does, goes back and switches again, and says
  what it did not try. Those who develop Reel live on main, so nobody else tries release → release.
  The file `demo` in its data folder keeps it off the owner's Keychain and start at login.
- Where only test files (`*_test.go`, `*.test.ts`) changed since `make mac` passed here, run `scripts/mac-passed tests`
  in place of it: it runs the changed tests and records the code they passed on. Of a package outside `MAC` it runs the
  whole package of each Go file, of one in `MAC` the tests of the changed files and its tests for the Mac.
  Code, scripts, the `Makefile`, the settings of the checks, test data and helpers of tests (`internal/prepared`,
  `nodestest`) still ask for `make mac`. The refusal names which of the two to run.
- A new package with tests that Linux skips, or with slow ones (about 20 s on a free Mac), goes into `MAC`; one whose
  every test CI runs also into `BY_CI`. A new skip in a test Linux builds gets a row in `internal/verifymap/map_test.go`.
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

## Example

While editing `domain/nodes`: `scripts/in-turn go test ./domain/nodes/ -run '<Test>'`. When the task is done:
`jig verify`, `make mac`, then `jig task ship`.

## Rationale

A person works on this Mac. Every session ran every test, several at once, so the tests took longer than the code and
the Mac stopped answering (owner, 2026-12-25). Most of that load was starts, not work: git takes about 10 ms of CPU each
time, and `cmd/reel` alone started it 14,000 times. Until 2026-12-30 `scripts/in-turn` let one check of the whole Mac through at a time;
the owner took that off, as with several sessions a task stood in the queue longer than it was tested. The price: checks
share the cores and the memory, so each may take longer. What still leaves the person room is at most 4 processes of Go
for each check, its share of the cores and the low priority. Only Claude Code has the hook that holds to this rule. Rejected: `go env -w` (a person's own setting), a profile for
the heavy tests (every plain `jig verify` would run them), `hooks.ready` and `hooks.ship` (Reel would open no pull request
for a team's file), and a lock inside the tests (their time limit would run while they wait).

Measured 2026-12-31 on 10 cores (a change of `claude-code` and `handlers/runs`; each checkout starts `jig verify` and
`make mac` at once; two series):

| | Checks as they fell | Turns in a checkout, a share, one run of a changed package |
|---|---|---|
| four checkouts, all done | 639 and 642 s | 469 and 573 s |
| of their 16 checks green | 1: `claude-code` hit Go's limit of 600 s | 14 |
| `git status` meanwhile, median | 160 ms | 45 ms |
| one checkout | 171-182 s, 2 of 6 green | 189 and 204 s, 4 of 4 green |

A lone checkout pays some 20 s for it. Turns alone took four checkouts 750 s, 7 of 8 green. A constant `GOMAXPROCS=4`
slowed a lone one from 280 to 375 s, hence a share by the number of running checks; it is taken at the start, so one that
began alone keeps all cores. Two tests of `claude-code` still fail on time beside others. A change of
`cmd/reel` alone runs that package whole in a lone checkout in 140 s, once for both checks (182 s in all); beside others it
was not measured. By the records of that day, copying worktrees, repeated merges and memory were not the main cause. The
runs before took nothing from Go's cache; those after could, within one series.

One line fixed in one test ran all of `make mac` again, and waited for the turn each time: more than 20 minutes for an
edit of a couple (2026-12-30), so the changed tests are enough after a pass. The price, accepted by the owner,
2026-12-30: a break in tests that Linux skips, and that were not among the changed ones, is found only by the next
`make mac`.

Until 2026-12-30 `make mac` ran all of `MAC` whole for every change, though CI runs most of those tests on each pull
request. `cmd/reel` has 132 tests of which Linux skips 20; whole it ran over 600 s beside other sessions, the 19 that
Linux does not build in 153 s (2026-12-30). The owner decided to run what the change reaches and CI cannot check. The
price: a break in a heavy test that Linux also has is found by CI, not before the ship. The ordinary tests of
`cmd/reel` no longer meet, on any Mac or in CI with the Mac's wiring, an edit of a package that only the Mac build has,
until `make stable`, which runs `make mac ALL=1`. After a pass, the other tests of a heavy package that use a changed
helper are left to CI.

Release 0.4.0 (2027-01-01) could not be built by `make stable`: the variable `ALL`, which `make` passes down, reached a
test, and only that command shows it. So a release is tried the same way before it is shipped.

The same code was tested up to four times: by its author after each edit, by `jig verify`, by `make mac` and by CI. A
change in `domain/notices` ran 7 packages in 3 min 05 s, `domain/lead` alone 155 s. So `jig verify` here leaves the
packages that depend on the change to CI. The price, accepted by the owner, 2026-12-30: a break in a package that
depends on the changed one is found 5-8 minutes later, by CI, and does not reach `main`.
