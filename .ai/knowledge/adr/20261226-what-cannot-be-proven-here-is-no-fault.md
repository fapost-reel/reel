---
id: adr-20261226-what-cannot-be-proven-here-is-no-fault
type: adr
status: proposed
date: 2026-12-26
domains: []
paths:
  - "domain/artifacts/**"
  - "domain/nodes/**"
  - "domain/verify/**"
  - "domain/process/**"
summary: A verification may say unproven, which waits for a person and spends no repair; failed has to name a fault with its proof or it is refused; nothing unproven is sent.
---
# What cannot be proven here is no fault of the change, and a failure names its fault

## Context

Two runs stopped on 2026-12-26 with `failed` and nothing to repair. In one a new test needed a port that this Mac does not give the
checks; in the other a criterion could not be shown here at all. The form of a verification told the agent to write `failed` for "a criterion you
could not check", so a repair was spent and the person read "the author says there is nothing to repair".

## Decision

- **A verification has a third result, `unproven`**: nothing is broken, but a criterion cannot be proven here. The run waits for a person at
  once, in every mode, and spends no repair. It has not passed: it is not sent, not merged and not `ready`, by whomever.
- **A result has to be borne out**, or it is refused and the next attempt is told why. `failed` names a failed check or a broken criterion with its proof,
  `unproven` what is not proven and why, and `passed` leaves no criterion open and names no fault. Where Reel's own checks were red, its document needs no word of an agent.
- **Doubt counts as broken.** `unproven` beside a fault is read as `failed` and repaired, and no word of an agent lifts a red check of Reel's.
- **A verification refused until no attempt is left waits for a person without stops too**, since nobody showed a fault and a closed run cannot go on.
- **Reel says what the person can do, not the agent.** It names the project's setting of the ports only where one of its own checks was seen to be refused a port of this
  Mac and opening it would help: not for the internet, a folder or a socket that is a file, not in a container, and not where the
  ports are open already. A stop at the levels Commit and Branch, where such a refusal is `blocked`, names it as well.
- **A person accepts or withdraws a criterion in a conversation about the step** (adr-20261225-a-person-talks-about-a-step-and-the-stage-runs-again):
  the verification runs again and follows it.
- A run begun before goes on as it did: the mark is the stage's own, `Grounds`.

It replaces, for a verification that is unproven or refused so and for it alone, of adr-20261222-a-project-autopilot-has-two-modes and
adr-20261222-reel-ships-the-work-itself, that without stops a run is closed. The rest of both stands, "A verification that did not pass is
never sent" among it. It narrows adr-20261224-a-person-opens-this-macs-ports-to-the-checks: a check left to CI still lets a run reach its pull request, but not
where a criterion has no other proof than that check. Such a run stops before anything is sent. It extends
adr-20261226-a-check-red-without-the-change-is-for-a-person. The question of adr-20261226-work-reel-did-not-check-waits-for-a-person is another
one: there the verification passed on the agent's proof and a person is asked before the merge; here nothing proves the criterion.

## Alternatives

- A button that sends unproven work with a mark on it — not built: the owner rejected sending such work in
  adr-20261222-reel-ships-the-work-itself. Only they may take that back.
- Telling "not proven" from the text of a `failed` — rejected: doubt would become a wait where it has to be a repair.
- Letting the agent name the setting — rejected: it does not know the access and would name one that does not help.
- A new kind of stop — rejected: the ways on are those of a verification that did not pass.

## Consequences

- Such a stop counts as a failure of the autopilot, as every stop at a verification does.
- An agent may call a fault unproven. Then a person sees it, and nothing goes out.
- A project that wants its new tests of a port proven here opens the ports, or reads a stop for each such task.
- A refusal that names neither listening nor an address of this Mac, as Python's and PHP's may, gives no advice about the ports.
- An older build reads `unproven` as no failure, so a migration keeps it from the records.
