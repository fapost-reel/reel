---
id: adr-20261226-ci-tags-the-merge-that-raised-the-version
type: adr
status: accepted
date: 2026-12-26
domains: []
paths:
  - ".github/workflows/**"
  - "cmd/reel-build/**"
  - VERSION
  - CHANGELOG.md
summary: "CI, not a person, tags a release: the merge that raised VERSION, once its checks passed; what then still holds that a person decides."
---
# CI tags the merge that raised the version

## Context

adr-20261226-stable-takes-only-a-release says how a release comes to be: "**A person tags.** `make release` checks all of it … No CI and
no agent tags." It rejected "CI tags a raised number … for now: Jig's autopilot may merge a minor raise, and a release would go out without
a person." On 2026-12-26, asked to run `make release` for 0.1.0, the owner refused and pointed at Jig, where CI sets the tag (its ADR-0034).

## Decision

**This replaces that one paragraph, "A person tags", and that one rejected alternative.** The rest of
adr-20261226-stable-takes-only-a-release stands: what a release is, where its number and notes stand, and what stable takes.

- **The person's decision is the merge of the pull request that raises `VERSION`.** The tag follows from it, and nobody types one.
  `make release` is gone.
- **The job `release` of `checks.yml` tags**, after the job `checks` passed, on a push to `main` only. It alone may write to the repository
  (with `publish`, since adr-20270102-a-trial-program-is-built-with-each-release-and-published-by-a-switch). It
  calls `reel-build tag`, which decides and is tested, and which refuses to run outside GitHub Actions.
- **The tag stands on the merge that raised `VERSION` to its number**, found on `main`'s first-parent line, not on the tip: the notes do not tell what was
  merged later. Jig tags the tip. The tag carries the notes of that number.
- **Only where `checks` passed on exactly that commit.** For the pushed commit this run says so; for an earlier one GitHub is asked. A check that still
  runs leaves the tag to its own run. One that failed, or is not there, turns the job red.
- **A missed tag is made good by the next push**, since every push looks for a number without a tag.
- **Refused, red and with the reason:** a number that is not X.Y.Z, one lower than the highest release, one without a section in `CHANGELOG.md`.
- **A tag that is on origin is never moved or deleted**, and nothing is pushed with force.

What holds that a person decides, now that no number is typed:

- Reel merges no raise without a person's yes (adr-20261223-a-raised-version-waits-for-a-person).
- Jig holds a raise only where `release.merge` is `human`. That is a setting of one clone, and the owner's has it.

What does not hold it:

- In another contributor's clone Jig's default is `release.merge: agent`: its autopilot may merge a minor raise by itself, and CI then tags it.
- `main` takes pull requests only (adr-20261222-reel-is-developed-with-jig-until-it-develops-itself), but whoever may write to the repository, a person or
  an agent with their access, can merge a raise once its checks passed, and could send a tag as well.
- The job checks neither who merged nor whether there was a pull request.

## Alternatives

- `make release` at a terminal, as before — rejected by the owner, who said that CI is to tag, as in Jig. Jig's own reason, in its ADR-0034: a tag
  by hand is the discipline the framework exists to remove, and a version and its tag could disagree.
- Both ways side by side — rejected: two places that decide the same.
- A tag on the tip, as in Jig — rejected: it releases what the notes do not tell.
- A workflow of its own, started when `checks` ends — rejected, as in Jig: `needs` gives the same guarantee without asking for the outcome.
- A question in CI before the tag, by an environment with a reviewer — not taken: the merge is the decision.

## Consequences

- The merge of a raise cannot be taken back: the tag follows within one run of the checks. A fault is mended by the next number.
- A contributor whose agent merges with Jig sets `jig config set --local release.merge human`. Nothing checks that they did.
- Where two raises are merged close together and the higher one is tagged first, the lower one gets no tag and its run is red. Its notes
  stay in the change log.
- A raise whose check failed for good keeps the job red at each push until that check passes or the number is raised.
- GitHub is reported to refuse a tag sent with the job's token when the workflows of its commit are those of no branch's tip
  (github.com/orgs/community/discussions/151442). It can happen when a workflow was changed between the raise and a late tag. The job is then
  red and nothing is tagged: a person who may change workflows sends that one tag, or the number is raised.
- A tag sent with the job's token starts no other workflow.
- The name of the job `checks` is read by `make stable` and by `reel-build tag`.
