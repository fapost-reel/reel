# Changes

What each release of Reel brings, for the people who use it. A release is a section `## X.Y.Z` with the number
of `VERSION`, then lines that begin with `- `, as plain text: no markup and no names of tasks. A plain line may
stand before them, to say what they are about.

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
