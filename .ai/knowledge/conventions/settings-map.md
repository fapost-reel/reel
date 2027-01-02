---
id: convention-settings-map
type: convention
status: active
domains: []
paths:
  - "domain/**"
  - "adapters/**"
  - "cmd/**"
summary: "Look up a new setting or changeable number here first and write its row: every Jig key, Reel's own settings and the numbers kept in code."
reviewed_at: 2027-01-02
---
# Settings map: every setting has a row

## Practice

Before a new setting, or a number in code that a person might want to change, look here first, and write its row in the
same change.

- The team's settings are in `.ai/config.yaml`, a person's and the machine's in Reel's database, secrets in the Keychain.
  Reel does not open Jig's `.ai/config.local.yaml`.
- The project's tracker is in `.reel/tracker.md`, beside the process, and a person's consent to it in the database
  (adr-20261224-an-issue-is-read-by-a-short-step).
- The project's scripts after a pull request is opened or merged are listed in `.reel/hooks.yaml`, and a person's yes to their text is in the database.
- The team's board, the policy of its cards and where each event leads them are the section `board` of `.reel/process.yaml`, read from the default branch; a
  person's yes to it is in the database, with the number of the event it counts from (adr-20261227-a-program-moves-the-card-and-never-twice). The token for a
  board over HTTP is the person's, typed in the settings of a project or while its folder is connected, and kept in the Keychain, one for an address on the whole machine
  (adr-20261228-a-trackers-setup-writes-the-board-and-one-adapter-speaks-http), or that of `gh` or `glab` where the section says so (`http.auth.from`), which is kept nowhere
  (adr-20261230-a-board-of-github-projects-moves-with-the-token-of-gh, adr-20261231-a-board-of-gitlab-moves-between-its-lists-with-the-token-of-glab). Where there is no section, the page sets a board of YouTrack, of GitHub Projects or of GitLab up and sends it, or puts it into the commit that connects
  the folder; the project of the tracker that Reel was asked to make is in the database by its folder (`tracker_places`), and in no file (adr-20261229-a-board-is-set-up-on-the-page-with-the-token-before-the-text,
  adr-20261229-a-tracker-set-up-while-a-folder-is-connected-goes-with-its-commit).
- The team's channel and the texts of its messages are the section `channel` of the same file, read from the default branch; the token of Slack is the person's,
  typed on "This Mac" and kept in the Keychain (adr-20261228-the-team-is-told-in-the-persons-name-after-each-yes).
- How a project releases, the file of the number, the file of the notes and the form of the tag, stands in its knowledge document
  `convention-releases`, read from the default branch. Without that document Reel finds these in the project's files, and a person chooses
  what stays unclear, and may correct the rest beside the number.
- The account of `gh` that `make stable` clones and asks GitHub as is a setting of the clone, `git config reel.account <login>`, kept in its git settings and shared by its
  worktrees. Without it the only account `gh` holds is taken; with several `make stable` refuses before it builds, and `make next` leaves the check of GitHub unknown.
  The active account is never taken. It is not in Reel's database: opening that brings stable's records up to date, and before the first stable build there is none.
- Whether the program of a release is published is the variable `REEL_TRIAL_RELEASES` of Reel's repository on GitHub, which only the owner sets; `least` in
  `scripts/install.sh` is the oldest macOS of that program (adr-20270102-a-trial-program-is-built-with-each-release-and-published-by-a-switch).
- Whether a Mac follows Reel's own `main` is a person's press on "This Mac", kept in `main.json` of the data folder: not in the database, which may be put
  back as it was, and not in `builds.json`, from which an older parent drops what it does not know (adr-20270101-the-mac-reel-is-developed-on-runs-main-by-a-press).
- The stages of a route that happen outside Reel are in `.reel/process.yaml`, each with its `signal`: `person` or `approved`.
- A setting of Reel is listed in `settings.All()` (`domain/settings/settings.go`).
- `TestEverySettingHasARow` (`domain/settings/map_test.go`) holds the first two tables to `jig config keys --json` and to
  `settings.All()`. It does not see a number written into code: that is for review.

A decision is one of:

- **Changes**: Reel reads the key from `.ai/config.yaml` and changes it from the page, a key at a time: one the person left alone is not
  sent. Where the change would hold runs or pull requests back at the project's level, the page says so before the yes.
- **Reads**: Reel only reads it there.
- **Own**: Reel keeps its own value in its database.
- **Later**: the function itself is not there yet.
- **Not needed**: Reel has no use for it.

## Jig's keys

| Jig key | Decision | Setting | What Reel does |
|---|---|---|---|
| `git.branch_template` | Changes | `branch_template` | The name of a run's branch, `task/{id}` unless set; a taken name gets the run's number |
| `worktree.carry` | Changes | `carry` | Copies the paths into a run's tree, before those the profiles name in `carry`; a path git does not ignore stops the start |
| `git.base_branch` | Changes | `base_branch` | Written when Reel creates the file. Not the default branch on GitHub: no pull request is opened. Says where the epic of a removed specification must be merged; read from the commit of the forge's default branch, and for the board which pull request leads past staging |
| `git.flow` | Reads | `flow` | `staging`: no run starts, by hand or by the autopilot, until Reel can work through that flow. Shown on the page and not changed there: Jig ships nothing by `staging` without `git.staging_branch`, so one key alone would stop the whole team. The queue's board shows its two places |
| `forge` | Changes | `forge` | `none`: no pull request is opened. `github` and `gitlab` choose nothing: the address of `origin` does (adr-20261224-reel-asks-a-gitlab-itself-with-the-token-glab-holds) |
| `hooks.ready` | Changes | `hooks_ready` | The project's scripts Reel runs in the verification, after its checks and before the agent, in the sandbox. Read at the run's base commit. A refusal is repaired or waits for a person |
| `hooks.consolidate` | Changes | `hooks_consolidate` | As `hooks.ready`, after the consolidation and before its report is published |
| `hooks.ship` | Changes | `hooks_ship` | As `hooks.ready`, at ship before anything is committed or sent; a refusal waits for a person. A change of the team's file, a set of decisions on knowledge, the section `board` a person set up, the branch that connects a project, and a run begun before Reel ran the scripts, open no pull request where any of the three is set |
| `checkout.busy_ttl` | Reads | `busy_ttl` | So as not to take the task of a live Jig session, or start by hand in a checkout one works in. Read from the checkout, as Jig does, not from a commit |
| `git.staging_branch` | Later | — | With the staging flow. Until then only the queue's board reads it, from the commit of the forge's default branch, to say which of the flow's places a task stands in |
| `git.staging_land` | Later | — | With the staging flow |
| `git.staging_review` | Later | — | With the staging flow |
| `git.promote_merge` | Later | — | With the staging flow |
| `git.staging_stale_after` | Later | — | With the staging flow |
| `agent.git_staging` | Later | — | With the staging flow |
| `git.branch_per_task` | Not needed | — | A run always has a branch of its own |
| `git.worktree_root` | Not needed | — | Trees are in Reel's data directory; one of a run checked in a container lies in `<project>.worktrees/reel-runs` |
| `git.delete_merged_branches` | Later | — | With Reel's cleanup |
| `task.issue_pattern` | Reads | `issue_pattern` | The number in a task's id: written into `state` and named by the commit and the pull request. Read from the checkout, as `jig task new` does. A pattern POSIX does not have, such as `\d`, is told on the New task page and gives no number, where Jig reads a letter |
| `worktree.share` | Not needed | — | An agent writes only in its own tree, and a shared directory would break that |
| `worktree.setup` | Later | — | The command needs the network, which the sandbox does not give |
| `worktree.setup_timeout` | Later | — | With `worktree.setup` |
| `hooks.timeout` | Changes | `hooks_timeout` | What bounds each script, 5m unless set, 0 for none; read as Jig reads a duration, anything else is 5m. The page takes no bare number but 0, which Jig reads as days |
| `agent.git` | Own | `level` | The project's level |
| `autopilot.git` | Own | `level` | The same level: Reel has one |
| `autopilot.unattended` | Own | `autopilot` | The "Without stops" position of the switch |
| `autopilot.parallel` | Own | `parallel` | "Tasks at a time" of the project, 1 to 64, 1 unless set; the machine's limit stands beside it |
| `autopilot.runner` | Not needed | — | Reel carries a run itself |
| `agent.ci_timeout` | Own | `checks_wait` | "Wait for checks" before a merge, 1 to 1440 minutes, 30 unless set; a release that waits holds the other merges no longer than this |
| `github.account` | Own | `account` | The project's account, on GitHub or on its GitLab |
| `release.merge` | Not needed | — | Every raise of the version waits for a person, a minor one too, where Jig may let the agent merge it: adr-20261223-a-raised-version-waits-for-a-person |
| `route.depth` | Own | `route_depth` | "Route depth" on the page "Flow", tab "Process", `full` or `lean`, `full` unless set. A task's own `route_depth` in its `state` wins; `hotfix` is a task's alone and such a task runs alone |
| `verify.full_run` | Changes | `full_run` | `On this Mac` and `In CI` on the page. `local`, the default: the checks Reel runs before a verification are the full set, but for a change of documents no check reads, which runs none, and for a repeat of a green run, which is carried under both values. `ci`: what changed since the run's base, and the full set is left to CI. Read at the base commit. A change to `ci` says before the yes whether checks run on the project's pull requests, or that Reel cannot tell; it forbids nothing |
| `verify.busy_ttl` | Not needed | — | It guards `jig verify`, which Reel does not run. Reel queues its own checks of one container in memory |
| `monitor.steps` | Not needed | — | How many last steps `jig monitor` shows in a terminal. Reel's page of a run shows its whole journal |
| `housekeeping.cadence` | Not needed | — | Task folders are Jig's to clean |
| `housekeeping.fetch` | Not needed | — | Reel fetches the default branch into its own copy before each autopilot run |
| `housekeeping.trash_ttl` | Not needed | — | Task folders are Jig's to clean |
| `housekeeping.extract_ttl` | Not needed | — | Jig's journal; Reel has its own |
| `housekeeping.abandoned_ttl` | Not needed | — | Task folders are Jig's to clean |
| `housekeeping.stale_after` | Not needed | — | Task folders are Jig's to clean |
| `notify.telegram.token` | Own | `telegram_token` | The token of the person's bot, typed on "This Mac" and kept in the Keychain; the page never shows it |
| `notify.telegram.chat_id` | Own | `telegram_chat` | The chat the messages go to, chosen on "This Mac" from those that wrote to the bot, or typed |
| `notify.autopilot` | Own | `notify_autopilot` | Telegram tells of the runs of the autopilot; on unless turned off, for every project of the machine |
| `notify.interactive` | Own | `notify_manual` | Telegram tells of the runs a person started; off unless turned on |
| `knowledge.require_frontmatter` | Changes | `require_frontmatter` | Required unless turned off, read at the run's base commit: consolidation writes no document without front matter |
| `profiles` | Reads | `profiles` | Which of Jig's profiles Reel runs before a verification, read at the run's base commit; `generic` alone checks nothing. Run without a script: `go`, `node`, `php`, `python`, `ruby`, `rust`, `shell`, `swift` and layers over them; of another one the document says that Reel does not run it. Their `carry`, `lock` and `install` say what a run's tree is given; `covers` hands a check to another profile and `requires` only warns |
| `adapters` | Not needed | — | Jig's own installation |
| `upgrade.merge` | Not needed | — | Jig's own upgrade |
| `run.exec` | Own | `check_place` | Not Jig's command, since any command of a person's outside the sandbox would be all of this Mac. Where the checks run: not chosen, the default, in the container a person allowed (with the digest of its name, user and mounts), or on this Mac. Kept in Reel's database, changed by a person alone |
| `run.path` | Not needed | — | A folder Jig puts first on `PATH` for its checks, made for the PHP of Laravel Herd. Reel takes no path a person types; Herd's PHP is chosen in `home_tools` |
| `claude.implement_model` | Own | `models` | A person chooses a provider and a model on the page "Flow": for every stage, for one stage, for one stage in one class or in a release, and for the conversations about no stage. The first found holds: the stage's choice in this class or in a release, the stage's choice in every class, the general one, the executor of `.reel/process.yaml`, Reel's own. A stage takes it when its first attempt begins; a running one finishes on its model. Kept in Reel's database for each project, changed by a person alone; nothing is written into the repository |
| `claude.review_model` | Own | `models` | As above: a review is a stage like any other |
| `codex.implement_model` | Not needed | — | Another runtime is phase 5 of the roadmap: it adds its models to the list of "Flow" |
| `codex.review_model` | Not needed | — | As above |
| `executor.implement_runtime` | Not needed | — | As above |
| `executor.review_runtime` | Not needed | — | As above |
| `executor.implement_model` | Not needed | — | As above |
| `executor.review_model` | Not needed | — | As above |

## Settings Jig has no key for

| Setting | Owner | What it is |
|---|---|---|
| `machine_parallel` | machine | Autopilot runs at a time on the whole machine, 1 to 64, 16 unless set. A manual run is not counted |
| `spoken_language` | machine | The language agents speak to the person in: conversations from their first message, questions, and what leads to a change. Nothing by default: the language the person writes in. Chosen on "This Mac", by a person alone |
| `documents_language` | machine | The language of knowledge, code comments and what is sent out, in a project whose knowledge names none. Nothing by default: then the titles of what was merged into the repository lately name it, and without them the brief's does. The project's own word stands over it, for it is the team's |
| `node_token` | machine | The token of the nodes, in the Keychain. The page shows whether and when it was saved, never its value |
| `slack_token` | machine | The person's own token of Slack for the messages to the team and the look for messages that name them, pasted on "This Mac" and kept in the Keychain. The page shows whether and when it was saved, never its value |
| `tracker_tokens` | machine | The person's own tokens of the trackers whose boards are asked over HTTP, one for an address, typed in the settings of a project once its board is allowed, or for the address the person typed in a setup, and kept in the Keychain. The database has the addresses and whose each token was when it was saved. "This Mac" lists them and takes one out; none is shown. Next keeps none |
| `notify_mac` | machine | macOS notifications when a run or a request for a review waits for the person, on unless turned off |
| `address` | machine | Where the page is served: port 4747, and 4749 for next (`reel serve --next`). Shown only; `reel serve --port` changes the port, and `reel login on --port` the one a start at login uses |
| `data_dir` | machine | Reel's data directory, `~/Library/Application Support/Reel`, and `Reel Next` for next. Shown only; `reel serve --data` changes it, and `reel login on --data` the one a start at login uses |
| `start_at_login` | machine | Whether launchd starts stable's Reel when the person logs in and after a crash, off unless turned on. It is the file `~/Library/LaunchAgents/com.fapost.reel.plist`, no record of the database; turned on and off on "This Mac" and by `reel login`, by a person alone |
| `trust` | project | Whether the person trusts the project, `yes` or `no`, nothing until they answer. Asked when its folder is connected; without a yes nothing begins (adr-20270101-a-person-says-once-whether-they-trust-a-project) |
| `check_access` | project | What the checks of a task reach on this machine: `closed`, the default, no port; `open`, every port but Reel's own and the page and Reverb of a Reel Next that runs when a check starts, by checks that then run one at a time on the machine. In next it is `closed` whatever is kept. Kept in Reel's database, changed by a person alone |
| `home_tools` | project | Which versions of tools in the person's home folder the project's runs may read: none, the default, or one version each of nvm's Node, pyenv's Python and Herd's PHP (`nvm/v20.12.2 pyenv/3.12.1 herd/php84`), chosen by name from what lies there. Kept in Reel's database, changed by a person alone; the repository's files do not ask for it |
| `conversations` | project | On the page "Flow", tab "Process". What the agent a person talks with about a task remembers: `one`, the default, one session for the whole task; `new`, each conversation anew, and nothing of what was said is kept. It decides too whether a conversation about the project is kept, for 30 days, to be gone on with; a change to `new` erases those. Kept in Reel's database, changed by a person alone |

## The list of the scripts after a merge

`.reel/hooks.yaml`, the team's, read at the default branch after a pull request is opened or merged: `schema: 1`, `after.opened[]` and `after.merged[]` with `run`, a file in
`.reel/hooks/`; `timeout`, above zero up to 1 h, 10 min unless set; `ask`, to wait for a person at every start. The yes to it is
the project's, in Reel's database, a person's alone.

## Numbers that stay in code

None of these is a setting. One that a person needs to change becomes one, with its row above. The page's files are under
`adapters/delivery/laravel`.

| Where | Numbers |
|---|---|
| `scripts/in-turn` | A check of this repository runs at most 4 processes of Go (`-p`), at niceness 10; it waits 15 min at most for another check of its checkout, which it looks at every second; beside others it gets as `GOMAXPROCS` the cores divided by their number, rounded up, at least 2 |
| `scripts/mac-passed` | All calls of `make` and `go list` that choose the tests of a Mac have 40 s together, and the look at the changed files ends 10 s later: the hook has 60 s, and one that runs over them lets the ship through |
| `adapters/desktop/launchd` | A failed start at login is made again no sooner than 30 s after the last one, and a Reel is given 60 s to end; Reel gives up after 5 starts in 15 minutes, or 20 in 24 hours, that did not end well; `launchctl` is waited for 5 s; the log of these starts is up to 1 MB and the one before it |
| `cmd/reel/atlogin.go` | A start at login waits 10 minutes for the data folder and 60 s for a build that lost its parent |
| `domain/settings/settings.go` | The defaults and ranges of the settings above |
| `handlers/runs/newtask.go` | `mendingTries` 100 numbers are tried for the id of a task that mends a breakage or a defect |
| `domain/artifacts/breakage.go`, `defect.go` | `breakageTitle` 100 characters of the title of a task filed for a breakage or a defect, `breakageQuote` 6000 of the output of checks its goal quotes |
| `cmd/reel/cli.go`, `next.go` | `defaultPort` 4747; `nextPort` 4749; `peerWithin` 2 s for the Reel of the other line to answer over its socket |
| `cmd/reel-build/follow.go`, `main.go` | The follower asks origin for `main` every 30 s and a busy next every 5 s; a commit that could not be built is tried again after 10 min; a build has 60 s to serve and 45 s to end, and one that ended by itself is started again where it ran for 1 min; one question may take 1 min, a clone 5 min; `buildTail` 20 lines of a failed build are shown; it builds with at most 4 processes of Go (`-p`), at niceness 10; `followedPort` 4749; `stopWait` 10 s for what a stopped command started |
| `domain/lead/decisions.go` | `titleWidth` 72 characters, up to which the title of a set of decisions names the documents; `forgeWithin` 1 min for all that a reading of the knowledge, or of the specifications, asks of the forge |
| `handlers/knowledge/knowledge.go` | `filesShown` 200 files of one glob go to the page; `within` 2 min for a request over all |
| `resources/js/pages/Knowledge.vue` | `freshFor` 30 s between two readings the window's focus asks for; `endedFor` 1 day that a merged or failed set stands on the page |
| `handlers/specs/specs.go` | `within` 2 min for a request over all |
| `resources/js/pages/Specs.vue` | `freshFor` 30 s before the window's focus reads the default branch again, the tasks alone before it; `endedFor` 1 day that a merged or failed set of roadmap edits stands on the page |
| `domain/lead/release_rules.go` | To find the rules of a release in a project with no document of them, `lookedAt` 80 files at the top of the default branch are read for the last number; the forge is asked within `forgeWithin` |
| `domain/nodes/files.go` | `MaxCheckedFile` 8 MB, the greatest file a check of a release reads |
| `handlers/reviews/reviews.go` | `doneShown` 20 requests to the person that are over go to the page |
| `handlers/release/release.go` | `within` 2 min for a request that reads the release |
| `resources/js/pages/Release.vue` | `freshFor` 30 s before the window's focus reads the default branch again; 5 changes and 3 queued tasks are shown, the rest behind "more" |
| `handlers/runs/start.go` | `within` 2 min for a look at what holds the starts by hand, of at most `mostAsked` 500 tasks |
| `resources/js/starts.ts` | `freshFor` 30 s before the window's focus asks again what holds a start |
| `resources/js/components/FileItemForm.vue` | A task filed from a roadmap item has priority 4 unless the person picks another |
| `resources/js/components/KnowledgeDocument.vue` | `few` 4 files of a glob stand open, the others behind "more" |
| `resources/js/diff.ts` | `pairs` 4 million, lines of the one text times lines of the other, between the first and the last that differ: above it what went and what came are shown whole, one after the other |
| `domain/workspace/hometools.go` | `homeVersion`: the name of a tool's version has at most 80 characters |
| `adapters/sandbox/seatbelt/sandbox_darwin.go` | `spareProxies` 32 listeners held back, so that a proxy opened after a check began is still closed to it |
| `domain/lead/specedit.go` | A draft of a specification takes at most `specEditLimit` 50 edits and leaves each file at most `specFileLimit` 256 KB; the forge is asked within `forgeWithin` |
| `domain/lead/teamchange.go` | `ciWithin` 20 s to look whether a project has CI, while the person waits to see a change; the same for all the forge is asked of what will not work in a folder being connected |
| `domain/forge/forge.go` | `NewestPulls` 3 pull requests that look reads at the most, found among the `NewestListed` 20 newest |
| `handlers/settings/change.go` | `previewWithin` 2 min to show a change of the team's file, the fetch of the default branch included |
| `handlers/settings/programs.go` | `programsWithin` 15 s for all the versions and accounts "This Mac" asks of the programs Reel uses; the page keeps the answers for a minute |
| `adapters/container/docker/docker.go` | `callLimit` 10 s for a call of Docker but the check's own command; `answerLimit` 256 MB of an answer |
| `adapters/container/docker/sweep.go` | `clientGrace` 2 s a client is given to end before the search; 2 s between TERM and KILL in the container |
| `adapters/runtime/claude-code/container.go` | `includeLimit` 50 files a config of git is followed to, `configLimit` 1 MiB of each |
| `adapters/project/git/signs.go` | `envLimit` 1 MiB of a `.env` read for `DB_HOST` |
| `domain/verify/access.go` | `packagesNamed` 30 packages a line of a check left to CI names |
| `adapters/store/sqlite/schema.go` | `personalSettings` repeats the defaults 1, 30 and 16 and the ranges in the database; they change with `settings.go`, by a new migration |
| `domain/jigformat/taken.go` | `checkout.busy_ttl` when the file sets none: 12 hours |
| `domain/jigformat/issue.go` | `maxIssue` 40 characters of an issue's number |
| `domain/tracker/config.go` | `maxTools` 20 tools of a tracker |
| `domain/tracker/issue.go` | An issue that is taken: `MaxTitle` 300 and `MaxText` 40,000 characters, `MaxComments` 200 |
| `domain/jigformat/queue.go` | `queueStep` 100, the distance Jig leaves between two positions |
| `domain/process/defaults/process.yaml` | `max_attempts` 2, and 1 for ship. A project changes it in `.reel/process.yaml`, ship's excepted. With 1 nothing is repeated, but without stops the first attempt that Reel may have broken off, a power cut included, and one that met the provider's limit or no network |
| `domain/artifacts/check.go` | `findingsLimit` 8 findings in the check of a plan |
| `domain/artifacts/conflict.go` | `bothLimit` 200 KiB of what the two sides did to the files both changed, a file that does not fit being named without it; its reader is shown `lostShown` 200 missing lines, `lostLine` 200 characters of each |
| `domain/artifacts/losses.go` | `lossesShown` 3 lines are named for each file of a resolved conflict in which an edit is lost |
| `domain/nodes/conflict.go` | `MaxResolutions` 2 conflicts of one pull request taken up by runs, counted anew after "Check again" |
| `domain/nodes/pull.go` | `MaxPullUpdates` 3 updates of a branch that fell behind, for a run, counted anew after "Check again" and after a look of Reel's own |
| `domain/nodes/resend.go`, `domain/lead/resend.go`, `domain/nodes/suspend.go` | Without stops Reel repeats the sending of a run `resentAtMost` 3 times since a person's last word; one stop is looked at `resendLooks` 10 times, after 1, 3, 7, 15… minutes; while the project is suspended a run at ship is looked at `sendingLooks` 10 times |
| `domain/nodes/pull.go` | `ownLooks` 3: how often Reel looks again by itself at a pull request it left, after 30 min, 1 h and 2 h, since a person last had it looked at |
| `domain/nodes/sawchecks.go` | `checkNames` 20 names of red checks are kept of one look, `checkName` 100 characters of each; the rest are counted |
| `domain/nodes/past.go` | Jig's limits on past findings: `pastPerFile` 3 for one file, `pastPerStage` 10 in a request, `pastDays` 90 days of age, `pastSummary` 160 characters of a summary |
| `domain/nodes/receipt.go` | `readingLimit` 1 min to read what a review read from git, within ship's 10; the same bounds the judging of what consolidation wrote |
| `domain/nodes/consolidation.go` | `refusedLines` 20 reasons of a refused consolidation, the rest counted |
| `domain/nodes/refused.go` | `refusalLimit` 8000 characters of the refusal the next attempt of a stage is told |
| `domain/artifacts/review.go` | `quotedLimit` 300 characters of a line of a review that was not taken are quoted by its refusal |
| `domain/artifacts/secretplaces.go` | `placesNamed` 3 places named of each kind of key a refusal found, the rest counted |
| `adapters/tasks/jig/review.go` | `reviewTries` 3 writings of a task's review files when somebody writes in between |
| `domain/nodes/disconnect.go` | `namedTasks` 3 tasks are named by the refusal to disconnect a project, the rest counted |
| `domain/nodes/suspend.go` | `failuresToSuspend` 3 failed autopilot runs in a row; without stops a suspension is tried again after `firstTry` 30 min, doubled to `longestTry` 4 h; the same reason is not told twice within 24 h |
| `domain/nodes/postpone.go` | Without stops a run that met the provider's limit or no network waits for the reset the provider named, where that is less than 8 days away, else `firstWait` 30 s, doubled to `longestWait` 30 min; `answeredForgiven` 5 such attempts of a stage in which the provider had answered do not count against `max_attempts`, and neither does the first attempt of a node that Reel may have broken off |
| `domain/nodes/findings.go`, `circles.go`, `rounds.go` | `RepairLimit` 2 repairs before a person is asked; `minorLimit` 5 P2 and P3 of a report, or of the first report's Noticed; `circleLimit` 3 refusals the same way, told apart by 200 characters; `ignoredLimit` 300 characters of an ignored line |
| `domain/lead/lead.go` | Store looked at every 250 ms; 30 s pause after a network or provider failure; grace at stop 15 s, 30 s for a stage that acts outside; `finishing` 30 s to write a result; `namesWithin` 30 s for the names of the checks on the newest pull requests, asked before a verification; `waitLook` 10 s between two looks at a run that waits for the provider or for a switch of builds |
| `domain/lead/outcome.go` | `lookWithin` 1 min for one look at an unknown outcome or at a pause |
| `domain/lead/changes.go` | `fetchWait` 15 s that a look at a pause waits for the copy of the default branch |
| `domain/nodes/pausefiles.go` | `filesNamed` 2000 files the record of a pause names; past it the tree alone |
| `domain/lead/queue.go` | Queues looked at every 5 s; 30 s pause after a failure; a task whose start was refused is left 10 min |
| `domain/lead/watch.go` | A pull request Reel does not merge: one look every 30 s at the most, at the same one again after a 50th of its age, no sooner than 5 min and no later than 24 h; a look ends after 2 min. The reviews are read by the same times |
| `domain/lead/reviews.go` | `readPatience` 24 h that a failure which may pass is waited out before the page says that the reviews are not read; since when is kept over a restart, and it takes 3 failed looks (`silentLooks` in `domain/nodes/silence.go`) |
| `domain/lead/board.go` | Boards looked at every 30 s, a card at once after an event or an answer, else by the times of `watch.go`; `boardTime` 3 min for one conversation with a project's board, and the cards it was too short for come first at the next look; `boardMoves` 3 moves after one reading; a board not read for 24 h (`readPatience`, counted as for the reviews) is said on the page |
| `domain/lead/incoming.go` | Review requests to the person: each project looked at every 5 min (`requestsEvery`); a pull request without a change is read again after 1 h (`requestAgain`); the channel is read 7 days back at first (`channelBack`), at most 5 pages of 200 messages a look (`channelPages`); a silent source is said after 24 h (`readPatience`) |
| `domain/nodes/incoming.go` | `incomingOld` 24 h: a request older than that at the first look at its source is kept and not told |
| `domain/external/board.go` | `maxColumn` 100 characters of a column's name, and of the name of a token's owner; the id of a card that goes into a move has at most 200 (`itemID`) |
| `domain/tracker/server.go` | The address of a tracker's API is at most 300 characters |
| `domain/secrets/tracker.go` | A token of a tracker has 8 to 1000 characters |
| `domain/lead/channel.go` | The channel looked at every 30 s, each thing by the times of `watch.go`; a lost message is looked for from 1 min before to 5 min after its time; what is not read or not asked about for 24 h is said on the page, each message by its own count, sooner where nobody could be asked any more after that |
| `domain/nodes/channel.go` | An opened or merged pull request is asked about within 24 h of its record (`messageFresh`); a sending is given up after 1 min (`MessageLost`); a task's title in a draft is cut at 300; that a channel is not read is told to the person once in 24 h for a project |
| `domain/external/channel.go` | A text of the section is at most 1000 characters, a message 3000 |
| `adapters/board/mcp/mcp.go` | `longest` 4 MiB of an answer; `answerTime` 60 s for one, `writeTime` 10 s to send a request, `stopTime` 30 s to stop the server |
| `adapters/board/httpapi/httpapi.go` | `answerTime` 30 s for one answer, `longest` 4 MiB of it; `distance` 700 ms between two requests to one address; a tracker that was asked too often is left alone until the time it names, `shortRest` 1 min where it names none and `longRest` 1 h at the most, also where it says so in an answer of 200 or 403 |
| `adapters/board/youtrack/youtrack.go` | `listed` 50 projects shown at once, the others by a search; a short id Reel asks for is a capital Latin letter and up to 19 more letters and digits (`shortID`), for YouTrack names no limit of its own |
| `adapters/board/githubprojects/githubprojects.go` | 50 projects of the repository and 50 of its owner shown at once, the others by a search; 100 newest projects looked through for the one Reel made; 100 fields of a project, 100 boards of an issue and 100 values of its card, the most GitHub gives; an id has at most 100 characters (`nodeID`), as has the title of a project |
| `adapters/board/gitlabboards/gitlabboards.go` | The first 100 boards of a project and the first 100 lists of a board, the most GitLab gives at once; a board and a list are known by a number of at most 19 digits (`number`) |
| `domain/lead/merge.go` | A pull request looked at every 30 s; no check at all after 2 min means none runs; `mergesFor` 10 min past the limit for a forge that is still merging |
| `domain/executors/talk.go` | `ConversationLimit` 4 hours, the longest a conversation in a terminal lasts |
| `domain/nodes/draft.go` | The agent's brief is at most 64 KiB and its title 200 characters |
| `adapters/runtime/claude-code/talk.go` | The result of a conversation is looked for every 500 ms; its terminal starts with 100 columns and 30 rows; `againWithin` 1 min in which a session the CLI does not take is started anew |
| `adapters/runtime/claude-code/statusline.go` | The status line of a conversation: the share of the context turns yellow at 70 % and red at 90 %, its bar has 10 cells, a word of the CLI is cut at 40 characters and the session's id at 8, and 4 columns of the window are left to the CLI |
| `adapters/runtime/claude-code/session.go` | `memoryLimit` 32 MiB of a session that is kept |
| `domain/nodes/discuss.go` | `agreementLimit` 4000 characters of an agreement |
| `domain/lead/discuss.go` | `journalShown` 2000 events of a step its conversation is given; 5 s before the end of one is written again |
| `domain/lead/memory.go` | `memoryLimit` 64 MiB of a file of what was said; `dialogKept` 24 h for that of a dialog that made no task |
| `terminal/ticket.go` | 4 agents of terminals at once on the machine: open dialogs, conversations about steps and readings of folders, live conversations about projects and the unused tickets for a new one; a ticket lives 30 s, and one that returns to a live conversation takes no place |
| `terminal/live.go` | `liveLimit` 3 live conversations about projects at once, unused tickets for a new one counted |
| `terminal/live.go` | `aloneLimit` 1 h that a conversation about a project runs with no page |
| `terminal/live.go` | `replayLimit` 1 MiB of what the agent wrote, kept in memory for a page that returns, sent in frames of 32 KiB; a page with over 4 MiB waiting for it is disconnected; 20 notices are told again; `redrawPause` 100 ms that the agent of a returning page has another size, so that it draws anew |
| `domain/lead/converse.go` | `conversationKept` 30 days that what was said in a conversation about a project stays |
| `domain/executors/talk.go` | `PasteLimit` 10 MiB of an image pasted into a terminal |
| `handlers/conversations/conversations.go` | `spentWindow` 30 days over which the cost of a project's conversations is summed on the page |
| `terminal/socket.go` | A frame of the page is at most 64 KiB, 1 MiB may wait to be typed; 30 s to send a frame, 5 s to read out an ended agent; at most 500 columns and 300 rows |
| `resources/js/terminal.ts` | Input is sent in pieces of 16 KiB; the same bounds of the size |
| `domain/report/report.go` | `Repository`, the address of the issues of a fault report (`https://github.com/fapost-reel/reel`), and `LinkLimit` 6000 characters of the whole encoded link, past which the person copies the text |
| `resources/js/components/FaultReport.vue` | `quiet` 250 ms the person stops typing before the text is checked |
| `domain/hooks/hooks.go` | `DefaultTimeout` 10 min and `MaxTimeout` 1 h of a script after a merge; the list and the files of its folder hold 1 MiB together |
| `domain/nodes/hookruns.go` | `ScriptAge` 24 h after a merge, by the forge's time, or after a pull request was opened, past which no script of it starts by itself |
| `domain/lead/after.go` | `scriptGrace` 5 s a script is given when the daemon stops; `scriptShown` 32 KB of the end of its output kept, out of `scriptRead` 64 KB; the leader's 250 ms and 30 s pause; `journalRead` 1000 events read at once |
| `adapters/sandbox/seatbelt/scripts_darwin.go` | `drained` 5 s for the end of the output after a stop |
| `domain/lead/tidy.go` | A reason names at most 100 paths |
| `adapters/runtime/claude-code/checks.go` | The checks of an attempt, the runs of the evidence among them, get 30 min together, beside the agent's 45; 32 KB of the start and of the end of a command's output are kept; `reportLimit` 16 MiB for the report a runner writes of one test |
| `domain/nodes/busy.go` | `busyNamed` 2 changed files are named where a busy checkout is told beside the ways to start, the rest counted |
| `adapters/trees/apfs/trees_darwin.go` | `mainNamedLimit` 5 files that stand in the way of a manual start are named, the rest counted |
| `adapters/trees/apfs/fill_darwin.go` | 5 min for all that is copied into a tree for the profiles |
| `adapters/runtime/claude-code/carry.go` | `carriedLimit` 2 GiB of a tree that is hashed for a green run; a larger one is never carried |
| `adapters/runtime/claude-code/evidence.go` | `keptLines` 64 KB of the lines of a test's output that are kept wherever they stand; `gitTries` 5 copies of `.git` before the copy of the tree is given up, 100 ms after the first and twice as long after each next, since git's maintenance changes `.git` under a copy |
| `adapters/runtime/claude-code/programs.go` | `programTime` 10 s for a program to say its version, before a run starts and on "This Mac" |
| `domain/verify/report.go` | `linesKept` 1000 lines of a project's script are kept of each state and of what the check met, a refusal or a busy port, the first of them |
| `domain/verify/programs.go` | `wantsLimit` 60 characters of the version a project asks for are shown |
| `domain/verify/before.go` | `testsRead` 256 KB of the lines of failed Go tests that are compared; past it none is called old. `testsNamed` 3 old tests a line names |
| `domain/verify/evidence.go` | `copyTimeout` 3 min for a run of a Go test in a copy of the tree; `noteLimit` 300 characters of a note |
| `domain/verify/witness.go` | `runLimit` 3 min for a run of one test of node, php or shell, the same as `copyTimeout` |
| `adapters/runtime/claude-code/runtime.go` | An attempt ends after 45 min; `lineLimit` 16 MiB, `resultLimit` 1 MiB, `patchLimit` 10 MiB, `streamLimit` 100 MiB |
| `adapters/runtime/claude-code/execution.go` | 5 s grace at cancel or time limit; 10 s for the output to be read out; 30 s to stop the sandbox |
| `adapters/runtime/claude-code/output.go` | Taking the change gets at least 1 min |
| `adapters/runtime/claude-code/snapshot.go` | `scanLimit` 50 MiB |
| `adapters/runtime/claude-code/stream.go` | `short` cuts a message for the journal at 300 characters |
| `adapters/runtime/claude-code/hooks.go` | 1000 characters of what a passed or set aside script said go into the journal; git over the tree of a gate gets 10 min |
| `adapters/runtime/claude-code/issue.go` | Reading an issue ends after 4 min, under the 5 after which a browser gives up; the server gets 30 s to start and 60 s for a call |
| `adapters/runtime/claude-code/token.go` | A token dated up to 1 hour ahead is let pass; `tokenShortest` 90, `tokenLimit` 512 |
| `domain/secrets/claudecode.go` | `ClaudeCodeLife`, how long a saved token is taken for valid: 360 days |
| `adapters/runtime/ship/ship.go` | A whole ship is bounded by `limit`, 10 min; 1 min to ask whether the ref was written; git's `WaitDelay` 5 s |
| `adapters/runtime/ship/look.go` | `fileShown` 256 KiB of the changed lines of one file are shown before the sending, `allShown` 2 MiB of all files together; past either a file is named with the reason |
| `adapters/runtime/ship/team.go` | The search for `node_modules` and `vendor`: `foundDepth` 4 folders deep, `foundFolders` 5000 folders |
| `adapters/runtime/ship/version.go` | `shownVersion` 100, how much of a version is kept and shown |
| `adapters/runtime/ship/body.go`, `domain/executors/executors.go` | `TextLimit` 60,000 characters of a pull request's text and `TitleLimit` 200 of its title; of an agent's words `sentenceLimit` 1000 for the goal and the why, `itemLimit` 500 for one line, `itemsShown` 12 lines of a list |
| `adapters/runtime/ship/titles.go` | `titlesShown` 10 titles of what was merged are told to a stage that writes, out of the last `titlesRead` 50 commits |
| `adapters/runtime/ship/conflict.go` | `mergedTold` 50 titles of what was merged into the other side of a conflict, `subjectTold` 300 characters of each |
| `adapters/forge/github/github.go` | `ghLimit` and `httpLimit` 30 s; `replyLimit` 4 MiB; `quoted` 300; `sshLimit` 5 s to ask ssh about an alias of a host |
| `adapters/forge/github/merge.go` | `pageSize` 100, `maxPages` 10; `shownCommits` 250, all that GitHub lists of a pull request |
| `adapters/forge/github/asked.go` | `searchLimit` 1000 results that GitHub gives of one search: more pull requests that wait for the person is a failure |
| `adapters/forge/github/reviews.go` | One page of 100 of each list of the reviews: more of a list is a failure, more pushes are "not read" |
| `adapters/forge/gitlab/merge.go` | `lookLimit` 2 min for one look at a merge request, and for the reading before one merge |
| `adapters/sandbox/seatbelt/sandbox_darwin.go` | `outputLimit` 64 MiB, `tailLimit` 2 KiB, `bound` 5 s that a stop is given |
| `adapters/sandbox/seatbelt/owner_darwin.go` | `sharedWait` 500 ms another holder of the agent's socket is given to let go, `sharedLook` 10 ms between two looks |
| `adapters/sandbox/seatbelt/proxy.go` | `headerLimit` 16 KiB, `headerWait` 30 s, `dialWait` 20 s |
| `adapters/secrets/keychain/keychain_darwin.go` | An answer within 10 s, `answerLimit` 4 KiB |
| `domain/notices/text.go` | A message: a title of 80 characters, a line of 300, a reason of 200; the first 2000 of a text are searched for paths |
| `domain/nodes/notices.go` | A message is sent within a day of its event (`noticeAge` 24 h) or dropped; `noticeRead` 1000 events read at once; a question or a decision is cut at 260, so that the count of the others stands; that a board is not read is said once in 24 h for a whole project, and so is, counted apart, that it lacks a column of the section |
| `adapters/channel/slack/slack.go` | One request within 10 s; 256 KiB of an answer, 8 MiB of a page of messages; one page of 200 messages is read, so more replies are not counted; a name is cut at 80 |
| `adapters/channel/telegram/telegram.go` | One request within 10 s; 64 KiB of an answer to a message, 1 MiB of the updates a chat is found in |
| `adapters/desktop/macos/notice.go`, `program/main.swift` | The notification program is waited for 30 s; it ends by itself after 25 s, 10 s when started by a press, and 10 min while macOS asks the person for permission |
| `adapters/desktop/macos/folder.go` | The window that chooses a folder is closed after 4 min; `waitDelay` 1 s; `quoted` 300 |
| `adapters/tasks/jig/standing.go` | 10 s for git to say whether the branch of an epic is merged |
| `adapters/tasks/jig/parked.go` | 2 s for git to say the team's flow; past it the board is shown without the places of the staging flow |
| `adapters/tasks/jig/gate.go` | 10 s for git to say which hash the repository uses |
| `adapters/tasks/jig/queue.go` | `writeTries` 5; Jig's `revisionsKept` 16 and `bumpTries` 64 |
| `adapters/delivery/daemon` | `codeLife` 30 s of a one-time code; `grace` 5 s, `readHeader` 10 s; `attempts` 10 for a port free on both loopbacks; `maxAnswer` 4 MiB of what a tool answers |
| `adapters/delivery/acts/acts.go` | `ReasonLimit` 1000 characters for the reason of a pause, a stop or another action on a run, for a button and a tool alike |
| `adapters/delivery/tools` | `finishedShown` 20 finished runs beside the unfinished ones; `maxArguments` 4 MiB of a call; `instructions.md` at most 4000 characters, held by `tools_test.go` |
| `adapters/delivery/tools/mcp/mcp.go` | `maxLine` 16 MiB of one message |
| `cmd/reel/mcp.go` | The name a client gives itself is kept to 64 printable ASCII characters |
| `cmd/reel/cli.go` | `defaultPort` 4747 (`--port` changes it); `startsWithin` 10 s for a daemon that is starting |
| `cmd/reel/parent.go` | A build has 60 s to say that it is ready (`readyWithin`) and 45 s to end before it is killed (`stopGrace`); a second `reel serve` waits 2 min for a switch, and a new build as long for the data folder to be free (`waitSwitch`); beside a parent on main a second `reel serve` says that it may be pausing once nobody has answered and no build has held the data folder for 3 s, looked at once a second (`pausedAfter`); a start at login waits the 2 min |
| `domain/builds/fallen.go`, `cmd/reel/fallen.go` | On a Mac that follows main a build that fell is started again at once, and then after 1, 5 and 15 min and every hour (`Pauses`); one that lived 1 h is counted anew (`Steady`); the second cut off start makes a new build unfit |
| `cmd/reel/switcher.go` | A switch that waits looks every 500 ms whether anything is under way (`waitingPoll`); the trial on a copy of the records has the parent's 60 s and 45 s |
| `domain/builds/builds.go` | The current build, the previous one, the one being tried, the release and the build of `main` that are offered and the 3 newest stay (`kept`) |
| `cmd/reel-build/mainline.go` | `looksBack` 50 commits of `main` are asked about before `make main` says that none passed its check |
| `adapters/builds/local/process.go` | The last 8 KB of what a build wrote to stderr are kept to say why it ended or did not start, and nothing of its stdout (`tail`); its output is waited for 1 s after it ended |
| `resources/js/switching.ts` | How the builds stand is asked every 5 s, and every second while a switch is under way |
| `cmd/reel-build/main.go` | The check on GitHub is the one named `checks`, which `make stable` and the tag of a release wait for; the tests of this Mac are `make mac ALL=1`, the whole list since a release's clone differs from `origin/main` in nothing, and every 30 s it says what they are at (`sayEvery`) |
| `adapters/store/sqlite/backup.go` | `keptCopies` 20 copies of the records made before migrations, in `backups/` of the data folder, and one broken database of a failed one |
| `resources/js/pages/Machine.vue` | What a stop would cut off is asked for every 3 s, beside the live refresh |
| `adapters/delivery/laravel/laravel.go`, `reverb.go` | `sendWithin` 2 s; `reverbStarts` 10 s, `reverbPause` 1 s |
| `adapters/delivery/laravel/handlers/frame/frame.go` | `wordsWithin` 2 s to ask a forge for the words of a page, which may start git, ssh or glab |
| `adapters/delivery/laravel/live/live.go` | Journal looked at every 250 ms, in a `batch` of 500 |
| `adapters/delivery/laravel/handlers` | `journalShown` 200, `textShown` 200 KiB; `reasonLimit`, which is `acts.ReasonLimit`, for the reason of a dismissed finding and for the remark on an accepted criterion; `answerLimit` 4000 characters for a remark on a design and for each answer there |
| `domain/attach/reading.go` | of what an agent proposes for a folder: `answerLimit` 256 KiB in all, `documentLimit` 64 KiB for a document, `noteLimit` 1 KiB for each of at most `notesLimit` 100 notes; `listLimit` 500 lines in each list it is given |
| `handlers/connect/connect.go` | `lookWithin` 1 min to read a folder or ask the forge about its branch or what it does not allow, `sendWithin` 10 min to send it or take it back |
| `adapters/delivery/acts/connect.go` | `readWithin` 3 s for one folder in the list of those being connected, `connectWithin` 5 min for a commit, or a taking back, whose page is gone; `factsWithin` 20 s to read from the git of a folder what will not work in it, past which that is said to be not known |
| `adapters/project/git/limits.go` | `longHistory` 2 GiB, from which on a person is told what the history of a project takes before it is connected; `countWithin` 8 s to count it, past which the size of the whole repository is told as the most it can be |
| `handlers/projects/overview.go` | `answerWithin` 3 s for the folder of one project on the page of all of them |
| `resources/js/pages/Projects.vue` | `pause` 1 s between two refreshes of the page of all projects |
| `resources/js/pages/Reviews.vue` | `pause` 1 s between two refreshes of the page of the reviews and the board |
| `adapters/delivery/acts` | `SettledShown` 20 proposals decided lately, in the tool `waiting` |
| `adapters/runtime/claude-code/firstwords.go` | `askedLimit` 4096 bytes of the person's first message are told, less than a pipe takes at once; `topicRunes` 80 of them name the conversation |
| `resources/js/pages/Conversations.vue` | Whose turn it is is asked every 5 s while a conversation is open |
| `resources/js/components/KnowledgeInForce.vue` | `shelf` 15 documents, above which a folder begins folded; `few` 4 files of a glob |
| `resources/js/components/Dropdown.vue` | Letters typed on a list are taken together until a pause of 600 ms |
| `resources/js/components/CopyId.vue` | "Copied" stands for 2 s after a task's id was copied |
| `resources/js/components/FileNames.vue` | `few` 5 names of a list are shown, the rest counted |
| `resources/js/journal.ts` | `shown` 120 characters of a line stand before it is unfolded |
| `resources/js/live.ts` | `settle` 100 ms, `patience` 3 s, `again` 3 s, `afterRestart` 10 s |
| `resources/js/pages/Empty.vue` | Asks for projects every 3 s |
| `resources/js/components/TaskForm.vue`, `taskId.ts` | The goal is 5 to 24 rows high; an id made of a title has at most 60 characters |
| `resources/js/components/Judged.vue` | A list of more than 5 criteria is folded away |

## Example

Jig gets a key `git.sign_commits`. Once the tests' copy of Jig is the newer one (feature-jigformat), `TestEverySettingHasARow` fails and names the key. The author
decides what Reel does with it, say Later, and adds the row to "Jig's keys". If Reel is to change it from the page, the
same change adds the setting to `settings.All()` with `Keys: []string{"git.sign_commits"}`, and the row names it.

## Rationale

Agents kept inventing settings and limits again: a number went into code, or into another file than Jig's, and a project
could no longer go to Reel and back with one answer to each question. The map is delivered with every change of code, and
the test keeps its two lists complete. Decided in
adr-20261223-the-teams-settings-stand-in-jigs-file-and-a-persons-own-in-reel.
