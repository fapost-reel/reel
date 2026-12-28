---
id: adr-20261228-only-the-agent-itself-reaches-claude
type: adr
status: accepted
date: 2026-12-28
domains: []
paths:
  - "adapters/sandbox/**"
  - "adapters/runtime/claude-code/**"
  - "domain/workspace/**"
summary: Claude's hosts open through the sandbox's proxy only for the agent process Reel started, as the kernel tells it; its commands and the project's code are refused, and a person sees it.
---
# Only the agent's own process reaches Claude

## Context

An agent and the commands it starts share one sandbox, and only the agent has a reason to talk to its provider. The way out is
therefore given to a process and not to a sandbox. The owner approved closing it on 2026-12-28, as the first part of the
design about what Reel trusts in a project; this design was approved within those bounds by the agent that ran the task unattended.

Tried on Claude Code 2.1.345 before the design: in a stage, in a conversation and in the reading of an issue it connects from the
one process that was started, and no process it starts was seen to hold its sockets.

## Decision

- **A host is either the command's own or everybody's** (`Limits.Own`, `Limits.Hosts`). Claude's hosts are the agent's own. The
  hosts a person allowed to a tracker's or a board's server stay open to every process of that step: the server is a child itself,
  often behind a wrapper, and no code of the project runs there. A name in both lists is the command's own.
- **The kernel says who asks, never the request.** Before it dials, Reel looks which process holds the other end of the connection:
  it must be the started one, by its pid and the time it began, still running, and nobody beside it. Once it has ended, nobody
  reaches its hosts through that proxy.
- **The agent's program must be one macOS keeps a debugger out of** (the hardened runtime or a program of Apple's, without
  `get-task-allow`): else a command could work from inside the agent. The official build is such a program. Another is refused, and the refusal says
  what to install.
- **What cannot be told is refused**, in words that do not blame a command.
- **A person sees it**: one line of the run's journal, or a notice beside the terminal of a conversation, for each sentence and attempt.
- **A conversation whose CLI is started anew begins from files Reel laid**, for the CLI takes settings from its own directory, where
  a command could have written.
- **The data of Homebrew's programs is closed to reading** (`/opt/homebrew/var`, `/usr/local/var`), but for brew's own records and the cache of fonts.

It changes, of adr-20261222-a-node-runs-on-a-token-of-its-own, that Reel does not check the signature of the CLI. The rest of it stands: a
node may still debug its own processes.

## Alternatives

- A password of the proxy in its address: every command can read the environment of the CLI.
- Comparing the program's path: a command can start the same program.
- A rule of the sandbox's profile: it holds for the whole sandbox, the agent's commands included.
- No debugger for any command of an agent: it takes from the project's work what the signature already gives.
- Judging the program before a run starts: a `claude` that is a script is only known once it runs.
- A proxy that reads the requests or adds the token: rejected in adr-20261222-a-node-runs-on-a-token-of-its-own.

## Consequences

- The agent itself still talks to Claude, on the person's own token, and what it reads goes into that talk.
- A secret a command read can still be written into the change, which Reel sends to the branch: the search for secrets knows known kinds only.
- The rule is about the sandbox of an agent. Outside it are what a person allowed to run elsewhere (a container, a script after a merge) and the programs of this Mac that checks with
  open ports reach.
- If a later Claude Code connects from a child, stages stop with a line in the journal; `goesout_darwin_test.go` shows it on a Mac
  that has the new version. CI has no Claude Code, so there it is skipped.
- A new connection to Claude costs a look at every process, about 5 ms.
- `csops`, which tells the signature, is private to macOS, as `sandbox_check` is.
