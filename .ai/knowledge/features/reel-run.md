---
id: feature-reel-run
type: feature
status: active
domains: []
paths:
  - "domain/lead/**"
  - "cmd/reel/**"
  - "adapters/runtime/ship/**"
  - "domain/reach/**"
summary: How the leader carries a run in the daemon, what a stop, a crash and a database error do to it, and what is known not to work.
reviewed_at: 2026-12-23
---
# How the daemon carries a run

## What

`domain/lead` holds one leader for a daemon. Four times a second it looks at the journal and gives each running run a
goroutine that takes one node after another: claim, request, start, events, result. `cmd/reel` gives it the
runtimes, the sandbox, the trees and the way to the forge.

## Why

The leader reads what to do from the database and is never called to do it. A button of the page, a restart and the
queue work alike, and no signal can be lost.

The queue has a loop of its own (`domain/lead/queue.go`), every 5 seconds: a change of Jig's file leaves no event, and a
tree or an answer of GitHub takes seconds that no run should wait for.

## Constraints

- When the store fails to give or take something, the leader has to look again without a new event (`lookAgain`). A
  run would otherwise stand still until something else happens.
- A result is written on a context that outlives the daemon's stop. A stop waits up to 15 seconds for an agent and 30
  for ship. After an ordinary stop the run takes its next attempt at the next start; with none left it waits, in
  every mode.
- At a start every lost attempt is proved stopped before anything is claimed. Not knowing means waiting.
- Reel's own fault in an attempt is written as an unknown outcome: a repeat would spend tokens and meet it again.
- Before a token is spent, a manual start asks everything that is known to stop it: the checkout is clean and,
  unless the level is a commit, its commit is in the remote's main branch and the account can push. What Jig's files hold
  against it (`Tasks.MayStart`) is asked before git and the forge. The list of tasks on the page asks the same.
- Ship refuses a change with a file under `.ai/workspace/` or `.ai/runtime/`, or with `.ai/config.local.yaml`, which may hold a
  token, instead of leaving it out: a tracked one is a mistake of the project that a person has to see.
- A node's shell is a login shell, and macOS puts the directories of `/etc/paths` first there. The runtime puts
  its own search path before them again; without it an old Go in `/usr/local/go` won over the one in Homebrew.
- A P0 or a P1 is repaired twice by Reel in every mode; then the run waits, holds no slot and counts as no failure
  (adr-20261223-a-review-is-repaired-twice-before-a-person-is-asked). The deferred and dismissed findings are told in the
  `Review` section of the pull request, and the deferred ones in the commit too. They come from the ledger, which does not move once ship
  has begun. What the route left out, a hotfix, a lowered class or a plan
  nobody checked, is told in the `Route` section of the pull request, from pinned records alone, so a repeat of ship sends the
  same text. A failure is named there by its kind only: its message may hold a path of the person's.
- An action of the page names the stop it answers by node and by the number of its `run.waiting` event: a repeat may
  wait at the same node again. The check and the action hold one lock, and nothing but an action moves a waiting run. The
  answer about a merge names the commit that was shown: a run that has ended has no stop.
- The scheduler starts only after the recovery: the sweep takes a tree without a run for a leftover, and one is there
  between the making of a tree and the start of its run. The queue is read again after the tree is made, and `StartAutopilot`
  asks what the database knows once more in one transaction; a refusal removes the tree.
- Whether a run is shown first is decided in one place, `change.sending`, from the level and the run's mode.
- The merge of a manual run, and of any change that raises the version
  (adr-20261223-a-raised-version-waits-for-a-person), waits for a person after `pull.ready`, with no look at the forge meanwhile; the limit of the wait
  counts from ship until they are asked, and from their yes after it. It ends a wait for checks, never one whose checks
  have passed: a Mac that slept all night still asks, or merges what was allowed.
- A file named `demo` in the data directory keeps the daemon from leading runs: `reel-demo` fills such a directory with
  runs of a fake executor, and a real agent would carry them on.
- The level is read again in the transaction that claims ship, right before anything is pushed or written, and before
  a merge. A change after such a look comes too late: that is a moment before a push and the few requests of a merge.
  A yes to what was shown is used up when it would be something else now, and the person is asked anew.
- A run that began at the level merge and was sent under a nearer one gets its `pull.left` in the claim: a level that
  is raised later is no yes to that pull request.
- What waits to be merged is every completed run of that level with neither `pull.merged` nor `pull.left`, so a
  restart loses nothing. The forge is asked how the pull request stands before every merge: an answer that was lost
  may have merged it. A look comes every 30 seconds and starts `gh` twice, four times when it merges. A merge needs
  two green looks in a row, since GitHub lists a check that waits for another one only after that has ended, and the
  checks are read once more right before it.

- An update of a branch that fell behind is written as `pull.update` before it is pushed
  (adr-20261223-a-merge-follows-the-latest-checks-on-an-up-to-date-branch). Its commit is the pull request's from then on: `PullOf` takes the
  question and the yes back, and a branch that still holds the commit before gets the recorded update again.
- How many places are taken is counted by one rule, `nodes.PlacesTaken`, before the default branch is fetched: a merge that
  lands during the fetch must not let a task start on the base before it. The machine's limit counts running runs alone.
- The queue is read in two layers: `adapters/tasks/jig` follows `jig queue next`, and `Engine.Queue` lays over it Reel's own runs,
  which Jig does not see. The first differs from Jig in this: a task whose
  `task.md` or journal cannot be read is held, a base branch comes from a commit, a person's own `checkout.busy_ttl` is not
  read, and of repeated lines of one task the first counts.
- A task waits until what it depends on is merged (adr-20261223-a-merge-releases-the-tasks-that-wait). A merge by Reel stands in its own
  journal alone, since Reel writes no branch into Jig's files. It does not count at the level commit, where nothing is fetched before a run.
- A hotfix runs alone, one Jig works on and a running one of Reel alike: its project takes nothing new and lets no other
  answered run go on, and wants no place of the machine for them. Runs under way finish. A stopped hotfix holds nobody.
- Answered runs of a project go on by the priority of their task, then by the earlier stop.
- Which projects get the machine's free places is decided on the loop of the queue before any look starts, since each look
  has a goroutine of its own. A project that cannot start wants no place, so it holds no other up.
- A tree is made from the repository that has the base, which may be Reel's copy; what `worktree.carry` names is always
  taken from the project's folder, the only one that has it.
- A change of the team's file is no run. It is recorded with its commit and branch before the first outside step, and each
  step does nothing when it took effect already, so a restart goes on with it. How its pull request stands is judged by the
  same function as a run's (`judge`).
- Every finished run of the level merge must come to `pull.merged` or `pull.left`: until then one of the autopilot keeps
  new tasks waiting, also while a person is asked about a raise of the version.
- A base is bound to the level it was chosen for: a level moved before the start refuses it. Whether a commit is in the
  default branch is decided by a repository that has the forge's present tip. The setting `reel.from` in a copy's git config says which
  repository and branch it was fetched from; without a match its last ref counts for nothing.
- A ready run whose base is in no repository any more is closed with the reason: left alone it would keep every new task
  waiting. Only two fetches that succeeded, a pause apart, and did not bring the base back count as proof; a failure of any
  kind leaves the run as it is.

## Known limits

- Where Reel still does less than Jig:
  - it writes no branch and no closing into a task's `state`, so a merged task stays `active` in Jig
    until a person closes it there: `status ready`, `knowledge_consolidated true`, `status consolidated`. For T2 and above Jig
    also asks for the receipt of a review, which Reel does not write: the person first lowers the class to T1 with a reason;
  - a pull request that conflicts with the main branch stays open for the person;
  - it cannot send work into an epic, and refuses a manual run of such a task.
- A failed check ends the wait at once, and a pull request that was left is not looked at again: a re-run counts only when it has begun by
  the next look.
- A branch that somebody deletes in the moment between the last look and the push of an update is made anew by that push.
- How GitHub lists attempts, runs and jobs was read on GitHub on 2026-12-23. An update of a branch was tried against git and a
  server that answers so, not on GitHub.
- The process of an autopilot run is the one in the default branch on the forge, or at the level commit as last fetched, not
  the person's newest commit.
- A damaged disk can still stop an autopilot with only a line in the log: a ready run whose base cannot be read, or whose
  base in the copy lost a file, is neither closed nor mended, and new tasks wait for it.
- A first download that takes longer than 10 minutes starts over at every try, and only the daemon's log says so.
- Reel's copy of a default branch (`bases` in the data directory) is never cleaned, not even when its project is removed.
- Runs of Jig's own autopilot take none of Reel's slots.
- One task folder whose `state` is there and cannot be read makes the queue unreadable: nothing is taken and no hotfix holds an
  answered run until it is mended, and only the daemon's log says so.
- Why nothing of a queue can be taken, such as a class without a route, stands only in the daemon's log.
- While a person is asked about a merge, Reel does not see that the pull request was merged or closed on the forge; "Leave
  it open" then records it as left open, and "Merge" as merged. Tasks that wait for it wait until one of them is pressed.
- The merge was tried against a server that answers as GitHub is documented to, not against GitHub.
- An autopilot's waiting merge is stopped by lowering the project's level; there is no button for one run. A pull request that was
  left is not tried again.
- When the daemon is killed during a push, git may finish it. It ends by its own limit of 120 seconds without progress,
  and a repeat finds the branch.
- A changed git name or e-mail between two tries of ship gives another commit, and the second is refused.
- Proxies and certificates that stand only in the person's git settings are not used for the push.
- Inside the sandbox no port can be opened, so tests that start a server fail there. In Reel itself those are
  `cmd/reel`, `adapters/delivery` and the adapters that start a sandbox of their own.
- A file a person makes in the checkout before the implementation ends counts as part of the change and is sent.

## Decisions and rejected alternatives

- Where a setting stands and how the team's file is changed:
  adr-20261223-the-teams-settings-stand-in-jigs-file-and-a-persons-own-in-reel.
- What is sent and by whom: adr-20261222-reel-ships-the-work-itself.
- Where an autopilot run starts from: adr-20261223-an-autopilot-run-starts-from-a-copy-of-main-that-reel-keeps.
- What the autopilot takes, the level, and who is asked: adr-20261223-a-project-has-one-level-and-the-mode-says-who-asks.
- One command: adr-20261222-everything-is-done-on-the-page.
- `REEL_REAL=1 go test -run TestARealAgentTakesATaskToAPullRequest ./cmd/reel` takes a small task through the route with the
  person's Claude Code and a local repository. It spends their subscription, so it never runs by itself.
