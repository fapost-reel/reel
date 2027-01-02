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
  - "domain/external/**"
  - domain/nodes/external.go
  - cmd/reel/switcher.go
  - domain/nodes/reviews.go
  - domain/nodes/board.go
  - domain/nodes/channel.go
  - domain/nodes/incoming.go
  - domain/nodes/trackers.go
  - domain/nodes/defect.go
  - adapters/delivery/laravel/resources/js/components/Defects.vue
  - domain/artifacts/defect.go
  - adapters/delivery/acts/defect.go
  - adapters/delivery/laravel/handlers/runs/defect.go
summary: How the leader carries a run in the daemon, what a stop, a crash and a database error do to it, and what is known not to work.
reviewed_at: 2027-01-02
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

- What a stop of the daemon would cut off is `Engine.InTheWay`: the running runs, read from the store, but for one with no
  unfinished attempt once the gate is shut, and what is counted in
  memory while it is under way (a script after a merge, a dialog, a conversation about a step, the reading of an issue, a look at a board, a message to the team, a merge, an update of a branch, the
  sending of a change, the leaving out of a document before the sending, the connecting of a folder, a project being made in a tracker). A new way to begin such work passes `Engine.Enter`, or "This Mac" says that a stop is safe when it is not.
  `Enter`, `MayBegin` and the write of a run's row also ask whether the person trusts the project (`ErrUntrusted`, adr-20270101-a-person-says-once-whether-they-trust-a-project): the autopilot passes over one without a yes in silence.
- The same entry is a gate that a switch of builds shuts (`nodes.WorkGate`, shared by copies of the engine, in memory only). While
  Reel waits to switch (`Drain`) new runs, dialogs, conversations, readings of issues, looks at a board, messages to the team, connecting a folder, making a project in a tracker, the leaving out of a document and whatever would set a waiting manual run
  going are refused with the reason, and so are the next stage of a running run and a script after a merge; merges, updates and sends of finished runs go on, and a run that runs may be replaced by
  one of another class. Closed, it lets nothing in; it is closed first and looked at second (`CloseIfIdle`, one writing
  transaction). A run asks twice: early (`MayBegin`, before the task's folder, the fetch and the tree) and in the transaction that
  writes it running (`domain/nodes/gatekeeper.go`), which every write of a run's row passes. The end of work under way is never
  refused: the end of a conversation is written, and a manual run it held stays held while the gate is shut. A refusal is
  `ErrShut`, sets no task aside and suspends nothing. A gate that opens again writes no event, so whoever was refused has to look
  again by itself (`lookLater`). No stage begins while the gate is shut: the claim of an attempt asks it in the write that would
  insert it, so nothing is spent. A run between its stages keeps its goroutine, which looks at the gate by itself (`follow`):
  a run let go would stand for ever, since no event would bring it back, and the shared timer of `lookLater` could fire while the run is
  still led. It holds nothing in memory that a restart needs. A script that is due stays due. A wait for a merge is not stretched by a closed gate, which is closed only
  for as long as a switch takes.
- A run held by a red check is continued on a newer commit by `domain/lead/fresh.go`, on the request of the page and not from the loop: the tree
  has no run until it is written, so nothing is made before the sweep of a start is over. The checkout of the old run is taken back after the
  records are written, and once more at a start if Reel fell in between. `Leader.Parting` has to be set wherever a leader serves the page.
- Without stops a run that met the provider's limit or no network stays `running` and `follow` starts nothing for it until the time in its newest
  `run.postponed` (`nodes.PostponedOf`). A suspended project is looked at again when `nodes.TryDue` says so, and `Suspended` is cleared only once the try worked. Whoever
  reads `Suspended` as "nothing starts" asks that too; whoever adds a stop for access decides in `suspensionOf` whether Reel may repeat it
  (adr-20270101-without-stops-a-limit-and-a-suspension-pass-by-themselves).
- Without stops the loop of merges also looks at the sendings that did not get through and repeats them (`domain/lead/resend.go`, `domain/nodes/resend.go`, adr-20270101-without-stops-a-sending-is-made-again-once-the-forge-shows-what-arrived).
  `unsentOf` alone says which may be, and the message to the person asks it too: a new reason to stop at ship is the person's until it is named there. The count of looks is in memory, so a restart counts anew; that they ended is `sending.left`.
- When the store fails to give or take something, the leader has to look again without a new event (`lookAgain`). A
  run would otherwise stand still until something else happens.
- A result is written on a context that outlives the daemon's stop. A stop waits up to 15 seconds for an agent and 30
  for ship. After an ordinary stop the run takes its next attempt at the next start; with none left it waits, in
  every mode.
- At a start, and before every claim, each lost attempt in the run's tree is proved stopped, once (`attempt.gone`). Not knowing means waiting
  (adr-20261225-a-person-pauses-a-run-and-stops-a-stage).
- Why a run waits with an unknown outcome is read from the attempt's event, not written at the wait (`nodes.LostWhy`): so old records say
  too that Reel itself stopped, and how often the stage was repeated before, never by whom. The words of that event must not change.
  Where the record holds no cause, as when the agent's own program was lost, the page and the tools say "no data".
- A start puts the tree of a lost attempt back only for a repeat that is due (`Engine.WouldDo`, the facts of `lost`): the process proved
  stopped, the change kept (`change.kept`), the files put back, and only then the attempt written as unknown. Until that last write the attempt is
  active, so a crash in between spends no repeat and the next start goes on. A change already kept is never kept again: the
  tree may be half put back. If that cannot be finished, the reason says that the files may be a mixture.
- "As the stage found it" is what git sees. An ignored file that the attempt moved or deleted does not come back, and where it removed a `.gitignore` that
  ignores itself, the files that one hid are taken for the attempt's: they are in the kept change and not in the tree.
- Whose a file is, the disk says and not a list of git: before a put-back every path it would write is looked at on the disk, and what lies there has to be in the
  kept change by that very name and byte for byte. A snapshot of git goes through the filters of `.gitattributes` and passes over some files. So where a
  repository has `eol=crlf` or `ident`, a changed file of that kind is not put back and the run waits for a person.
- The contents of the attempt's start that are in no commit lie in `start` of its state directory, which `Discard` removes last. Its agent could write
  there, so only the name counted from the files is believed.
- Each attempt has a context of its own under that of its run, so a stop of a stage ends it alone. A stop recorded between the claim and
  that context is found by asking once more right after it is made.
- Reel's own fault in an attempt is written as an unknown outcome: a repeat would spend tokens and meet it again.
- A task with no class is taken like any other, and what could stop its work from being sent is asked first, as if its route sent it.
- Before a token is spent, a manual start in the checkout asks everything that is known to stop it: the checkout is clean and,
  unless the level is a commit, its commit is in the remote's main branch and the account can push. What Jig's files hold
  against it (`Tasks.MayStart`) is asked before git and the forge. The list of tasks on the page asks the same.
- The queue and the page of a run that can be run again say beforehand what a manual start would refuse. `StartManual` and
  `TaskStarts` go through one function (`Leader.startable`, `domain/lead/start.go`), so a new question of a start goes there and is
  said too; the route is asked by `nodes.TaskRoute`, which `Engine.start` asks as well. What is of the checkout is asked once for all
  tasks of a look, and an account to choose is no hindrance. A checkout behind the main branch holds no start, only a commit that is
  not in it. Not asked beforehand: whether the forge has the run's branch already, and
  whether the project's texts of instructions can be kept.
- Which version of Node, PHP and Python the project asks for, and which the sandbox finds, is compared at the same moment, by hand, for the queue, for a small fix, a breakage and a run continued on a newer commit
  (`domain/lead/programs.go`, adr-20261226-an-old-program-stops-a-run-before-it-starts). What is only told is `run.programs`.
- Ship refuses a change with a file under `.ai/workspace/` or `.ai/runtime/`, or with `.ai/config.local.yaml`, which may hold a
  token, instead of leaving it out: a tracked one is a mistake of the project that a person has to see.
- A node's shell is a login shell, and macOS puts the directories of `/etc/paths` first there. The runtime puts
  its own search path before them again; without it an old Go in `/usr/local/go` won over the one in Homebrew.
- A P0 or a P1 is repaired twice by Reel in every mode; then the run waits, holds no slot and counts as no failure
  (adr-20261223-a-review-is-repaired-twice-before-a-person-is-asked). The deferred and dismissed findings are told in the
  pull request's text under **Deferred findings** and **Dismissed findings**, and the deferred ones in the commit too. They come from the ledger, which does not move once ship
  has begun; at the stop before it, leaving a document out may defer a minor finding again. What the route left out, a hotfix, a lowered class or a plan
  nobody checked, is told under **Route** in the pull request's text, from pinned records alone, so a repeat of ship sends the
  same text. A failure is named there by its kind only: its message may hold a path of the person's.
- A risk test that was not seen red, with its reason, and the test of a hotfix's bug are told there too.
- A yes given by Reel to a design, a design nobody else read, and what the run's tree was not given are told under **Route** too.
- The title and text of a pull request say what changed and why, what was checked and what was not, and what a person
  has to see before the merge; no report of a stage is put into them, and the proof of a criterion
  stays in Reel (adr-20261230-a-pull-request-carries-a-short-summary-and-the-proof-stays-in-reel). They are made of the knowledge report's front
  matter and lists, the verification's criteria and Reel's own records (`adapters/runtime/ship/body.go`), so what a
  person has to see is not left to the report.
- At the stop before ship a person may write both. Their words are a decision `wording` of the run, no yes, and stand
  for the one text they were written over, named by its digest: a finding or a waiver that came since shows Reel's own
  again. A person may take out of their text what Reel names there, a finding or a criterion nobody checked among it: the
  edit is theirs, and the text is sent as they leave it. An older build would send Reel's own over a sending that was
  begun with a person's and could not finish it, so migration `0035_wording` has it refuse the records.
- At that stop a person sees the changed lines of every file, from the commit that would be sent, and may leave out a document that the knowledge stage
  alone wrote, or send the work back with their words (adr-20270101-a-person-leaves-a-document-out-and-sends-other-work-back).
  What was left out is a decision `leave_out` for each document, told to every stage after it, and no record lifts it: whether it is still out is read from
  what would be sent (`notSent`, `domain/nodes/leaveout.go`). The run waits again at a new node of ship, whatever its level has become. The report of the
  knowledge loses what it says of such a document where the pull request's text is taken from (`artifacts.WithoutKnowledge`): a new field or section of
  the report that `body.go` reads has to be added there.
- The answer of `/runs/{run}/preview` has two readers, the page of the run and the page of a release. Both take the type `Preview` of `types.ts`.
- An action of the page names the stop it answers by node and by the number of its `run.waiting` event: a repeat may
  wait at the same node again. The check and the action hold one lock, and nothing but an action moves a waiting run, without stops also a repeated sending and the try of a suspension, which name the stop or ask anew in their write. The
  answer about a merge names the commit that was shown: a run that has ended has no stop.
- The scheduler starts only after the recovery: the sweep takes a tree without a run for a leftover, and one is there
  between the making of a tree and the start of its run. The queue is read again after the tree is made, and `StartAutopilot`
  asks what the database knows once more in one transaction; a refusal removes the tree.
  A press that makes a tree itself, for a small fix, a breakage, a release or a run continued on a newer commit, is refused until the recovery is over (`Leader.swept`). A test that
  calls `Swept` says so too early while its leader starts: it waits for the start first (`started`).
- Whether a run is shown first is decided in one place, `change.sending`, from the level, the run's mode and whether it resolves a conflict.
- In a manual run Reel writes its own fields of the consolidation into the documents of the person's checkout
  (feature-knowledge).
- The merge of a manual run, of any change that raises the version
  (adr-20261223-a-raised-version-waits-for-a-person), of a run that left a check to CI
  (adr-20261224-a-person-opens-this-macs-ports-to-the-checks) and of one whose work Reel did not check itself
  (adr-20261226-work-reel-did-not-check-waits-for-a-person) waits for a person after `pull.ready`, with no look at the forge meanwhile; the limit of the wait
  counts from ship until they are asked, and from their yes, "Check again" or a look of Reel's own after it. It ends a wait for checks, never one whose checks
  have passed: a Mac that slept all night still asks, or merges what was allowed.
- Without stops only a raised version is asked about. The rest is merged once its checks have passed, after `merge.unchecked` has named what did not
  run here, and a question of before is taken back by `pull.unasked`
  (adr-20270101-without-stops-reel-merges-what-it-could-not-check-and-writes-it-down). Who is asked is decided in one place, `due.asks`.
- What Reel checked itself is the last `checks.ran` of the run, written with each verification: `all`, `none`, or `part` and the profiles Reel
  does not run. No event, or another word, is not known and holds the merge. The leader says whether it asked for checks (`Result.Checked`), and
  the lines of Reel's section say what ran (`artifacts.RanHere`): whoever changes a line of `domain/verify` keeps its `ran_test.go` green.
- A file named `demo` in the data directory keeps the daemon from leading runs: `reel-demo` fills such a directory with
  runs of a fake executor, and a real agent would carry them on.
- The level is read again in the transaction that claims ship, right before anything is pushed or written, and before
  a merge. A change after such a look comes too late: that is a moment before a push and the few requests of a merge.
  A yes to what was shown is used up when it would be something else now, and the person is asked anew.
- A run that began at the level merge and was sent under a nearer one gets its `pull.left` in the claim: a level that
  is raised later is no yes to that pull request.
- What waits to be merged is every completed run of that level whose last of `pull.merged`, `pull.left` and `pull.again` is not one of the first two, so a
  restart loses nothing. One that a person holds (`pull.hold`) ends as merged or left once the forge has said how it stands; a fault that
  does not go by itself or a lowered level ends it too, with a reason that says it may have been merged, but not while the forge says it is merging. The forge is asked how the pull
  request stands before every merge: an answer that was lost may have merged it. A look comes every 30 seconds and starts `gh` twice, four times when it merges. A merge needs
  two green looks in a row, since GitHub lists a check that waits for another one only after that has ended, and the
  checks are read once more right before it.

- An update of a branch that fell behind is written as `pull.update` before it is pushed
  (adr-20261223-a-merge-follows-the-latest-checks-on-an-up-to-date-branch). Its commit is the pull request's from then on: `PullOf` takes the
  question and the yes back, and a branch that still holds the commit before gets the recorded update again.
- What is known of a run that waits with an unknown outcome is asked when the page shows it (`domain/lead/outcome.go`), a
  request of its own that is kept nowhere: files and the forge move on after a crash. It stops no process that may be the
  work and writes nothing. A process has ended when every lost process of the tree is proved so, those of closed runs too;
  only then is the tree named and compared with the attempt's `executor.tree`, since naming it stops what runs under the
  attempt's mark. There is one look in a tree at a time, of a minute at most; the claim of an attempt and the end of a
  run cut it off and wait for it first. An error, a timeout or a silence is "not known", never "changed" or "none".
- Of a lost sending both the person's repository and the forge are asked, whatever the level is now. A branch or a pull
  request is the run's only by its commit: the one its `ship` recorded as pushed or branched, else the one that a
  preview makes. None is made when the level has crossed between staying on the machine and going to the forge since the run began: the text
  of the commit may be another one, so whose the branch is stays unknown. So it is with a person's words for the pull
  request where no pull request is opened now or was then.
- A paused run is told what changed around it (`domain/lead/changes.go`), by a request of its own that shares the one look
  in a tree with the above: `Resume`, a cancel, the end of the run and the daemon's stop cut it off and wait for it before
  anything begins there, and a press waits for nothing. As a pause begins, Reel writes the files that differ from the run's
  base into the journal (`run.files`), once, only while that pause holds; without it the files are "not known", so a pause
  an earlier daemon did not note stays so. Without that measure a half written file of a failed attempt would pass for
  somebody's edit, since any stage may write. The record of over 2000 files keeps the tree alone.
- Main is held against Reel's copy from where the two parted, through a bare repository that borrows the objects of the
  person's repository and of the copy, so neither is written: it lives for one look and no run stands on it, so a cleaning of the person's
  repository can spoil no more than that look. A run begun on a commit only the person has is compared too.
  The fetch is one for a project, goes on by its own limit whoever stops waiting, and ends with the daemon; a look waits 15
  seconds for it and then says what the copy says, with the time it was fetched (`reel.fetched` in the copy's config; an
  older copy has none). At the level commit nothing is fetched and no copy is read. "Nothing changed" is said only when
  every part is known and empty.
- The documents are those `knowledge.given` names for completed attempts of the run's chain, held by their hashes against
  the default branch. The run goes on with the text it began with.
- Unlike Jig's report of a resumed task, no count of files not in a commit is told: Reel never commits in a run's tree, so
  it would equal the change.
- The history of interventions on the run's page is read from what runs record anyway (`nodes.History`): the decisions of
  the run and of those it replaced, and the events by which Reel settled something or a person stepped in without a
  decision. A kind of record that the page does not know is shown as it was written.
- "Cancelling" stands only while an attempt is at work. After a cancel whose attempt was lost the run waits, and closing
  it is the one way on.
- How many places are taken is counted by one rule, `nodes.PlacesTaken`, before the default branch is fetched: a merge that
  lands during the fetch must not let a task start on the base before it. The machine's limit counts running runs alone.
- The queue is read in two layers: `adapters/tasks/jig` follows `jig queue next`, and `Engine.Queue` lays over it Reel's own runs,
  which Jig does not see. The first differs from Jig in this: a task whose
  `task.md` or journal cannot be read is held, a base branch comes from a commit, a person's own `checkout.busy_ttl` is not
  read, and of repeated lines of one task the first counts.
- A task waits until what it depends on is merged (adr-20261223-a-merge-releases-the-tasks-that-wait). A merge of a run of Reel,
  whoever made it, stands in Reel's journal alone, since Reel writes no branch into Jig's files. It does not count at the level commit, where nothing is fetched before a run.
- A hotfix runs alone, one Jig works on and a running one of Reel alike: its project takes nothing new and lets no other
  answered run go on, and wants no place of the machine for them. Runs under way finish. A stopped hotfix holds nobody.
- Answered runs of a project go on by the priority of their task, then by the earlier stop.
- Which projects get the machine's free places is decided on the loop of the queue before any look starts, since each look
  has a goroutine of its own. A project that cannot start wants no place, so it holds no other up.
- A tree is made from the repository that has the base, which may be Reel's copy; what `worktree.carry` and the profiles name is
  always taken from the project's folder, the only one that has it (adr-20261224-a-runs-tree-takes-what-the-profiles-name).
  What the profiles name and the tree did not get is written after the start as `run.left_out`; when that fails, the daemon's log has it.
- A change of the team's file, a set of decisions on knowledge, a set of roadmap edits and the section `board` a person set up are no runs. Each is recorded with its commit and branch before the first outside step, and each
  step does nothing when it took effect already, so a restart goes on with it. How its pull request stands is judged by the
  same function as a run's (`judge`), and right before the merge the default branch is read anew: when it no longer holds what the
  person saw, the pull request stays open (adr-20261224-decisions-on-knowledge-travel-as-the-teams-file-does).
- "Check again" and, without stops, a look of Reel's own (adr-20270101-without-stops-reel-looks-again-at-a-pull-request-it-left) write `pull.again`, and whoever asks whether a wait has ended has to read the newest of the three events, not whether
  one is there: `PullOf`, `PullTalks`, `RunFilter.Unsettled` in both stores, the page. A task taken back from `ready` meanwhile stays `active` until
  the merge closes it. A pull request a person merged themself is found merged at the first look after the press.
- Every finished run of the level merge must come to `pull.merged` or `pull.left`: until then one of the autopilot keeps
  new tasks waiting, also while a person is asked about a raise of the version, but for one without stops that is asked or that Reel looks at again by itself.
- A base is bound to the level it was chosen for: a level moved before the start refuses it. Whether a commit is in the
  default branch is decided by a repository that has the forge's present tip. The setting `reel.from` in a copy's git config says which
  repository and branch it was fetched from; without a match its last ref counts for nothing.
- A ready run whose base is in no repository any more is closed with the reason: left alone it would keep every new task
  waiting. Only two fetches that succeeded, a pause apart, and did not bring the base back count as proof; a failure of any
  kind leaves the run as it is.

## Pull requests Reel does not merge

- `domain/lead/watch.go` watches every completed run of a trusted project with a pull request that neither has `pull.merged` nor `pull.unwatched` and is not waited for by the
  loop of merges: at the level Pull request, left open, or while the person is asked (adr-20261225-a-merge-counts-whoever-made-it). Its schedule is in memory: a
  restart looks at each once more. Of those that are due the one whose own time between two looks runs out first goes first.
- A merge found on the forge is written by `Engine.Landed` alone, with the forge's time in `OccurredAt`; `Engine.Pull` writes the merge Reel just made.
  Whoever compares times of `pull.merged` has to choose between the two of the event.
- The records of scripts carry their moment; none means `merged`, as records from before `opened` have none.

## What a merged run broke

- A person marks a merged run on its page (`domain/nodes/defect.go`). Merged is the run's `pull.merged` alone, never its status:
  a completed run whose pull request is open takes no mark. No agent and no tool marks, takes back or names a task; the tools
  show the marks. Nothing waits for a mark, and it files nothing by itself.
- The records are decisions of the run: `defect` (`marked`, `taken_back`) and `defect_task`. A mark is named by the number of
  its decision, and the records after it begin their reason with that number. The newest task of a mark holds, and takes the
  place of another only knowingly: none is filed while the mark's task is under way or merged, nor by a form filled in when
  the mark had another one.
- "Not marked" is said of a merged run without a standing mark. It is never "no defects": nobody may have looked. Where a
  mark was taken back the card says so, not that nobody said the run broke anything.
- The task that mends a mark is filed from the page's form and then goes the ordinary way (feature-new-task-page). One whose link
  could not be written stands all the same: the page offers to file one again, and the daemon's log has the fault.

Jig writes such a thing as a finding of the task, `--found-by after-merge`, closed as `dismissed` when mistaken. Reel binds it to
the run, asks for no severity or place, and takes it from a person alone.

## Stages outside Reel

- An external stage begins and ends as events of a completed run (adr-20261225-an-external-stage-is-events-after-a-completed-run): a restart changes nothing, and
  its time counts from the event.
- The reviews are read by a loop of their own (`domain/lead/reviews.go`), with the schedule of the watch: every pull request a run of a trusted project sent, at any level,
  until its end was read once (adr-20261227-review-rounds-are-counted-from-readings-of-the-forge). The reading after the end is due at once. A stage that
  waits for the approval and begins only after that last reading ends by it, in the transaction of the person's press before it.
- A failure that may pass, such as a lost network, is written after a day, which is counted in the records over restarts (`Engine.Silent`); one that will not, at once. After the end only the second closes the reading:
  its reason begins with `over: `, so a day without a network never loses the last words.
- A reading is an event of the run and no move of it. Whoever asks for a run's last event asks `nodes.LastMove`; whoever asks for the family `pull.` names
  the kinds it means, since `pull.reviews` may come at any time.
- It begins only where the run opened a pull request. When the outcome of ship was unknown, it begins with the end of the repeat, and never
  in a run a person closed, though a pull request may be open.
- A merge, a closed pull request, a conversation about the run, a closed task or a new run of the task leaves the wait as it is: only its signal
  ends it.
- Its beginning is told beside "Run ended", not in its place, since that one carries the count of the findings; at the level Merge, where
  "Run ended" is silent, it is told all the same. One begun by the person's own press is not told, nor one that ended before the message was sent.
- One with `approved` is told at its beginning only where no approval can be read any more. Else it is told once, by the first reading, or failure to
  read, after which none can.

## The card of an issue

- A loop of its own (`domain/lead/board.go`) opens the board once for all cards of a project that are due, one project at a time, so a board that hangs
  holds only the boards of other projects, for three minutes. When that was too short for all cards, those left are due still and come first at the next look, and no
  silence is counted for them. Before the first reading it stops what a killed Reel left of a server: a late call could land after it.
  While that cannot be stopped no card is read but over HTTP, where nothing is left behind, and it counts as silence of the board.
- By which port a project's board is reached is told by the yes, which keeps the address (`external.Leads`). So the projects that share a token are known without their
  branches.
- The tasks of a project are read again after each answer of the server, since one of the same issue may have begun meanwhile.
- The events are written under the newest run of the issue, and the card is folded from those of all its runs. A move that was begun and has no reading after it
  is a move cut off: a reading at its goal, where the newest event wants the card, or, after a move forward, further on settles it, any other asks, also when no event leads the
  card any more. An error of the call itself says nothing of where the card is.
- The yes is looked at again after the default branch was fetched, right before the server starts, before each card, and once more before each move.
- A token of a tracker is saved for the text that was shown and allowed, or for the address the person typed in the setup of a board, once the tracker said whose it is. Its address is written before the Keychain gets it, with no
  name, and the name after: a Reel that ends in between leaves no token that nobody sees, and none under the name of another. A new token clears the waits of all boards.
- A press of "Move" is an order that stands until a reading finds the card there; it falls when the card is no longer where the page showed it. "Leave" makes the
  present column the record.
- Where a card belongs: at a stage outside that waits and is named; else at `merged`, once merged and with no named stage ahead; else where the newest event led.
  A started task without an event since the yes holds the card, since Reel does not know how far it is. A task folder that cannot be read counts as open once
  a run of that task was there.
- An issue whose tasks are all merged or closed, with nothing left to do, is read no more. A card that no event leads is not read either, and no silence of the
  board is counted for it; only words of silence that were said already are read back.
- A question about a card keeps no run waiting, and a run that goes on or asks about its merge shows both. It is told once; that a board is not read once a day
  for the project, not for each card. The day of silence begins with the first failure, that of reading the default branch included, and goes on over restarts
  of Reel; it takes three failed looks, so that a Mac which slept between two of them has no such day. Where the board answered and gives the card no one place, that is no silence: it is
  said at the first look, also right after a move of Reel's own, and leaves the count of silence as an answer does. It is the same event `card.unread`, marked `unclear`, and every text about it says that the board answers: the person is told
  of each such card for itself, and once a day for the project of what is so for every card, a column that is gone. The message leaves the reason to the page, since it names columns. A reading ends the count at once, whatever comes of the move after
  it, and so does a time in which nothing led the card.
- Why a card or the reviews are not read is said in the words of the last failure: "no token is saved" is false once one is, though something else fails by then.
  They are written again only when they differ. The words a service counts by are left out of that, the number of a request, a port or a time, and so is the last word
  of two texts that were cut, and so are the names Reel makes up for one look. The code of an answer and a name that ends in a digit are not (`external.SameWhy`). The same holds for the sources of review requests, for
  one request and for the team's channel. Nobody is sent a second message for the same silence. A tracker that was silent for the whole time of a look is the reason of the cards after it too.
- A column outside the list is anybody's text. It is shown on the page alone, cut to 100 characters: no message and no answer of Reel's tools names a column.
- Next moves cards too, once a person said yes there: its records and its yes are its own, so both builds allowed at once would move the same cards. It moves none over
  HTTP: the tokens stay with stable, and a yes to such a board is refused there.

## Messages to the team

- A loop of its own (`domain/lead/channel.go`) asks the person about what is due, says that a sending cut off by the end of Reel is unknown, looks for it once and
  reads the thread of a request while its pull request is open. Only the press sends, not the loop.
- What is due is decided in the transaction, from the records alone; the network is asked only then. With no token nobody is asked and nothing is said of
  it; the failures before such a time, or before one in which the team had no text for it, are forgotten. A request that was sent already is the exception: that its thread is read no more is said, also to a person who took the token away themself.
- The events are written under the newest run that sent the pull request and folded by its address: a second run with the same address asks nothing twice.
- "Fixed" is due when a commit was pushed after the last review of a person, not of a bot, and that review is newer than the one already asked about.
- The question about a pull request that is merged or closed is over, except for that about the merge. A message that is being sent keeps a newer moment
  waiting, for a minute at most.
- A yes given on an old page is refused by the number of its question. An answer that arrives after the person said "It did not arrive" is believed, unless the
  message was sent again meanwhile.
- A look at the channel that fails at the press is `channel.failed` too, though nothing was begun: the reason and the text the person left stay above a reload.
  With no token, or with a locked Keychain, the press is only refused.
- Nothing is said of a channel where no section is known to be: most projects have none. With the forge silent what this Mac holds of the branch tells that, Reel's copy
  and then the person's clone, since either may be the older one.
- Failures are counted for each message apart. Counted for the project, single ones of different weeks would add up to "a day of silence".
- A reason that is said names what it is about: a message, a moment, or with neither the thread. It ends with that, so a reading of the thread takes back its own reason
  alone. Once the pull request is merged or closed, only those of the word about the merge and of a message that is still looked for stay.
- Why nobody was asked about an answer is over when none is due any more, since the reviewer looked again, and of any moment when the team took its text out: a
  `channel.unread` without a reason says so, and is told to nobody. Where it was only too late to ask, the reason stays: it says why nobody was asked.
- A reading of the thread with nothing new is written only when it is the first, so that the page tells "Not read yet" from "No reply or reaction yet", and when it ends a
  silence. It says of nobody that they answered.
- A lost message is not taken for another of the same words. That other counts only in the same channel and where it was sent within six minutes: one of long ago would keep
  every later one from being found.
- A failure that may pass is said after a day of silence, as for the board. Where the moment itself would be over by then, it is said on the last look before that:
  else the person would never learn why nobody was asked.
- The press that sends takes no lock of the page's actions: Slack may take half a minute, and the records let one press through. The other answers about a message take it.
- The page of the journal says what happened in a sentence: a draft stays in the record. No message to the person names the channel or holds the text.
- `asks`, `heard` and `unread` are no work that going back to the previous build would lose; whatever was sent, skipped or answered is.

## Review requests to the person

- A loop of its own (`domain/lead/incoming.go`) looks at each project, the channel first and then the forge, since the forge is asked about the addresses the channel named. A
  failure of one does not stop the other, and one pull request that cannot be read stops none of the rest.
- A mention waits in memory until its pull request was read, however long the forge is silent. Then it stands in the record: the channel is read seven days back only, and a
  restart would else forget why there is a request.
- Whether a project names a channel is read from what this Mac holds of its default branch. Only one that does is fetched, every five minutes: else each connected repository
  would be copied to learn that it has none.
- A channel that was silent and is looked at no more, since the team took it out of the file or the person took the token away, is silent no longer: `incoming.read` ends that,
  though nobody read it. Else the page would never say again that nobody waits. The failures before that are forgotten too, or the first one after it would be "a day of
  silence". A project that was disconnected or whose git was held keeps the count of each thing it looked at: nothing records when the last look was.
- What the channel alone told of is asked about by every folder of the repository in use as the same account, also once the folder that recorded it is disconnected: no search
  finds it again. Nobody is told twice. One that ended meanwhile is recorded as done, or it would be asked about for good.
- What is new is counted against the last record, not against a list of what was seen: another state, or a later review of the person. So a second round between two looks is
  told, and pushes that cannot be read for a moment tell nothing twice.
- "The first look at a source" is since the project was connected last, by the source's name: the repository and the account, or the workspace, the channel and the person. Another
  account, another channel or the token of another person begins anew.
- A pull request that could not be read when it was found is kept with the reason. When it turns out to ask nothing it is done, or "no data" would stay for good.
- A project with git held, or without a yes of the person, is passed over.

## Scripts after a merge

- A loop of its own (`domain/lead/after.go`) looks when the journal tells of a merge, a pull request opened, a script or the yes. For each project it fetches and writes what runs for
  each moment of a run (`opened`, `merged`), and runs one script at a time; projects do not wait for each other, and merges and the queue wait for none.
- The records are events of the run (`script.*`), read by `nodes.ScriptsOf`. A state is named by the number of its event: a
  press and a start are a compare-and-write on it, so a second press, or an old page, does nothing.
- A start is written before the tree is made. Whatever dies after that leaves an unknown outcome; at the next start its
  processes are stopped by the mark and its tree removed only then. The sweep of trees passes over those of scripts.
- Right before the process starts the records are asked again: a Stop or a taken yes while the tree was made keeps it from starting.
- A list that cannot be taken at a merge runs nothing for it, also once it is mended; the run and the list of runs say so until
  the person leaves it.
- When the daemon stops, a script gets 5 s and is then stopped; its outcome is unknown.
- The fetch is the one of the autopilot (`Bases.Fresh`), so what runs may hold what was merged after. A network failure writes
  nothing and is tried again after the pause.

## Messages to the person

- Which event is told, on which channel and in which words is decided in `domain/nodes/notices.go` alone; a new `Need` without a line of its own
  fails `TestEveryNeedHasItsLineAndThePersonsOwnStopsAreSilent`. A person's own act (a pause, a cancel, "leave it open", a held merge) is told back to nobody.
  A conversation about the run is their act while it lasts; one that broke off is told (feature-stage-conversations).
- The selection reads the records alone, never a file, and always moves its cursor: a damaged text or event costs its own message and
  no other. The title and a question are read only when the message is sent, and Reel's own words stand in for what cannot be read.
- A run that is to be merged by Reel says nothing of its end when it completes: that is the merge, or a pull request left open. A stage outside that begins
  then is told, by the rules of such a stage.
- `notices_after` started at the end of the journal when the table was made: an update of Reel tells nothing of the past.
- A path is told by its beginning, so some of it can stay in a message: what follows a space in an unquoted path, a path in no known root that is joined
  to what stands before it, as in `log./work/x`, and one inside a web address.
- A test message of Telegram leaves no record and takes no warning away: it says nothing of the message that was lost.
  A test that macOS took does take away a refusal from before it, since notifications work
  again and the red line would only mislead. When it was is kept on the machine (`desktop_shown_at`), not in the journal. The next refusal
  shows again.

## Checks in a container

- Where the checks run is asked before a tree is made (`take`, `ready`) and at each attempt (`request`); the stage's mark `Place`
  says whether a run asks at all (adr-20261225-checks-run-in-the-container-a-person-allowed).
- The set of held projects is filled at the daemon's start from the store before anything runs git, and what a check of a lost
  attempt changed is compared then (`CompareGuards`), again after its processes are proved gone, and by `Recover`.
- While git is held: the autopilot is suspended, a start by hand is refused, a stage of a running run fails as a configuration
  fault and waits, and the loops of merges, watches and changes of the team's file pass the project over.
- A tree of a run placed beside the project is left there after a failed or cancelled run, as in the data folder.

## Review files

- What review finds reaches Jig as two files of the task's folder, `findings` and `receipt`, for a run whose route has
  `re-review`. Reel's ledger is the truth and the files mirror it (`domain/nodes/receipt.go`): written after the
  transaction that moved the run, never inside one, and again by `Recover`. A row is Reel's when its place, text, finder
  and round are those of a finding; every other row, and one whose status or reason was set through Jig, is left as it
  is. The receipt is signed once no reader can follow, and is written first, naming the ledger to be, so that a crash
  between the two reads as stale.
- On a gated route the receipt pins the hash of the design the yes was given to, taken from Reel's records and not from
  `design.md`. So the order of the two writes does not matter, and a file that is missing or was changed since reads as
  stale.
- After a merge a run that read its change closes its task only when the journal says that the receipt of that reading
  stands in the folder: the writing is tried once more, and then the task stays open with the reason, so that no receipt
  of another review closes it. A hotfix has no review in Jig's route, so none is asked of it.
- A receipt Jig signed later, or over a fix (`fixes`, `evidence`), stays: only its `findings:` line moves.
- A writing that fails stops no run: the journal says `task.review_not_written`, with no path in it, or
  `task.review_written`. Jig's own commands claim no revision, so a write of theirs in the very moment Reel replaces the
  file can be lost.

## Project checks

- Before the agent of a verification Reel runs the project's checks in the same attempt (`adapters/runtime/claude-code/checks.go`);
  what runs and what it comes to is decided in `domain/verify`. The route's stage says so (`Checks`), so a run begun before
  goes on as it did.
- Before them the journal tells what will run (`plan: …`), and a change of documents that nothing reads runs none and has one line
  (`domain/verify/explain.go`, `inert.go`; adr-20261224-a-change-of-documents-no-check-reads-passes). `Request.Search` is asked before any command: the first one empties
  the folder git works in.
- A green result is recorded in `green/` of Reel's data folder, and a repeat over the same tree but for documents no check reads says
  so in one line and runs none (`domain/verify/carry.go`, `carry.go` of the adapter; adr-20261224-a-green-result-is-carried-over-documents).
- When they passed, the risk tests are proven in the same place (`domain/verify/evidence.go`, the copy in `evidence.go` of the adapter;
  adr-20261224-reel-sees-a-risk-test-fail-without-the-change). Those of node, php and shell are read from the runner's report (`witness*.go`;
  adr-20261224-a-test-of-another-stack-is-red-by-its-runners-report).
- A red `go test` is repeated in a copy without the change (`domain/verify/before.go`), and what was red there for the same reason is `blocked` and waits for a person with that reason
  (adr-20261226-a-check-red-without-the-change-is-for-a-person). The stage's mark `Compares` says so; with it the base's changed files are read before the first check of every verification.
- After a red one the agent does not run, and the change goes back within the repairs of review. The section `Nothing to repair` of an author who left the tree alone ends them early for the red they saw; another red is repaired
  (`redNow`, by check, package and file; adr-20261231-a-refusal-and-an-authors-word-excuse-only-the-red-they-are-of).
- A verification says in rows what its result rests on, and Reel reads the fields alone. A row `unproven` waits for a person with no repair; with only rows `ci` open the work is sent (`artifacts.DidNotPass` alone says what may go on), and
  the check each names (`checks.named` in the journal) has to pass on the commit before a merge. A result its rows do not bear out is refused (`artifacts.CheckGrounds`, the stage's mark `Grounds`;
  adr-20261226-what-cannot-be-proven-here-is-no-fault, proposed). `DidNotPass` also lets through a row `unproven` that ends with a name of `artifacts.CannotRun`, so whoever asks it for a run asks `nodes.GoesOn` with the mode:
  only without stops does such work go on. Reel's section says itself whether a port was refused that the setting would open (`artifacts.NeedsPort`).
- An open row is held to the names the task's documents gave (`artifacts.Names`, the mark `Named`), and what a person accepted by a press has to come back in their words; the words of a press they took back are refused. What the stage is told and what it is
  checked against are read in one place, `domain/nodes/asked.go`; migration `0036_criterion` has an older build refuse the records (adr-20261230-a-row-left-open-names-what-the-task-asked-and-a-press-accepts-it).
- The project's scripts of `hooks.ready` run after green checks in the same attempt, those of `hooks.consolidate` after its agent, or with no agent in a run that resolves a conflict, and those
  of `hooks.ship` before anything is sent (`hooks.go` beside each; adr-20261224-the-projects-scripts-guard-three-gates). The stage's mark
  `Hooks` says so. The leader tells the request the lists, the limit, what was set aside and the task's documents.
- The time of ship starts anew after its scripts, and what would be sent is held to the yes and the level again after them.
- The leader's loop of merges also closes tasks: a run with `pull.merged`, and if a person started it with `task.to_close`, and neither `task.closed` nor `task.left_open` is asked
  about at each turn, so a restart loses none (adr-20270102-a-merge-closes-the-task-of-a-manual-run-too).
  Without trust, or while files of git changed by a check were not looked at, it waits. It also takes a task back from `ready` when its run ended without a merge, so for up to 30
  seconds after a cancel such a task cannot be started.

## Known limits

- A listing of a tree that a crash of the daemon cut off leaves its state directory until the next look at that run.

- The merges of the team's file, of decisions on knowledge, of roadmap edits and of the section `board` are no runs and start no script.
- A merge by a person of a branch that was rebased or force-pushed is unknown, and starts nothing. A pull request at the level Pull request that was
  closed is not watched any more, also when it is reopened. The commits of GitLab's merge request and the time of its merge were read in its documents in part, never on
  a GitLab.

- Where Reel still does less than Jig:
  - it writes no branch into a task's `state`, and closes there only the tasks whose run was merged, by whomever: a T0, a T1, and a T2 or a
    T3 whose receipt names the review its class asks for, unless filed before `route_evidence` or a hotfix of T2, which ask
    for none; a T3 also with a yes to its `design.md` as it is, unless a P0 or a P1 is open or fixed in its `findings`. A T4
    closes with a receipt of its review and a yes, both of its three texts as they are. The task of a manual run merged before
    adr-20270102-a-merge-closes-the-task-of-a-manual-run-too a person closes. The receipt is current on the branch Reel sent, unless consolidation
    added to a document a path or a domain the change matches: Jig calls it stale then, as it would its own. After the merge
    it is stale too, so a person who closes a merged task by hand signs it first: `jig task receipt <id> --stage review` (`architecture-review` for a T3),
    `jig context acknowledge`, then `status ready`, `knowledge_consolidated true` and `status consolidated`. Reel signs
    no receipt for an empty change to spare them that;
  - a P0 or a P1 of a run that was cancelled or failed stays open in `findings` after a later run of the task is read
    clean: only a reader of its repair or a person ends one
    (adr-20261223-a-review-is-repaired-twice-before-a-person-is-asked). A person closes such a task after
    `jig task finding set <id> <F-id> dismissed --reason <text>`; Reel leaves a row changed so as it is;
  - of Jig's profiles it runs `go`, `node`, `php`, `python`, `ruby`, `rust`, `shell`, `swift`, the layers over them and those with a `verify.sh` of the project's; of
    containers Devilbox alone, with no risk test and no `verify.sh` there; a risk test of Python, Ruby, Rust or Swift is "not proved", since no report of their runners is read;
    a green result is carried over an edit of documents alone, not of comment lines. Under `verify.full_run: ci` a script with no test named after it leaves
    `tests/run.sh` to CI, unless the functions it edits tell who calls them (adr-20261224-a-covered-check-runs-once);
  - a pull request of a change of a shared file that conflicts with the main branch stays open for the person; that of a run is resolved by another run
    (adr-20270101-a-run-of-its-own-resolves-a-conflict-of-the-pull-request), and of a manual run merged only after a yes
    (adr-20270102-a-conflict-of-a-manual-run-is-resolved-too);
  - it cannot send work into an epic, and refuses a manual run of such a task.
- A failed check ends the wait at once, and a re-run counts by itself only when it has begun by the next look;
  later a person presses "Check again": a red check is no reason Reel looks at again by itself.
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
- A task whose `state` is there and cannot be read holds itself and what waits for it. Whether it is a hotfix that Jig works on cannot
  be known, so the others do not wait for it. A prune of the queue takes nothing out until the file is mended.
- That a task is passed over because its class has no route stands only in the daemon's log; the queue page may call it next.
- The merge was tried against a server that answers as GitHub is documented to, not against GitHub.
- Nothing on GitLab was tried against a real one. What holds a merge there and what does not is in
  adr-20261225-a-gitlab-merge-waits-for-every-pipeline-of-the-commit.
- "Do not merge" or a lower level that comes while Reel reads the forge for the last time before a merge, up to two minutes on GitLab, comes too late.
  So does a change of the default branch under a change of the team's file, of decisions on knowledge, of roadmap edits or of the section `board`.
- A waiting merge is stopped by "Do not merge" for one run, or by lowering the project's level. A pull request that was
  left is tried again only after "Check again" or, without stops, a look of Reel's own, which "Do not merge" ends too.
- When the daemon is killed during a push, git may finish it. It ends by its own limit of 120 seconds without progress,
  and a repeat finds the branch.
- A changed git name or e-mail between two tries of ship gives another commit, and the second is refused.
- Proxies and certificates that stand only in the person's git settings are not used for the push.
- A program installed in the home folder is not seen by a run, but for one version of Node from nvm, of Python from pyenv and of PHP from Herd that a person
  chose for the project (adr-20261226-a-person-lets-runs-read-one-tool-of-the-home-folder); `/opt/homebrew/bin` and the system's are.
  Where the project's files name a version of Node, PHP or Python, another one is told before the run.
- A check that needs a port runs only in a project a person opened. What the sandbox refuses is left to CI at the levels Pull request and
  Merge, of a script only the check during which it was refused (`scriptRun`); at the others the run waits for a person, whose ways on are a rework, another try or closing the run. Of Reel itself
  `cmd/reel`, `adapters/delivery/daemon` and the adapters that start a sandbox of their own are always left: they need a sandbox in a sandbox or
  `/tmp`. Its tests that start Jig are red, with the change and without it, where the only Node new enough for Jig is in the home folder
  and nobody opened it: the run then waits for a person.
- Which system CI runs on Reel does not know. Where anything was left to CI it says that tests for macOS alone were checked by nobody if CI is not on macOS.
- A file a person makes in the checkout before the implementation ends counts as part of the change and is sent.

## Decisions and rejected alternatives

- Where a setting stands and how the team's file is changed:
  adr-20261223-the-teams-settings-stand-in-jigs-file-and-a-persons-own-in-reel.
- What is sent and by whom: adr-20261222-reel-ships-the-work-itself.
- Where an autopilot run starts from: adr-20261223-an-autopilot-run-starts-from-a-copy-of-main-that-reel-keeps.
- What the autopilot takes, the level, and who is asked: adr-20261223-a-project-has-one-level-and-the-mode-says-who-asks.
- Marks of defects as decisions of the run. Rejected: a table, a migration for what a decision does already; one mark for a run,
  where a second defect would have to take the first back; a task of a mark filed as a hotfix by default, where its depth and
  priority are the person's to choose.
- One command for the person: adr-20261222-everything-is-done-on-the-page. `reel mcp` is started by an agent's client:
  adr-20261226-an-agent-acts-through-reels-tools-on-a-socket-of-its-own.
- `REEL_REAL=1 scripts/in-turn go test -run TestARealAgentTakesATaskToAPullRequest ./cmd/reel` takes a small task through the route with the
  person's Claude Code and a local repository. It spends their subscription, so it never runs by itself.
