---
id: adr-20261224-decisions-on-knowledge-travel-as-the-teams-file-does
type: adr
status: accepted
date: 2026-12-24
domains: []
paths:
  - "domain/knowledge/**"
  - "domain/nodes/**"
  - "domain/lead/**"
  - "adapters/runtime/ship/**"
  - "adapters/store/**"
summary: A person's decisions on knowledge go out as one commit and one pull request, merged by Reel at the level Merge; what the person saw is compared again right before the merge.
---
# Decisions on knowledge travel as the team's file does

## Context

A proposal reaches no agent until a person accepts it and the main branch holds the decision: a stage reads the knowledge of its run's
base commit. In Jig an agent carries the decision out by a skill and a person merges it. In Reel the person decides on a page, so the
program has to write, send and merge it. A change of the team's file already travels that road. A decision edits a few lines of a
document's front matter, so an edit of the text below them made meanwhile merges with it silently: a text nobody saw would come into
force. Approved by the owner, 2026-12-24.

## Decision

- **A person's decisions on knowledge are sent by Reel**, as one commit, one branch and one pull request for each press, as far as the
  project's level, a merge included. The autopilot never sends one.
- **A decision names what was shown**: the bytes of the document and the hash of the file it links. It is compared with the default
  branch when it is sent and again right before Reel merges; another text sends or merges nothing. The second comparison holds for a
  change of the team's file too.
- **A set is judged whole.** One refusal, or a failure of the knowledge check that was not there before, refuses all of it, before the
  sending and before the merge.
- **Where no check runs in the repository it is merged all the same**, since the person saw all of it.
- **A document that a set has decided is decided again only when the person asks for that**, until its pull request is closed, its
  branch is gone or its text is another.
- **The team's rules hold when it is sent and again right before the merge.** With scripts in `hooks.*` no pull request is opened for a set.

It replaces, of adr-20261223-the-teams-settings-stand-in-jigs-file-and-a-persons-own-in-reel, the words "for a change of the team's
file alone, that a merge needs a check that passed": they hold for a set of decisions too. It extends, of
adr-20261224-the-projects-scripts-guard-three-gates, the cases in which the scripts hold the pull request back because no gate is
passed: a set of decisions is the third. The rest of both stands.

## Alternatives

- Writing into the person's working folder — rejected: an uncommitted decision reaches no agent and blocks a manual run.
- One branch that grows, as Jig's `knowledge/decisions` — rejected: Reel merges it itself, and a person may have changed it.
- A table and a road of their own — rejected: the restart, the levels and the merge would be written a second time.
- Keeping the decisions and working out the files anew — rejected: after a restart the commit would be another.
- Bringing a branch that fell behind up to date, as for a run — rejected: few repositories ask for it; it stays open with the reason.

## Consequences

- About a second lies between the last comparison and GitHub's answer. An edit that lands in it is not seen: GitHub cannot merge on
  the condition that the base is a given commit.
- A pull request that a person merges is not compared by Reel.
- A decision that waits in Jig's branch `knowledge/decisions` is not seen, and the document is offered again. The same verdict twice
  changes nothing; two different ones conflict.
- A closed pull request frees its documents when its head is the set's own commit. Where somebody added a commit, such as GitHub's
  "Update branch", they stay held until the branch is removed or the person asks to decide again.
- An older Reel would take a set for a change of the team's file, so none may be under way when going back to one.
