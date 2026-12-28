---
id: adr-20261222-a-node-runs-on-a-token-of-its-own
type: adr
status: accepted
date: 2026-12-22
domains: []
paths:
  - "domain/workspace/**"
  - "adapters/sandbox/**"
  - "adapters/trees/**"
  - "adapters/runtime/**"
  - "domain/secrets/**"
  - "adapters/secrets/**"
summary: A node writes only its tree and state directory, runs on its own Keychain-held token handed over by descriptor, and reaches no Keychain and no other process's debugger.
supersedes: adr-20261222-what-a-node-may-touch
reviewed_at: 2026-12-22
---
# A node writes its tree and a state directory, never `.git`, runs on a token of its own and reaches no Keychain

## Context

adr-20261222-what-a-node-may-touch let a node use the person's own login, which kept the Keychain open to it, and put
off a separate token to the task that brings the secrets adapter. That task (`node-token-secrets`) built it and found
on the way that a node could attach a debugger to a process outside its sandbox. This record restates the earlier
decision with both changes, so that one document says what a node may touch. Decided with the owner at the gate of
`node-token-secrets`.

## Decision

- A node writes in its tree and in **a state directory of its own beside the tree**, removed after the attempt.
- **All of `.git` is read-only** for a node, in an autopilot run and in a manual one. Reel makes the commits, at ship.
- **Home directories, temporary files, volumes and terminals are closed to reading**, but for a named list: the CLI
  and the directories of tools. The Keychain files are no longer on it.
- **An autopilot tree is a clean repository at the run's base commit**, with that commit's history and nothing else.
  Ignored directories a project needs are copied by name.
- **A node runs on a long-lived token of its own, never on the person's login.** The person makes it with
  `claude setup-token` and saves it in the Keychain; Reel only reads it, through the secrets port. With no usable token
  an attempt is refused; there is no fallback to the person's login.
- **Reel reads the token only when it starts an attempt** and hands it to the CLI on a descriptor of a pipe whose
  writing end is closed, never in an environment, an argument or a file. Git and Reel's other commands get neither the
  descriptor nor the variable that names it, and the agent's commands do not get the token.
- **The Keychain is closed to a node**: its services and those of `trustd` are not on the list a node may look up.
- **A node attaches no debugger to a process of anybody else**: neither by the task port nor by `ptrace`. Its own
  processes it may debug.
- A token is taken for valid for 360 days from the date the Keychain gives for it; whether it was revoked shows only in
  the first answer of the API (401).
- An agent CLI's own permission checks are switched off, because the profile is the boundary; such a CLI is only ever
  started by the sandbox.
- The `change` artifact is one text: the agent's report, the base commit, the tree and the patch.

## Alternatives

- The token in the CLI's environment, the documented way — rejected: any node reads another process's environment
  (`kern.procargs2`).
- A proxy of Reel that adds the token to each request — rejected: the subscription's traffic would pass through Reel,
  which Anthropic's terms forbid developers to intermediate; Reel would hold the token for the whole attempt.
- A file in the state directory — rejected: a secret on disk breaks `RULES.md`, and the agent would read it.
- `apiKeyHelper` — rejected: it runs inside the sandbox and still has to get the token from somewhere.
- The Keychain item readable by Reel alone — put off: Reel is built without a lasting signature, so macOS would ask
  again after each build. To come back to once Reel is signed.
- `claude auth status` to check a token — rejected: it says "logged in" for any token and knows no expiry.
- The rest as in adr-20261222-what-a-node-may-touch: the state directory inside the tree, closing only the hooks and
  config of git, reading left open, opening `~/.claude`, the patch as an artifact of its own, a clone of the project's
  folder, finding a node's processes by group or parent.

## Consequences

- No node runs until the person saves a token, and again once a year.
- The descriptor (`CLAUDE_CODE_OAUTH_TOKEN_FILE_DESCRIPTOR`) is not documented by Anthropic. A CLI that drops it makes
  every node fail to log in, loudly; `TestTheCLITakesTheToken` catches it.
- The token sits in the CLI's memory. A debugger cannot reach it there only because the CLI is signed with the hardened
  runtime; Reel checks that before the CLI reaches Claude (adr-20261228-only-the-agent-itself-reaches-claude).
- Any program of the person's outside the sandbox can read the token through `security`, as it could the login.
- A node still reads the environment of the person's other processes; Reel's token is not there, other secrets may be.
- Whoever uses Reel brings access to Claude of their own, and how it is paid for is their choice
  (adr-20261226-how-claude-is-paid-for-is-the-persons-choice).
- An agent cannot commit, and a tool in the home directory needs an entry in the list.
- `sandbox_check`, which finds the processes, is private to macOS. Without it Reel refuses to start nodes.
- A changed form of `change` needs a new schema version, because kept artifacts never change.
- A tool that checks certificates through the system's services may need `trustd` back inside a node: that is a
  decision of its own, not a quiet addition to the list.
- Writing only in the tree and state directory, `.git` read-only and a closed home folder do not hold for checks that run in an
  allowed container; they hold for agents (adr-20261225-checks-run-in-the-container-a-person-allowed).
