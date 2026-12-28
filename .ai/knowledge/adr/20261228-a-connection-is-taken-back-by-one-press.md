---
id: adr-20261228-a-connection-is-taken-back-by-one-press
type: adr
status: accepted
date: 2026-12-28
domains: []
paths:
  - domain/attach/connect.go
  - domain/lead/connect.go
  - adapters/delivery/acts/connect.go
  - adapters/runtime/ship/connect.go
  - adapters/project/git/connect.go
  - domain/forge/forge.go
  - "adapters/forge/**"
  - "adapters/delivery/laravel/handlers/connect/**"
  - adapters/delivery/laravel/resources/js/components/ConnectTakeBack.vue
summary: One press closes the pull request of reel/attach and deletes the branch on the forge and here, only as Reel made it and as it was shown; the branch here goes last.
---
# A connection is taken back by one press

## Context

Whoever changed their mind while the branch `reel/attach` waited had no way out on the page: "Add without changing it" was not
offered, "Forget it" left the branch and its pull request, and the same folder opened on "Waiting for the merge" again. The way
out was two git commands, shown in some of the cases. adr-20261227-connecting-a-folder-is-a-press-and-the-team-merges said of the
branch and the pull request that "Reel deletes neither". The owner allowed this one exception, and took it into 0.3.0, on 2026-12-28.

## Decision

- **"Take it back" undoes what Reel's own two presses made, and nothing else.** It closes the open pull request of `reel/attach`, deletes the
  branch on the forge and then in the folder, and takes the folder off "Being connected". A project of the list stays in it.
- **The person first reads each thing that goes**, and the press carries what they read: the commit, whether the branch was on the forge, the open
  pull request. Where there is more by then, nothing is done and it is shown anew. A forge ends every open pull request from a deleted branch or into it, so
  where another one hangs on the branch the press is refused and names it.
- **Only the commit Reel made is removed**: the whole hash that was shown, which adds Reel's record to its one parent under Reel's own message, by one
  person at one time, and is the one entry in the history git keeps of that branch in the folder. Reel makes the branch by one change of the ref; a commit
  that was amended, rebased or put there later leaves another entry. Where git keeps no such history nothing is removed.
- **Each branch goes in one step on the condition that it still holds that commit**: `git update-ref -d` with the old value in the folder,
  and on the forge a deletion with `--force-with-lease=<ref>:<commit>`. With the expected value named, that flag overwrites nothing: it is the one way git has to
  delete on such a condition. It is used for this deletion and for no push of a commit.
- **The branch in the folder goes last.** Reel keeps no hash of it, so it is the proof of what Reel made; a press that stopped half way is
  finished by the next one, also after "Forget it". Once it is gone nothing more is deleted anywhere.
- **It is refused with the reason, and the rest is left**, for another commit in either place, a branch that is checked out in any working copy, a
  merged pull request or a default branch on the forge that holds the connection, a branch that is the default one there, and a forge that does not
  answer, is not known or has no account. A folder without a remote named origin asks no forge.
- **The project's level is not asked.** It bounds how far work goes out, and this takes back.
- **"Add without changing it" is offered while the branch waits too**, and the page says that the branch, and an open pull request, stay.
- **A repository without a commit is neither added nor connected**: nothing can be worked on in it.

It changes, of adr-20261227-connecting-a-folder-is-a-press-and-the-team-merges, three sentences: "Reel deletes neither"; for this deletion, "Nothing is forced"; and that
"Add without changing it" stays for every folder that could be added before: one without a commit cannot. That Reel never merges a
connection stands, and so does "a push is never forced" of adr-20261222-reel-ships-the-work-itself: no commit is sent here.

## Alternatives

- Showing the two commands in every case — rejected: who connects on the page may not work in a terminal, and the commands check nothing.
- "Forget it" does it all — rejected: it is pressed to tidy the list, and would close a request the team is reading.
- Keeping the hash of the commit in the records — rejected: another state that git changes without Reel, and gone after "Forget it".
- Deleting the branch on the forge before the pull request is closed — rejected: a GitLab with merge trains does not say how an open request without its branch stands, so a repeat could not finish.
- A plain deletion right after a look — rejected: a commit somebody pushed in between would be lost.

## Consequences

- The port of the forge can close a pull request, by this press alone. Nothing else in Reel closes one or deletes a branch of a person's repository or of a forge.
- If somebody pushes in the moment after the request was closed, their branch stays and the request is closed: they open it again.
- A branch left from a connection that was merged and taken back, or made from a commit the default branch lacks, is still removed by hand.
- A branch in the middle of a rebase is not seen as checked out.
- A repository that keeps no history of its refs, or whose entry git dropped with age (90 days as git is set), gets the reason and the command after the press: the page does not know it before.
- A pull request from the branch into another repository, the one a fork came from, is not seen: Reel opens none.
