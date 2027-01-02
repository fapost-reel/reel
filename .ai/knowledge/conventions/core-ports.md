---
id: convention-core-ports
type: convention
status: active
domains: []
paths:
  - domain/nodes/ports.go
  - "domain/executors/**"
  - "adapters/store/**"
  - "adapters/tasks/**"
  - "adapters/runtime/**"
  - "domain/workspace/**"
  - "adapters/sandbox/**"
  - "adapters/trees/**"
  - "adapters/project/**"
  - "domain/secrets/**"
  - "adapters/secrets/**"
  - "domain/forge/**"
  - "adapters/forge/**"
  - domain/lead/lead.go
  - domain/tracker/tracker.go
  - "domain/notices/**"
  - "adapters/channel/**"
  - "adapters/desktop/**"
  - "domain/external/**"
  - domain/nodes/external.go
  - "domain/builds/**"
  - "adapters/builds/**"
  - domain/nodes/other.go
  - "adapters/hometools/**"
  - domain/nodes/files.go
  - "adapters/board/**"
  - domain/lead/board.go
  - domain/lead/channel.go
  - domain/lead/incoming.go
  - domain/lead/boardtoken.go
  - domain/attach/connect.go
  - domain/lead/connect.go
summary: What implementations of Store, Content, Source, Bases, Releases, Files, Publisher, Runtime, Reader, Tasks, ChangeReader, KnowledgeKeeper, Sandbox, Programs, Trees, Forge, Secrets, Keeper, Telegram, Desktop, Board, Tracker, Connector, BoardSource and Channel, and whoever signals the end of an external stage, may, must and must not do.
reviewed_at: 2027-01-02
---
# What the core's ports promise

## Practice

An implementation of a port keeps these promises, and its tests show it.

**Store** (`domain/nodes`)

- MAY keep records as it likes and serve readers in parallel.
- MUST write a transaction as a whole or not at all, give a read one consistent view, return events in order
  without gaps, and refuse a second active attempt of a node, a second unfinished run of a task and two
  unfinished runs in one tree.
- MUST, under a limit, give the oldest events after the cursor from `Events`, which a follower reads on from, and the
  newest ones from `RunEvents`, which a page shows. Both come oldest first.
- MUST leave a disconnected project out of `Project` (`ErrNotFound`) and `Projects`, and give those alone in `Disconnected`; its runs and events are given
  as before (feature-disconnect-a-project).
- MUST give for `EventFilter.Every` the events of every run and none that has no run, in the same order and under the same limit.
- MUST refuse a second change under way of the same kind for a project, and give the changes of the kind it is asked for alone.
- MUST give in `TaskEvents` every event of one task of a project, with a run or without, oldest first, and keep the
  conversation and client of an agent's events and decisions.
- MUST give in `ProjectEvents` only the events of the project that have neither task nor run, of the types asked for as
  `EventFilter.Types` names them; in `ClientEvents` the events of the project whose client is the one asked for; and in
  `ProjectObservations` only the observations of the project that have no run, so that the cost of a conversation about the
  project never counts in a run's. All oldest first.
- MUST give the rows of a task's findings in the order they were added, and refuse an unknown severity or status and a
  deferred P0 or P1; it changes and removes none of them. Asked of the task `""`, `Findings` gives the rows of every task
  of the project, and of no other.
- MUST give in `CheckResults` how the checks of a run ended, in the order they were added, change and remove none, and refuse what
  `CheckEnd.Validate` refuses and nothing more. No rows means "not recorded", never "all passed".
- MUST keep a `Silence` until it is dropped, over a restart too: by it a day without an answer is known.
- MUST keep one notice of an event on a channel, whoever inserts it again, and refuse a state of it that goes back.
- MUST keep a proposal as it was written and give each a number of its own; of one that exists it writes only the state,
  the outcome, who settled it and when, once, through `SettleProposal`, which refuses (`ErrRefused`) one that is no longer
  open and names an unknown one `ErrNotFound`. It deletes none. `Proposals` gives a project's open ones in the order they
  were made, and its settled ones newest first, up to the limit. Pinned by `adapters/store/sqlite/proposals_test.go`;
  which proposal stands and who may settle it is the domain's (adr-20261226-an-agent-proposes-and-only-a-persons-press-carries-it-out).
- MUST NOT decide which move is allowed, change what is finished, or put 0 for missing data.
- A change that writes what an older build would not understand brings a migration, even an empty one. An older build refuses
  records by the names of the migrations alone, so without one it opens them and writes over what it cannot read.

**The records on disk** (`adapters/store/sqlite`)

- MUST refuse records that name a migration this build does not have (`ErrNewer`), before anything of them is written. The check
  reads the journal of the database too: a newer build that was killed may have left the name there alone.
- MUST copy records that are there before their first pending migration, and migrate nothing without the copy. A fresh database
  needs none. No new copy is made while the records are those of the newest one.
- MUST, when a migration fails or was cut off, put the copy back before anything else is read, keep the broken database beside, and
  never let its `-wal`, `-shm` or journal be read into another one. A kill at any step is finished by the next start.
- MUST NOT remove the copy a return needs, whatever its age by its name says.

- MUST, opened `Holding`, keep what a return takes after a migration until `Confirm` or `Return`; `Return`, `Keep`, `Rewind` and
  `Confirm` each do nothing twice, so a kill in the middle only has them run anew.

**A parent and its build** (`adapters/builds/local`, pinned by `contract_test.go`). The two may come from different commits, so the
contract only grows and each side ignores what it does not know.

- The parent runs `serve` with the data folder, the port, the assets and `--no-open`, sets `REEL_PARENT` to the version of the contract it
  speaks, and `REEL_SWITCH` for a start that is not confirmed; descriptor 3 is read by the build and 4 written, one JSON object a line. The `v` of "ready" is the
  version of the build.
- From version 2 the first line the parent writes, before the start, is the token of the page (`key`), empty for a trial. A build MUST wait for it only where `REEL_PARENT`
  says 2 or more, and makes a key of its own where it got none; a build of version 1 passes the line over. No message with a key is ever printed.
- From version 3 the parent goes back by itself, from version 4 over a migration too. A build under one older than 4 MUST say so on the page and not promise it. In "ready" of a switch a
  build MUST give `settled`, the fingerprint of the records beside the journal (`sqlite.Settled`), taken before "work"; without it nothing goes back over its migration by itself.
- A build MUST say "ready" only after the migration, the page and the check of the sandbox, and until the parent says "work" touch
  nothing but the database: no recovery, no leader, no message, nothing written that is sent or kept in a project. It MUST stop
  when the parent is gone.
- The parent MUST record a build as current before it says "work", open no database while a build lives, and switch nothing by
  itself, but for the way back from a build of main that fell over (adr-20270102-a-bad-build-of-main-gives-way). It alone, holding `parent.lock`, writes `builds.json` and `main-parent.json`, returns a copy, and reads `trying` as a switch that failed. A
  `builds.json` that cannot be read, or a current program that is missing, starts nothing and is named; where the Mac follows main, a missing
  program is a build that does not start.
- The parent MUST compare the journal's last event again once the build is gone, before it puts a copy back: a build takes answers
  until it ends. With a newer one the newer build starts again, on its own records. Readings of reviews, of the checks of a pull request, of cards, of the team's channel and of who asks for the person's review are no such event, nor is
  the question about a message to the team, which Reel puts again, or that the person was told of a request for their review (`incoming.told`): for the parent and for the page alike (`sqlite.LastWork`).
- After the confirmation there is no automatic way back on a Mac that keeps to releases, nor where the records were changed and something was done since or that is not known: the parent MUST ask
  `LastWork` and `Settled` first (adr-20270102-a-build-that-changed-the-records-gives-way-where-nothing-was-done). What Reel notes with no event and nobody acting, and makes again, MUST be left out of `Settled`, and of the rest only what is written beside an event. On one that follows main the parent MUST go back
  by itself from a build of main that fell twice within an hour of life, and MUST NOT leave over a build or over what it cannot write.
- The parent MUST name a build unfit only once another got ready, its start was cut off twice, or a person went back from it, and MUST NOT let that keep the current build from being started.
- A build of `main` (`from-main.json` beside it) MUST be switched to only by the press that says so, but for a way back to it, and only after the build it names as the one it holds. Where a
  release runs, its program and the records MUST be copied to `before-main/` first, which nothing removes; without the copy nothing is switched
  (adr-20270101-the-mac-reel-is-developed-on-runs-main-by-a-press).

**A follower and its next** (`adapters/builds/local/followed.go`, pinned by `followed_test.go`; adr-20261230-a-follower-keeps-next-on-main). It
only grows too.

- The follower sets `REEL_FOLLOWED`; descriptor 3 gives next one line, the token of the page, and its end says that the follower is gone. Next
  MUST take the variable out of its environment and keep the descriptor from every program it starts, and MUST end when the stream does.
- `POST /stop` on `reel.sock` answers `{"underWay": […]}`, empty where next ends (`adapters/delivery/daemon/stop_test.go`). The follower MUST NOT
  take an error, or an answer it does not know, for a yes.

**The other line** (`MayAdd`, `MayDrive` of `nodes.Engine`)

- MAY wait a moment for another program, and refuse where it cannot tell (`nodes.Elsewhere`, with what to do).
- MUST be asked outside any transaction. A refusal suspends no autopilot and sets no task aside: it passes by itself.
- MUST compare folders as adding a project does: the same path or the same file. A second clone of a repository is another
  project to both lines.

**Source** (`domain/nodes`)

- MUST read `Team` from the commit alone, as the process: a commit without the file sets nothing, a link or another
  thing than a file in its place is refused, and what cannot be read names its key.
- MUST read `Tracker` under the same rules, and say when there is none.
- MUST read `Derived` from the profiles of the commit alone, give nothing for one that is a link, and give the lists of the named
  profiles where their stack cannot be built.
- MUST read `Programs` from the commit alone, and follow no link to a file that names a version.
- MUST read `Specs` from the commit alone, one entry for each folder of `.ai/specs` by Jig's id grammar, in order of id: a
  file it does not hold is nil, what cannot be read is said on its own entry, and a link in place of `.ai` or `.ai/specs` is refused.
- MUST have `BranchTaken` read branch names and no commit: the repository's own branches and those fetched from origin,
  with those below the name. It asks no forge; `Branches` does. `BranchTips` are the same branches with their commits,
  each marked where it is what was fetched of origin, or a branch of its own that a working folder has checked out.
- MUST have `Contains` ask the repository that holds the commit, the project's or Reel's copy: a tip it lacks is not in it,
  and any other failure is an error.
- MUST have `Publisher.MergedInto` say yes only for a pull request of the branch merged with exactly that commit into the
  branch asked about, none for "" or while one of the branch is open; `State.Base` is filled for a pull request that is over.

**Branches** (`domain/nodes`)

- MUST say whether the repository the work goes to has a branch of the name or below it, fetched or not, or fail; it
  writes nothing. `BranchTipsOnForge` gives those branches with the commits the forge has them at.

**Content** (`domain/nodes`)

- MUST return from `Put` only when the bytes would survive a crash, and refuse bytes that no longer match their
  digest.

**Runtime** (`domain/executors`)

- MAY send any number of events and not know a cost.
- MUST return from `Start` at once and do the work in the execution. A stage that acts outside is not broken off by its
  start's context: `Cancel` alone stops it, and lets a push that has begun finish.
- MUST, as a `Salvager`, name a lost attempt's tree by the hash the attempt gave it, and remove only what that attempt
  left outside its tree. `PutBack` MUST leave the tree as that hash names it, checked against the files, or as it was; refuse before it writes
  where a `.gitignore` or a `.gitattributes` git sees differs, where the disk holds in the way of a write anything that the kept change does not hold byte for byte, or where a content cannot be read; finish what it began when its context ends; and never write the tree's
  `.git`. It is given only a tree that Reel made, whose change is kept.
- MUST, as a `Lister`, list every file that differs from the base commit by its name as it is, ignored ones left out,
  stop what it ran under the request's `Attempt`, and leave no process and no directory; fail rather than give a part.
- MUST end with exactly one result, name what actually ran, stop the whole process tree on cancel, and report as
  unavailable what it does not know.
- MUST give in `Result.ResetsAt` when the provider's limit that failed the attempt ends, and leave it zero where the provider named no time: the
  run waits until then, so a guess would hold it.
- MUST give in `Result.Lost` how many of its events did not fit, 0 when all did, and leave it nil where it did not count.
- MUST give with its result how each check it ran ended, the project's scripts of a gate among them but for those of
  ship, which are not recorded: also when the checks did not finish, and with every other end of the attempt after a report
  was made.
- MUST stop every process of the attempt before reading what it wrote, and take that for untrusted data.
- MUST clear known secrets before anything reaches the disk or the journal.
- MUST answer "unknown", not "cancelled", when it cannot prove that every process stopped.
- MUST, when the request names checks, run them before the agent with its limits, no network but this machine's ports where the
  request opens them, and no token, and stop each one's
  processes before the next. A test that is run without the change runs in a copy: no check puts the run's tree back; `PutBack` alone does, at a recovery. No check
  runs for a change no check reads, nor where a green run is carried.
- MUST, when the request names scripts of a gate, let nothing go out of the attempt before they passed, give a `refusal` or a
  verification that did not pass when they did not, and end as unknown when a process of theirs cannot be stopped.
- MUST, as `Gates`, run only the scripts of the request, over a tree that is what is to be sent, and send nothing itself.
- MUST NOT publish artifacts, change statuses, or judge success by an exit code, but for that of a project's check or script.
- MUST NOT run git in a node's tree outside the sandbox.
- MUST NOT set `Result.Checked`, `Result.Framed` or `Result.Returned`: the leader does, from what it asked the attempt for and that it came back.

**Reader** (`domain/tracker`), of an issue

- MAY read one issue at a time, and answer `ErrBusy`, its only error, having started and spent nothing.
- MUST start only the request's command, let the agent call only its named tools and give it no other, reach only its hosts and
  read only its files beside what the CLI needs; the limits are the program's and not the prompt's.
- MUST give an issue only after a named tool answered and every process of the reading is proved stopped, also when the caller
  has gone; and name every text that is not word for word in the answers to calls that name the issue.
- MUST give a digest of all the server answered to the named tools, and none when an answer failed, is missing or was no text: only an
  equal one lets a later reading be called the same.
- MUST refuse a server whose program lies in a project, in Reel's data or among the logins of Claude Code: an agent that works
  there could put another in its place under the same consent.
- MUST report what was spent for every end, and as unavailable what it does not know.
- MUST NOT write what the server or the model said to the disk, or put it into a failure.

**Talker** (`domain/executors`), a conversation in a terminal

- MAY refuse where a stage would be refused, and end a conversation by itself when its result is taken.
- MUST give the agent the limits, tools and token of a stage and nothing more, and no instruction of the project; the one
  addition is a project conversation's own tools socket (`Talk.Reel`), and nothing of the data folder with it.
- MUST, with `ReadOnly`, leave out every tool of the agent's that writes files.
- MUST show the person `Talk.Project` and `Talk.Branch` cleaned of what drives a terminal, and give the agent neither as an
  instruction.
- MUST, in `Conversation.Paste`, lay the image only in the conversation's own state directory and give its absolute path;
  refuse what is not an image by its content, what is larger than `PasteLimit` and a conversation that is over, and write nothing then.
- MUST stop every process before it reads the result it returns. The one exception: while the agent lives it may look at the
  file, with the same guards, to learn whether it can be taken. Only a reason why not leaves such a look.
- MUST refuse a file or a patch it is given that holds a known secret; return nil from `Close` only when no process and no state directory is left,
  remove that directory only after a proven stop, and name in `Left` every conversation whose directory is still there.
- MAY not know the cost, and not be able to go on with a session: it then starts anew and says so.
- MUST, in `Conversation.Spent`, give what the conversation has cost so far as the runtime estimates it without waiting for
  its end, and `known` false where it cannot say: never a zero for a missing figure.
- MUST, in `Conversation.Waits`, say that the agent waits only on the runtime's own word, and false where it cannot tell; and in `Conversation.Topic` give the beginning
  of what the person first said without known keys, from memory alone, "" before that: neither goes to a file or the journal.
- MUST lay a patch on its tree before the agent starts, or start nothing; take the snapshot of `Unfinished` without writing to the tree it reads;
  and give what `Memory` and `Remember` return only after every process has stopped, never with a known secret.
- MUST NOT leave what was said in a file after the end unless it was asked to keep it (`Keep`), and never the token.

**ToolSockets** (`domain/lead`), the daemon's sockets of project conversations

- MUST bind each socket to one project and one conversation's name: what is asked through it acts on that project alone, and no
  header the caller sends widens it.
- MUST be shut before the conversation's processes are stopped, and `Sweep` MUST remove what an earlier daemon left.
- MUST NOT lead to the daemon's own socket, the page or its token.

**Sandbox** (`domain/workspace`)

- MAY refuse more than it was asked to.
- MUST let a node write only in its tree and state directory and never in the tree's `.git`, reach only the named
  hosts, find every process of an attempt by its id, after a restart of Reel too, and report a stop only when none is
  left.
- MUST open a host of `Own` for the started command alone, not for a process it starts, a later process with its pid or one that shares its
  socket, and refuse when it cannot tell; say each refusal through `Refused`, in words that name no process or path.
- MUST, with `Loopback`, let a command listen, and connect to this machine alone, close to it every port of `Closed` and of
  its own proxies, those that start later included, and refuse it when `Closed` is empty.
- MUST NOT, as the runtime, ask for `Loopback` for anything but a project's check and a risk test: never for the agent, git or a script.
- MUST give in `Code` the exit code of a command that ended, and -1 when a signal ended it or nobody knows.
- MUST hand a command only the files the command names (`Extra`), and no other command any of them; a terminal (`Terminal`) opens nothing in the limits.
- MUST, with `Sockets`, let a command connect to these unix sockets and no other, and refuse them together with `Loopback`.
- MUST, with `Tools`, let a node read these folders, or single files, and in them no name that logins are kept under, and refuse a folder that is no real
  path or holds the tree or the state directory.
- MUST NOT run anything without the limits in force (a script a person allowed goes through `Scripts`, Docker's client through `StartDocker`), stop a process of anybody else, or give a process the Keychain,
  the task port of anybody else's process or a debugger on it.

**Programs** (`domain/workspace`), the programs of this Mac as a stage finds them

- MAY take a few seconds, and answer one question at a time.
- MUST ask the program itself, in the sandbox, by the shell and the `PATH` of a check, with the tools of the home folder it is
  given and no project, network or token; ask Claude Code by the path a stage starts it with, and the others where there is no Claude Code too; tell one that
  is not there from one that does not answer, which is an error; end by itself; and leave no process and no folder.
- MUST NOT know what version anybody needs.

**HomeShelf** (`domain/workspace`), the versions of tools in the person's home folder

- MAY find fewer than there are.
- MUST take a name that is listed there and nothing else, look anew at each call, give only folders within that one version,
  or the one file of a version that is a single program, and refuse one with a link anywhere between the home folder and it.
- MUST NOT read what a file holds, or give the home folder, one above it or the manager's own.

**Scripts** (`domain/workspace`), a script of a project that a person allowed

- MAY read and write all the person may, and reach the network.
- MUST mark every process with the start's id, find and stop each, a detached one and one of an earlier daemon too, and report a
  stop only when none is left.
- MUST run what the request's files hold, in place of what the tree's folder holds, and keep only the end of the output.
- MUST NOT be given to a runtime, start an agent, a check or a script of a gate, or hand the script anything of Reel's
  environment but the person's own `HOME`, `USER`, `LOGNAME`, `SHELL`, `LANG`, `TMPDIR`, `SSH_AUTH_SOCK` and `PATH`.

**Secrets** (`domain/secrets`)

- MAY refuse when what holds the secrets is locked or does not answer in 10 seconds.
- MUST read a value only in `Read`, tell a secret never saved (`ErrMissing`) from one it could not read, and put no value
  into an error.
- MUST NOT write, change or search secrets, pass a value in an argument or an environment, or give a secret under
  another name.

**Keeper** (`domain/secrets`)

- MUST write and remove the tokens of the Telegram bot, of Slack and of a tracker at an address alone, check the form of each before anything else, and answer nil from `Save` only when what can be read
  afterwards is what it was given.
- MUST NOT put the value into an argument, an environment, a file, a log or an error, or pass on what the tool printed.

**Telegram** (`domain/notices`)

- MUST send a text once, in at most 10 seconds, follow no redirect, and answer `Sent` only for Telegram's own yes, `Failed` only when the
  message certainly did not go, and `Unknown` for all else.
- MUST mark nothing as read in `Chats`, and keep a stranger's name to one line.
- MUST NOT pass on anything the HTTP client said, since it holds the token, or let a setting change the address.

**Desktop** (`domain/notices`)

- MUST say `Failed` with what to do when macOS may not show a notification, and `Unknown` while macOS still asks the person.
- MUST give a text to a program so that it cannot be read as an option, and open no address but one of this machine.

**The launchd agent** (`adapters/desktop/launchd`, no port of the core: `cmd/reel` uses it as it is)

- MUST take the person's home and `launchctl` from whoever uses it, and refuse everything without them.
- MUST leave nothing of a turning on that failed, and say that it is off where it was on before.
- MUST NOT stop a Reel that works when it is turned on or off; only `reel login stop` does, and only the process that holds the lock.
- MUST NOT write into its file, or into the log, a proxy address that may hold a password, or a one-time link.
- MUST give up on a Reel that does not come up, keep why, and leave launchd nothing to start again.

**Containers** (`domain/workspace`), the container a project lives in

- MAY refuse, and read from Docker the containers, their folders, labels, state, `MY_USER` and the names, not the values, of the variables that lead a Laravel to its database.
- MUST run only commands it built, by a container's full id; write down an attempt before its first command; give an exit code
  only when the wrapper wrote it in the container and the container did not start again, -1 else; find an attempt's processes by
  its mark, and by folder only for a tree Reel placed; report a stop only when a search answered that none is left, or the
  container is gone, stopped or started later; and say `ErrDockerSilent` apart from "not found".
- MUST NOT start, stop or change a container; run compose or a program that reads the project's files; hand a container a secret
  of Reel's; serve an agent, git or a script; work with a container that holds Docker's socket; or end a process of anybody else.

**Sandbox**, `StartDocker`: MUST start Docker's client at one of its fixed places and no other program, with the mark of the
attempt alone.

**Trees** (`domain/workspace`)

- MAY refuse a repository or a disk it cannot clone from.
- MUST, in `Place`, move a filled tree to `<project>.worktrees/reel-runs/<run>/tree` with no link on the way, keep its record in
  the data folder with that path, and remove only the recorded path.
- MUST give the named commit of the repository it is given with its history, and the carried paths of the project's
  folder, which may be another one: Reel's copy of a default branch holds nothing that git ignores. It gives no other
  branch or stash, no personal file that is not named to be carried and no remote, refuse a manual run in a checkout with changes, naming the files, and remove only a directory it made.
- MUST, in `Fill`, only fill empty places of a tree no node has been in, bring no `.env` but those packages published in a named `node_modules` or `vendor`, no half of a folder and nothing git would take for the
  run's change, start no copy after its limit of time, and say of each path it did not take why, with no path of this machine.
- MUST, in `Restore`, take back a whole patch but for the files it is told to keep, or change nothing when a file of it is not as the
  patch left it.
- MUST, in `Put`, put a patch only into a tree of its own making that was neither placed nor worked in, return the hash of the tree as it then stands,
  and refuse, naming the files, where the tree's commit holds a path of the patch otherwise than the commit it was made from. The difference from the
  commit has to be the patch byte for byte, in the form of `internal/gitpatch`.
- MUST NOT put into a tree a person's own settings of Jig, or a folder that holds them, however the path to them is
  written or reached, nor a copy under any name of those that an `.ai` of the tree leads to; what only an `.ai` outside the tree leads to it cannot know. It leaves them out and makes the tree. A link to the root of the repository it refuses, and
  makes no tree.
- MUST NOT change the main checkout in any other way, write its `.git`, remove it, or share a git file with the person's
  repository.

**Forge** (`domain/forge`)

- MAY know only the code hosts it was made for, and say so of any other remote. One that could not tell gives an error, which may pass by itself, never
  "not mine".
- MAY let through in `Check` an account whose right to write the forge does not show in full; the push then tells.
- MUST act as the login it is given, whichever is active on the machine, and tell an account that may not (`ErrAccount`)
  from an outcome nobody knows (`ErrUnknown`).
- MAY give the token of its program to a board of its own host, and of no other, for the caller to clear (`BoardToken` of `adapters/forge/github` and `adapters/forge/gitlab`). It says for which server, never whose the
  token is where the program knows but one for each server.
- MUST find a pull request by its own branch before another is opened, and give in `All` every one of the branch, open or
  not. Both MUST fail for an answer that is no list or only a part of one: "none" lets a sending be repeated.
- MUST merge only the commit it is given, and refuse (`ErrRefused`) when a rule of the branch still asks for something, also
  for an account that could pass it by; report checks it cannot read in full as an error, never as passed.
- MUST name in `State.Missing` each required name that no check of the last commit proves: where several have the name, every one has to be a success, and a skipped, neutral, cancelled or unfinished one is none.
  MUST read the required names again in `Merge` right before it merges and refuse without them. MUST give in `CheckNames` only names that `State` compares, word for word.
- MUST say `ErrConflict` in `Merge`, and not `ErrRefused`, for a conflict with the base, also where the forge learns of it only when it is asked to merge.
- MUST refuse in `Merge` a commit on which no check ran. `MergeUnchecked` takes such a commit and differs in nothing
  else: a failed or pending check holds it too. It is for a change the person saw in full, of the team's file, of decisions on knowledge, of a roadmap, of a specification's text or of the section `board`, never for a run's work.
- MUST count a check that failed until a later success of the same check answers for it, never a skipped, cancelled or running
  one; read every attempt; wait for a workflow run that has not ended, whatever it has listed; and let what it cannot tell count as
  failed, or fail itself (adr-20261223-a-merge-follows-the-latest-checks-on-an-up-to-date-branch). On GitLab the pipeline is what counts, and only its own jobs run again answer for it
  (adr-20261225-a-gitlab-merge-waits-for-every-pipeline-of-the-commit).
- MUST give in `State.Red` the names of the failed checks it can name, as the forge writes them, in `State.Unnamed` how many of `Failed` none of them
  speaks for, and in `State.Took` only times the forge named; a name or a time it cannot read leaves the rest of the state as it is: nothing is decided by them.
- MUST take for merged only an answer that says so of the commit, say `ErrUnknown` of any other success, and `ErrMerging` in `State` while the forge is merging.
- MUST answer `Ending` of an open pull request with one request for it, beside what proves the account, and read no check, say `Holds` only when the commit was seen among those of
  the merged pull request, and leave `At` zero where the forge names no time (adr-20261225-a-merge-counts-whoever-made-it).
- MAY answer `ErrNoReviews` in `Reviews` while it reads no reviews of its forge, and leave out the pushes when it says so (`PushesUnread`) and has the rest.
- MUST, in `Reviews`, read each list to its end or fail, since a part is never given for the whole; give only times and commits the forge named, and a
  verdict it has no word for as none; tell a bot from a person and a team from both; and keep in the list, without a name, whom the forge does not
  name (adr-20261227-review-rounds-are-counted-from-readings-of-the-forge).
- MUST, in `Asked`, find who is asked by name and never only through a team, read each search to its end or fail, leave out a number that is no pull request, and give only
  addresses of the repository; MAY answer `ErrNoReviews` as `Reviews` does. `Number` MUST know an address of another repository from its own
  (adr-20261228-review-requests-are-looked-for-by-name-and-the-forge-goes-first).
- MUST NOT, in `Reviews`, change anything on the forge, give the text of a review, or take the time of a push from the date of a commit.
- MUST read in `ChecksRun` the last commits of merged and closed pull requests too, only those of the repository's own branches, and count no
  skipped check, nor a run of the base branch itself, whose commit a fast-forwarded pull request shares; fail for what it could not read, never say that none ran; and name how many it looked at, since none seen on none says nothing.
- MUST count in `Signed` every kind of rule the forge has by which a branch takes only signed commits, answer for a branch that is not there too, and fail for a rule it could not read, never say that there is none.
- MAY miss in `Signed`, of a branch that is not there, a rule the forge shows only to those who administer the repository, as GitHub's older protection of a pattern of names.
- MAY count in `ChecksRun` a check that names no branch, as GitHub's of another app and its commit statuses do: outside CI that runs on the
  base branch alone is then taken for one of pull requests, where these are fast-forwarded by hand.
- MAY refuse in `State` (`ErrRefused`) a pull request it can never merge, but never one that is merged or closed.
- MUST say `Behind` apart from `Blocked`, and refuse to merge such a branch with a failure that is tried again, not `ErrRefused`.
- MUST tell a refusal that passes by itself, such as a main branch that moved a moment before, from `ErrRefused`: the merge
  is tried again.
- MUST know its host behind an alias of the person's ssh, and start ssh only for an address that would else be a repository.
- MUST send a token only to the host of the repository it was asked for, over https, and follow no redirect.
- MUST take a state it has no word for as not known, never as closed, merged or passed.
- MUST give the words a person reads of it, and break in `Defuse` what it would act on in a text beyond what every forge does.
- MUST name in `Touching` every open pull request from the branch or into it, a fork's into it too, or fail.
- MUST close in `Close` only an open pull request whose last commit is the one it is given, say `ErrRefused` of a merged one or another commit, and give nil
  only when the forge says that it is closed.
- MUST end a text of the forge that it cuts for an error with "…": where it is cut differs with the length of a number in it, and the reasons are compared.
- MUST NOT put a token into an argument, an error or a file, force a push, approve, or delete a branch.

**Outbox** (`domain/lead`), `Sent`, what is out there of a sending with no known outcome

- MUST change nothing, on the machine or on the forge, and ask both places whatever the level is now.
- MUST tell a branch or a pull request as the run's only by its commit, and say of what it could not learn that it is unknown, of a forge
  it could not ask that it was not asked, and of neither that there is none.

**Outbox** (`domain/lead`), `Update` of a branch that fell behind

- MUST make the same commit from the same two; ask `record` with it before the push; push without force and only onto the
  commit it is given; and do nothing when the branch holds the new one already.
- MUST say `ErrConflict` for a conflict, and for what no repeat changes `ErrRefused` or a failure of the kind validation or
  configuration, such as a push the forge refuses; and leave the branch as it was then.
- MUST NOT make a branch anew that was gone when it looked, or write into the person's repository.

**Outbox** (`domain/lead`), `Conflict` of a branch with the one it goes into

- MUST join the commit the branch holds with the tip the forge names in that very call, name every file git could not settle, give git's merged
  tree as a patch from that tip, and change nothing anywhere.
- MUST say `ErrRefused` where the branch is gone or holds another commit than the one it is given, and a failure of the kind network where the two join clean by now.

**Bases** (`domain/lead`)

- MAY fetch the whole history the first time, and refuse when a commit is in neither repository.
- MUST give from `Fresh` the commit the forge named as its default branch in that very call, or an error, never an older
  one; give from `Fetched` that commit as the copy has it, fetching nothing, and none where the copy is of another repository than
  the project has now; name in `Holding` a repository that has the commit; keep the last copy usable when a fetch breaks off;
  and have `Mend` give up a copy only when git answers that it is damaged, so that the next `Fresh`
  makes it anew.
- MUST NOT write into the person's repository, run anything of what it fetched, or put a token into a file, an argument,
  an environment or an error.
- MUST give in `Since` what the copy holds now, fetching nothing and asking no forge; count and list from where the commit
  and the branch parted; say apart "no repository", "no copy of it" and "no history in common"; take a copy of another
  repository for none; and fail, never give an empty answer, for what it could not read.
- MUST give in `Apart` (the port `Parting`) how many commits each of two commits has that the other lacks, from the checkout and the copy as they are,
  fetching nothing and writing neither; and fail, never give zero, for a commit that neither has.
- MUST give in `Titles` what was merged into the branch up to the commit, newest first, from the checkout and the copy as
  they are, fetching nothing and writing neither, with no key in a title.

**Releases** (`domain/lead`)

- MAY ask the checkout's origin for its branches and tags, and take one tag of it into Reel's own copy, under a ref of Reel's own.
- MUST return every commit of the default branch's first-parent line that no release described, read at the branch as the forge gave
  it in this very call; take the tags of one prefix alone where there are several, none without a choice; and fail where the forge
  did not answer. A commit that is missed goes out untold, and a tag that is sent is not taken back.
- MUST say in `Brought` only what the branch proves of a sent commit: that it is on the line or was merged into it, or that a later
  commit holds exactly what it changed. It MUST NOT take a number in a title for either, and says "nothing" where it cannot tell.
- MUST NOT write in the person's folder, make, move or delete a tag, or give a branch or tag seen before for the one that is there now.

**Publisher** (`domain/lead`), a change of the team's file, a set of decisions on knowledge, a set of roadmap edits, a set of edits of a specification or the section `board`

- MAY refuse (`ErrFileChanged`) when a file on the commit is another than the one it is given.
- MUST commit exactly the files it is given with exactly their bytes, on the commit it is given, as the person: the team's file alone, documents
  that are regular files under `.ai/knowledge/` of that commit already, one `.ai/specs/<id>/roadmap.md` that is there, `spec.md`, `roadmap.md` or both of one specification that are there, or `.reel/process.yaml` alone.
- MUST give the same
  hash for the same arguments and send no commit under another; ask `may` right before a step takes effect; and do
  nothing for a step that took effect already, so that a restart opens no second pull request.
- MUST name in `Ended` only a merged or closed pull request whose head is the commit, and none while one of the branch is
  open, so that a pull request a person ended is not opened again.
- MUST judge what git ignores by the rules of the commit alone, as a run's tree will.
- MUST give from `LocalDefault` the tip of the default branch, whatever is checked out, and from `Repository` the one `origin` names, or say in words why none is known.
- MUST give from `Approved` the bytes of a file by its hash, or say that git has them no more, and never other bytes.
- MUST NOT mix the two, make or remove a document, write a working file, move a branch, or force a push.

**Folder** (`domain/attach`), a folder being connected, and **Connector** (`domain/lead`), the sending of its branch

- MUST refuse in `Free` a folder whose git is held off, by the records of both lines, without starting git.
- MUST write nothing in `Branch`, `Propose`, `Facts`, `Unpushed`, `Empty`, `Removable`, `Reachable` and `Signed`, and name a branch that does not add Reel's record foreign, never one that waits.
- MUST give in `Facts` only what the commit it is asked for shows, with the profiles as the plan leaves them, tell a profile Reel does not run from one that ends a run at its checks, name a map of tests that ends one there because it cannot be read, download nothing for it, and give beside an error of `Facts` or of `Signed` what was learned before it.
- MUST know a file of Git LFS in `Facts` by the pointer the commit holds, and not by an attribute: a file committed whole before its attribute is whole in a run too.
- MUST say `forge.ErrNoRepository` in `Reachable` where `origin` is no repository of a forge Reel knows.
- MUST name in `Branch`, in the state `pull`, the commit of origin that has the record (`Origin`): what a person is told of the project is read there, and not at the local tip.
- MUST plan anew in `Commit` and commit only the plan of that base and digest, else answer `ErrMoved` with nothing done; a document of the
  answer takes the place of an empty form of that plan and of nothing else.
- MUST add the section of a `Tracker` it is given at the end of the process file as the plan leaves it, and look for files git does not hold after that. Where the section has no
  place it says so in `NoBoard` and plans the rest without it; `Commit` never makes that plan for an answer with a `Tracker`.
- MUST push in `PushReady` only the commit the branch of the folder holds, one commit on its parent that adds the record, from a
  repository of Reel's own; ask `may` right before; do nothing for a branch of the forge that holds it already.
- MUST remove in `Remove` and `TakeBack` only the branch of a connection, in one step on the condition that it holds the commit it is given, `Remove` only a commit that
  `Removable` takes for Reel's own, and the caller asks `Removable` before `TakeBack`; close in `TakeBack` only the pull request that was shown, and refuse where another hangs on the branch; and count what is gone already as done (adr-20261228-a-connection-is-taken-back-by-one-press).
- MUST NOT merge, force a push of a commit, or delete any other branch, here or on the forge.

**Tasks** (`domain/nodes`)

- MAY create a task folder, change the fields it knows, and give an empty queue where there is no file.
- MUST list a damaged folder without failing the others.
- MUST say in `Queue` whether the project is on Jig's staging flow (`Staging`) by the default branch, and where a task whose work was sent there waits (`Parked`) by
  Jig's own files. A git that cannot be asked means neither, and never fails the reading.
- MUST have `Standing` say of each task what `jig spec list` judges by: merged when it is closed, when the last housekeeping run
  saw its work merged, or when a purge line says so and no folder has its id again; there, with the reason, when its state cannot be read. It writes nothing.
- MUST take a new task without a class and write no class for it, and refuse a class Jig does not have.
- MUST write in `SetClass` what `jig task set <id> class` writes, in one replacement of the file: a lower class with where
  it was lowered from and why, a return to that class without both, and the depth `full` for a hotfix raised to T3 or T4.
- MUST write in `Close` the knowledge decision and the closing in one replacement of the file under the claim of a revision, with the
  bytes compared again after the claim; write nothing for a closed task; and refuse (`ErrRefused`) one that a person has to
  close.
- MUST write in `Ready` and `Reopen` the status alone, in one replacement under the claim of a revision as in `Close`: `ready` only over
  `active` and only for a task `Close` would take, `active` only over `ready`. Any other status is somebody's own and is refused
  (`ErrRefused`); a live session of Jig is an error that passes; a task that is so already is not written.
- MUST write in `SetGate` the documents of the gate as they were shown, the answers and the standing so that `jig task gate` computes
  the same, each step doing nothing when it is there already, with the hash of each answer and decision taken of its own texts; and
  refuse (`ErrFileChanged`), writing none, when Reel did not show one of the files that are there: Jig would see a yes to another text.
- MUST say in `Check` what `Create` of the task would refuse now, and write nothing: an id a new task may not have
  (`ErrInvalidID`), one that is taken (`ErrTaskExists`), a brief Jig would read as without a goal (`ErrNoGoal`), one the
  queue could not file, and a project whose git would take a task's files or the queue into a commit; several come
  joined with `errors.Join`, each for itself.
- MUST say in `MayStart` and `MayStartNew` what Jig's files hold against a manual run (`ErrRefused`), with what to do, and
  write nothing: a task that is not active, is paused, was started in Jig or is held by a live session of it; a T3 or T4 task
  without a goal; a task whose specification builds on an epic, or whose `Spec:` line leads nowhere; and a checkout in which
  a live session of Jig works on another task, which alone is `CheckoutBusy`. `MayStartAside` is `MayStart` without the checkout,
  and `MayFix` `MayStartNew` without it, for a run in a tree of Reel's own.
- MUST read `IssuePattern` from the checkout as `jig task new` does; write in `Create` the issue it finds in the id, none when the
  pattern cannot be read; and refuse in `Check` an id without the issue that the task's specification says its items share.
- MUST keep everything it does not know, refuse to write a file that changed after it was read, and match a task id
  exactly, on a case-insensitive disk too.
- MUST give the queue in the order Jig advises, say of each task that may not be taken why, one held by a live session of
  Jig included, count a dependency of which
  nothing is known as unfinished, and refuse (`ErrUnreadable`) a queue of another version.
- MUST write the queue only under Jig's claim of a revision (`.ai/runtime/revision`), or one of the two writers loses its
  change; and refuse (`ErrFileChanged`) a change made for a revision that is no longer the queue's.
- MUST leave the queue as it was when a change is refused: `ErrNotFound` for what is not there, `ErrRefused` for the rest.
- MUST NOT take a task whose files are there and cannot be read for one that is gone: the queue lies outside git, and a line
  that `Prune` took out does not come back. In `Queue` such a task holds itself and what waits for it (`HoldUnreadable`), with the file
  and the system's answer in its words; `Prune` then takes out nothing.
- MUST leave in `Prune` the lines of the tasks it is told Reel works on and the waits on them, and give with dry what the write would do.
- MUST write a move and the priority given with it both or neither.
- MUST in `WriteReview` leave every row of a ledger that is not the mirrored finding's byte for byte, and one changed
  through Jig too; write the receipt first, naming the ledger to be, and in it the approved design where one is given; replace a file only while it holds what was read
  (`ErrFileChanged`); make no task folder (`ErrNotFound`); and say with `ErrReceiptKept`, having written the rest, that
  the receipt left in the folder is one Jig signed.
- MUST skip in `Ledgers` a task whose ledger cannot be read.
- MUST say in `CheckAll` what `EnqueueAll` of the batch would refuse, tasks not made yet among it, and write nothing.
- MUST write in `EnqueueAll` every line and wait of a batch in one change of the queue or none, checked against the queue
  as it is then written: a task waits only for one of the batch or one that is queued.
- MUST refuse in `Unstarted` (`ErrRefused`) a task that is not active in Jig, is paused, was started there or is held by a
  live session of it.
- MUST in `EditBrief` change the title and the named sections and keep every other line; refuse a file whose digest is not
  the expected one (`ErrFileChanged`), what `Unstarted` refuses, and an edit that would leave no goal, open a heading of a
  section's level or move the task to another level of the queue. `ReplaceBrief` puts bytes back only over the digest given.
- MUST in `LinkSpec` add one `Spec:` line under the title of task.md and keep every other byte, and write nothing when the
  same line is there; refuse what `Unstarted` refuses, a file whose digest is not the expected one (`ErrFileChanged`), another
  `Spec:` line, what Jig refuses of the `Issue:` line of the specification, and a line that would move the task to another level of the queue: a run reads its brief once
  (adr-20261222-every-task-starts-with-an-immutable-brief), and Jig reads the line. `Create` writes `NewTask.Spec` as that
  line between the title and the goal.
- MUST NOT put Reel's own data into Jig's files, or change the queue while reading it.

- MUST write in `Abandon` what `jig task abandon` writes for a release's task, refusing beforehand (`MayAbandon`) one that is under way or
  belongs to a specification; and in `SetNotesThrough` what `jig task set <id> notes_through` writes.

**Files** (`domain/nodes`), a file of a project for a check that nothing of a run may talk round

- MUST follow no link at any part of a name, refuse a name that leaves the root and what is no regular file, and refuse a file over
  `MaxCheckedFile` rather than cut it; read `AtCommit`, `TopFiles` and `FilesIn` from the person's repository or Reel's copy, never from the git of
  a run's tree; and keep "not there" apart from "could not be read".
- MUST NOT write anything or run what the project names.

**Signals of external stages** (`Engine.EndExternal` and `Engine.RecordReviews` in `domain/nodes`), whoever tells Reel that a stage outside is over: the page, and
the loop that reads the reviews

- MAY tell it late, twice or never.
- MUST name the wait it answers by the number of its event `external.waiting`, or, for a signal that one stage of a route alone may wait for, by that signal; give the time it happened outside where that is
  known, no earlier than the wait began and no later than now, and take "that wait has ended already" for an end, not a failure.
- MUST NOT end a stage of another signal, which only a person may; begin a stage, or end one that has not begun; change the run's
  status, its evaluation or acceptance; merge the pull request or close the task. A signal says what happened outside, not that the work is good.

**Board** and its **Cards** (`domain/external`), the team's board

- MAY refuse a server or a tracker that does not start, does not answer or answers with no JSON.
- MUST make exactly the named call with the issue, the column, its id and the id of the card that was read last put in as text; forget that id before each reading, and move
  nothing where the section needs one and none was read; give an error of a move without a word on whether the card
  went, since a server gives one of a call that did its work too; start a server in a sandbox alone, with the named hosts and files and nothing of a project, of
  Reel's data or of Claude Code's logins; return nil from `Close` and `Sweep` only when nothing of a server is left; and wait for whatever a move has to wait
  for before `Column` returns, since a move is written down before it is made and one that is cut off is asked about.
- MUST forget the id of the column with that of the card, and move nothing where the section needs it (`read.column_id`) and none was read; and tell an answer that is whole and gives the card no one place (`external.Unclear`), which
  is said at once, from a failure, which is said after a day.
- MUST NOT call another tool, make another request, repeat a move, take one for done, or put a word of the server, of the tracker or of the login into an error.

It is somebody else's system. Whether a card went is said by the next reading alone.

**Tracker** (`domain/external`), a `Board` that is asked over HTTP with a token of the person's

- MAY refuse without a token or with a Keychain that is locked, and leave a tracker that said it was asked too often alone for up to an hour.
- MUST read the token anew for each card, so that one taken away serves the next card no more; send it in the named header, over https, to the allowed address or, where it is asked for a
  setup, to the address it is given; keep a distance between two requests to one address, but before a move, which waits for nothing; and refuse an answer that gives the token back where a column or a name is looked for, before
  the text is cut or cleaned.
- MUST ask the program a section names (`http.auth.from`) for its token each time (`Lend`), for the address and as the account of the project, and keep it nowhere; ask the tracker whose it is, in the queue of all
  requests, where the program holds one for a server and not for an account (`httpapi.Program.Whose`) and the project has an account chosen, and let one of somebody else go nowhere; make no request of a section
  that `Takes` refuses, which asks nobody and is asked before a yes, before a card is read and before a token is looked at; and take an answer that holds an error for no answer.
- MUST NOT follow a redirect, send the token anywhere else, or put it into an error, a column or a name; name a moment in an error, which is kept with a card for
  as long as it is true.

It runs in Reel's own process, so no sandbox holds what it reaches: the checks of the address and of the path do (`domain/tracker`, `domain/external/boardhttp.go`).

**Connector** (`domain/external`), the setup of a board in one kind of tracker

- MAY refuse a draft it would not ask for, and an answer it cannot read.
- MAY read once in `Create` before the request that makes, and name in an error the login a token belongs to.
- MUST give in `Words` all that the page says of its tracker, for the repository it is given: the page has no words of its own for what a place is called, for an empty list or for what a move does besides moving the card. An empty `Where` says
  that Reel makes no place there, and `Check` then refuses. MUST mark a column `Resolved` only where a card is not to be led there at first. MUST give in `Numbers` a pattern that knows the number it gives as an example.
- MUST make one request in each other method, once, or fail before it, but in `Who` one more for the rights of the token (`Words`, `Numbers`, `Check`, `Sample` and `Section` ask nothing); send the token to the given address alone, through the client that
  moves the cards, so that both keep one distance and one rest; tell a request that certainly never left from any other (`TrackerError.Left`); take an answer to a
  guest for a refusal of the token; give only texts that are fit to be shown (`external.Shown`), and name the values a section cannot hold instead of leaving them out unsaid.
- MUST know in `Find` a place without a short id by its name and its maker, the newest first, and never give one that is said to be another's.
- MUST NOT delete, change a column, repeat `Create`, keep the token, or put a word of the tracker or the token into an error.

**BoardSource** (`domain/lead`), what a commit says of the board, and the section for it

- MUST read from the commit alone; tell a file that stops the runs (`process.ErrInvalid`) from a section that cannot be taken (`external.ErrBoard`).
- MUST read what `WithBoard` gives back by the code that reads the default branch, and take its digest from that; refuse with `UnwrittenError`, the section in it, where the rest of the
  file would mean anything else than before.
- MUST NOT write a file.

**Channel** (`domain/external`), the channel of the team

- MAY make several requests to read, each in at most 10 seconds.
- MUST send a message by one request, letter for letter, with no markup, no preview and nobody told by name; answer `MessageSent` only with the number the
  service gave, `MessageFailed` only when the request did not leave the Mac or the service named an error it gives before it posts, and `MessageUnknown` for all
  else; and tell the time by the clock of the service.
- MUST give of a message by somebody else no text, and its link and the addresses in it only where it stands in the channel and names the owner of the token as a person; and say
  when a channel holds older messages than those it gave, or a thread more.
- MUST NOT send again, follow a redirect, read another channel than the named one, change or delete a message, or put the token or a colleague's text into an
  error or a log.

A message in a person's name cannot be called back, and the token may do more than Reel needs.

**KnowledgeKeeper** (`domain/nodes`)

- MAY refuse a patch or a tree it cannot put together, with a reason of its own.
- MUST take the change and the knowledge from their patches alone, in a repository of its own, and leave nothing behind.
- MUST give `judge` the tree that would be sent, and the files outside the knowledge that were changed or removed after
  the change; write its edits into the knowledge's own tree with each document's mode, and give a patch from the base
  that applies and gives that tree.
- MUST give what it was given back when there are no edits, and the error of `judge` as it is.
- MUST write the edited documents into the run's tree as well, and nothing else there or in the project, with no git:
  each a regular file reached through no link that holds the judged bytes or the edit already, its line ends and its
  mode kept. When any of them differs, nothing is written; that is said (`inTree` false) and is no error. A failure of
  the disk in the middle is an error and may leave some of them written.
- MUST NOT decide what may be written, or change anything outside the edited documents.
- `LeaveOut` MUST put each named document back as the base has it, a new one by removing it, in the knowledge's tree and patch first, give
  `judge` the tree that remains, and only then write the run's tree, by the rule above. Here a file that differs is a refusal and not
  `inTree` false: what is sent and the run's tree have to be one. Cut off in the middle and called again, it finishes.
- `LeaveOut` MUST refuse with `nodes.ErrRefused`, and write nothing, a path outside `.ai/knowledge/`, one the knowledge did not change, one the
  change did, and one that is no regular file or whose mode was changed. It MUST leave the report as it is.

**ChangeReader** (`domain/nodes`)

- MAY read the project's repository for its objects and the person's settings of it.
- MUST take the change from its patch, applied to the base, and refuse a patch that does not give its tree: the tree a
  node wrote in may be gone or other.
- MUST write nothing in the project and leave nothing behind, and stop when the context ends.
- MUST count as Jig does, or the receipt reads as stale: its own tree without `.ai/knowledge` and `.ai/specs`, and the
  hash of the difference as git prints it to the person.

**Source** (`domain/nodes`)

- MAY cache by commit.
- MUST take the content from the commit alone, refuse a name that may come to mean another commit, say when there is
  no such commit, refuse unknown and repeated fields, and name the file and the field in an error.
- MUST give in `Knowledge` the documents, the files they link, every path of the commit with its hash, and a YAML reader
  that names each fault, by its line where it has one, and never panics; refuse a link or a file in place of a folder as
  `knowledge.ErrInvalid`.
- MUST NOT read the working tree, reach the network, run hooks or filters, or decide which process is allowed: that
  is `domain/process`.

## Example

`adapters/store/sqlite` refuses a change of a finished row with a trigger, although `domain/nodes` never asks
for one: its test writes plain SQL past the domain.

## Rationale

The rules about moves live in one place, `domain/nodes`; the store is the last guard of the history. Exit codes
and zeros of the agent CLIs are not to be believed (feature-cli-capabilities). A project must be able to go back
to Jig without loss.
