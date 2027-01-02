---
id: adr-20270102-the-site-describes-the-last-release
type: adr
status: accepted
date: 2027-01-02
domains: []
paths:
  - "docs/**"
  - VERSION
  - CHANGELOG.md
summary: The site is built from the branch docs-site, which a release moves to its tag; main is not what people have.
reviewed_at: 2027-01-02
---
# The site of the documentation describes the last release

## Context

`docs/` changes with the code, so `main` tells of buttons that no release has yet.

## Decision

- The site is built from the branch `docs-site`, not from `main`.
- The last step of a release moves that branch to the commit of the release's tag by a plain push, never a forced one:
  `git push origin "v0.6.0^{commit}:refs/heads/docs-site"`.
- For now the person, or the agent that leads the release, does it. CI does not.

## Alternatives

- Building from `main` — rejected: it tells of what people do not have.
- Versions in Mintlify — rejected: every page is copied for each one.
- A repository of its own for the documentation — rejected: a page could no longer change with its code.
- The job `release` moving the branch — not taken: it and `publish` alone may write to the repository, and the token of a job may not
  push commits that change workflows.

## Consequences

- A release that skips the step leaves the site at the release before; nothing checks it.
- A correction of a page waits for the next release.
- The site is set to build from `docs-site` in Mintlify by the owner; the branch is first made by such a push.
