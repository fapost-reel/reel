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

The leader reads what to do from the database and is never called to do it. A button of the page, a restart and,
later, the queue work alike, and no signal can be lost.

## Constraints

- When the store fails to give or take something, the leader has to look again without a new event (`lookAgain`). A
  run would otherwise stand still until something else happens.
- A result is written on a context that outlives the daemon's stop. A stop waits up to 15 seconds for an agent and 30
  for ship. After an ordinary stop the run takes its next attempt at the next start; with none left it waits, in
  every mode.
- At a start every lost attempt is proved stopped before anything is claimed. Not knowing means waiting.
- Reel's own fault in an attempt is written as an unknown outcome: a repeat would spend tokens and meet it again.
- Before a token is spent, a manual start asks everything that is known to stop it: the checkout is clean and,
  unless the level is a commit, its commit is in the remote's main branch and the account can push.
- A node's shell is a login shell, and macOS puts the directories of `/etc/paths` first there. The runtime puts
  its own search path before them again; without it an old Go in `/usr/local/go` won over the one in Homebrew.
- An action of the page names the stop it answers by node and by the number of its `run.waiting` event: a repeat may
  wait at the same node again. The check and the action hold one lock, and nothing but an action moves a waiting run.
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

## Known limits

- The merge was tried against a server that answers as GitHub is documented to, not against GitHub.
- A waiting merge is stopped by lowering the project's level; there is no button for one run. A pull request that was
  left is not tried again.
- When the daemon is killed during a push, git may finish it. It ends by its own limit of 120 seconds without progress,
  and a repeat finds the branch.
- A changed git name or e-mail between two tries of ship gives another commit, and the second is refused.
- Proxies and certificates that stand only in the person's git settings are not used for the push.
- Inside the sandbox no port can be opened, so tests that start a server fail there. In Reel itself those are
  `cmd/reel`, `adapters/delivery` and the adapters that start a sandbox of their own.
- A file a person makes in the checkout before the implementation ends counts as part of the change and is sent.

## Decisions and rejected alternatives

- What is sent and by whom: adr-20261222-reel-ships-the-work-itself.
- One command: adr-20261222-everything-is-done-on-the-page.
- `REEL_REAL=1 go test -run TestARealAgentTakesATaskToAPullRequest ./cmd/reel` takes a small task through the route with the
  person's Claude Code and a local repository. It spends their subscription, so it never runs by itself.
