# Rules and Invariants

Normative requirements for this project. Rules say how work must be done; invariants say
what must always hold. Both are enforced in review and verification. Area-specific rules
are added as sections of this file.

Source of every entry: spec `reel`. A check named below that does not exist
yet is a test the first slices must add; the Jig corpus round trip (`domain/jigformat`), the import test
(`domain/imports_test.go`), the check of the recorded runtime streams (`adapters/runtime/fixtures_test.go`), the
store tests (`adapters/store/sqlite`), the journal tests (`domain/journal`) and the recovery test
(`domain/nodes/recovery_test.go`) exist.

## Invariants

- Reel never removes or rewrites a field of a Jig file it does not understand; reading and writing Jig's
  files is a lossless round trip. Checked by the round-trip test over the Jig corpus, and by "attach → work
  → detach → `jig status` clean" in CI (`TestAttachWorkDetachLeavesJigClean`). (adr-20261221-jig-files-are-the-truth-reel-keeps-the-rest)
- Attaching and detaching take a file away unasked only when the manifest, or for Reel's own files the commit that attached it, names
  it and its content is the one that was installed. Anything else needs a person's yes to the content that was shown, and only a
  person gives it, at a terminal or on the page, never an agent or an option. Checked by `domain/attach/attach_test.go`, `domain/attach/detach_test.go`,
  `adapters/project/git/attach_test.go`, `cmd/reel/attach_test.go` and `adapters/delivery/acts/connect_test.go`. (adr-20261221-reel-is-a-separate-successor-of-jig)
- Reel sends the branch that connects a project only by a person's press, as the commit they said yes to, and never merges it, at any level.
  A board that commit adds is the one that was shown, and is named in the pull request.
  Checked by `domain/lead/connect_test.go`, `adapters/runtime/ship/connect_test.go` and `TestOnlyTheSectionThatWasShownIsCommitted`. (adr-20261227-connecting-a-folder-is-a-press-and-the-team-merges,
  adr-20261229-a-tracker-set-up-while-a-folder-is-connected-goes-with-its-commit)
- Reel closes a pull request and deletes a branch of a person's repository or of a forge in one case alone: a person takes a connection back. Only what they were shown goes, nothing where another pull request of that repository hangs on the branch, only the commit
  Reel made, each branch in one step on the condition that it still holds that commit, the one in the folder last. Checked by `adapters/project/git/takeback_test.go`,
  `adapters/runtime/ship/takeback_test.go`, `adapters/delivery/acts/takeback_test.go` and `adapters/forge/forgetest`. (adr-20261228-a-connection-is-taken-back-by-one-press)
- Nothing an agent proposes for a folder being connected reaches its commit without a person's yes to that document, given to exactly the text that was shown; Reel takes the text
  from its own record. Checked by `adapters/delivery/acts/connect_knowledge_test.go` and `domain/attach/reading_test.go`. (adr-20261227-a-project-without-jig-is-connected-with-documents-a-person-accepted)
- A node's and an attempt's identity, inputs and parameters are never modified, their status only moves forward,
  and a finished one never changes; a published artifact is never modified. A change is a new attempt, a new node
  or a new artifact. The one parameter written later is a node's executor: once, as its first attempt begins, and until then it is that of the route; the node of a change carried
  into a continued run, and that of the knowledge without what a person left out, has no attempt and keeps the executor of the one that wrote it.
  Checked by store tests that refuse an update. (adr-20261221-stages-exchange-only-artifacts-and-runs-are-immutable-nodes,
  adr-20261231-a-stage-takes-the-persons-model-as-it-starts,
  adr-20270101-a-person-leaves-a-document-out-and-sends-other-work-back)
- A stage receives only its stage request: its instruction, the project's knowledge, what reviews of other tasks found
  in its files, its input artifacts and the output of the project checks Reel ran in the same attempt, or the line that says why none ran, how the documents'
  paths describe the change, why its last attempt was refused, for a verification the names a row may leave open and the rows of what a person accepted and the names of what they took back, the languages the person chose and, where they chose none
  for documents, the titles of what was merged into the repository lately, for a stage that writes what is sent out;
  a stage's output reaches the next stage only as a published artifact that passed its form check.
  Checked by the executors' contract tests.
- A task is "succeeded" only when its checker passed; with no checker it is "not verified". Checked by
  evaluation tests. (adr-20261221-success-is-a-checker-and-numbers-stay-apart)
- Missing data is never recorded as zero; every observation carries unit, source, availability and method
  version. Checked by journal tests.
- An unknown outcome after a crash waits for a person. The one exception: autopilot without stops repeats the
  attempt while the stage has attempts, when the old process is known to be stopped, the tree is as the stage found it, the stage works only in its own
  tree and no person asked to stop it; with none left it closes the run, or goes on without the check of a plan, only where that tree is as it was. A sending is repeated, without stops alone, only after the forge has proved what of it arrived, or the person's repository where nothing goes to the forge. Where the tree differs, Reel first keeps the unfinished change in the records and then
  puts the files back, only in a tree it made; what cannot be kept is neither put back nor repeated.
  Checked by `domain/nodes/recovery_test.go`, `domain/lead/recovery_test.go`, `domain/lead/resend_test.go` and `adapters/runtime/claude-code/putback_darwin_test.go`.
  (adr-20261222-a-project-autopilot-has-two-modes, adr-20270101-without-stops-a-sending-is-made-again-once-the-forge-shows-what-arrived)
- No secret appears in a file, an argument, a log, an artifact or a configuration snapshot; provider keys and the
  token of the nodes live in the Keychain, and the nodes' token reaches the CLI only on a descriptor, never in its
  environment. Reel writes the token of the person's Telegram bot, their own of Slack and those of trackers, which they type on the page: to the Keychain
  alone, and none is ever shown, sent back or told in an error. That of a tracker goes to the address it was given for alone: that of a text the person allowed, or
  the one they typed themself in the setup of a board, never one of a file they did not see. A board may take the token of `gh` in its place, asked for each time and kept
  nowhere: it goes to GitHub alone, with requests that Reel itself has written and no other. That of `glab` serves a board of GitLab the same way: it goes to the server `glab` holds it for alone, and, where an account is
  chosen for the project, only while that server says that the token is of that account (`TestTheTokenOfAProgramGoesOnlyWithASectionThatIsTaken`, `TestTheTokenOfAProgramComesBackNowhere`, `TestTheTokenOfAProgramIsProvenInItsTurn`, `TestTheTokenGoesOnlyWithTheRequestsOfTheSetup`,
  `adapters/board/githubprojects`, `adapters/board/gitlabboards`).
  Checked by the secret tests of `domain/artifacts`, `domain/nodes`, the runtime adapters, `adapters/channel/telegram`, `adapters/channel/slack`,
  `adapters/board/httpapi`, `adapters/board/youtrack`, `domain/lead` (`TestATokenOfASetupGoesToTheAddressThatWasTyped`), `adapters/delivery/laravel/handlers/settings` and `adapters/secrets/keychain`, for known kinds of keys, and by `TestTheCLITakesTheToken`.
  (adr-20261221-macos-only-with-a-launchd-daemon, adr-20261222-a-node-runs-on-a-token-of-its-own,
  adr-20261225-reel-tells-the-person-once-through-their-own-bot-and-a-program-of-its-own,
  adr-20261228-the-team-is-told-in-the-persons-name-after-each-yes,
  adr-20261228-a-trackers-setup-writes-the-board-and-one-adapter-speaks-http,
  adr-20261229-a-board-is-set-up-on-the-page-with-the-token-before-the-text,
  adr-20261230-a-board-of-github-projects-moves-with-the-token-of-gh,
  adr-20261231-a-board-of-gitlab-moves-between-its-lists-with-the-token-of-glab)
- Through the proxy of an agent's sandbox only the agent's own process, which Reel started, reaches its provider; no command or code of the project in that sandbox does.
  Checked by `adapters/sandbox/seatbelt/own_darwin_test.go` and, with the real CLI, `adapters/runtime/claude-code/goesout_darwin_test.go`.
  (adr-20261228-only-the-agent-itself-reaches-claude)
- One event of the journal is at most one message to the person on a channel, also after a crash, and no message holds a run, a merge or the
  daemon's stop. Checked by `domain/lead/notices_test.go`, `domain/nodes/notices_test.go` and `adapters/store/sqlite/notices_test.go`.
  (adr-20261225-reel-tells-the-person-once-through-their-own-bot-and-a-program-of-its-own)
- An agent's action is recorded as `agent`, never as `person`, its events and decisions with the client and the `reel mcp`
  session (the record's `conversation`) it came from, and nothing that counts a person's decisions counts it. An agent lifts only a
  pause an agent set: never a person's, nor that of a terminal conversation on the page. Checked by `adapters/delivery/acts/acts_test.go`, `domain/nodes/control_test.go`,
  `domain/nodes/agentpause_test.go`, `domain/nodes/circles_test.go` and `domain/nodes/history_test.go`.
  (adr-20261226-an-agent-acts-through-reels-tools-on-a-socket-of-its-own)
- A proposal changes nothing until a person presses it: `propose` writes only proposals and their events (the new one, and
  the older open one of the same kind for the same thing settled `replaced`; a draft of a specification's edits reads the default
  branch first, into Reel's own copy, and writes nothing of the project), the press runs the very call of the run page's
  button as the person, and a proposal whose state has passed does nothing when pressed. An agent never takes or declines
  one: only a person does, once (the domain refuses an agent), and a refusal is written in Reel's name. Checked by
  `domain/nodes/proposal_test.go` (`TestOnlyAnAgentProposes`, `TestAnAgentNeverDecidesAProposal`,
  `TestAProposalIsNoDecisionOfTheRun`) and `adapters/delivery/acts/proposals_test.go` (`TestAProposalDoesNothingByItself`,
  `TestAPressDoesItAsThePerson`, `TestAPassedStateIsRefused`, `TestTwoPressesAreOneAction`).
  A draft of a specification's edits is refused at the press, and settled `refused` by Reel, when a file it changes is not on the default
  branch as the draft found it; Reel never applies its edits to moved text. Checked by `adapters/delivery/acts/specedit_test.go`
  (`TestAProposedSpecEditSendsNothing`, `TestAPressOnAMovedSpecSpendsTheDraft`, `TestAMovedDraftIsNotDismissedAsThePersons`) and
  `domain/lead/specedit_test.go` (`TestAMovedSpecIsNotSent`).
  (adr-20261226-an-agent-proposes-and-only-a-persons-press-carries-it-out, adr-20261226-a-specification-is-edited-by-an-agents-draft-and-a-persons-press)
- A fault report holds only closed fields that Reel computes on request (Reel's version, the system, and for a stage its id, its runtime
  and the kind of its error), never an error's message, a path, a task's text or a key; the title is made of them alone; Reel sends nothing, and the
  person reads, edits and sends it themself. The edit is checked and never stored or logged. Checked by `domain/report/report_test.go`,
  `adapters/delivery/laravel/handlers/report/report_test.go` and `adapters/delivery/laravel/resources/js/faultreport.test.ts`. (adr-20261226-a-fault-is-reported-by-the-persons-own-press)

## Rules

- Packages under `domain/` import no framework and no adapter. Checked by an import test.
  (adr-20261221-the-core-is-go-with-laravel-for-go-at-the-edges)
- Every adapter of a port has contract tests; runtime adapters are tested on event streams recorded from
  the real CLI. (adr-20261221-an-executor-is-runtime-provider-and-model)
- Agents run inside the Seatbelt sandbox, write only in their own tree, its `.git` excepted, and in their own
  state directory beside it, and never push. Checked by
  `adapters/sandbox/seatbelt/run_darwin_test.go`. (adr-20261222-a-node-runs-on-a-token-of-its-own)
- Nothing of the person's home folder is read by a run beyond what Reel lists itself, but for one version from each version manager that a
  person chose for that project: its own folders, or its one file where a version is a single program, for reading, no link followed, names that hold logins closed. No agent and no file of a
  repository chooses it. Checked by `adapters/sandbox/seatbelt/hometools_darwin_test.go`, `adapters/hometools/hometools_test.go`,
  `domain/nodes/hometools_test.go` and `adapters/runtime/claude-code/hometools_test.go`. (adr-20261226-a-person-lets-runs-read-one-tool-of-the-home-folder)
- A project's checks run outside the sandbox in one case alone: in the container a person allowed for that project, started by
  Reel's own `docker exec` with a command Reel built. Reel runs `docker` outside the sandbox, with the attempt's mark and no other
  program that way; no agent, git or script goes into a container, and nothing runs there while the container holds Docker's
  socket. Checked by `adapters/runtime/claude-code/container_test.go`, `adapters/container/docker/command_test.go`,
  `adapters/sandbox/seatbelt/docker_darwin_test.go` and `domain/lead/checkplace_test.go`.
  (adr-20261225-checks-run-in-the-container-a-person-allowed)
- Nothing of a project begins before a person's yes to it, and nothing new after their no: a run is held where its row is written, any other work in `Engine.Enter`, and a loop over
  projects passes over one without a yes. `Trust.Allows` alone decides, and only a person on the page answers. Whoever adds a place that starts work adds it to
  `internal/startgate/startgate_test.go`. Checked by it, `domain/nodes/trust_test.go`, `domain/lead/trust_test.go`, `adapters/delivery/tools/trust_test.go` and, with a planted
  folder, `cmd/reel/trust_darwin_test.go`. (adr-20270101-a-person-says-once-whether-they-trust-a-project)
- After a check in a container changed what git runs or Reel reads, nothing of Reel's starts git in that project outside a sandbox
  until a person has looked. Whoever adds a way to start git asks `workspace.GitHeld` first. Checked by
  `domain/nodes/checkplace_test.go` and `domain/lead/checkplace_test.go`. (adr-20261225-checks-run-in-the-container-a-person-allowed)
- Outside the sandbox git starts no program that the settings or attributes of a person's folder name. It is run there through
  `internal/foldergit`, which gives git none of the folder's settings but a short list of data; the ship, which keeps the settings,
  runs only named commands that read objects and refs. A new place that starts a program fails a test until it is accounted for. Checked by
  `internal/foldergit/foldergit_test.go`, `internal/verifymap/programs_test.go`, `adapters/project/git/connect_test.go` and
  `adapters/runtime/ship/quiet_test.go`.
- A script of the project runs outside the sandbox in one case alone: one of `.reel/hooks.yaml`, after a run's pull request was opened or merged, whose
  exact text the person allowed, with their rights and the mark of its start. No agent, check or script of a gate is started that
  way, and Reel gives it none of its own secrets. Checked by `domain/lead/after_test.go` and
  `adapters/sandbox/seatbelt/run_darwin_test.go`. (adr-20261225-a-projects-scripts-run-after-a-merge-once-allowed)
- A pull request counts as merged only by Reel's own merge or once the commit the run sent is proved to be in it and it went into the default
  branch; what cannot be proved is unknown. Checked by `domain/lead/watch_test.go` and `adapters/forge/forgetest`. (adr-20261225-a-merge-counts-whoever-made-it)
- Reel moves a card on the team's board only as the text of the default branch says that a person allowed, never the same move twice without a person's word
  unless Reel itself took the card back in between, and never takes the answer to a move for proof of where the card is. Checked by
  `domain/external/board_test.go`, `domain/lead/board_test.go`, `adapters/board/mcp/mcp_test.go` and `adapters/board/httpapi/httpapi_test.go`.
  A yes may be given to a text on its way there; until the branch holds that very text nothing moves (`TestABoardIsAllowedWithTheSendingAndMovesNothingBeforeTheMerge`).
  Connecting a folder with a board and adding it to the list are no yes to that board, and a project that comes back to the list has none
  (`TestNoYesToABoardComesWithItsConnection`, `TestAProjectThatComesBackHasNoYesToItsBoard`).
  (adr-20261227-a-program-moves-the-card-and-never-twice, adr-20261229-a-board-is-set-up-on-the-page-with-the-token-before-the-text,
  adr-20261229-a-tracker-set-up-while-a-folder-is-connected-goes-with-its-commit)
- A project in a tracker is made only by a person's press, by one request that is written down before it goes and is never repeated by itself, and only where the
  section of its board can be sent, or can go with the connection of its folder: here and, as asked right before, on the forge. It is remembered for the folder, also when the
  connection is given up. Whether it was made is told by its short id, its name and its maker, by the last two alone where places have no short id, else by the person; Reel removes nothing there. Checked by
  `TestAPlaceIsMadeByOneRequest`, `TestAPlaceThatWasAskedForIsSettled`, `TestNoPlaceIsMadeForASectionThatCannotBeSent`, `TestNothingIsMadeForAFolderThatCannotBeConnected`,
  `TestAFolderIsHeldWhileAPlaceIsMadeForIt`, `TestAPlaceKnownByItsNameIsMadeByOneRequest`, `domain/nodes/place_test.go`, `adapters/board/youtrack/youtrack_test.go` and
  `adapters/board/githubprojects/githubprojects_test.go`. (adr-20261229-a-board-is-set-up-on-the-page-with-the-token-before-the-text,
  adr-20261229-a-tracker-set-up-while-a-folder-is-connected-goes-with-its-commit, adr-20261230-a-board-of-github-projects-moves-with-the-token-of-gh)
- A message to the team goes out only on a person's press, to the channel and with the text they saw, once: Reel sends none again by itself, and calls one failed
  only when it certainly did not go. Checked by `domain/nodes/channel_test.go`, `domain/lead/channel_test.go` and `adapters/channel/slack/slack_test.go`.
  (adr-20261228-the-team-is-told-in-the-persons-name-after-each-yes)
- Reel commits and pushes at ship, outside the sandbox: only what was verified and the knowledge, built from artifacts.
  The project's scripts of `hooks.ship` run in the sandbox before anything is written or sent, and nothing else of the tree is run
  (adr-20261224-the-projects-scripts-guard-three-gates, checked by `adapters/runtime/ship/hooks_test.go`). It never forces a push and never goes further than the project's level.
  A branch that fell behind gets one
  thing more, a merge of the default branch, whose checks are waited for anew; it is pushed without a
  question, also in a manual run, and merged only after a yes to that commit where one is asked for. It runs no script of the project (adr-20261223-a-merge-follows-the-latest-checks-on-an-up-to-date-branch,
  checked by `adapters/runtime/ship/update_test.go` and `domain/lead/update_test.go`).
  A resolution of a conflict goes only into the open pull request it is of, while the branch holds the commit that was resolved, once another agent has read it in
  its own run, in every class, and with no marker of the merge left. An edit of either side that Reel's count is sure is lost holds it, whatever an agent says, until the edit
  is back or a person dismisses the finding; one in doubt holds it until another agent has given its verdict. No text says that nothing was lost (adr-20270101-a-run-of-its-own-resolves-a-conflict-of-the-pull-request,
  checked by `domain/artifacts/losses_test.go`, `domain/nodes/losses_test.go`, `adapters/runtime/ship/conflict_test.go`, `domain/nodes/conflict_test.go`, `domain/lead/conflict_test.go` and `cmd/reel/conflict_test.go`). A manual run sends and merges only after the person's yes, which at the level merge covers the resolution of a later conflict
  in the same pull request and never its merge (adr-20270102-a-conflict-of-a-manual-run-is-resolved-too, checked by `domain/lead/conflict_test.go` and `domain/nodes/conflict_test.go`), a small fix after one yes to both for the commit that was shown
  (adr-20261226-a-small-fix-runs-in-a-tree-of-its-own-and-asks-one-yes, checked by `domain/lead/fix_test.go`),
  a release after one yes to its notes, given only while the forge says that the default branch holds nothing after what they tell, which is asked again right before
  the push and right before the merge, and whose branch is never brought up to date (adr-20261226-a-release-is-a-queued-task-whose-notes-reach-the-tip-of-main,
  checked by `domain/lead/send_release_test.go` and `adapters/runtime/ship/release_test.go`),
  and a change that raises the version is merged only after it in every mode (adr-20261223-a-raised-version-waits-for-a-person, checked by
  `domain/lead/release_test.go`). Checked by `adapters/runtime/ship/ship_test.go` and
  `domain/lead/reach_test.go`. (adr-20261222-reel-ships-the-work-itself, adr-20261223-a-project-has-one-level-and-the-mode-says-who-asks)
  Beside that, and beside the branch that connects a project (above), it sends five things, each seen by the person on the page and alone in its commit: a change of `.ai/config.yaml`, a set of
  decisions on proposed or linked knowledge, or in its place the edit of one document in force, which changes documents under `.ai/knowledge/` only, and a set of roadmap edits, which changes one
  `.ai/specs/<id>/roadmap.md` only, and the section `board` at the end of `.reel/process.yaml`, all four made by the person; and a set of an agent's edits of a specification, shown to the person word for word
  before their press, which changes `spec.md` and `roadmap.md` of one specification only and keeps every task id, check mark and item a roadmap set holds.
  Before it merges any, what the person saw has to be what the default branch holds: for a roadmap, the items chosen,
  each as it was shown, while the rest of the file may have changed; for a specification, each file whole, and so for the process file.
  An edit leaves the front matter of its document as it is but for `reviewed_at`, and adds nothing that looks like a secret. Checked by `TestOnlyWhatWasShownIsSent`, `TestOnlyDecidedDocumentsAreSent`,
  `TestATeamChangeKeepsToTheLevel`, `TestDecisionsKeepToTheLevel`, `TestWhatMovedIsNotMerged`, `TestARoadmapCommitHoldsOneRoadmap`,
  `TestOnlyTheItemThatWasShownIsFiled`, `TestAMovedItemIsNotMerged`, `TestARoadmapKeepsToTheRulesAndTheLevel`, `TestARoadmapIsSentPastTheWorkingFolder`,
  `TestASpecCommitHoldsOneSpecification`, `TestAnEditOfASpecificationKeepsFormatAndProgress`, `TestASpecSetIsMergedOnlyAsItWasSeen`, `TestASpecSetKeepsToItsGuards`,
  `TestAHeldItemIsNotRewritten`, `TestASpecEditIsSentPastTheWorkingFolder`, `TestJigReadsASentSpecEdit`, `TestACommitOfTheBoardHoldsTheProcessFileAlone`,
  `TestAnEditKeepsTheFrontMatter`, `TestAnEditGoesAlone`, `TestAnEditOverAnotherTextIsNotMade`, `TestAnEditSendsNoKey`,
  `TestOnlyTheProcessFileThatWasSeenIsSentAndMerged`, `TestABoardKeepsToTheRulesAndTheLevel` and `TestASectionIsNotAddedWhereItWouldChangeTheRest`.
  (adr-20261223-the-teams-settings-stand-in-jigs-file-and-a-persons-own-in-reel, adr-20261224-decisions-on-knowledge-travel-as-the-teams-file-does,
  adr-20261226-roadmap-edits-travel-as-decisions-on-knowledge-do, adr-20261226-a-specification-is-edited-by-an-agents-draft-and-a-persons-press,
  adr-20261229-a-board-is-set-up-on-the-page-with-the-token-before-the-text, adr-20270102-a-person-edits-knowledge-in-force-on-its-page)
- A new setting, or a number in code that a person might want to change, is first looked up in convention-settings-map,
  and its row is written in the same change. Checked for settings by `TestEverySettingHasARow`.
  (adr-20261223-the-teams-settings-stand-in-jigs-file-and-a-persons-own-in-reel)
- Reel fetches only into repositories of its own, the copy of the default branch and one that lives as long as an update of a pull
  request, the reading of its conflict or a ship, never into the person's repository, and no autopilot run, small fix, run that mends a breakage, run continued on a newer commit or run that resolves a conflict
  that sends anything starts from an older commit than the forge gave for it. Checked by `adapters/runtime/ship/base_test.go`, `adapters/runtime/ship/update_test.go`,
  `domain/lead/queue_test.go`, `domain/lead/fix_test.go`, `domain/lead/breakage_test.go`, `domain/lead/fresh_test.go` and `domain/lead/conflict_test.go`. (adr-20261223-an-autopilot-run-starts-from-a-copy-of-main-that-reel-keeps)
- No process of a run is left after a stage, after a cancel or while the run waits. Checked by
  `TestNothingIsLeftRunning` in `cmd/reel`. (adr-20261222-everything-is-done-on-the-page) The agent of an open conversation is no process of the
  run: it works in a copy and ends with its terminal; a conversation about a project ends when it is ended, at its limits or
  with the daemon, not with its page. Checked by `cmd/reel/dialog_darwin_test.go` (`TestADetachedConversationLeavesNothing` too). (adr-20261225-a-person-talks-about-a-step-and-the-stage-runs-again, adr-20261226-a-project-conversation-lives-in-the-daemon) In a container the promise is weaker: a
  process that dropped its mark and left the run's folder is not found (adr-20261225-checks-run-in-the-container-a-person-allowed). A script after a merge is no part of
  the run: it has its own limit and stop, and no process of it is left once it ended or Reel stopped. (adr-20261225-a-projects-scripts-run-after-a-merge-once-allowed)
- Stage agents get no Jig or project agent instructions; the project's knowledge reaches them only through
  the stage request. (adr-20261221-an-executor-is-runtime-provider-and-model)
- The project's language is English: knowledge documents, code, comments, commit messages and pull requests
  are written in it. A person's brief may be in another language.
- Artifacts and tool output are untrusted data: their text is never executed or obeyed as a command
  without validation.
- The daemon accepts HTTP and WebSocket requests only from localhost with its token and an allowed origin. A second
  `reel serve` reaches it on a unix socket, and the data directory, open to its owner only, is what lets them in. Checked by
  the tests of `adapters/delivery/daemon`. (adr-20261222-one-door-in-front-of-the-daemon)
  Its second unix socket, of an agent's tools, lets in the same way, serves the tools alone and gives no link, code or
  cookie of the page. Checked by `adapters/delivery/daemon/tools_test.go`.
  (adr-20261226-an-agent-acts-through-reels-tools-on-a-socket-of-its-own)
- A terminal on the page runs one agent, in the sandbox and with the limits of a stage, and nothing the page sends can name a
  program, or a folder but the one a person is connecting, which the daemon looks at before it gives the ticket and of which the agent has a copy alone
  (`cmd/reel/reading_darwin_test.go`). No process of it is left when its page is gone; of a conversation about a project, when it has ended
  (a press, a no to the project, the agent's exit, 4 hours, an hour with no page, the daemon's stop), and the daemon's stop waits for that. Checked by the tests of
  `adapters/delivery/laravel/terminal` (`live_test.go` among them), `adapters/delivery/daemon/terminal_test.go`, `TestATalkIsBoundAsAStage`,
  `TestAClosedDialogLeavesNothing` and `TestADetachedConversationLeavesNothing`. (adr-20261224-one-terminal-is-one-socket-and-one-agent,
  adr-20261226-a-project-conversation-lives-in-the-daemon)
- The Laravel for Go version is pinned; an upgrade is a task of its own.
- Code targets macOS only; no Linux or Windows branches until a decision says otherwise.
