---
id: adr-20261222-what-a-node-may-touch
type: adr
status: accepted
date: 2026-12-22
domains: []
paths:
  - "domain/workspace/**"
  - "adapters/sandbox/**"
  - "adapters/trees/**"
  - "adapters/runtime/**"
summary: A node writes its tree and a state directory beside it, never .git; home is closed to reading; trees hold only the base commit; the CLI's own permission checks are off.
reviewed_at: 2026-12-22
---
# A node writes its tree and a state directory, never `.git`, and reads no home directory

## Context

adr-20261221-macos-only-with-a-launchd-daemon puts executors into Seatbelt with writes "only in their own tree" and
trees as clones. Building the first executor showed what that leaves open: the CLI needs a place for temporary
files, a node that writes `.git` can make git run its programs outside, a copy of the project's folder carries
tokens, and a node reads the whole home directory. Decided with the owner at the gate of `claude-code-executor`.

## Decision

- A node writes in its tree and in **a state directory of its own beside the tree**, removed after the attempt. This
  widens "only in their own tree".
- **All of `.git` is read-only** for a node, in an autopilot run and in a manual one. Reel makes the commits, at ship.
- **Home directories, temporary files, volumes and terminals are closed to reading**, but for a named list: the CLI,
  the Keychain files its login needs, and the directories of tools.
- **An autopilot tree is a clean repository at the run's base commit**, with that commit's history and nothing else.
  Ignored directories a project needs are copied by name. This replaces the clone of the whole folder.
- A node uses **the person's own login** for now. An attempt is refused when the login ends before its time limit.
- An agent CLI's own permission checks are switched off, because the profile is the boundary; such a CLI is only ever
  started by the sandbox.
- The `change` artifact is one text: the agent's report, the base commit, the tree and the patch. The code can be
  rebuilt from it.

## Alternatives

- The state directory inside the tree — rejected: it would reach `git status`, the patch and the main checkout.
- Closing only the hooks and the config of git — rejected: `.git/commondir` gets around it.
- Reading left open — rejected: other projects, personal instructions, Reel's data and future hidden checkers.
- Opening `~/.claude` so that the CLI's own permission checks work — rejected: it holds the person's instructions,
  history and settings.
- The patch as an artifact of its own — rejected: a stage has one output, and the report without its patch cannot be
  rebuilt into code.
- A clone of the project's folder — rejected: `.env`, tokens and uncommitted edits would come along.
- A separate long-lived token, with the Keychain closed to nodes — put off to the task that brings the secrets
  adapter.
- Finding a node's processes by group or parent — rejected: a process that leaves its session is lost.

## Consequences

- An agent cannot commit, and a tool in the home directory needs an entry in the list.
- Until the separate token exists, a node may be able to ask the Keychain what the person's programs may ask.
- `sandbox_check`, which finds the processes, is private to macOS. Without it Reel refuses to start nodes.
- A changed form of `change` needs a new schema version, because kept artifacts never change.
