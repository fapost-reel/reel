# Changes

What each release of Reel brings, for the people who use it. A release is a section `## X.Y.Z` with the number
of `VERSION`, then lines that begin with `- `, as plain text: no markup and no names of tasks. A plain line may
stand before them, to say what they are about.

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
