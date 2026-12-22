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
summary: What CI runs on Linux and on macOS, where darwin-only code goes, and why a new check belongs to a Jig profile.
reviewed_at: 2026-12-22
---
# Continuous integration

## Practice

- `.github/workflows/checks.yml` runs `.ai/scripts/jig verify` on Linux for every pull request and every
  push to `main`. A new check goes into a Jig profile, not into the workflow, so a developer and CI always
  run the same set.
- Code that builds or runs only on macOS lives in files named `*_darwin.go` and `*_darwin_test.go`, so the
  Linux run skips it. `.github/workflows/darwin.yml` runs it on macOS when a pull request touches such a
  file or a darwin-only adapter directory, or when a person starts it by hand.
- A new darwin-only directory is added to the `paths` of `darwin.yml` in the change that creates it.

## Example

A Seatbelt test calls `sandbox-exec`: it goes into `adapters/sandbox/seatbelt/run_darwin_test.go`. Its pull
request gets both workflows; one that changes only a plain package gets `checks` alone.

## Rationale

- The repository is private on the free plan, and a macOS minute counts as ten.
- `main` cannot be protected on that plan, so nothing but the wait in `jig task ship` keeps a red change out
  of it: merge through that command, not by hand.
- The file name is a build constraint, not a second platform: Reel still targets macOS only (`RULES.md`).
