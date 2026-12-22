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
summary: What CI runs on Linux, why macOS-only code is verified on a developer's Mac before a merge, and why a new check belongs to a Jig profile.
reviewed_at: 2026-12-22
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
  a green Linux run says nothing about the sandbox.
- `.github/workflows/darwin.yml` runs the tests on GitHub's macOS and is started by hand only.

## Example

A Seatbelt test calls `sandbox-exec`: it goes into `adapters/sandbox/seatbelt/run_darwin_test.go`. CI on its pull
request is green without running it, so the author runs `jig verify` on a Mac and writes that into the pull request.

## Rationale

- The repository is private on the free plan, and a macOS minute counts as ten. GitHub's macOS machines can also keep
  a pull request waiting, while Reel is developed on Macs anyway. The price: nothing but this rule stops a change whose
  macOS tests nobody ran. A Mac of our own as a GitHub runner would bring the automatic check back.
- `main` cannot be protected on that plan, so nothing but the wait in `jig task ship` keeps a red change out
  of it: merge through that command, not by hand.
- The file name is a build constraint, not a second platform: Reel still targets macOS only (`RULES.md`).
