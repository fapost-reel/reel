---
id: convention-look-at-jig-first
type: convention
status: active
domains: []
paths:
  - "**"
summary: What Jig already does is ported with its sources, tests and defaults, not designed again; the owner is shown only the differences.
reviewed_at: 2027-01-01
---
# What Jig already does is ported, not designed again

## Practice

- At the start of every task, and before asking the owner to choose how Reel should behave, look at how Jig solves the
  same thing: its skills (`.claude/skills/jig-*`), its settings (`jig config keys`) and its scripts (`.ai/scripts/lib`).
- Say in the analysis or the design what Jig does there, and what Reel takes over or does differently, and why.
- Offer the owner Jig's solution as one of the choices when a question remains. Where Jig has none, say so.
- Take over the idea and what practice taught, not the code (adr-20261221-reel-is-a-separate-successor-of-jig).
- What Jig already does is ported, not designed: same behaviour, same names, same defaults. The task names the Jig
  sources and tests it ports, and Jig's test cases are carried over to Go. No code is copied into Reel; the tests run a whole copy
  of Jig, which is test data and in no build (feature-jigformat).
- A port differs from Jig only where the program now does what an agent did by a skill. The order, conditions and limits
  of a skill become code; its guidance on how to think and write stays in the stage's instruction.
- The owner is shown the differences from Jig, not the whole behaviour. With no differences there is no question.
- What Jig does not have is a task of its own, with its own design.

## Example

"May a pull request go out in the person's name without a question?" Jig answers it once, with a personal setting of how
far the agent takes a finished task (`agent.git`: none, commit, push, pr, merge), and asks nothing at each task.

## Rationale

Jig has been used on real projects, and its rules are what that use taught. A question asked without looking there costs the
owner time and may miss a better answer. Stated by the owner, 2026-12-22.

Looking was not enough: tasks described a goal, each agent designed its own answer, and the owner had to recall what Jig
does to judge it. So a task now names what it ports, and only the differences reach the owner. Reel stays independent and
never runs Jig: the program leads the flow, not an agent with a skill. Accepted by the owner, 2026-12-23.
