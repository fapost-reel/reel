# Changes

What each release of Reel brings, for the people who use it. A release is a section `## X.Y.Z` with the number
of `VERSION`, then lines that begin with `- `, as plain text: no markup and no names of tasks. A plain line may
stand before them, to say what they are about.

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
