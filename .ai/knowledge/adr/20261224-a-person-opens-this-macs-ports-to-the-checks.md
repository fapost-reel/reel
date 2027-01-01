---
id: adr-20261224-a-person-opens-this-macs-ports-to-the-checks
type: adr
status: accepted
date: 2026-12-24
domains: []
paths:
  - "adapters/sandbox/**"
  - "adapters/runtime/claude-code/**"
  - "domain/verify/**"
  - "domain/nodes/**"
  - "domain/lead/**"
  - "domain/workspace/**"
summary: A person's setting of each project, closed by default, opens this Mac's ports but Reel's to its checks, one attempt at a time; what the sandbox refuses is left to CI at the levels Pull request and Merge, by name, and a person is asked before the merge.
reviewed_at: 2027-01-01
---
# A person opens this Mac's ports to a project's checks, and what the sandbox refuses is left to CI

## Context

The checks of a verification ran without a port, and a refusal of the sandbox was `blocked`. A project whose tests open a port, Reel
itself among them, stopped at each task for a person who could mend nothing. The code that asks for the port is what an agent has
just written, so opening it is a right of the machine's owner. The owner asked for a setting of each project: a critical one keeps
its checks closed and waits longer for CI, any other opens its machine to them.

## Decision

- **`check_access` is a person's setting of one project, `closed` by default**, kept in Reel's database and in its journal. The repository
  cannot ask for it: a task could then open the machine to itself. It is read at the start of each attempt, and the document says with
  what access the checks ran.
- **Open gives the checks of the profiles and the risk tests this machine's ports, and nothing else.** The internet, the home folder and
  Docker's socket stay closed. The agent, git and the project's scripts of `hooks.*` get no port in either setting.
- **Reel's own ports stay closed**: the page's, Reverb's and those of all proxies, through which another attempt's hosts are reached. While
  they are not all known, the checks run closed and the document says so. 32 ports for proxies are taken before the first open check
  starts, since a profile cannot be changed afterwards; a proxy beyond them waits for the open checks to end.
- **Open checks run one at a time on the machine**: all share one loopback, and two that take one port would fail each other. The wait is
  not counted in the 30 minutes.
- **What the sandbox refused is left to CI where somebody waits for CI**, at the levels Pull request and Merge: `left to CI (…)`, and
  `left_to_ci` in the front matter. The verdict stays what the other checks gave, `none` when nothing passed. At the levels Commit and
  Branch it is `blocked` as before, and a level lowered after the verification has the person asked before anything is sent.
- **Nothing that was left is merged unasked.** A green CI does not say that it ran that check, so its names stand in the document, the
  journal, the pull request and the question to the person, who answers for an autopilot run too. Since 2027-01-01 one without stops is merged
  with a record instead (adr-20270101-without-stops-reel-merges-what-it-could-not-check-and-writes-it-down).
- **`go test` is judged by package**, so that a fault in one does not hide behind a refusal in another. A package that was refused may
  hold real faults, and the line says so. A script is judged by check
  (adr-20261231-a-refusal-and-an-authors-word-excuse-only-the-red-they-are-of).
- **`blocked` stays** for a port that somebody else holds and for a check that was refused and then hung: CI would tell a person less
  than a look does. A risk test that was refused is "not proved".
- **`~/go/pkg/sumdb/sum.golang.org/latest` can be read beside Go's module cache, by every node.** Without it `go` refuses a newer toolchain.
  It holds one public tree head.
- A run begun before this goes on as it did (the stage's mark `Access`).

It extends adr-20261224-reel-runs-the-projects-checks-itself, which left this to the owner, and
adr-20261224-reel-sees-a-risk-test-fail-without-the-change, where such a refusal was always `blocked`.

## Alternatives

- One setting of the whole machine — rejected by the owner: projects differ in what they risk.
- A key in the project's `.ai/config.yaml` — rejected: the repository would grant itself the right.
- Opening the ports a project names — rejected: tests take free ports, whose numbers nobody knows.
- Leaving a refused check to CI and merging when CI is green — rejected: Reel's own CI is Linux and never runs the tests of the sandbox.
- Running open checks side by side — rejected: a port taken by a neighbour looks like a fault of the change.
- A profile that allows the loopback after `(deny network*)` and then denies single ports — rejected: some of the denied ports stayed
  open, always the same ones, and nobody knows why. The profile denies everything but the loopback in one rule
  (feature-seatbelt-sandbox).

## Consequences

- With Open, the code of a task reads and changes whatever listens on this Mac without a password, such as a local database, and through a
  local service with a way out it may reach the internet. The setting says so beside itself.
- A second Reel on this Mac is not closed: its ports are not this one's to know.
- A test that listens on every address answers in the local network: Seatbelt has no rule that lets a node listen and forbids that.
- The checks of a second open project wait, up to 30 minutes for each one before them.
- A refusal is known by what a check prints. A test that prints such words when it fails is left to CI; the person is asked before the merge.
- Reel's own tests of the sandbox cannot run inside a sandbox and never run in a run of Reel. `make mac` runs them
  (convention-continuous-integration).
- The scripts of `hooks.*` that need a port are still blocked (adr-20261224-the-projects-scripts-guard-three-gates).
- Docker's socket stays closed. From an allowed container Reel's ports may be reachable, `check_access` does not apply there,
  and a refusal there is not left to CI but waits for a person (adr-20261225-checks-run-in-the-container-a-person-allowed).
