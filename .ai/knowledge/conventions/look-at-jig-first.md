---
id: convention-look-at-jig-first
type: convention
status: active
domains: []
paths:
  - "**"
summary: Before a task and before a question to the owner, check how Jig solves the same thing, and say what Reel takes over or does differently.
---
# Before designing something, look at how Jig does it

## Practice

- At the start of every task, and before asking the owner to choose how Reel should behave, look at how Jig solves the
  same thing: its skills (`.claude/skills/jig-*`), its settings (`jig config keys`) and its scripts (`.ai/scripts/lib`).
- Say in the analysis or the design what Jig does there, and what Reel takes over or does differently, and why.
- Offer the owner Jig's solution as one of the choices when a question remains. Where Jig has none, say so.
- Take over the idea and what practice taught, not the code (adr-20261221-reel-is-a-separate-successor-of-jig).

## Example

"May a pull request go out in the person's name without a question?" Jig answers it once, with a personal setting of how
far the agent takes a finished task (`agent.git`: none, commit, push, pr, merge), and asks nothing at each task.

## Rationale

Jig has been used on real projects, and its rules are what that use taught. A question asked without looking there costs the
owner time and may miss a better answer. Stated by the owner, 2026-12-22.
