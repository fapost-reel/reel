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
  - ".ai/profiles/interface/**"
summary: What CI runs on Linux and what a short check of an edit runs by .ai/verify/go.map, why macOS-only code is verified on a developer's Mac before a merge, and why a new check goes into a profile and into the workflow.
reviewed_at: 2027-01-02
---
# Continuous integration

## Practice

- The job `checks` of `.github/workflows/checks.yml` runs on Linux for every pull request and every push to
  `main`: `go vet ./...` and `go test ./...`, and for the interface `npm run types`, `npm run test` and
  `npm run build`, each a step of its own that runs though an earlier check failed. It calls neither Jig nor a
  profile.
  Its `go test` also holds `docs/` to the code, against the first parent of the merge commit
  (convention-documentation-follows-the-code).
- `.github/workflows/docs.yml` builds the site and checks its links when `docs/` changed. It is no profile and no part of
  `checks`: an outage of npm or Mintlify must not hold every pull request and the release.
- **A new check goes into a profile of `.ai/profiles` and also as a step of the workflow**, so a developer and CI
  run the same checks; on a Mac they are narrowed to the change. `internal/verifymap/ci_test.go` refuses a check
  of a profile that has no step, and a step it does not name.
- The interface's profile has its own `lib.sh` beside `verify.sh`, so it works without Jig. It keeps to the
  protocol by which `jig verify` and Reel call a profile: the `JIG_VERIFY_*` variables, a line per check and the
  exit status.
- The job `release` of the same file runs after `checks` on a push to `main` and tags the merge that raised `VERSION`. It and `publish` alone may write to
  the repository. What it decides is `reel-build tag`; `cmd/reel-build/workflow_test.go` holds the permissions of every workflow.
- After it, for the release whose tag it sent or whose commit it ran on, `program` builds and tries the program on a Mac, and `publish` puts it on GitHub only where the
  variable `REEL_TRIAL_RELEASES` of the repository is `on` (adr-20270102-a-trial-program-is-built-with-each-release-and-published-by-a-switch).
- Code that builds or runs only on macOS lives in files named `*_darwin.go` and `*_darwin_test.go`, so the
  Linux run skips it.
- **A change that needs tests of a Mac is shipped only after `make mac` passed on it, on a Mac**, or passed before an edit of
  test files alone that `scripts/mac-passed tests` then passed on (convention-checks-on-this-mac). CI does not check this: a green Linux run says
  nothing about the sandbox. The pull request says so and names the macOS version. Claude Code has a hook that
  refuses `jig task ship` without it; Codex, a terminal and Reel do not.
- **In a run of Reel these tests do not run:** a sandbox does not start in another. Where the change is inside one of
  their packages, the checks name them as left to CI and the person asked before the merge runs `make mac`. Without stops
  nobody is asked: the record of the merge names the tests built for macOS alone, and whoever reads it runs them. A change that
  reaches them through other packages is not named: `make stable` runs `make mac ALL=1` on the build before it
  may be switched to, and `make next` does not.
- `.github/workflows/darwin.yml` runs the tests on GitHub's macOS and is started by hand only, and rehearses `program`, keeping nothing. Run it on the
  branch of a change to `scripts/pack-program` or to what a build needs: otherwise the next release is the first to try it.
- **`jig verify --files`, and `jig verify` under `verify.full_run: ci`, run what `.ai/verify/go.map` gives:** the
  tests of the changed package, and of nothing that depends on it. A file whose own rule names a package runs that one,
  as those of `.github/workflows/**` and the `Makefile` name `cmd/reel-build`. `go vet` still reads everything
  (`checks.static.narrowed` in `.ai/profiles/reel-go`), so a caller the change broke is named at once. The map is for macOS:
  on Linux `go vet` stops at the packages that build only there. CI runs every package and reads no map
  (convention-checks-on-this-mac); `internal/verifymap/ci_test.go` holds the workflow to that.
- **Of the interface the same short checks run the tests its changed files reach**, as `vitest related` finds them, and the types and the build
  whole, since neither can be narrowed. `.ai/profiles/interface/verify.sh` chooses. vitest does not follow an import with `?raw`: a JSON is
  looked for by its name in the tests, so a test names the fixture it reads. A manifest, a config, a deleted file or a file of an unknown kind
  leaves the full set to CI, and so does a change no test reaches: it is never told as passed. Checked by `internal/verifymap/interface_test.go`.
- `internal/verifymap/map_test.go` holds the map to the packages of the tree and is in every rule: after a new, moved or
  removed package the short check fails and prints the line to write.
- The map ends with a rule for any other file: one with no rule makes Jig leave every test of the change to CI. Documents
  no test reads have `-`, so a change of them alone passes without a check.
- Each path of the map ends in `/`, or Jig adds every package that depends on it. After an upgrade of Jig, look at the
  package list of `jig verify --files domain/lead/lead.go`: a Jig that reads the path otherwise makes short checks slow
  again, never weaker. The setting that would say "take the filter as it is" is Jig's to add.

## Example

A Seatbelt test calls `sandbox-exec`: it goes into `adapters/sandbox/seatbelt/run_darwin_test.go`. CI on its pull
request is green without running it, so the author runs `make mac` and writes that into the pull request.

## Rationale

- CI called `jig verify` until the project began to move from Jig to Reel: `.ai/scripts` goes when Reel takes
  over, and Reel has no command that runs the profiles. Rejected: calling a profile's `verify.sh` from CI, as a
  step for each command shows which one failed. The price: a check is written twice, and only the test holds the
  two together.
- `cmd/reel` imports everything and runs the whole program, so with all importers each edit of the core waited for it
  (about two minutes of one test package). With the direct importers alone a change in `domain/notices` still ran 7
  packages in 3 min 05 s, and CI ran them all again. The price of the map: a break that only a package which depends on
  the edited one would show is found by CI, or by `make mac`, not by the edit.
- GitHub's macOS machines can keep a pull request waiting, while Reel is developed on Macs anyway. The price: outside
  Claude Code nothing but this rule stops a change whose macOS tests nobody ran. A Mac of our own as a GitHub runner is not the
  way out: the repository is open, and a pull request from a fork could run its code on that Mac.
- `main` is protected and takes no change whose `checks` did not pass. They may have passed on a branch behind `main`: it is not
  asked to be up to date, since each merge would then send every other open pull request back to its checks. Nor does the
  protection know of `make mac`. So merge through `jig task ship`, not by hand.
- The file name is a build constraint, not a second platform: Reel still targets macOS only (`RULES.md`).
