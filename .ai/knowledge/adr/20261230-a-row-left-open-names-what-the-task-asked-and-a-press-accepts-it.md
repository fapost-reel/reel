---
id: adr-20261230-a-row-left-open-names-what-the-task-asked-and-a-press-accepts-it
type: adr
status: accepted
date: 2026-12-30
domains: []
paths:
  - domain/artifacts/named.go
  - domain/artifacts/grounds.go
  - domain/nodes/criterion.go
  - domain/nodes/asked.go
  - domain/process/defaults/discuss.md
  - domain/process/defaults/forms/verification.md
  - domain/process/defaults/instructions/verify.md
  - domain/nodes/agreement.go
  - adapters/delivery/laravel/handlers/runs/discuss.go
  - adapters/delivery/laravel/resources/js/components/Agreement.vue
summary: A verification leaves open only what the task's documents named; a person accepts such a criterion by a press, which the next verification has to say back in their words.
reviewed_at: 2027-01-01
---
# A row left open names what the task asked, and a person accepts it by a press

## Context

adr-20261226-what-cannot-be-proven-here-is-no-fault asked for a row under `## Judged` for each criterion, risk, rule "or check". The first task Reel led to a pull
request by itself (run 01a2be71, 2026-12-28) stopped at its verification although every criterion was proven: the agent had added a row `unproven` for "the full set of
checks and `make mac`", which no document of the task asked for and which CI runs anyway. The person said in a conversation that this was enough for them. The next
verification passed and dropped the row, so the pull request never said what they had accepted. The page sent a person to "Discuss" for that, whose instruction did not know
what to do with it.

Jig calls "full set left to CI" no gap to fill, and has the agent gather the proof of each criterion. Reel keeps the first. It checks the second itself, since it leads a task with nobody beside it.

## Decision

- **A row `unproven` or `ci` is only of what the task's documents named**: a criterion or a risk of the brief, the specification, the plan or the design. Where the brief names no criterion that
  can be read, `The goal of the task` stands for it. Names are compared without marks, case and spaces, or by a label such as `AC-02`. An open row of anything else is refused, and the stage is told the
  names. What nobody named gets no row and goes under `## Not checked`, which the pull request may show. The other words are held to no name.
- **A person accepts a criterion by a press at the stop**, "Enough for me, I accept", one for each row `unproven`, with a reason they may leave out. The press is a decision `criterion` of the person and an artifact of answers.
  With the last row `unproven` accepted the verification runs again. A row `ci` has no press: the named check proves it. Decided with the owner, 2026-12-30.
- **The next verification has to say it back** as a row `accepted` in the person's exact words, or `broken` where it shows a fault; never `proven`, and never left out. So the words reach the pull
  request (adr-20261230-a-pull-request-carries-a-short-summary-and-the-proof-stays-in-reel).
- **A press is taken back only by the person, as they confirm an agreement about the verification.** The form lists the criteria they accepted, ticks beforehand those the text of the draft names
  by their words or their label, and takes back exactly what stays ticked when they press. The words decide nothing after that. A confirmation that names what was not accepted, or says nothing of what was, is
  refused and writes nothing. Each taking back is a decision of its own, and a later press stands again. Changed 2027-01-01: until then the words of the agreement alone decided.
- **What was taken back does not come back from an earlier report.** The next verification is told what the person took back, and a row `accepted` in the words of that press is refused. One in the words of the new
  agreement is taken: a criterion can be withdrawn that way.
- **A press is no agreement about a stage.** By itself it owes no run of a stage, so sending the change back after a press still goes through review. It is refused while a conversation or its draft holds the run.
- **Withdrawing a criterion stays in the conversation**, and the instruction of it says how to word both.
- **No tool of an agent accepts a criterion.**
- A run begun before is not held to names: the mark is the stage's own, `Named`.

It changes two sentences of adr-20261226-what-cannot-be-proven-here-is-no-fault, whose rest stands: a check has no row of its own unless it was run, and `accepted` comes from a press as well as from a
conversation. The button is not the one that decision and adr-20261222-reel-ships-the-work-itself reject: it sends nothing with a mark on it, but records the word of a person about one named criterion, and the work is sent
only after a verification that passed. It adds to adr-20261225-a-person-talks-about-a-step-and-the-stage-runs-again a second way to say one thing about one step.

## Alternatives

- Telling the agent in words alone to write no such row: rejected, it was told that a skipped check has not passed and drew its own conclusion.
- Dropping such a row in silence: rejected, Reel would rewrite an agent's report.
- One button that accepts everything open: rejected, a person has to see what they accept.
- Going by the words of the agreement alone: tried first and replaced. It took back in the person's name what they said to keep, and missed a taking back in other words.
- Any conversation after a press takes it back: rejected in review, since the page itself sends a person there to withdraw another criterion, and the first acceptance was lost.
- Accepting the words in any form: rejected, the agent would retell the person.

## Consequences

- The ticks set beforehand can be wrong both ways, as they come from words: "AC-01 stays accepted" ticks AC-01, and a taking back in other words ticks nothing. The person sees them before the press and corrects them.
- What an agreement says and what is ticked may contradict each other. The ticks hold: a criterion that is kept still has to be said back as accepted.
- What was asked for only in a conversation, or named as a risk only in the report of a change, cannot be left `unproven`: it goes under `## Not checked`.
- The comparison is of words. A criterion told anew without its label is refused, and that costs an attempt.
- An older build knows neither the press nor the names and could send the work without the person's word, so the empty migration `0036_criterion` keeps it from the records.
