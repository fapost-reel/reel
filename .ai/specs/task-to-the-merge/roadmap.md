# Roadmap — A task goes to the merge

Destination: a task taken into Reel gets to the merge, and the person is called only for a decision, with a true reason and a way to act on it.

## Phase 1 — Stops that can be trusted

Goal: what Reel says at a stop is true and can be acted on. Done when: a run with a red check, a refusal of the sandbox and a missing program stops once, names the red check, and the person gets on by a button or a command the page gave.

- [x] `REEL-48-red-stays-red` — Red stays red — a check that failed by itself is never left to CI because of a refusal beside it, and the reason of a stop is always that of the last verification
- [ ] `REEL-54-look-before-it-is-sent` — Look before it is sent — the change itself on the page, files outside the task marked and left out by a press, and a way back to the agent
- [ ] Knowledge stays in the task — the stage that keeps the knowledge changes no `paths` of a document the task did not touch
- [ ] Every stop names its way out — the whole reason, the command or the button, and the checks run again without an agent where only the Mac has changed

## Phase 2 — One agreement at the start

Goal: what is known before the work is asked before the work. Done when: a task in a project whose packages are not installed says so before its first run, and one started by hand asks once before the pull request, unless something goes beyond what was agreed.

- [ ] What this Mac lacks — a program or packages the checks need are named before the first run, for a `package.json` below the root too
- [ ] The agreement — the stop after the class also says how far to go, who reviews and what happens to remarks, and takes one yes (after: What this Mac lacks — a yes is asked when nothing is missing any more)

## Phase 3 — The round after the pull request

Goal: a pull request that needs more work gets it. Done when: on GitHub a colleague asks for changes, Reel pushes the fixes into the same pull request, the person sends the answers by one press, and the task is closed after the merge.

- [ ] Reel asks for the review — on GitHub, once the checks have passed (after: The agreement — the reviewer is named there)
- [ ] Remarks open a round — the agent gets the words of people who may write, fixes what it agrees with in the same branch and drafts answers for the rest (after: The agreement — it allows two rounds without a new yes)
- [ ] `REEL-82-the-autopilot-resolves-a-conflict` — A conflict of an autopilot's pull request is resolved by a run of its own — read by another agent and sent into the same pull request
- [ ] A red CI, or a conflict of a run started by hand, opens a round — shown at every level, sorted out first, and run once more where the change has nothing to do with it (after: Remarks open a round — it is the same round)
- [ ] Take a pull request — one made outside Reel is led after a press (after: Remarks open a round — what is taken goes through it)
- [ ] The merge closes the task — for a run started by hand too, as an autopilot's is closed today, and where a task stays open the page says why (after: The agreement — the yes to it is given there)
- [ ] fog: rounds on GitLab — Reel reads no reviews there yet, and what its approvals and discussions say of a round is not known

## Phase 4 — One page and one call

Goal: whose turn it is can be seen in one place, by a person and by an agent. Done when: a task from its start to its closing is followed on one page, and an agent outside Reel learns of its turn without asking again and again.

- [ ] The page of a task — whose turn, since when, what to do, and the road to the merge with its rounds (after: Remarks open a round — the road past the pull request is made of rounds)
- [ ] The call that waits — an agent asks once and is answered when the turn changes, with the class, the reason and the remarks (after: The page of a task — both read one answer)

## Waves

1. Red stays red; Look before it is sent; Knowledge stays in the task; Every stop names its way out; What this Mac lacks
2. The agreement
3. Reel asks for the review; Remarks open a round; The merge closes the task
4. A red CI or a conflict opens a round; Take a pull request; The page of a task
5. The call that waits

<!--
Rules (jig-idea §8):
- An item is a finished slice that makes the product noticeably better, never a layer.
- A dependency without a one-line reason is not a dependency.
- A `task-id` appears when the item's task is filed; `[x]` is set when that task is closed.
- `fog:` items are not split or sized; they become real items once the fog lifts.
- No dates, no point estimates: order is the priority.
- `jig spec list` counts checkbox lines only: `[x]` done, a leading backticked task id
  followed by a dash (`—` or `-`) filed, a leading `fog:` fog. Keep waves as a numbered list.
- A wave entry names an item by its title (the text before its first ` — `) or its task id,
  entries separated by `;` — `jig spec plan` reports an entry that names no item or several.
-->
