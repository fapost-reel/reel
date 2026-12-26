---
id: adr-20261226-attaching-is-a-commit-on-a-branch-of-its-own
type: adr
status: proposed
date: 2026-12-26
domains: []
paths:
  - "domain/attach/**"
  - adapters/project/git/attach.go
  - adapters/store/sqlite/standing.go
  - cmd/reel/attach.go
summary: reel attach and reel detach make one commit on a branch of their own from the files of a commit; edited files need a person's yes; detaching reads the project's history.
---
# Attaching is a commit on a branch of its own, made by two commands

## Context

Reel takes Jig's place in a project and leaves the same way (adr-20261221-reel-is-a-separate-successor-of-jig). What could
go wrong is known: an edited file lost, a stop in the middle, a colleague who still works with Jig. Jig's manifest names
what it installed, with a hash of each file, of its section in `AGENTS.md` and of its hooks. The button for it comes with
the task `connect-a-project`, while adr-20261222-everything-is-done-on-the-page leaves no command beside `reel serve`.

## Decision

- **Two commands, `reel attach` and `reel detach`**, typed by a person in a terminal. Without one they show the plan and
  make nothing; no option says yes for the person. The button will use the same functions (`git.PlanAttach`,
  `git.PlanDetach`, `Move.Commit`), and the owner may then take the commands away.
- **One commit on a new branch**, `reel/attach` or `reel/detach`, made from the commit of the default branch that is
  checked out. The checkout, its index and its branch are not touched, and what git ignores, the tasks and the queue, is
  not either. A path to be written where the folder has something git does not hold, a file or a link in a folder's place
  too, or one that git ignores, is refused: a merge writes over such a file and says nothing, here and at a colleague's. The branch is made last, by one change of a ref, so a stop at any step leaves the project as it was. The
  team merges it: before that Jig works as ever.
- **A file goes without a question only when the manifest names it and its content is the one Jig installed.** Anything
  else that would go, an edited file, section or hook, is shown and asked about; the yes is for the content that was
  shown, and one no ends the command with nothing made. The same holds for Reel's own files when it leaves.
- **The check profiles stay** (`.ai/profiles/`), though the manifest names them: Reel's checks read them.
- **Reel's skill, its server for Claude Code and Codex and a section of `AGENTS.md`** come where Jig's stood. They name no
  tool, since the server lists its tools itself, and they allow none: that is a person's own setting.
- **Detaching brings back what the history holds.** `.reel/attached.json` says only that Reel is attached. The commit that
  added it and the one before it say what was taken away, so no edit of that file can take away or hide anything.
  The commit may be a squash that holds work of the team too, so what Reel put is worked out anew from the commit before it. A
  shared file that is not exactly that keeps everything else; only Reel's part goes and Jig's comes back.
- **Detaching waits for Reel's work**: it is refused while the autopilot is on or a run is unfinished. Both commands read the
  records of stable and next without writing, before git is started, and refuse where they cannot read them.
- **The major version of the Jig that wrote the project stands for the version of the format**, which Jig does not give.
  Another one than 1, a linked Jig, or a file whose form is not known is refused with the reason.

It adds two commands to those of adr-20261222-everything-is-done-on-the-page; the rest of that decision stands.

## Alternatives

- No way in for a person until the button is there — rejected: an edited file has to be shown and asked about somewhere.
- A commit on the branch that is checked out, with the files changed there — rejected: a stop in the middle leaves half of
  each, and undoing it is work. A branch is undone by removing it.
- Running `jig init` for the way back — rejected: Reel runs no Jig, and it would bring another version and lose the edits.
- A record of every file that was taken away — rejected: it would be believed, and a slip in a merge of it could delete a file.
- Keeping an edited file on a no and going on — rejected: a skill that calls scripts which are gone is worth nothing, and
  "no" would no longer mean that nothing happened.
- Taking the profiles away — rejected: the project's checks would silently be others.

## Consequences

- A shallow clone or a rewritten history cannot be detached; the way out is `jig init`.
- When Jig is upgraded on the default branch before `reel/attach` is merged, the manifest conflicts. The branch is then
  removed and made anew.
- Between making `reel/detach` and merging it nothing stops a new run; the command says so.
- After Reel's own texts changed in a newer version, detaching asks about the older ones as about an edit.
- A project that ignores `.mcp.json` or `.codex/` takes that out of its `.gitignore` before it is attached, and one that
  ignores a path of Jig's before it is detached.
- What a project calls Jig's scripts from, its CI or its `Makefile`, is named and not changed.
