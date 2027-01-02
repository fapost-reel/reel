# Glossary

Canonical ubiquitous language for this project. One entry per term. Use the canonical
term in source code, database schema, APIs, documentation and commit messages.

## Build

One compiled Reel, named by the commit it was made from, seven characters of it, and that commit's time. A build made from
a tree with changes in no commit says so; one made outside a checkout names none. The builds a line can switch to stand in
`builds/<commit>/` of its data folder, each with its program, its checks, its release where it is one, the build it was made to follow where
`make main` made it, and what it said when it was last started.

Informal synonyms: version (avoid: that of a journal event, or of a release).
Use in: source code, documentation.

## Trusted project

A project a person said yes to when it was connected (`trust` is `yes`): Reel runs its scripts and follows its instructions. One with no answer *waits for your answer*, one with a no is
*not trusted*; nothing begins in either (adr-20270101-a-person-says-once-whether-they-trust-a-project). The permissions for a container, a board or scripts are no part of it.

Use in: source code, schema, documentation.

## Release

A commit of Reel's `main` with the tag `vX.Y.Z`, that number in `VERSION` and a section of `CHANGELOG.md` that says what is new.
Stable takes nothing else, but on the Mac Reel is developed on once a person moved it to `main`
(adr-20270101-the-mac-reel-is-developed-on-runs-main-by-a-press). A build of a release has `release.json` beside it and is named by the number alone; `X.Y.Z+abc1234` is any
build, and does not claim to be that release. That a *project's* version is raised is another matter
(adr-20261223-a-raised-version-waits-for-a-person).

Use in: source code, documentation.

## Line

A Reel on a data folder and a port of its own: `stable`, which carries the work and moves to another build only when a
person presses for it, or on a Mac that follows main back by itself from one that fell over (an *unfit* build, which Reel takes no more unasked), and `next`, started with `reel serve --next` beside it for trying Reel itself. Next runs the newest
build of stable's folder, or under a *follower* (`make follow`) the tip of `main` that the follower built. It has records of its
own, sends no message and takes no project of stable's. The word *channel* is taken by the channels of messages.

Informal synonyms: channel (avoid).
Use in: source code, documentation.

## Agent

As an actor of the journal, `agent`: an agent a person talks to through Reel's tools, outside Reel, such as a session of
Claude Code or Codex, or in a conversation about a project on the page. Its records name its *conversation*, one `reel mcp`
process outside Reel and the terminal conversation's name inside it, and its *client* (`reel-conversation` inside). What the agent of a stage writes is the `executor`'s.

Informal synonyms: assistant.
Use in: source code, schema, documentation.

## Tools socket

The daemon's second unix socket, `tools.sock`, on which an agent's tools are served. It gives no way into the page.

Informal synonyms: MCP socket.
Use in: source code, documentation.

## Proposal

A step only the person presses, laid ready by an agent with the tool `propose`: a draft answer to a run's questions,
cancelling, sending or merging a run, taking a queued task out of the queue, switching the autopilot on, or a draft of a
specification's edits. It records
the state it was made for and changes nothing by itself. It is `open` until a person takes it (as proposed or edited)
or declines it, a newer one of the same kind for the same thing replaces it (`replaced`), or Reel refuses it because
its state has passed (`refused`). It is no decision of the run: what the press does is the person's decision, as before.

Informal synonyms: suggestion (avoid).
Use in: source code, schema, documentation.

## Fault report

A text of closed fields that Reel makes when a person asks to report a fault: the version and build, the system, and
for a stage its id, its runtime with the version, and the kind of its error. It holds no error message, path, task text or key. The person reads it, edits it and opens
the issue on GitHub themself; Reel keeps it nowhere and sends nothing.

Informal synonyms: bug report (avoid).
Use in: source code, documentation.

## All projects

The entry page of Reel: a card for each project of this Mac with how much waits for the person, is under way and is in its queue.
It leads to connecting a folder, shows the folders being connected, and a project is disconnected here. It leads to the place where a thing is decided and decides nothing itself.

Informal synonyms: overview, home, dashboard (avoid).
Use in: source code, documentation.

## Disconnected project

A project a person took out of Reel. Reel neither shows, leads nor watches it, and keeps its records; the same folder added again brings it back.

Informal synonyms: deleted, removed project (avoid: nothing is deleted).
Use in: source code, schema, documentation.

## Waiting for you

Everything that waits for the person's press in a project: gates, runs' questions, sends, merge questions, pull requests Reel stopped leading, questions about a board card, messages to the team, other stops and the proposals
that stand alone. The one list and count of it is `acts.ForPerson`, which the rail, the page "All projects" and the tools
`projects` and `waiting` read. A stop is decided on its run's page; what an agent proposed, on the page of what it is about: the run, the queue or
the specifications. It has no page of its own.

Informal synonyms: inbox (avoid).
Use in: source code, documentation.

## Route

The ordered stages a task goes through, chosen by its risk class (T0–T4) and its depth, defined in the project's process
file. A task with no class yet has a route of one stage, which judges it.

Informal synonyms: workflow, pipeline.
Use in: source code, schema, API, documentation.

## Depth

How much of its class's route a task takes: `full`, `lean` (T2 without a plan) or `hotfix` (T2 without a plan and a review,
for one urgent fix, which runs alone). It also adds words to instructions: `lean` asks for a short analysis in T1, `hotfix`
for one test of the bug. The task's own, or else the person's setting.

Informal synonyms: short route, fast track.
Use in: source code, schema, API, documentation.

## Stage

One step of a route — the judging of a class, analysis, plan, implement, review, verify, consolidate — with its input and
output artifact schemas and its stage instructions.

Informal synonyms: step.
Use in: source code, schema, API, documentation.

## External stage

A stage of a route that people carry out outside Reel, such as a team's review or a check by hand. It comes after ship, has no
executor and no node, and ends on its *signal*: the person's word, or the approval of the pull request on the forge. While it lasts the run is completed and the work *waits
outside*; that time is neither work nor waiting for the person.

Informal synonyms: outside stage.
Use in: source code, API, documentation.

## External review round

The reviews of one commit of a pull request on the forge, by one reviewer or by all the people together. A review of a later commit begins the next
round; the author's own reviews and those of bots are in none of the pull request's. Not to be mixed up with the rounds of Reel's own review stage.

Informal synonyms: review round.
Use in: source code, API, documentation.

## Issue

A piece of work in the team's own tracker, named by its number (`SRD-12`). A task may carry one, read off the beginning of its id.
Reel never changes its text. What it read when the task was created is kept as `tracker.Card`, to compare a later reading with: that is no board card.

Informal synonyms: ticket.
Use in: source code, schema, API, documentation.

## Board card

An issue as it stands in a column of the team's board. Reel moves it when something happens in a run of that issue, as the project wrote down and a person
allowed. On the pages it is "the card". Not to be mixed up with the kept reading of an issue.

Informal synonyms: ticket on the board.
Use in: source code, API, documentation.

## Tracker connector

The part of Reel that sets a team's board up in one kind of tracker (`external.Connector`): it lists the places, reads the columns, makes a place on a person's press and
writes the section `board`. The words the page says of its tracker are its own (`external.TrackerWords`). It moves no card. A tracker without one is described by hand and works the same. Not the `Connector` of `domain/lead`, which sends
the branch that connects a project to Reel.

Informal synonyms: tracker setup, integration (avoid).
Use in: source code, documentation.

## Place in a tracker

Where the cards of a repository stand in a tracker (`external.TrackerPlace`): in YouTrack and in GitHub Projects a project, in GitLab a board of the repository's project, which a person makes there. On the page it is called as the tracker calls it. One that Reel was asked to
make (`nodes.TrackerPlace`) is `asked` until it is known how the request ended, then `made`, or it is gone from the records. It is kept by the folder (`nodes.FolderPlace`), which may be no project yet. Not the place where checks run.

Informal synonyms: tracker project, board.
Use in: source code, schema, documentation.

## Gate

The stop of a run at its design, at T4 also at its specification and alternatives: nothing is changed before a yes to the text that was shown. It is no stage. It stands `waiting`,
`answered`, `approved`, or `changed` when the yes was to another text.

A gate of the project's scripts is another thing: the moment `ready`, `consolidate` or `ship`, which the scripts of `hooks.<gate>` have to let pass. A script after a merge is neither.

Informal synonyms: human gate, approval.
Use in: source code, schema, API, documentation.

## Script after a merge

A script of the project, listed in `.reel/hooks.yaml`, that Reel runs with the person's rights after it recorded a run's pull
request as merged, whoever merged it, or as opened, once the person allowed the exact text. Which of the two it is, `merged` or `opened`, is its
moment. It stops nothing; a script of a gate does.

Informal synonyms: hook (avoid alone: `hooks.*` are the scripts of the gates), after hook.
Use in: source code, documentation.

## Finding

One thing found wrong, by a review, by the count of a resolved conflict or by the check of the knowledge in it, numbered `F<n>` in its task: a severity from P0 to P3, a place and a status (open, fixed,
closed, deferred, dismissed). A P0 or a P1 that is open or fixed blocks the run. The page says in which review it was first
found, `found in review 2`; reviews of the same change count as one.

Informal synonyms: remark, issue.
Use in: source code, schema, API, documentation.

## Risk test

A test named in a table `What can break`. It is proven when Reel saw it pass on the change and fail in a copy without the
change's code. A hotfix has a bug test instead, which only has to pass.

Informal synonyms: red first.
Use in: source code, documentation.

## Repair

A change sent back by Reel for a P0, a P1, a verification that did not pass, a script of the project that refused or a document
that binds the change and no stage was given, and the new reading of it. A refused consolidation is first repaired by itself, but in a
run that resolves a conflict its writer repairs it. A person sending a change back is a rework.

Informal synonyms: fix round.
Use in: source code, schema, documentation.

## Place of the checks

Where a project's checks run: in the sandbox of this Mac, or in the container the project lives in, once a person allowed it. A
tree of such a run is *placed* beside the project. While a check's changes to git's files are not looked at, git is *held* off the
project.

Informal synonyms: run environment (Jig: runenv).
Use in: source code, schema, documentation.

## Unproven

The result of a verification that found nothing broken and could not prove a criterion or a risk the task named on this Mac. Nothing is
repaired. The run waits for a person and nothing is sent, unless all that is open is proven by a named check of the pull request: then the
work is sent and merged only once that check passed. Without stops it is also sent where the criterion rests on a check whose program Reel itself says is
missing here (`could not run here: …`), and merged with a record that names it.

Informal synonyms: not checked, not proven here.
Use in: source code, documentation.

## Project check

A command of a Jig profile that Reel runs before the agent of a verification. It passes, fails, is skipped, is blocked by the
sandbox or the set-up or because it is red without the change too, is left to CI where the sandbox refused it and somebody waits for CI, or does not finish. A green
run of the checks can be carried: they are then not run again.

Informal synonyms: verify, test run.
Use in: source code, documentation.

## Stage instructions

The versioned text Reel gives the agent of one stage: the stage contract, the form of its output and the stage's
own text; rewritten from Jig's skills for an agent that runs a single stage.

Informal synonyms: prompt, skill.
Use in: source code, schema, documentation.

## Ship

The last stage of a route that Reel carries out: Reel itself takes what was verified as far as the level says. Its executor
is `reel`, which has no provider, no model and no stage instructions.

Informal synonyms: publish, deliver.
Use in: source code, schema, API, documentation.

## Level

How far Reel takes the work of a project's runs: show me first, commit, branch, pull request or merge. The person
chooses one for each project (`reach` in source code and schema). The mode of a run says whether they are asked on the way;
a raise of the version is asked about in every mode, and work that Reel did not check itself in every mode but without stops,
which merges it with a record.

Informal synonyms: reach, git rights.
Use in: API, documentation.

## Wording

The title and the text a person wrote for a run's pull request at the stop before ship, in place of Reel's own
(`executors.Wording`; a decision `wording` of the run). It stands for the one text it was written over and is no yes.

Informal synonyms: the edited text.
Use in: source code, schema, documentation.

## Stage request

Everything the agent of a stage is given: its instruction, the project's knowledge, what reviews of other tasks found in
its files, the input artifacts, for a verification the output of the project's checks and scripts and, when the last answer
of the stage was refused, why, for a verification also what may stay open, what a person accepted and what they took back, and the languages the person chose for this Mac; a stage that writes what is sent out is also told the titles of
what was merged into the repository lately, where the person chose no language for documents. A consolidation is also told how the documents' paths describe the change.

Informal synonyms: stage brief (avoid: a brief is the task's `task.md`), prompt.
Use in: source code, documentation.

## Stage contract

The part of every stage instruction that only Reel writes: what the agent is given, what it leaves, the form of
its questions and its limits.

Informal synonyms: common rules.
Use in: source code, documentation.

## Process file

The YAML file that holds a project's routes, stages and default executors: Reel's default, and
a project's `.reel/process.yaml` with only what differs.

Informal synonyms: workflow file, config.
Use in: source code, documentation.

## Brief

What a task is for — title, what and why, priority — written in the "New task"
window, by the person or at the end of a dialog with the agent, or filed by an agent through Reel's tools; saved as the task's
`task.md`, immutable once a run has read it. The first artifact of every task.

Informal synonyms: task description, ticket.
Use in: source code, schema, API, documentation.

## Technical specification

The artifact that says what will be true and what the change is. In T1 analysis and plan are one stage and implementation
works from it; in a higher class a plan or a design is made from it.

Informal synonyms: TZ, spec (avoid: clashes with a roadmap spec), plan (avoid: an artifact of its own above T1).
Use in: source code, schema, documentation.

## Classification

The artifact that names the risk class of a task and the reason. The stage `classify` writes it, the only one in the run of a
task that has no class yet.

Informal synonyms: triage, risk assessment.
Use in: source code, schema, documentation.

## Run

One passage of a task through a route, with the brief, the route and the base commit it started from. A task has
at most one unfinished run.

Informal synonyms: execution, session.
Use in: source code, schema, API, documentation.

## Manual run

A run a person starts, or an agent through Reel's tools, in the project's main checkout, outside the autopilot's limit. A
small fix is a manual run too, in a tree of its own: "in the checkout" is `Run.InCheckout()`, not the mode.
So is the run that prepares a release, a manual run that was continued on a newer commit, the run of a task
that mends a breakage, and the resolving run of a manual run.

Informal synonyms: run by hand.
Use in: source code, schema, API, documentation.

## Breakage

A red check that holds a run and that its change may have nothing to do with. A person files the task that mends it from
the page of the run, which then waits for that task. It is not a repair: that one is of the run's own change.

Use in: source code, interface, documentation.

## Defect

Something broken, found after a run's pull request was merged, that a person says the run brought. The person marks it on the
page of that run, in their own words; one run may have several. A mark taken back is no defect and stays in the history. A run
without a mark is "not marked", never one with no defects. It is no breakage, which is a red check that holds a run, and no
finding, which a review gives before the merge.

Informal synonyms: bug after the merge, escape.
Use in: source code, interface, schema, documentation.

## Continued run

A run that took the place of one held by a red check, on a newer commit of the default branch and with the same change, by a
person's press "Continue on fresh main". It works in a tree of Reel's own. A run replaced for another class is not one.

Use in: source code, documentation.

## Resolving run

A run that takes up the conflict of a completed run's pull request with the default branch, in the mode of that run. It stands on the tip of that branch in a tree of
Reel's own, writes the **resolution**, has it read and sends it into the same pull request, which is its own from then on.

Informal synonyms: conflict run, merge run (avoid).
Use in: source code, documentation.

## Small fix

A T0 task an agent's tool `small_fix` files and starts at once, never queued, as a manual run marked `Run.Fix` in a tree of
Reel's own from the default branch, leaving the person's checkout alone. One yes on its preview sends it and, at the level
merge, merges the commit that was shown once its checks pass.

Informal synonyms: quick fix.
Use in: source code, schema, documentation.

## Autopilot

The project's switch — off, with stops, without stops — under which Reel takes tasks from the queue itself. With
stops a person decides where a run needs a decision; without stops the recommendation is taken. Suspended it takes no task: until a person lifts that
or, without stops, until what suspended it was tried again and works.

Informal synonyms: unattended mode.
Use in: source code, schema, API, documentation.

## Queue

Jig's file of the tasks to do, with their priority, 0 to 5, their order and what each waits for. The autopilot takes
tasks from it. Reel writes it when a task is filed, when it has closed one that was merged, and when a person changes it
on the queue page or an agent through Reel's tools.

Informal synonyms: backlog.
Use in: source code, documentation.

## Slot

A place for one running autopilot run. A project has as many as its person sets, and the machine has a limit over all
projects. A run that waits for a person holds none; one whose pull request waits to be merged keeps its place in the
project from new tasks, and none of the machine. Without stops it gives that place up while a person is asked about
the merge or Reel looks again by itself at a pull request it left.

Informal synonyms: worker, parallel.
Use in: source code, API, documentation.

## Team setting

A setting everybody on the project shares. It stands in `.ai/config.yaml` in the main branch.

Informal synonyms: project config.
Use in: source code, documentation.

## Personal setting

A person's own setting of one project, such as its level. It stands in Reel's database on their machine.

Informal synonyms: my settings.
Use in: source code, documentation.

## Machine setting

A setting over all projects of one Mac, such as how many autopilot runs run at a time. It stands in Reel's database.

Informal synonyms: system setting, This Mac.
Use in: source code, documentation.

## Node

One logical run of a stage for a task, immutable once finished: its inputs, parameters, what actually ran,
its output and its events.

Informal synonyms: step run, node run.
Use in: source code, schema, API, documentation.

## Attempt

One physical execution inside a node; a retry is a new attempt of the same node.

Informal synonyms: try, execution.
Use in: source code, schema, API, documentation.

## Unfinished change

What a lost attempt left in its tree, kept in the records before Reel puts the files back (`change.kept`). It is no artifact and no
change: no stage is given it and nothing of it is sent.

Use in: source code, interface, documentation.

## Stage round

One time a stage is gone through in a run, each a node of its own. The page numbers it from the second on (`round 2`), in
the list of artifacts from the first. It grows from such things as a repair, a rework or an answer to the stage's questions
(`round 2, answered`). Not an attempt, which repeats inside one node, and not an external review round.

Informal synonyms: pass (avoid).
Use in: source code, documentation.

## Fork

A new node made from an existing node's inputs with different parameters (executor, route, instructions),
running beside the original.

Informal synonyms: branch (avoid: clashes with git), variant.
Use in: source code, schema, API, documentation.

## Pick

The explicit choice of which node's result becomes the task's result.

Informal synonyms: select, accept candidate.
Use in: source code, API, documentation.

## Artifact

An immutable, schema-checked result of a node, published atomically with an envelope (producer, inputs,
digest); the only way stages exchange information.

Informal synonyms: output, document, result.
Use in: source code, schema, API, documentation.

## Executor

The combination runtime × provider × model, with a budget and an attempt limit, that runs a node.

Informal synonyms: profile, agent (avoid: see Agent).
Use in: source code, schema, API, documentation.

## Runtime

What runs an attempt: an agent CLI — Claude Code, Codex CLI, OpenCode — or a script; for ship, Reel itself.

Informal synonyms: harness, agent (avoid as an actor: see Agent), CLI.
Use in: source code, schema, documentation.

## Provider

Where a runtime's model is served from: a subscription, OpenRouter, Ollama.

Informal synonyms: backend, vendor.
Use in: source code, schema, documentation.

## Checker

Acceptance tests kept outside the agent's tree that decide whether a task succeeded.

Informal synonyms: hidden tests, verifier.
Use in: source code, schema, documentation.

## Journal

The append-only record of events, observations and results of checks that feeds the interface and the metrics.

Informal synonyms: event log, telemetry.
Use in: source code, schema, API, documentation.

## Interactive node

A node whose stage is a conversation with the person in an agent session, ending when its artifact is
written.

Informal synonyms: chat step.
Use in: source code, documentation.

## Conversation

A person talking with an agent in a terminal on the page, from the opening of the terminal until the agent has written its
result or either of them ends it. It is about a new task, about a step of a run, about the first knowledge of a folder being connected, or about the project (a *project
conversation*, in the section Conversations, whose agent acts through Reel's tools), and is no node itself. A project
conversation is held by the daemon, not by its page: closing the page detaches it, and it goes on until it is ended, reaches
its limits or the daemon stops.
The `conversation` of an agent's journal record outside Reel is another thing, one `reel mcp` session (see Agent).

Informal synonyms: dialog, chat, session.
Use in: source code, documentation.

## Agreement

What a person confirmed of a conversation about a step: a text the stage is given as an answer when it runs again. Until then it is a draft.
A person may also write it themself, with no conversation and no draft, as they send the work back at the stop before ship.

Informal synonyms: outcome, conclusion.
Use in: source code, schema, documentation.

## Left out

Said of a document that the knowledge stage wrote and a person took out of what is sent, by a press at the stop before ship (a decision `leave_out` of the run). It is as
the base commit has it again, in what is sent and in the run's tree. Code is never left out: the work goes back to its stage instead (*Send back*).

Informal synonyms: not sent, dropped (avoid: dismissed, which is said of a finding).
Use in: source code, schema, documentation.

## Accepted criterion

One criterion or risk a verification left unproven that a person said is proven well enough for them, by a press at the stop (`Pressed`; a decision
`criterion` of the run) or in an agreement about the verification. The verification says it back as a row `accepted` in their words. The person takes a press back as they confirm an agreement about the verification, from the list the page shows.

Informal synonyms: a press (avoid: approval, which is the yes at a gate).
Use in: source code, schema, documentation.

## Pause

A request, a person's or an agent's, that a run begins nothing more. The stage under way finishes, and the run then waits as
paused until it is resumed: a person's pause by a person alone.

Informal synonyms: hold, freeze.
Use in: source code, schema, documentation.

## Stop of a stage

A request, a person's or an agent's, to end the attempt at work now. The run then waits for the person to run the stage again or to close it. A cancel ends the whole
run.

Informal synonyms: abort, kill.
Use in: source code, schema, documentation.

## Release plan

The queued task `release-notes-<date>` of a project's next release, which waits for the tasks chosen for it. The run that prepares it
is a manual run marked `Run.Release`, in a tree of Reel's own, started on the page Release alone. While it is under way Reel holds its
other merges in the project.

Informal synonyms: next release.
Use in: source code, documentation.

## Held merge

A pull request of a finished run that a person asked Reel not to merge, or that waited when they said no to the project. It stays open.

Informal synonyms: merge on hold.
Use in: source code, documentation.

## Notice

What Reel tells the person away from the page about one event of the journal: a Telegram message or a macOS notification. The page calls
them messages and notifications.

In code `notices.Message` is its text and `notices.Alert` the form macOS is given.

Informal synonyms: push.
Use in: source code, schema, documentation.

## Message to the team

What Reel writes, after a person's yes and in their name, to the channel of a project's team about a pull request: the **request** for a review, the answer in its
thread that something was fixed, and the word of the merge. The pages call the panel "Team channel". Not a notice, which goes to the person themself.

Informal synonyms: review request, announcement.
Use in: source code, schema, documentation.

## Incoming review request

A pull request of somebody else that the person was asked by name to review, on the forge or in the team's channel. It is new, a follow-up, waiting for the author or done,
by the same rounds as those of the person's own pull requests. In code `external.Incoming`. Not the request of a message to the team, which the person puts.

Informal synonyms: review request.
Use in: source code, schema, documentation.

## Attach

Moving a project to Reel: Jig's machinery removed and its data kept, or, where there never was Jig, an empty `.ai/` begun. Its reverse is detach. The page calls it
"Connect project". The **reading** of a folder is what an agent proposes for its three shared documents before the commit. A **connection** is a folder noted once the person said whether they trust it, an agent has read it or its branch `reel/attach`
was made or sent from the page, that is no project of the list yet; the note stays until the folder is added, forgotten or taken back. A place made in a tracker for the folder is no such note. To **take a connection back** is to undo it: its pull request is closed and its branch deleted, there and here.

Informal synonyms: connect, migrate, install Reel.
Use in: source code, CLI, documentation.

## Reference task

A frozen past task with a checker, used to compare executors or processes in an experiment.

Informal synonyms: benchmark task, eval task.
Use in: source code, schema, documentation.

## Specification

A plan kept under `.ai/specs/<id>/`: what is to be built in `spec.md` and its roadmap in `roadmap.md`. It is a plan, not
knowledge, so no agent is given it as a rule.

Source code, addresses and the page say `spec`, as Jig does.

Informal synonyms: spec.
Use in: source code, schema, API, documentation.

## Roadmap

The list of a specification's items by phase, with its wave list.

Use in: source code, schema, API, documentation.

## Roadmap item

One checkbox line of a roadmap with its continuation lines. It is filed when it names a task id, and known by a handle its text
gives.

Informal synonyms: item.
Use in: source code, schema, API, documentation.

## Set of roadmap edits

What a person sends from the specs page with one press: tasks filed from, or linked to, items of one roadmap and items checked
whose task merged. Reel sends it as one commit and one pull request, as a set of decisions on knowledge
(adr-20261226-roadmap-edits-travel-as-decisions-on-knowledge-do). Source code says `RoadmapEdits`.

Informal synonyms: roadmap set, the changes (on the page).
Use in: source code, schema, API, documentation.

## Draft of a specification's edits

A proposal of the kind `spec_edit`: an agent's exact-once replacements of a specification's `spec.md` and `roadmap.md`,
applied by Reel to the default branch and kept whole, as each file was and is to be. A person's press sends it as a set of
spec edits, one commit and one pull request; a file that moved since the draft refuses it
(adr-20261226-a-specification-is-edited-by-an-agents-draft-and-a-persons-press). Source code says `SpecDraft`, and the
set it becomes `SpecEdits`.

Informal synonyms: spec draft, spec edit.
Use in: source code, schema, API, documentation.

## Phase

A "## Phase N" section of a roadmap: items that together make a step worth having.

Use in: source code, schema, API, documentation.

## Wave

A numbered entry of a roadmap's "## Waves" list: items that may go on together once the waves before it are merged.

Use in: source code, schema, API, documentation.

## Fog

A roadmap item not clear enough to be a task yet, written "fog: …".

Use in: source code, schema, API, documentation.
