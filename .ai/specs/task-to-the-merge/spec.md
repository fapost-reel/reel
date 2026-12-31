# A task goes to the merge

Summary: A person agrees with Reel once at the start of a task; then Reel leads it through the pull request, the checks, the review and the fixes to the merge, and calls the person only for a decision, with the exact reason and what to do.

Depth: normal — the stages, the sending, the reading of reviews and the closing after a merge are built; new are the way back into work after a pull request and one agreement in place of several stops.

## Idea

The request, 2026-12-31 (quoted, then translated):

> Ну мне нужно чтобы твоя работа была не только по спеке. Нужен полной проход. Создать пр, отдать на ревью, дождаться результатов. Рил должен следить за этим. Возможно есть смысл вынести весь процесс на отдельную страницу. […] Нужно думать как сделать это комфортнее

(I need your work to be more than following the specification. A full pass is needed: create the pull request, give it to review, wait for the results. Reel has to watch over it. It may make sense to give the whole process a page of its own. […] We need to think how to make this more comfortable.)

> мені треба саме флоу все удосконалити

(What I need is to improve the whole flow.)

## Goal and problem

- Who is worse off without this, and how: the person whose task Reel leads. After the pull request a run is "Completed", though the work is not. Remarks, a red CI and a conflict are carried back to the agent by hand, and before the pull request some stops give a wrong reason or no way out.
- What is true when the work is done: a task taken into Reel gets to the merge, and every time the person is called there is a decision to make, a true reason and a button or a command for it.

What a trial showed (`REEL-47-read-again-keeps-columns`, T1, build 0.3.0+4e117a8, pull request #201, 2026-12-31): 10 minutes of work, about $5.10 by Reel's estimate, the code written three times and verified four, and

- a red type check was reported as left to CI, since the output of the same profile held one refusal of the sandbox (`domain/verify/report.go`); the checks said "passed", and only the agent noticed;
- after a new verification the run stopped with the reason of the one before, "there is nothing to repair" (`domain/nodes/rounds.go`);
- packages that were not installed and a Node that was not allowed were found after two rounds of paid work;
- the stage that keeps the knowledge took globs of planned code out of four decisions the task did not touch, as its instruction says (`domain/process/defaults/instructions/consolidate.md`), and before sending these files could be neither left out nor sent back;
- nobody was asked for a review; CI went red on a test the change does not reach, and Reel said nothing of it to the person or to the agent;
- Reel saw that the person had merged the pull request, a commit of theirs on top included, but left the task open without a word, since it closes only the tasks of its autopilot (`domain/nodes/close.go`).

The person merged it without a review, so of the round after a pull request the trial showed only the red CI and the merge.

## Stress test

- Hidden assumptions — "this holds only if …": a round can start only if the branch on the forge still holds the commit Reel sent. After a rebase by somebody else it is the person's again.
- The main trade-off: less is asked, so more is sent under the person's name without a yes for each time. The agreement at the start says what, and two rounds in a row are the limit.
- The weakest point: the way of a remark back into work was never seen on a live review. After it, whether a red check has to do with the change is a judgement. A wrong "no" runs a check once more for nothing; a wrong "yes" has an agent mend somebody else's test.
- Failure modes — cause, what breaks, the signal that shows it:
  - a remark asks for something outside the task → the agent widens the change → files outside the task are marked, and the round waits for the person instead of being sent;
  - text of a stranger reads as an order → the agent follows it → only people who may write to the repository are read, as a quotation, in the same sandbox as before;
  - a colleague pushes while Reel works → the push is refused → Reel takes the branch as it is now and never forces;
  - the pull request is merged or closed during a round → the fixes have nowhere to go → the round ends and the person is told;
  - the reviewer and the agent disagree → the same remark comes back → after two rounds in a row the person decides.
- Other shapes considered, and why this one: see "Decisions".

## Scope and non-goals

- In scope: the way of one task from its brief to the merge: its stops, the agreement at the start, the round after the pull request, a page of the task and one call for an agent.
- Not doing: which model, instruction or route a stage works with (cards REEL-38 and REEL-46). Merging where the level of the project does not allow it.

## Decisions

All agreed on 2026-12-31.

- **The whole way is improved, and in this order**: stops that can be trusted, one agreement, the round after the pull request, one page and one call — rejected: starting from the page, because it would show reasons that are wrong today.
- **The agreement is the stop that is there already**, after the class is judged, made complete: the class with its reason, how far to go, who reviews, what happens to remarks. What this Mac lacks is said before any run — rejected: a new stop before the class, because judging it outside a run was rejected (adr-20261224-the-agent-judges-the-class-and-writes-the-criteria).
- **Reel reads the text of remarks and gives it to the agent**, only from people who may write to the repository, as a quotation and not as an order — rejected: the verdict alone, as today, because the person then carries the words by hand. An ADR has to change what `convention-core-ports` forbids `Reviews` to give.
- **Fixes go into the open pull request without a new yes, two rounds in a row at most**, as inside a run (adr-20261223-a-review-is-repaired-twice-before-a-person-is-asked) — rejected: a yes for each sending.
- **An answer to a colleague goes out under the person's name, so only after their yes**, one press for a round.
- **A red CI is sorted out first.** Where what failed has nothing to do with the change, Reel runs that check once more and says so; an agent is sent only to what the change broke — rejected: a round for every red, because the trial's own red was a test of another package.
- **A pull request made outside Reel is led only once a person takes it by a press** — rejected: taking all of them, because nobody agreed to it.
- **The merge closes the task of a run started by hand too**, by the yes of the agreement (2026-12-31, after the trial) — rejected: leaving it to the person, because Reel has no press for it and does not say that it waits. It changes adr-20261224-reel-runs-the-projects-checks-itself, which closes only the tasks of autopilot runs. Of a small fix, which has no such agreement, adr-20261226-a-small-fix-runs-in-a-tree-of-its-own-and-asks-one-yes stands.
- **Before sending, the change itself is seen**, files outside the task are marked, they can be left out, and the work can go back to the agent — rejected: names of files alone, as today.
- **The stage that keeps the knowledge leaves alone the `paths` of documents the task did not touch** — rejected: removing every glob that matches nothing, because a decision about planned code then reaches nobody when that code is begun.
- **No epic**: the pull requests go into main one by one, since every phase is useful by itself.

## Open questions

- How does Reel tell that a red check has nothing to do with the change: by the packages the change reaches, by the same check on the base, or by asking an agent? "A red CI or a conflict opens a round" depends on it.
- Which files belong to a task when its analysis named none? The mark in "Look before it is sent" depends on it.
- Who builds which phase: the first two touch code of phases other people lead in the spec `reel`.

## Set aside

- unexplored: a count of what stops runs and for how long, to see where the way is slowest (near to Dashboards of the spec `reel`).
- unexplored: several tasks waiting in one queue of reviews.
- unexplored: a hunt for weak points of this plan by an independent agent; offered, not run.

## Assumptions left untested

- A round starts from the tip of the branch on the forge, not from the change Reel stored, since others may have added commits — taken at normal; pull request #201, which holds such a commit, would test it.
- Remarks of bots are not read, as bots are in no round today (adr-20261227-review-rounds-are-counted-from-readings-of-the-forge) — taken at normal; a team that lives by a reviewing bot would test it.
- Naming the reviewer in the agreement is the yes to ask them on the forge — taken at normal; the first review asked for this way would test it.
- A round whose change reaches files outside the task waits for the person instead of being sent, as something beyond the agreement — taken at normal, and not shown before this was written; the first such round would test it.
- GitHub comes first; on GitLab Reel reads no reviews yet — taken at normal.
