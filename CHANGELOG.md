# Changes

What each release of Reel brings, for the people who use it. A release is a section `## X.Y.Z` with the number
of `VERSION`, then lines that begin with `- `, as plain text: no markup and no names of tasks. A plain line may
stand before them, to say what they are about.

## 0.6.0

Reel now looks after a run you started yourself as it does after one of the autopilot: it has a conflict of the pull request resolved, and closes the task after the merge. An update no longer waits for a whole run, only for its stage under way, and open tabs stay signed in through it. On the Mac that Reel is developed on, you can move to the newest main by a press, and back.

Before you upgrade

- The records are kept as in 0.5.0. So you can go back to 0.5.0 on the page This Mac and keep the work done since, as
  long as you have not switched to yet another build. That way was tried with both programs, but not with projects and
  runs in the records. Coming from 0.4.1 or older, go straight to 0.6.0 and read what 0.5.0 lists under this heading:
  from there the way back is as narrow as it says.
- This one switch is still carried out by 0.5.0. It waits for whole runs, unless you pause them, and signs your open
  tabs out.
- After the switch, renew the part that starts Reel, which a switch leaves as it was. Bring your copy of Reel's
  sources to 0.6.0 and run make build there. Then wait until nothing is under way. If you start Reel yourself, stop it
  with Ctrl+C and start it with bin/reel serve. If it starts at login, run bin/reel login on, then log out and in.
  This signs the tabs out once more. Until you have done it, each switch signs them out, and Reel does not go back by
  itself from a build of main.
- If a run you started yourself waits for its merge, a conflict of its pull request is now resolved too, which spends
  your subscription. You are asked before the merge, also where you had said yes to it.
- If 0.5.0 saw a run of your own merged, close its task yourself, in Jig: Reel leaves it alone. Where 0.6.0 is the
  first to see the merge, it closes the task, however old the run is.
- A pull request that was left open before the upgrade stays so until you press "Check again".

What you can do now

- If you develop Reel on this Mac, you can run its newest code there, called main, with the same projects and records.
  Others can pass over this and the next item. Run make main in Reel's sources: it builds the newest commit whose
  checks passed on GitHub. Then This Mac offers "Move to main". There is nothing to build until something was merged
  after this release. Reel tries the build on a copy of your records, and copies your release and the records before
  the switch. "Back to releases" switches nothing at once: main goes on, and the next release is offered once it is
  built. Where you do not press, Reel takes only releases, as before.
- Go back from a build of main. One that falls over is started once more, and if it falls again within an hour, Reel
  returns to the build before, with the work done since. You can do the same on This Mac, or with the command reel
  back where no page opens. This Mac shows the whole line to type, and a second one for where that does not help. The
  second brings back the release you left with its records as they were: what was done since is lost to it. Keep both
  outside Reel.
- Read how Reel works, in the folder docs of the sources: what it is, where you decide, what the sandbox does not
  protect, nine of its pages, and every command and setting. Connecting a project, a new task, the page of a run and
  This Mac are not described yet.

What behaves differently

In a run you start yourself:

- When its pull request conflicts with the default branch, Reel has an agent resolve it and another one read the
  result, and sends that into the same pull request without asking again, at most twice in a row. This holds where the
  project is set to merge, also while the autopilot is off. Before the merge it always asks, and shows what is left of
  each side in each file. Releases and changes to shared files stay with you as before.
- After the merge, yours or Reel's, the task is closed and leaves the queue. If Reel leaves it open, the page of the
  run says why. Where it cannot be told that the merge holds the work of the run, as after a rebase, the task stays
  open and the page only says that it may have been merged.

On the autopilot without stops:

- A pull request that was left open for a reason that may pass is looked at again after 30 minutes, then 1 and 2
  hours, and merged by the same rules. Such a reason is that the time for the checks ran out, that GitHub or GitLab
  did not answer, or that the branch kept falling behind. After a failed check, a conflict that was not resolved, or a
  commit of somebody else it still waits for you. So it does once you changed the autopilot, the level or the trust
  meanwhile. "Do not merge" ends the looks. The page says when Reel looks again. A message comes only once it is
  merged or waits for you.

Everywhere:

- From the next switch on, an update no longer waits for a whole run, only for its stage under way. The run goes on
  with its next stage by itself afterwards, and you need not pause it. An open conversation still holds the update
  until you end it.
- Once you have renewed the part that starts Reel, open tabs load the new build of a switch by themselves and stay
  signed in. One in which you have typed something waits for your press.
- In a project you do not trust, no task is closed after a merge until you do, also not one of the autopilot.
- Reel keeps the last 20 copies of the records from before a change in how they are kept, not 5.

What was fixed

- A second task filed for the same red check could take the place of the first without a word. Reel now refuses it
  while the first is under way, or where the first was filed or merged after you opened the form, and says so.
- In a project that is neither on GitHub nor on GitLab, the pages Knowledge and Specs said that origin did not answer
  and offered to try again. They now say what is the matter, and that the level Commit works there.
- The window for disconnecting a project now says what does not come back with it: the autopilot is off, and you are
  asked again about trust and the board.
- The page Knowledge told you to merge a pull request that Reel merges itself. It now says to wait for it.

What it does not do yet

- What the earlier releases list under this heading still holds, but for two things of 0.5.0: without stops, some pull
  requests that were left open are looked at again, and a switch no longer waits for a run that a limit holds.
- A build of main is one from before a release. The tests for your Mac are not run on it, and This Mac says so.
  Nothing newer is taken by itself: run make main and press again.
- Where a build of main has changed how the records are kept, Reel does not go back by itself. It starts that build
  again and again, in the end once an hour. The command reel back then helps only if nothing was done since, and
  otherwise only the second line on This Mac.
- Those commands are typed on the Mac itself.
- There is still no program to download. CI builds an unsigned trial of one with each release; it is for a narrow
  circle and is not offered to everybody yet.

Tried only against stand-ins or in tests so far, so watch the first time you use them:

- a conflict of a run of your own, and the closing of its task, on a real GitHub or GitLab;
- a pull request looked at again on a real GitHub or GitLab;
- an update that waits for the stage of a real agent;
- the renewed part that starts Reel at a real login, and a build of main that falls over there, in a power cut or on a
  full disk. The move to main, the return by itself and both commands were tried with real programs on new records;
- what the earlier releases list here: take it as still untried.

## 0.5.0

On the autopilot without stops, Reel now brings a task to the merge by itself in many more cases. It waits out a limit of your subscription or a lost network, sends again what did not get through, and merges what it could not check here, with a record of it. In both modes of the autopilot it now has a conflict with the default branch resolved. You are asked once for each project whether you trust it. And before a pull request is sent, you can look at every changed line.

Before you upgrade

- If you use the autopilot without stops, know that it now merges more. Until now it asked you before it merged work
  that Reel could not check all of on your Mac, or a project whose checks it does not run. Now it merges such work
  once the checks of the pull request have passed. So what guards your default branch there is the CI of the project:
  look whether it is good enough, or choose the autopilot with stops for the runs to come. A raise of the version is
  still asked about.
- This also holds for work from before the upgrade. In such a project Reel takes back, soon after it starts, a
  question about a merge that it would not ask now, and merges once the checks have passed. If you do not want one of
  them merged, answer it before you upgrade, or set the level of the project lower than a merge. To switch the
  autopilot off is not enough for these. An autopilot that was suspended is tried again by itself, and a sending that
  failed for the network may be made again. Both stay with you if the autopilot is off.
- The records are kept in a new way, and 0.4.1 refuses them afterwards. Reel copies them first, and the only way back
  is that copy. On the page This Mac you can go back only as long as nothing new was recorded since the switch. What
  the autopilot does by itself counts, so the way may close within minutes. Later a fault is mended by a newer
  release.
- Bring your copy of Reel's sources to 0.5.0 before you run make stable. Coming from 0.3.0, go straight to 0.5.0, and
  read what 0.4.0 lists under this heading too.
- Projects that are connected now count as trusted, and nothing changes for them. If there is one you do not trust,
  press "Stop trusting" in its settings after the upgrade. A folder that was still being connected is asked about
  first, and so is a project you disconnected and connect again.

What you can do now

- Say once whether you trust a project, when you connect its folder and before any agent reads it. Without your yes
  nothing of it begins: no run, conversation, check or script, and nothing is sent or merged. With a yes Reel does not
  ask about changes to the files of the project, whoever makes them. What you allow one by one stays as it was:
  scripts after a merge, the container for the checks, the board and the tools of a tracker still wait for you when
  they change. You can change the answer in the project's settings. A no there switches the autopilot off, pauses runs
  after their stage, closes conversations and holds merges that wait. A later yes starts none of it by itself.
- See the changed lines of every file before you send the work, where Reel stops to show it to you. Known kinds of
  keys are hidden, and a file too large to show says so.
- Leave a document out at that stop, if only the stage that writes knowledge has changed it. Reel marks those that
  seem not to belong to the change. You are shown what is left before anything is sent. In a project with a script of
  its own that judges the knowledge, nothing can be left out.
- Send the work back from there in your own words, to have the code changed or the knowledge written again.

What behaves differently

- When the pull request of an autopilot's run conflicts with the default branch, Reel starts another run that resolves
  it, in both modes and only where the project is set to merge. One agent joins the two sides, another reads the
  result, the checks run again, and the result goes into the same pull request, with nothing forced. That spends your
  subscription as any run does. While the autopilot is off or suspended no such run starts, and once the time for the
  checks is over the pull request waits for you. After two resolutions the next conflict waits for you, until you
  press "Check again". Pull requests of runs you started yourself, of releases and of changes to shared files such as
  the settings or a roadmap stay with you as before.
- Such a resolution is held where Reel finds that an edit of either side is gone. The agent may mend it twice, then
  you are asked, with some of the lines named. Where Reel is in doubt, another agent has to judge it first. This does
  not see everything, as told below.

On the autopilot without stops alone; with stops, and in a run you start yourself, all of this stays as it was:

- Reel merges by itself what it could not check here, once at least one check of the pull request has passed on that
  very commit and none has failed. Before that it writes down what did not run, and the page of the run names it. Reel
  does not know whether CI ran it. Tests that the project itself leaves to CI by its setting for the full set are not
  named there. An open finding that blocks, a commit of somebody else or a review that the repository asks for still
  stops the merge.
- A criterion of the task that could not be proven here goes on too, but only where the program of the check that
  would prove it is missing on your Mac. That this check would prove it is the agent's word, and the record shows the
  two side by side. Where the sandbox refused the check and no check of the pull request is named that proves the
  criterion, or where no check can prove it at all, the run still waits for you.
- A limit of your subscription or a lost network no longer uses up the attempts of a task. The run waits for the time
  Claude Code names, or else tries again after 30 seconds and then ever more seldom, up to every half hour. Work that
  is cut off again and again after the service had answered is forgiven five times for a stage.
- A suspended autopilot tries again by itself after 30 minutes, then 1, 2 and every 4 hours, and goes on once that
  works. The page says why it waits and when it tries again, with a button to end the wait. Where a check in a
  container changed files that git runs, it still waits for you. So it does where Reel may repeat none of the runs
  that were refused access, such as when you paused the only one.
- When a sending did not get through, Reel looks at GitHub or GitLab for what arrived, and sends again only where
  nothing stands in the way, three times at most. It looks for up to some 17 hours, and then tells you. A sending that
  was cut off by a crash of Reel itself still waits for you: look for the branch and the pull request, then press
  "Repeat".
- A stage that Reel broke off keeps its attempt the first time, and is repeated as long as attempts are left and its
  files could be put back. If Reel crashed and no attempt is left, the run now ends as failed where the stage has
  changed no file; until now it waited for you. In the other cases it still does.
- A run that waits for your answer about a merge no longer keeps the next task from starting. That task may then begin
  without the waiting work, and conflict with it later.

In every run:

- An agent and the checks can no longer write some files that git usually ignores and that start programs of yours:
  settings.local.json of Claude Code, lefthook-local, mise.local.toml, .envrc.local, .envrc.private and the hooks that
  husky makes. Where a task needs one changed, the agent tells you. A test of a project that writes a file of such a
  name fails under Reel, and so may the install of a package that brings one.
- When you start a run yourself and the folder is not clean, Reel names up to five files that stand in the way. Where
  your own git settings alone hide a file, it says what to do.

What was fixed

- "Leave it open", pressed while Reel was looking at the pull request, could come too late. Now it stops that merge.
- A second task for a breakage of the same check was refused, since its suggested id was taken. Reel now suggests a
  free one.
- After the task for an earlier breakage was merged, the page advised to continue on fresh main though another check
  was red.

What it does not do yet

- What the earlier releases list under this heading still holds, but for one thing: Reel now asks for your yes to a
  project.
- In a resolved conflict Reel may miss that an edit was lost: where only the order of words changed, where the same
  words stand elsewhere in the file, where two lines differ only in signs or indent, or where a file that the default
  branch deleted came back. Another agent reads every resolution, but that proves nothing either. When two tasks
  changed the same lines, look at the merged result yourself.
- A yes trusts everybody who can change that project, later too. A change that weakens its checks is not noticed by
  Reel.
- After a no, what was already on its way may still go out, and a script that runs comes to its end.
- A run that resolves a conflict does not bring the knowledge up to date, and its sending is not made again by itself.
- A pull request that Reel left open, such as after a red check or the time limit, still waits for you, also without
  stops. Press "Check again" once the reason is gone.
- Without stops a weekly limit can hold a run, and its place, for days. A switch to another release waits for that run
  too, unless you pause it.
- Settings of editors and of other agents are not closed to the agent, even where git ignores them, and a check in a
  container can still write the closed files.

Tried only against stand-ins or in tests so far, so watch the first time you use them:

- a conflict resolved on GitLab. On GitHub it was tried with real agents in a trial repository;
- a real limit of a subscription: what Claude Code prints then was not seen;
- a sending made again on a real GitHub or GitLab;
- the way back from 0.5.0 to 0.4.1;
- what 0.4.0 and 0.4.1 list as untried: take it as still untried.

## 0.4.1

Reel itself is as in 0.4.0. This release is there because 0.4.0 could not be made stable from its own sources.

Before you upgrade

- Coming from 0.3.0, go straight to 0.4.1: the command make stable takes the newest release by itself. What 0.4.0 lists
  under this heading still holds, but that renewing the part which carries out the switch was tried since, as told below.
  Where it says to bring your sources to 0.4.0, bring them to 0.4.1.

What was fixed

- In the sources of 0.4.0, make stable stopped at the tests for your Mac, and the release could not be switched to. One of
  those tests took a setting that make stable passes on for its own. Nothing in Reel was at fault, and that test now
  leaves the setting out.

What was tried since 0.4.0

- Renewing the part that carries out the switch before you switch: 0.3.0 started under that of 0.4.0. Also make stable
  with an account named by git config: it asked GitHub and went on to the build and the tests.
- The switch from 0.3.0 itself and the way back are still untried.

## 0.4.0

You can now choose the model of every stage yourself, set up a board of YouTrack, GitHub Projects or GitLab without writing a file, and see on one page the reviews asked of you and how those of your runs' pull requests stand. Reel can tell your team in Slack about a pull request, after your yes. And a run held by a fault that is not its own no longer has to be done again. After a power cut in the middle of a stage, the autopilot without stops repeats that stage by itself.

Before you upgrade

- Bring your copy of Reel's sources to 0.4.0 before you run make stable. That of 0.3.0 would also build 0.4.0, but it
  would leave out the tests for your Mac and still call them passed.
- The records are kept in a new way, and 0.3.0 refuses them afterwards. Reel copies them first. On the page This Mac you
  can go back only as long as nothing new was recorded since the switch; later a fault is mended by a newer release.
- Coming from 0.3.0, the way back may close within minutes. The part of Reel that carries out the switch is still that of
  0.3.0, and it counts as something new what 0.4.0 notes by itself soon after it starts: that it looked for reviews asked
  of you. This Mac then still offers the way back, but pressing it only starts 0.4.0 again and says why. To keep the way
  open, renew that part before you switch: in the sources of 0.4.0 run make build, stop Reel and start it again with
  bin/reel serve. If Reel starts at login, run bin/reel login on as well, then log out and in. What 0.4.0 only reads then
  no longer closes the way. What you or a run do still does, and so do the checks of a pull request that waits for its
  merge and a notification about a run. This order was not tried.
- Choosing a model on the new page Flow counts as something new, and so does saving a token for a tracker: from then on
  there is no way back to 0.3.0, and taking the choice back does not open it again. So look first whether 0.4.0 works for
  you. Going back needs no reset of the models: it brings the records as they were before the upgrade. A token of Slack
  stays in the Keychain, where 0.3.0 does not show it: remove it on This Mac before.
- If a project is to name a channel of Slack in its process file, upgrade everybody first. 0.3.0 refuses such a file and
  starts no run there. A board set up in the new way is passed over by 0.3.0: it says so in the settings and moves no
  card.
- macOS will tell you of reviews that colleagues ask of you on GitHub, at first also those of the last day. The switch for
  notifications on This Mac turns them off, together with those about your runs.
- The text of a pull request is now short. The proof of each criterion stays in Reel, on the page of the run, and a
  colleague without Reel does not see it.
- If gh on your Mac is signed in to several accounts on github.com, name the one for your copy of Reel's sources before
  make stable: run git config reel.account there, with the login after it. Without that, make stable of 0.4.0 stops at
  once and names the accounts. With one account there is nothing to do.
- Pull requests that Reel stopped leading earlier, and of which it does not know that they were merged or closed, may
  appear under "Waiting for you" after the upgrade.

What you can do now

- Choose the model of each stage on the new page Flow: for every class of task, for one class alone, or for a release.
  There is also a general model and one for conversations. The choice is yours, for one project on this Mac, and nothing
  of it goes into the repository. It comes before what the project's file names, and holds from the next stage that
  starts, in a run that goes on too. With no choice all stays as it was. A model you cannot use ends the stage at once and
  says so; Claude Code no longer takes another in its place.
- Set up a board in the settings of a project, or while you connect a folder: for YouTrack, GitHub Projects or GitLab. You
  choose the project or board, the columns and what moves a card, try it on an issue, and see the text before it is sent
  as one commit. No card moves before that text is on the default branch and you have allowed it. YouTrack asks for a
  token of yours, kept in the Keychain; for GitHub and GitLab Reel uses the one that gh or glab holds, and names the
  command where a right is missing. Reel can create a project in YouTrack and GitHub; a board in GitLab you make yourself.
- Describe a board of any other tracker by hand where it can be read and moved over HTTPS with one request each. A program
  in between is no longer needed for that.
- See on the new page Reviews the reviews asked of you, the open pull requests that runs of Reel sent, with whose turn it
  is, and the cards of the issues those runs carry. Your other pull requests and cards do not stand there. The page only
  shows, and leads to where a thing is decided. Reel looks for reviews asked of you every five minutes, and counts only
  requests that name you, not those to a team.
- Tell your team in Slack about a pull request that a run sent: when it is opened, when fixes went out after a review, and
  when it is merged. The project names the channel and the texts in .reel/process.yaml, and you save a token of your own
  Slack app on This Mac. Each message waits for your "Send", goes out in your name, and is never sent twice by itself.
  With that token Reel also looks every five minutes through a channel a project names for messages that name you and a
  pull request. It keeps no text of a colleague.
- Go on with a finished change that is held by a red check. "Continue on fresh main" takes the same change to the newest
  default branch, and what you answered and approved goes along. Reel refuses it where the default branch has touched the
  same files, and the run then waits as before.
- File the task that mends such a check from the page of the run, with "File a task for this breakage". It can start at
  once, in a copy of its own, while the first run waits.
- Accept a criterion that cannot be proven on your Mac with one press: "Enough for me, I accept". The verification runs
  again and has to repeat your words, and they stand in the text Reel writes for the pull request. When you confirm a
  conversation about the verification, you see what you accepted and tick what you take back.
- Change the title and the text of a pull request before you send it.
- Mark on the page of a merged run what turned out to be broken, in your own words, under "Defects found after the merge".
  From there you can file a task to mend it. A mark can be taken back and stays in the history; a run without one is
  called not marked, never free of defects.
- Follow a conversation in a short view, with your messages, one line for the work and the answers, or in the detailed one
  as before. The choice acts from the next conversation. Under the terminal stand the folder, the branch, the model, how
  full the context is and the cost.

What behaves differently

- The queue and the page of a run say beforehand why a task cannot be started by hand, such as another run in the folder
  or files not committed, and how to lift it.
- The page Release no longer asks how the project releases in a form. Reel finds the files and the form of the tag itself,
  lets you choose where that is unclear, and shows them beside the number. What holds a release stands there before you
  press, and a release that stopped says why.
- Agents write a pull request in the language the project's knowledge names, then in the one you chose for documents, then
  in that of the titles merged last.
- A verification may leave open only what the task asked for. A check nobody asked for no longer stops a run that began
  after the upgrade.
- A pull request that Reel stopped leading, for a conflict, a failed check or the time limit, now waits for you: on the
  queue, in the list of runs and on the page of the run, with the reason and what you can do. Until now it did not stand
  under "Waiting for you": the reason was on the page of the run, at its stage ship, and the queue went on promising the
  merge.
- When Reel was cut off in the middle of a stage, as by a power cut, a run of the autopilot without stops goes on by
  itself at the next start, once for a stage. Reel keeps the unfinished change first, shown on the page of the run, puts
  the files back to where the stage began and repeats it. Until now it did so only where no file had changed. A second cut
  waits for you, and so do a cut while the work is being sent, a stage with no attempt left, and a change that cannot be
  kept or put back safely, such as one with a key in it or one of .gitignore.
- When you send work back, at a review, at a verification or at a design, you choose the reason from a list. Nothing is
  chosen for you, and the history shows it.
- The journal of a run names which checks of its pull request were red and how long they took, where Reel waits for them
  to merge.
- When the agent answered "nothing to repair" and the next verification fails for another reason, Reel has that repaired
  too, within the same two repairs as before. Until now such a run waited for you with the old answer. This holds for runs
  begun before the upgrade too.
- Route depth and the memory of conversations moved from the settings to the page Flow, on its tab Process.
- A stage gone through again is called round 2 everywhere on the page of a run.
- Every page is laid out as cards with room between them.

What was fixed

- A release could not be prepared with Claude Code at all: 0.3.0 stopped at its first stage and named an input of no known
  kind.
- A fault could be hidden where the sandbox refused another check of the same script: all of its red checks were then left
  to CI. Now only the one that was refused is.
- When a board's card or the reviews of a pull request could not be read, the page kept the first reason after another had
  taken its place.
- A refused sending of long edits of a roadmap looked like a success. It now says why it was refused.
- On This Mac the line that macOS refused notifications stayed after a test was shown.
- An item of a roadmap without a title could join a wave it was not named in.
- Connecting a project said that git has no user.name where git only could not read its settings.

What it does not do yet

- What the earlier releases list under this heading still holds, but for one thing: to move cards, Reel no longer needs a
  server for the Model Context Protocol on your Mac. A board it reaches over HTTPS works without one.
- Reviews on GitLab are still not read, neither those of your pull requests nor those asked of you.
- A board that is described already is not changed on the page, and there is no setup for ClickUp or other trackers.
- Only boards of GitLab whose lists are labels can be set up. Leading a card to Closed there closes the issue in your
  name.
- The models to choose from are those of Claude. Other agents and an API key are still to come.

Tried only against stand-ins or in tests so far, so watch the first time you use them:

- every board: nothing was sent to a real YouTrack, GitHub Projects or GitLab;
- the messages to a team, and the search for your name in a channel: no real Slack was asked;
- a notification about a review that was really asked. The question itself was put to GitHub;
- "Continue on fresh main", a task filed for a breakage, and a criterion accepted by a press, each with a real agent;
- a choice of model for one class or for a release. Models chosen for every class were tried in a real run, but a model
  that your account may not use only under a made-up name;
- the short text of a pull request and its language: hardly seen in real runs so far, and not with your own edit of it in
  a browser;
- the short view and the line under the terminal with a real agent: the real Claude Code was asked against a stand-in of
  the service;
- a release prepared and sent by Reel with a real agent;
- a real power cut, and the files put back after it: the tests end Reel at each step;
- a pull request that Reel stopped leading, and the names and times of its checks, on a real GitHub or GitLab;
- make stable with an account named by git config: it was not run against GitHub;
- the way back from 0.4.0 to 0.3.0;
- what 0.3.0 lists here, but for the stages of a run, which have since worked on the real service: take the rest as still
  untried.

## 0.3.0

You can now connect a project from the page, with Jig or without it, and see the queue as a board. Reel follows the reviews of a pull request and the card on your team's board. And in an agent's sandbox, only the agent itself reaches Anthropic, not the commands it starts.

Before you upgrade

- The records are kept in a new way, and 0.2.0 refuses them afterwards. Reel copies them first. On the page This Mac you
  can go back only as long as nothing new was recorded since the switch; later a fault is mended by a newer release.
- Coming from 0.2.0, the way back may close within minutes. The part of Reel that carries out the switch is still that of
  0.2.0, and it counts even a reading of reviews as something new. 0.3.0 reads every pull request it ever sent soon after
  it starts. This Mac then still offers the way back, but pressing it only starts 0.3.0 again and says why. To renew that
  part, bring your copy of Reel's sources to 0.3.0, run make build, stop Reel and start it again with bin/reel serve. If
  Reel starts at login, turn that off and on on This Mac once 0.3.0 runs, then log out and in. From then on, readings of
  reviews and of cards no longer count.
- Agents need a Claude Code that macOS protects from a debugger, as the official build is. Another one, or one started by
  a script of yours that stays in front of it, gets no connection, and its stages and conversations fail. The run's journal,
  or a notice beside the conversation, says that something was kept from the network. To check yours, run codesign -dv with
  the path of claude: a protected one shows runtime among its flags.
- If a project is to use your team's board, or a stage that ends with the approval, upgrade everybody first. 0.2.0 refuses
  a process file with either one and starts no run there.

What this release closes

- In 0.2.0, everything an agent started in its sandbox, the project's own code included, could also reach Anthropic's
  servers. Now only the agent's own process, which Reel started, reaches them: Reel asks macOS who is calling. What was
  refused stands in the run's journal, or beside the terminal of a conversation.
- Git keeps settings in a folder that can have it start programs. In 0.2.0, a folder somebody else had prepared could have
  such a program started outside the sandbox as soon as Reel looked at the folder. Now Reel has git start none of them
  there. An ordinary clone brings none along.
- Agents and checks could read what Homebrew's programs keep, such as databases and logs. That is now closed, unless the
  project itself lies there.
- What stays open: the agent itself still talks to Anthropic, and what it reads goes there. What a command read can still
  end up in the change; Reel looks for keys in it, but knows only the usual kinds. Nor does any of this restrain what you
  allowed to run outside the sandbox, or the programs of your Mac that checks reach once you opened its ports to them.

What you can do now

- Connect a project step by step, on a page of its own. For a project that Jig runs, you see what goes, what comes and
  every file of Jig's that was edited by hand, and you say yes to each of those. Reel then makes one commit on a branch of
  its own; your files and your branch stay as they are. Reel opens the pull request when you press, and never merges it.
  Once it is merged, Jig stops for everybody in the project.
- Connect a project that never had Jig the same way. The commit brings settings, the checks its files ask for, the lines
  for .gitignore and three documents: glossary, architecture and rules. An agent can read the code in a copy and propose
  their text, on your subscription; you accept or leave out each, word for word. Without that they are empty forms. The
  commit also brings Reel's skill and tools for Claude Code and Codex, and a section in AGENTS.md, for everybody in the
  project. You can open every file before you press.
- Change your mind while the branch of a connection waits for its merge. "Take it back" names what goes before you press:
  the open pull request is closed, the branch is deleted on the server and in the folder, and the folder leaves "Being
  connected". Your files and other branches stay. It refuses, and says why, for example when the pull request is merged
  already, when the branch is checked out or holds anything but the commit Reel made, when another pull request hangs on
  it, or when the server does not answer. You can also add the folder without changing it; the branch and the pull request
  then stay.
- Undo a connection after its merge: the command reel detach makes a commit for you to merge. It brings Jig back where Jig
  was; where it was not, it takes Reel out and leaves the knowledge and the checks.
- See the queue as a board: what waits for you, what is in progress, the backlog and what is paused, with two more columns
  in a project on Jig's staging flow, in which Reel itself still starts no run. Drag a card to pause a task, resume it,
  start it or change the order. Where a start would pass over something, Reel asks first. Runs that you started outside the
  queue stand there too.
- See the reviews of a pull request on the page of its run: who was asked, what each said in which round, and how long each
  side waited. Reel only reads, and counts bots apart. What GitHub does not tell is shown as no data.
- Have a stage that your process puts after the pull request end by itself when the pull request is approved, with the
  signal approved. You can still end it yourself.
- Have the card of an issue follow the run on your team's board: started, pull request opened, merged, and the stages
  outside Reel. The project describes the board in .reel/process.yaml, and nothing moves before you allow exactly that text
  in the settings; a changed text asks again. No agent takes part. Reel reads the card before and after, never repeats a
  move by itself, and asks you when a move failed or somebody took the card back.
- Choose on This Mac the language in which agents speak to you and the one for documents. A project whose own rules name a
  language keeps it for documents.
- Read and search the knowledge in force on the page Knowledge. What waits for your yes is on its second tab.
- Pause a run while it waits for you: it pauses once you have answered. And start a task again from the page of its run
  after the run failed or was cancelled.
- Report a fault from every page, even with no project.

What behaves differently

- "Connect project" stands where "Add project" stood. There, "Add without changing it" does what adding did.
- What an agent proposes now stands on the page it is about, no longer beside the conversations: on the run, on the queue
  or on Specs. A drafted answer is filled in where you decide.
- Conversations lists the open ones; the closed ones are behind the three dots. Each is named by its tasks. Before it has
  any, an open one goes by the first words you typed and a closed one by the time it began. The icon of an open one says
  whether the agent works or waits for you.
- The page Release is four steps with one button each: what goes in, the number, the notes and the release.
- The queue opens as a board. The list is one press away, and your browser remembers your choice.
- The settings of a project are in two tabs, yours and the team's. Report a fault is no longer on This Mac but in the bar
  at the side.
- A repository that uses a form of git Reel does not know is refused, and the refusal names it.
- A repository without a single commit is refused when you add or connect it, and Reel says why.

What was fixed

- In a project of Jig, the commands reel attach and reel detach broke off with an error when the queue held a task that a
  session of Jig had taken. They now read such a project, and so does the page that connects it.

What it does not do yet

- What 0.1.0 and 0.2.0 list under this heading still holds, but for one thing: Reel now sets up a project without Jig when
  you connect it. One you only add is as before.
- Do not give Reel a project you do not trust. It does not yet ask for your yes to the project's own instructions, and
  agents follow them. And it installs no packages: you do that in the project's folder, outside the sandbox, and whatever a
  package runs then has all your rights.
- Reel gives a project in Java, .NET or Dart its settings, but still runs no checks there.
- Reviews on GitLab are not read; a stage that waits for the approval is yours to end there.
- To move cards on your team's board, Reel needs a server for the Model Context Protocol that runs as a program on your
  Mac. A tracker that offers one only over the network needs a program in between. Reel sees no tasks of the same issue in
  other clones, so a card may move on while a colleague still works.
- You read the knowledge in force on the page, but cannot edit it there.

Tried only against stand-ins or in tests so far, so watch the first time you use them:

- the stages of a run, and the reading of an issue, on Anthropic's real service in the new sandbox. A conversation was tried
  there: the agent answered and ran a command;
- a connection sent to GitHub or GitLab as a pull request, and one taken back there;
- moving a card on a real team's board;
- a stage ended by a real approval. Reading reviews was tried on real pull requests of GitHub;
- the chosen languages and the names of conversations with a real agent;
- the way back from 0.3.0 to 0.2.0;
- what 0.2.0 lists here: take it as still untried.

## 0.2.0

You can now lead a whole project inside Reel: talk with an agent about it, take tasks from its roadmap, change its specifications and make its releases. A run also stops less often for what is no fault of the work.

Before you upgrade

- The records are kept in a new way, and 0.1.0 refuses them afterwards. Reel copies them first. On the page This Mac you
  can go back only as long as nothing new was recorded since the switch; later a fault is mended by a newer release.
- A run begun before the upgrade goes on with the instructions it began with. What is new below about verifications holds
  for runs begun after it.
- Building Reel now needs Node 24.15 or newer. make build and make stable say so before they begin, and name at once
  whatever else is missing or too old: Go, Node or Apple's command line tools.
- A PHP project may be refused a run that 0.1.0 would have started, where the PHP its checks would find is missing or older
  than composer.json asks for. The refusal says how to mend it.
- A project you attached with 0.1.0 keeps the older skill of Reel for sessions of Claude Code and Codex, which does not tell
  them how to change a specification. The upgrade does not replace it, and reel detach will say that it differs.

What you can do now

- Talk with an agent about the whole project, in the new section Conversations. It files tasks, changes the queue and starts
  runs through Reel, and changes no file of the project. What only you may press, it lays ready under "Proposed by agents"
  beside the terminal.
- Close the page and the conversation goes on; open it again and you are back in it. Up to three can run at once, in
  all your projects together. One ends when you end it, after an hour with no page, and after four hours at the latest. An
  earlier one can be continued for 30 days, unless the project's settings say to keep none, and one cut off by a restart goes
  on only when you press Continue. The page shows what the conversations cost, as an estimate and apart from runs.
- Paste or drop an image, up to 10 MB, into any terminal on Reel's page.
- File a task from an item of a roadmap on the page Specs, link an item to a task that is there, and check an item whose
  task was merged. Your choices go out with one press, as one commit and as far as the project's setting lets work go.
- Have an agent draft a change of a specification and its roadmap while you talk an idea over. The draft changes nothing: you
  read it word for word under "Proposed by agents" and send it with one press. If the specification changed meanwhile, the
  draft is refused and has to be made again.
- Plan and make a project's release on the new page Release. It shows what was merged since the last one and what the plan
  still waits for. Agents read every change, ask you for the number and write the notes; one yes sends the release, and
  Reel merges it if the project's setting goes that far, asking once more where it did not run all the checks itself. If
  something else is merged after the notes, nothing goes out until they tell it.
- While the agents prepare a release, Reel merges nothing else in the project. Once the release waits for you or for its
  merge, that holds only as long as the project waits for checks, 30 minutes unless you changed it. Reel never sets the tag:
  where your project uses tags, the next release waits until it is there.
- See on This Mac which of git, gh, glab and Claude Code are there, in which version, and whether gh and glab are signed in.
  What is missing stands there with the command that installs it.
- Let a project's runs use one PHP version of Laravel Herd, as they could already use a Node of nvm's or a Python of pyenv's.
- Take a project out of Reel, with the button beside Open on the page of projects. Reel then leaves it alone; its folder and
  records stay, and adding the same folder again brings back its tasks and runs, with the autopilot off. It is refused while
  anything of the project is under way, or while Reel is to merge a pull request of it or asks you about one. A pull request
  you merge yourself does not hold it back, but Reel stops watching it until the project is back.
- Choose a light or a dark look, or the one your Mac has.
- Report a fault from This Mac or from a stage that failed. Reel lays out its version, your macOS and, for a stage, its name,
  its runtime and the kind of its error. You read it, change it and open the issue on GitHub yourself: Reel sends nothing.

What behaves differently

- Projects are cards, each with three numbers that lead further: what waits for you, what is at work and what is queued.
  They take the place of the list of all that waits. The separate pages for what waits for you and for what the autopilot
  decided without you are gone: a run says itself what it waits for, and what agents propose stands on Conversations.
- The page of a run has tabs, and each part scrolls by itself: "Stages and journal", "Artifacts" with every file of the run,
  "Conversation" while there is one, and "Your decision" while the run waits for you. The stages are drawn as blocks with
  arrows; the table with the time scale is one press away.
- A design can be approved only once you have opened each of its documents.
- On the page Knowledge you accept or reject a document in its own line of the list.
- Lists to choose from are Reel's own, and the lists of projects and of tasks to wait for can be searched.
- A verification can now say that something cannot be proven here, for example because a test needs a port that is closed to
  it. That is no longer taken for a fault: no repair is spent, nothing is sent, and the run waits for you.
- Where only a check of the pull request can prove something, and the project's setting goes as far as a pull request, the
  work goes out as one. Reel merges it only once that very check has passed on that commit, and still asks you first. Where
  Reel has seen no such check on the project's newest pull requests, the run waits for you instead.
- The versions a project names for PHP and Python are compared before a run, as Node's was. Only a PHP that the checks are
  certain to need stops a run; a Python of another version is only told.

What was fixed

- An agent whose answer was refused is now told why at its next attempt, at every step. When a key or token was found in the
  work, it and you are told the kind, the file and the line, never the key itself. Before, a made-up key in a test could stop
  a run with nobody knowing where it stood.
- A second review no longer stops a run over how the agent worded that a finding was repaired. Reel reads one fixed field, and
  a repair that holds only in part counts as not repaired.

What it does not do yet

- What 0.1.0 lists under this heading still holds.
- An agent can change a specification that is there, not begin a new one.
- A conversation about a new task or about a step still ends with its page.
- A release cannot be prepared for a project that keeps its number only in the tag and has no notes, nor where work goes no
  further than a commit.
- This Mac calls glab signed in after a login through the browser too, though Reel does not take such a login. Sign in with a
  personal token.
- Of Herd only the PHP program itself is used, not its php.ini or its Composer.

Tried only against stand-ins or in tests so far, so watch the first time you use them:

- a whole release with real agents, and one sent to GitHub or GitLab;
- sending edits of a roadmap or a specification to GitHub or GitLab;
- real agents writing the new verification, and a merge that waits for a named check on GitHub or GitLab;
- pasting an image in the browser into a conversation with a real agent. Claude Code itself was seen to take one;
- a PHP of a real Laravel Herd;
- taking out a project with real work in it;
- what 0.1.0 lists here: take it as still untried, above all switching from one release to the next on This Mac, and back.

## 0.1.0

The first release. Reel takes a coding task on your Mac from a description to a pull request: Claude Code does the work step by step, Reel leads it, and a page in your browser shows it.

What you can do

- Describe a task in a form, or talk it through with an agent that writes the description for you. An issue of your
  team's tracker can fill the form too, through an MCP server the project names and you allow.
- Let Reel judge how risky the task is, in five classes, and choose its steps. A small one is written, checked and sent. A
  larger one is analysed and planned first, and its change is read by fresh agents. In the two highest classes no code is
  changed before a design is approved.
- Have Reel run the project's own checks itself, not take an agent's word for them: Go, Node, PHP, Python, Ruby, Rust,
  shell and Swift. A failed check or a serious review finding is sent back for repair up to twice, then Reel asks you.
- Choose how far the work goes: shown to you first, a commit, a branch, a pull request, or a merge once the checks of the
  pull request have passed, which is the setting a new project begins with. A task you start yourself asks before
  anything leaves your Mac.
- Keep a queue with priorities and dependencies, and switch on the autopilot to work through it, several tasks at once if
  you like. It stops for your decisions, or, if you choose so, takes the recommended answers and approves designs itself.
  Either way it does not merge without your yes what raises the project's version or what Reel ran no checks on.
- Watch a run live: its steps, what each one left behind, tokens, time and estimated cost. Pause it, stop a step, run one
  again, or talk with an agent about a step or a design.
- See what waits for you in all your projects on one page, and hear of it by a macOS notification or your own Telegram bot.
- File tasks, start them and follow runs from a session of Claude Code or Codex, once you add the MCP server reel mcp to
  it and put bin/reel on your PATH as reel. Such an agent can prepare an answer, a merge or a cancellation, but it takes
  your press on the page to carry it out.
- Work on a project that uses Jig, the tool Reel grew out of. Reel reads the same tasks, queue, roadmaps and knowledge,
  and you approve proposed knowledge on the page. The command reel attach puts Reel in Jig's place, in a commit you
  merge, and reel detach brings Jig back.
- Change the steps and the instructions of the agents for a project, with files in its .reel folder.
- Have Reel start when you log in, and switch to a newer release, or back, on the page This Mac. Both need a Reel placed
  by make stable.

How the agents are held

- An agent at work on a task runs in a macOS sandbox. It writes only in the working copy of its run and a temporary folder,
  cannot read your home folder but for that copy and some tools, and reaches only Anthropic's API. It can still read the
  environment variables of your other programs, so keep no secrets there. A task you start yourself on the page works in
  your own checkout, the autopilot in copies.
- Your own set-up of Claude Code, such as CLAUDE.md, skills, hooks and MCP servers, does not reach these agents.
- The project's scripts after a pull request is opened or merged, and checks in a Devilbox container (a Docker set-up for
  PHP), run outside that sandbox. Neither runs before you allow it for the project.

What it does not do yet

- Only Claude Code does the work. Codex and other agents cannot be chosen for a step.
- It does not set up a new project. Without Jig you add .ai/workspace and .ai/runtime to .gitignore yourself, and Reel runs
  no checks, since it reads from Jig's files which to run.
- Its checks install nothing and have no network: the project's packages have to be there already. The ports of your Mac are
  closed to them until you open them, and most tools kept in your home folder are not seen.
- It opens pull requests on github.com and GitLab only, straight into the default branch and never into a staging branch.
  One on which no check runs there is left for you to merge.
- It has no checks of its own for Java, .NET and Dart, and knows no containers but Devilbox.
- There is no program to download: you build Reel from its source.

Tried only against stand-ins so far, so watch the first time you use them:

- merging on GitHub, and everything on GitLab;
- make stable, and switching to another release and back;
- Telegram messages, starting at login, and reading an issue from a tracker;
- a live session of Claude Code or Codex working through reel mcp;
- checks with Jest, Vitest, ESLint, Pest, PHPStan, pytest, Ruff, mypy, RSpec, RuboCop and Rust's cargo, and with PHPUnit
  and Pint outside a Devilbox container.

What it needs

- macOS. It was made and tried on macOS 27, and no older one is known to work.
- Claude Code with a subscription, and a token of its own for Reel's agents, kept in the Keychain. The page This Mac shows
  the two commands that make and save it.
- git 2.38 or newer, and gh signed in for GitHub or glab for GitLab.
- To build it: Go 1.27.5, Node with npm, and Apple's command line tools. In Reel's repository run make build, then
  bin/reel serve, which opens the page. To run the release itself, run make stable before that: it needs gh, and
  tests the release on your Mac for several minutes.
