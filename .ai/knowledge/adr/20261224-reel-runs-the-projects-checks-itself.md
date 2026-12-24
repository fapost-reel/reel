---
id: adr-20261224-reel-runs-the-projects-checks-itself
type: adr
status: accepted
date: 2026-12-24
domains: []
paths:
  - "domain/verify/**"
  - "adapters/runtime/claude-code/**"
  - "domain/nodes/**"
  - "adapters/tasks/jig/**"
  - "domain/process/**"
reviewed_at: 2026-12-24
summary: "Reel runs the project's checks in the stage's sandbox before the agent of a verification, repairs a red one within the limit of review, waits for a person at a blocked one, and closes in Jig what it merged: T0, T1, and T2 and T3 with the receipt their class asks for."
---
# Reel runs the project's checks itself, repairs a red one and closes the task after the merge

## Context

The agent of the verification ran the checks and its word was the result. A red check stopped or closed the run, and a merged
task stayed open in Jig's files. In Jig a script runs the checks, a red one is repaired by the agent within the limit of two,
and the agent closes the task. In Reel a program leads the route, so the program does all three.

## Decision

- **The checks run inside the attempt that writes the verification, before its agent.** They are Jig's profiles, its map and
  `verify.full_run`. The mark of the attempt covers a cancel, a lost daemon and the processes left. An attempt that is lost
  has an unknown outcome and is never green.
- **They run in the sandbox of the stage, with its environment, without network and without the token**, but for this
  machine's ports where a person opened them (adr-20261224-a-person-opens-this-macs-ports-to-the-checks), one after another, and
  every process is stopped before the next one and before the agent. 30 minutes bound them all.
- **The exit code is believed for these commands alone.** Of an agent it still proves nothing.
- **The document is Reel's.** Its front matter says `result` and `checks`. The agent runs only after checks that did not fail, and its
  "passed" never overrides them.
- **Three things are told apart.** `failed` is the change's to mend. `blocked` is a check that the sandbox, the closed network or
  the set-up refused: no repair mends that, so the run waits for a person in every mode. A check that was killed or ran out
  of time judges nothing, and the attempt is repeated.
- **Files that the checks change fail them.** What is sent is what was checked, so the change has to hold what they write. A tree
  that differs from the change before the checks, as after an attempt that was broken off, is `blocked`: a person looks.
- **A change of documents that no check reads runs none**, and the plan of the checks is told before them
  (adr-20261224-a-change-of-documents-no-check-reads-passes).
- **What one check leaves in the state directory is gone before the next**, but for Go's build cache. No result of a test is taken
  from that cache (`GOFLAGS=-count=1`); a compiled package that a script planted there would be.
- **Jig's `go`, `node`, `php` and `shell` run without a script of the project's, and layers (`extends`) are resolved as Jig does**, so
  `laravel` runs php's tests through artisan. A stack or a layer that cannot work runs nothing.
- **A check installs nothing.** Packages the project names and the tree has not, `node_modules` or a tool of `vendor/bin`, block the
  check with the reason, where Jig skips it or lets it fail: a repair cannot bring them; a run takes them from
  the project's folder when it starts (adr-20261224-a-runs-tree-takes-what-the-profiles-name). So does the
  package manager of a declared script of node that the sandbox does not see. `composer`, `shellcheck` and a tool the project does
  not name are a skip when they are missing, as in Jig; where all of `vendor` or a package the project asks for is missing, nobody
  knows which tools come with it, and each check of a tool that is not there blocks.
- **The commands of `node`, `php` and `shell` have an empty home folder** in the state directory. The person's is closed, and pnpm, yarn and
  composer break on that or make every red test look refused.
- **Where nothing passed and Reel does not know a profile, the document says `checks: none`**, never `passed`. The run goes on, and the
  last gate asks the records as after checks that passed.
- **The list of profiles and `verify.full_run` are the base commit's; profiles, maps and scripts are the tree's**, since a task may
  mend the checks. The document names a change of them.
- **A verification that did not pass is repaired as a P0 or a P1 is**: the same count, the same limit of two, the same sign when the
  same checks are red again. After that the run waits for a person in every mode. It still counts as a failed run.
- **After a proven merge of an autopilot run Reel closes the task** with the knowledge decision, in one write under Jig's
  revision, and prunes the queue. A T4 is closed by the records of its route
  (adr-20261224-the-gate-of-a-critical-task-holds-three-texts). It stays open without them, and the journal says why. So does a T2 or a T3 filed with `route_evidence: required`, as every new one is, whose receipt does not name the review of
  its class, but for a hotfix of T2, whose route has no review, a T3 without a yes to its `design.md` as it is, and any task with a P0 or a P1 open or fixed in its `findings`. Until 2026-12-24 Reel wrote no receipt, and
  every such T2 and T3 stayed open (feature-reel-run).
- A run begun before this goes on as it did, and so does a project whose only profile is `generic`. The profiles beyond `go`, the layers and
  `none` have a mark of the stage of their own, `Stacks`.

It replaces, in adr-20261222-reel-ships-the-work-itself, that a run without stops is closed when its verification did not pass,
where Reel ran the checks.

## Alternatives

- A stage of its own with the runtime `reel` — rejected: that runtime has no process to find after a restart.
- Running the checks outside the sandbox, as Jig does — rejected: they are the code an agent has just written.
- Taking a check the sandbox refused for a failed one — rejected: an agent would "repair" it by skipping the test.
- Taking it for "not checked" and going on — left to the owner then. Since adr-20261224-a-person-opens-this-macs-ports-to-the-checks
  it is left to CI, where somebody waits for CI, and a person is asked before the merge.
- Refusing a project with a profile Reel cannot run yet — rejected: the document names it, and its checks are the agent's
  as before.
- Writing a receipt of review to close T2 — rejected: it would claim a review Jig did not see. Since 2026-12-24 Reel writes
  the receipt of the review its own route ran (feature-reel-run), and of nothing else.

## Consequences

- A Go project finds its modules in the home folder's cache, which a node reads. One whose tests open a port needs Open, or its check is
  left to CI or blocked (adr-20261224-a-person-opens-this-macs-ports-to-the-checks).
- A repeated verification runs the checks again, unless only documents none of them reads differ from a green run Reel saw
  (adr-20261224-a-green-result-is-carried-over-documents, which changes what stood here: nothing green was reused).
- A project on node or php whose packages are not installed in its folder waits for a person.
- A project's own `verify.sh` keeps the person's closed home folder: a red test of pnpm in it may be told as `blocked`.
- `.env` comes into an autopilot's tree only when `worktree.carry` names it, never by a profile, and then an agent can read it. Without it a Laravel test
  that needs the key of the application is `blocked`; a key for the tests in `phpunit.xml` mends that.
- `covers` of a profile hands a check over, but not in a change that edits it, and `requires` warns (adr-20261224-a-covered-check-runs-once).
