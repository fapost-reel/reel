---
id: convention-continuous-integration
type: convention
status: active
domains: []
paths:
  - ".github/workflows/**"
  - "**/*_darwin.go"
  - "**/*_darwin_test.go"
  - go.mod
  - "adapters/sandbox/**"
  - "adapters/secrets/**"
  - "adapters/trees/**"
  - ".ai/verify/**"
  - "internal/verifymap/**"
summary: What CI runs on Linux and what a short check of an edit runs by .ai/verify/go.map, why macOS-only code is verified on a developer's Mac before a merge, and why a new check belongs to a Jig profile.
reviewed_at: 2026-12-24
---
# Continuous integration

## Practice

- `.github/workflows/checks.yml` runs `.ai/scripts/jig verify` on Linux for every pull request and every
  push to `main`. A new check goes into a Jig profile, not into the workflow, so a developer and CI always
  run the same set.
- Code that builds or runs only on macOS lives in files named `*_darwin.go` and `*_darwin_test.go`, so the
  Linux run skips it.
- **A change that touches such a file, or code it uses, is merged only after a full `.ai/scripts/jig verify` on a
  Mac, on the code being merged.** The pull request says so and names the macOS version. CI does not check this:
  a green Linux run says nothing about the sandbox. Reel's own checks of such a change leave these tests to CI and name them, since a
  sandbox does not start in another: the person who is asked before the merge runs them.
- `.github/workflows/darwin.yml` runs the tests on GitHub's macOS and is started by hand only.
- **While working, `.ai/scripts/jig verify --files <files>` is quick on purpose.** `.ai/verify/go.map` gives it the
  package of the change and the direct importers that have tests, without `cmd/*` and the sandbox; an edit inside one of
  those runs that one. It proves the edit, not the task, and is for macOS: on Linux `go vet` stops at the packages that
  build only there.
- **Before a task is done, a full `.ai/scripts/jig verify`** runs every package, and so does CI. It reads no map.
- `internal/verifymap/map_test.go` holds the map to the imports and is in every rule: after a new, moved or removed
  package, or a new import, the short check fails and prints the line to write. A package whose tests read the files of
  another without importing it is named in `readers` there, by hand.
- Each path of the map ends in `/`, or Jig adds every package that depends on it. After an upgrade of Jig, look at the
  package list of `jig verify --files domain/lead/lead.go`: a Jig that reads the path otherwise makes short checks slow
  again, never weaker. The setting that would say "take the filter as it is" is Jig's to add.

## Example

A Seatbelt test calls `sandbox-exec`: it goes into `adapters/sandbox/seatbelt/run_darwin_test.go`. CI on its pull
request is green without running it, so the author runs `jig verify` on a Mac and writes that into the pull request.

## Rationale

- `cmd/reel` imports everything and runs the whole program, so with all importers each edit of the core waited for it
  (about two minutes of one test package, one `jig verify` at a time in a clone). The price of the map: a break that only
  `cmd/reel`, the sandbox or a package that depends on the edited one through others would show is found by the full run,
  not by the edit.
- The repository is private on the free plan, and a macOS minute counts as ten. GitHub's macOS machines can also keep
  a pull request waiting, while Reel is developed on Macs anyway. The price: nothing but this rule stops a change whose
  macOS tests nobody ran. A Mac of our own as a GitHub runner would bring the automatic check back.
- `main` cannot be protected on that plan, so nothing but the wait in `jig task ship` keeps a red change out
  of it: merge through that command, not by hand.
- The file name is a build constraint, not a second platform: Reel still targets macOS only (`RULES.md`).
