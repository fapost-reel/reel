---
id: adr-20261226-a-specification-is-edited-by-an-agents-draft-and-a-persons-press
type: adr
status: accepted
date: 2026-12-26
domains: []
paths:
  - domain/lead/specedit.go
  - domain/nodes/specedit.go
  - domain/jigformat/specedit.go
  - adapters/delivery/acts/specedit.go
  - adapters/delivery/laravel/resources/js/components/SpecDraft.vue
  - adapters/delivery/laravel/resources/js/components/SentSpec.vue
summary: An agent's propose spec_edit is a draft of exact-once replacements Reel applies to spec.md and roadmap.md; the person sees it word for word and one press sends it as the fourth kind of change, refused whenever a file moved since the draft.
reviewed_at: 2026-12-26
---
# A specification is edited by an agent's draft and a person's press

## Context

The spec `reel` has the person lead a project by conversation: an idea is talked over with an agent before it is a task,
the agent "prepares edits of the spec", and sending them is the person's press (spec `reel`, "Leading a project by
conversation"). In Jig the agent writes `.ai/specs/<id>/` on a branch `spec/<id>` and `jig spec ship` sends it. In Reel
the agent writes no file: proposals (adr-20261226-an-agent-proposes-and-only-a-persons-press-carries-it-out) lay a step
ready, and Reel already sends a person's roadmap edits as a change of its own
(adr-20261226-roadmap-edits-travel-as-decisions-on-knowledge-do). Approved at the gate by the agent in an unattended
run, 2026-12-26; the owner has not yet seen the page.

## Decision

**The draft is a proposal**

- `propose` has the kind `spec_edit` (`nodes.ProposeSpec`): a specification on the default branch and exact-once
  replacements of `spec.md` and `roadmap.md` (`nodes.SpecEdit`: file, old, new). Reel applies them in order to the
  default branch's text (`Leader.DraftSpec`); each `old` occurs exactly once where it is applied, or nothing is
  proposed. The proposal keeps the result whole: each changed file as it was and as it is to be, and the commit it was
  computed on (`nodes.SpecDraft`). The `spec` tool with `text` gives the exact text.
- A newer draft of the same specification replaces the open one, whichever conversation made it; another
  specification's draft stays.
- Drafting reads the default branch (a fetch into Reel's own copy) before the actions' lock is taken, bounded as a
  reading of the forge is; it writes nothing but the proposal and its event.
- A draft keeps Jig's format and progress (`jigformat.SpecEditRefused`): `spec.md` keeps a title; an item that names a
  task or is checked stays as it was, and none gains a task or a check (those are roadmap sets'); the epic and shared
  issue lines stay; the wave plan gets no new problem. An item a roadmap set holds is not changed or removed. A secret,
  a file over 256 KB or more than 50 edits refuse it. Only a specification that is there is edited.

**What the person saw is the whole file**

- The page shows each file's change word for word. The row asks whether the default branch still holds each file as
  the draft found it (`SpecStanding`); a file that moved disables the press and says so.
- At the press `Leader.SendSpec` reads the default branch anew: a moved file refuses the draft (`SpecMovedError`), a
  draft whose files the branch holds already, or that an unmerged, unreleased set sends already, is refused too
  (`SpecSentError`). Reel settles such a draft `refused`. Any other refusal leaves it open. Dismissing a moved draft is
  settled `refused` by Reel, not as the person's decline.
- Reel never applies the agent's replacements again on moved text: the agent drafts anew.
- Right before Reel merges, every file has to be as the person saw it or as the set makes it, no item a roadmap set
  holds may be changed, the specification still Reel's to edit and the team's rules have to allow it.

**A set of spec edits is the fourth kind Reel sends**

- One commit of `spec.md`, `roadmap.md` or both of one specification that is there, one branch and one pull request
  per press, as far as the project's level (`nodes.SpecEdits`, journal word `spectext`). The same guards as a roadmap
  set: no open epic and no Jig edits waiting on `spec/<id>`, the team's rules, no pull request with scripts in
  `hooks.*`, one set of the kind under way per project, refused while another set of the same specification merged
  since it began. A spec send and a roadmap send of one project never interleave.
- The commit and the pull request hold no text of the specification and no words of the agent.
- The autopilot never sends one: only a person's press does.
- Tasks are filed from the merged items with the specs page's File, unchanged.

It amends adr-20261226-an-agent-proposes-and-only-a-persons-press-carries-it-out: a seventh kind in the closed list,
replaced per specification and not per run, task or project; a press that is no button of the run's page but the
sending of a set; a propose that reads the forge before it writes; and a proposal whose state passed that only the
press or the row can tell, since the records cannot read git. It amends
adr-20261226-roadmap-edits-travel-as-decisions-on-knowledge-do with a fourth kind beside the third, and keeps the items a
roadmap set holds from being changed by it. The rest of both stands.

## Alternatives

- The whole new file as the agent's input — rejected: a model retyping 46 KB would send its slips unseen.
- A unified diff as input — rejected: models get line numbers and context wrong, and a patch tool is one more thing kept.
- Re-applying the replacements onto a moved file — rejected: what is sent would not be what was shown.
- Comparing items, as roadmap sets do — rejected: free text has no items to hold; the whole file is what was read.
- A new specification from a draft — left for later (decided without the owner): the smallest new surface first.
- A second skill installed by attach — rejected for now: the one `reel` skill gains a section, attach and detach stay.
- A proposal kind that files tasks from items — rejected for now: the specs page files them with one press already.

## Consequences

- A roadmap set merged between the draft and the press makes a draft that touches `roadmap.md` stale; the page says so
  before the press, and the agent drafts again in one call.
- The count of what waits cannot read git: a moved draft counts until its row is shown, it is dismissed or pressed.
- Each open draft keeps both texts of its files in its record. Only the rows of open drafts on the waiting lists carry
  them to the browser; counts, tools and the decided list carry the specification, the commit and the paths.
- The new kind is a migration (`0019_spec_text`), so an older Reel refuses these records.
