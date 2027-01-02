---
id: adr-20261226-a-small-fix-runs-in-a-tree-of-its-own-and-asks-one-yes
type: adr
status: accepted
date: 2026-12-26
domains: []
paths:
  - domain/lead/fix.go
  - domain/nodes/fix.go
  - domain/nodes/send.go
  - domain/lead/merge.go
  - "adapters/delivery/tools/**"
  - adapters/delivery/acts/acts.go
  - adapters/store/sqlite/schema.go
  - adapters/delivery/laravel/resources/js/components/SendPreview.vue
summary: A small fix from a conversation is a T0 manual run in a tree of Reel's own from the default branch, never queued, whose one yes on the preview sends it and merges the commit that was shown.
reviewed_at: 2027-01-02
---
# A small fix runs in a tree of its own, is never queued, and asks one yes

## Context

The person leads a project in words, and "fix that" in a conversation is the most frequent small thing they ask for. Until
now it could only become a manual run, which needs a clean checkout that no other manual run holds and asks twice, before
sending and before merging (adr-20261223-a-project-has-one-level-and-the-mode-says-who-asks), so small things would be
edited past Reel. The owner decided in the spec `reel` (2026-12-25, "Leading a project by conversation") that a small fix
becomes a T0 task that starts at once in a tree of its own, leaves the person's checkout alone and asks for one yes. The
design was approved by the agent at the gate of the task `small-fix-run`, in an unattended run, every gate question taken
as recommended.

## Decision

**What a small fix is**

- An agent's tool, `small_fix`, files a task of class T0, whatever class it is given, and starts its run at once. The task is
  **never queued**, so the autopilot never takes it (adr-20261223-a-new-task-is-started-or-queued-never-both).
- Its run is a manual run, `Mode` `manual`: the person decides, it takes no slot of the autopilot, and there is no limit on
  how many run at once. It is marked `Run.Fix`, the column `runs.fix`, written once (migration `0017_small_fix`), so that an
  older build refuses these records instead of taking a fix for a run in the checkout. `Run.InCheckout()` is a manual run that
  is not a fix: what holds a checkout — `Stands`, a start's "the checkout is taken", the tidying after a run, the page's reason
  why a task cannot start — asks it, and a fix neither waits for nor holds the checkout.
- It works in a tree of Reel's own, made as an autopilot run's is, from the default branch: from Reel's copy, fetched in the
  same pass, beyond the level commit, and as last fetched at it. The checkout's commit does not decide, so its unpushed
  commits never ride along. The person's working tree, index, HEAD and branch stay as they are, with uncommitted changes
  and while a manual run works there. Only the task's folder is written in `.ai/workspace`, which git must ignore.
- A run replaced for another class stays a fix in the same tree.

**The start**

- `Leader.StartFix` asks what a manual start asks, but neither for a clean checkout nor for one free of another manual run,
  and of Jig's files only the epic of the task's specification (`Tasks.MayFix`): a live session of Jig in the checkout does
  not hold a fix. It asks what the autopilot asks before a tree — the gate of the build, the other line, files a container
  changed, the base, the team's settings, a route for T0, the branch, whether the work could be sent, the home tools and the
  place of the checks — and chooses the run's id and branch names, which may ask the forge, before anything is written.
- The tree is made before the task's folder; the lock of the starts is held only while the folder and the run are written.
  A level of the project that moved since the base was chosen refuses. Whatever fails after the tree was made removes it.
- A refusal is the tool's answer, with what to do: nothing is queued and the autopilot is not suspended. The agent tells the
  person and asks; it does not file the same work otherwise unless they say so. A task made whose run did not start is
  named as saved and started later with `existing`, which takes only a task a tool made that has no run, is not queued and
  was not started in Jig.
- A start waits until the start of the daemon has swept the trees with no run, which a fix's tree is until its run is written.

**One yes**

- `Engine.MergesOnYes` alone says whether the yes to sending names the merge too: a fix of class T0, at the level merge,
  with no check left to CI and checked by Reel itself. The preview reads it and says "Send and merge"; `Send` refuses a yes
  given to a preview that said otherwise, and records the choice `send_and_merge`.
- The merge of a run with that yes asks nothing more for the commit that was sent. A commit that joins the branch since, an
  update of the branch included, takes the yes back and the merge is asked as for any manual run. A raised version, an update
  held for a person, a check left to CI and work Reel did not check are asked about as before
  (adr-20261223-a-raised-version-waits-for-a-person, adr-20261226-work-reel-did-not-check-waits-for-a-person). Red checks end
  the wait unmerged, as for every run, and the same commit gone green after "Check again" is merged without a question.
- Below the level merge the one yes is the yes to sending; at the level commit nothing leaves the machine and nothing is asked.

**What an agent may do** stays as adr-20261226-an-agent-acts-through-reels-tools-on-a-socket-of-its-own says: starting is the
agent's, sending and merging the person's press, which `propose` may lay ready. For Codex the tool needs its block:

```toml
[mcp_servers.reel.tools.small_fix]
approval_mode = "approve"
```

A red default branch is not a small fix: a fix is T0 and never a hotfix, so a check red without the change is held for the
person (adr-20261226-a-check-red-without-the-change-is-for-a-person). It is filed with depth hotfix and started.

It replaces, for a small fix alone, and leaves the rest standing:

- of adr-20261223-a-project-has-one-level-and-the-mode-says-who-asks, the two questions of a manual run, and that a manual
  run works in the checkout;
- of adr-20261223-an-autopilot-run-starts-from-a-copy-of-main-that-reel-keeps, that a manual run starts from the checkout's
  commit;
- of adr-20261226-an-agent-acts-through-reels-tools-on-a-socket-of-its-own, the closed list of tools, which `small_fix` joins,
  and the rejected run in a tree of its own, which a small fix now is;
- of adr-20261223-a-new-task-is-started-or-queued-never-both, that any unfinished manual run takes the checkout: only one in
  the checkout does.

## Alternatives

- A new value of `Mode` — rejected: `runs.mode` is under a check, and rebuilding the table under its triggers has no
  precedent; a fix is manual in who decides and differs only in where it works.
- Telling a fix by its tree alone, with no column — rejected: implicit, and an older build would open the records silently.
- Starting from the checkout's commit, as a manual run does — rejected: the person's unpushed commits would be sent with it.
- Counting fixes against the autopilot's slots — rejected: a fix is the person's and starts at once; a limit can come later.
- Merging without the person — rejected in the spec: they would see the change only in `main`.
- One yes over the version, the checks left to CI and unchecked work too — rejected: those decisions stand for every run.
- Reel closing the task after the merge — rejected then, and done since adr-20270102-a-merge-closes-the-task-of-a-manual-run-too.

## Consequences

- Small fixes run beside the person's work and beside each other; each takes a tree and a copy's history on the disk.
- An older build does not open a store once a fix was started in it.
- "Start again" on a cancelled fix starts an ordinary run in the checkout, which asks as a manual run does.
- A merged fix's task is closed by Reel, as a merged manual run's is (adr-20270102-a-merge-closes-the-task-of-a-manual-run-too).
- A run continued on a newer commit is in a tree of its own too (adr-20261231-a-run-goes-on-from-a-newer-commit-with-the-same-change).
- Whoever adds a place that means "in the checkout" asks `InCheckout()`, not the mode.
