---
id: feature-seatbelt-sandbox
type: feature
status: active
domains: []
paths:
  - "adapters/sandbox/**"
  - "domain/workspace/**"
  - "spikes/parallel-sandbox/**"
summary: "What the Seatbelt adapter must account for: full clones, git only inside the node's sandbox, writes through system services, a host-list proxy, and what is still the owner's to decide."
reviewed_at: 2026-12-22
---
# Seatbelt sandbox

## What

What the sandbox adapter and the workspace domain must account for. Source: the experiment in
`spikes/parallel-sandbox/` (macOS 27.0.1, Claude Code 2.1.345, codex-cli 0.167.0, 2026-12-22), where two
CLIs ran at once, each in its own tree, with the tested outside writes and `git push` refused. Its README
says what was observed and what was not checked. There is no adapter yet.

## Why

A node writes only where it may, cannot push, and cannot make Reel do either for it.

## Constraints

- **A writing tree is a full APFS clone of the repository, not a linked worktree.** A linked worktree keeps
  its index and objects in the shared `.git`, so a commit in it is refused.
- **Reel never runs git in a node's tree outside that node's sandbox.** The node can write the clone's git
  config, hooks and attributes, and git runs what they name. Turning off hooks and `core.fsmonitor` was not
  enough: a planted filter ran. The same holds for a tree whose root the node replaced by a symlink.
- **Denying file writes does not stop writes made by a system service for the node.** The macOS
  preferences service wrote into the home directory until the profile denied `user-preference-write`.
  Other services (`open`, Apple events, XPC) are not checked, so the list is not known to be complete.
- **The network needs a proxy.** Seatbelt filters by port, not by host name. Without the network rule a push
  over the network succeeds, whatever the file rules say. The node reaches only its own proxy, which lets
  through the hosts of its provider.
- **The outer profile is the only sandbox.** Codex cannot start its own inside it, so that one is switched
  off, and only ever under this profile.
- **Exit code 0 proves nothing.** A CLI exited 0 without doing its work; the adapter checks what a node
  produced.
- **Stopping a node is more than killing its process group.** A descendant that started its own session
  outlives it and keeps writing into the tree.

## Open, for the owner

- Each node also writes a private state directory beside its tree (`CLAUDE_CODE_TMPDIR`, `CODEX_HOME`).
  `RULES.md` says "only in their own tree": accept the directory, or place it inside the tree.
- Reads are not restricted: a node can read the Codex login file and the rest of the home directory.
- Whether Codex, given a home of its own per node, still picks up the person's instructions: not checked
  (feature-cli-capabilities found no flag that drops them).
- Who refreshes an expired Codex login. The node's link points at the shared file, which it cannot write.
- The profile refuses to open a listening port, so the port offsets of
  adr-20261221-macos-only-with-a-launchd-daemon need a rule of their own.
- One Claude node of 28 exited 0 without running its probe, beside a Codex node. The cause is unknown; twelve
  later pairs did not repeat it.
