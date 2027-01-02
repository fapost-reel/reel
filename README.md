<h1>
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="brand/logo-white.svg">
    <img src="brand/logo.svg" alt="Reel" height="72">
  </picture>
</h1>

Reel takes a coding task on your Mac from a description to a pull request. Claude Code does the work step by step, Reel
leads it, and a page in your browser shows what happens as it happens.

- **The process is code, not a prompt.** Reel judges how risky a task is, chooses its steps by that, and starts a fresh
  agent for each one. No agent can skip a step.
- **Checks are run, not believed.** Reel runs the project's own checks itself. What fails goes back for repair, then to you.
- **You decide how far it goes**: a change shown to you, a commit, a branch, a pull request, or a merge.
- **Agents are held.** They work in a macOS sandbox and write only in the working copy of their run and a temporary folder. Of the
  network the agent itself reaches only Anthropic's API, and the commands it starts not even that. Your home folder is closed
  to them, but for that copy, some tools and Go's downloaded modules.

Reel grew out of [Jig](https://github.com/fapost-jig/jig) and reads the same tasks, queue and knowledge.

## Where it stands

Reel is at an early stage: much is missing, and what is there still changes. **For now, use it to work on Reel itself, not on
your work projects.** Today:

- It runs on macOS only, and you build it from the sources: there is no program to download yet.
  CI builds an unsigned trial of one with each release; it is for a narrow circle and is not offered to everybody yet.
- Its agents are Claude Code only, on **a Claude subscription of your own**. An API key is not taken yet.

What it can and cannot do yet is in [CHANGELOG.md](CHANGELOG.md).

## What you need

| | |
|---|---|
| macOS | made and tried on macOS 27; no older one is known to work |
| Apple's command line tools | `xcode-select --install` |
| Go | 1.27.5 or newer |
| Node with npm | 24.15 or newer; the project's own checks use 24 |
| git | 2.38 or newer |
| [gh](https://cli.github.com) | signed in: `gh auth login`; for a project on GitLab, `glab` instead |
| [Claude Code](https://claude.com/claude-code) | the official build, with a Claude subscription of your own; an API key is not taken yet |

## First run

**1. Build.**

```bash
git clone https://github.com/fapost-reel/reel.git
cd reel
make build
```

**2. Give Reel's agents a token.** They run on your own Claude subscription, under a token kept apart from your login.
The first command makes the token and shows it; the second asks for it twice and saves it in the Keychain. Paste it as one line.

```bash
claude setup-token
```

```bash
security add-generic-password -U -s reel.node-token -a claude-code -w
```

Reel reads the token when it starts an agent, writes it to no file and never shows it. It is good for about a year.

**3. Start.**

```bash
bin/reel serve
```

It opens the page, usually at `http://reel.localhost:4747`. **This Mac** on that page says whether the token was found.
If you closed the page, run `bin/reel serve` again: the bare address does not let you in. If the port is busy, add
`--port 4748`. Ctrl+C stops Reel. Its records are in `~/Library/Application Support/Reel`.

**4. Connect a project and add a task.** Press **Connect project** and choose the main folder of a repository, not a worktree.
Reel asks once whether you trust the project: its agents follow a project's own instructions and run its scripts. Without your yes nothing starts. A project with Jig or without it is
connected in one commit that you merge; then add it to your projects, press **New task** and describe the work. The code an
agent reads goes to Anthropic, as with Claude Code itself. A new project is set to go all the way to a merge, though a task
you start yourself still asks before it pushes anything. How far Reel goes is changed in the project's settings: without the
right to push to the repository, choose a commit. The stages run on Claude's model sonnet, unless the project names another or you choose
one on the page **Flow**.

You may also add a folder without changing it. Only then, if the repository does not use Jig, add `.ai/workspace` and
`.ai/runtime` to its `.gitignore` yourself.

To look around without a token or a project, run `make demo`: a page of its own with invented runs.

`bin/reel help` lists the other commands. `make stable` builds the newest release instead of the sources you
cloned, and `bin/reel login on` starts it when you log in. `make stable` asks GitHub with `gh`: with several
accounts there, name the one for this clone with `git config reel.account <login>`.

## What is ahead

The order may change, and there are no dates.

- **Reel leads its own development.** Today its own repository is still led by Jig.
- **Your choice of access to Claude**: a subscription or an API key, asked when you connect Claude and changed at any time.
- **A program to download**, signed, updated by a button, with a guide through the first run.
- **The team around a task**: its card on the board, with a setup for YouTrack, GitHub Projects and GitLab, the reviews of
  colleagues, the reviews asked of you, a page with all of them and messages to the team in Slack are there; reviews on GitLab, and
  messengers other than Slack, are still ahead.
- **Other agents and models**: Codex CLI and OpenCode, OpenRouter, local models through Ollama.
- **Comparing**: one task done in several ways side by side, and measurements of which way works better.

The whole plan is in the [roadmap](.ai/specs/reel/roadmap.md).

## Report a fault

Press "Report a fault", which is on every page, or the one at a stage that failed. Reel lays out a report of its version,
your macOS and, for a stage, its name, its runtime and the kind of its error; you read it, change it and open the issue on
GitHub yourself. Or open an [issue](https://github.com/fapost-reel/reel/issues) by hand: what you did, what you expected,
what happened, and the output of `bin/reel version`. Read it once more before you send it: no keys, no code of a project
that is not yours to show.

Reel itself sends nothing about its use to anybody.

## Change Reel

Changes come by pull request only, never by a push to `main`. [AGENTS.md](AGENTS.md) says how work goes here, for people
and agents alike, and `.ai/knowledge/` holds the decisions behind the code.

## Licence

[MIT](LICENSE). What Reel takes from others is in [THIRD-PARTY.md](THIRD-PARTY.md).

Reel is not a product of Anthropic. Claude and Claude Code are Anthropic's, and their use is under Anthropic's terms.
