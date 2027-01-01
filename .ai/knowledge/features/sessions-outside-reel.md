---
id: feature-sessions-outside-reel
type: feature
status: active
domains: []
paths:
  - adapters/runtime/claude-code/session.go
  - "adapters/delivery/laravel/handlers/conversations/**"
  - adapters/delivery/laravel/resources/js/pages/Conversations.vue
summary: Where sessions of Claude Code begun outside Reel can be read, what is known of each, what is promised and what was only seen, and what continuing one costs.
reviewed_at: 2027-01-01
---
# Sessions of Claude Code begun outside Reel

## What

How a program on this Mac lists the sessions of a project that a person began in a terminal or in the desktop app, and what it can know of each.
Found out for the page Conversations, which shows only Reel's own; **nothing of this is built**. Checked on **Claude Code 2.1.358** and
**`@anthropic-ai/claude-agent-sdk` 0.3.358**, macOS, **2027-01-01**: on made-up files, on sessions the real CLI wrote against a local scripted
provider, and on 118 real ones, of which only counts, sizes and names of fields were taken.

*Promised* below means the vendor's documentation says it; *seen* means it was so in these versions and may change.

## Why

The page is to show every session of a project, wherever it was begun (`conversations-lists-all-sessions`), and the source decides what it can say.

| Source | What it lists | Stands on |
|---|---|---|
| `listSessions({ dir })` of the Agent SDK | the kept sessions of a folder and of its git worktrees | promised ([TypeScript](https://code.claude.com/docs/en/agent-sdk/typescript.md)) |
| `~/.claude/projects/<folder>/<id>.jsonl`, read directly | the same files the SDK reads | the place and the folder's name are promised; the lines are "internal to Claude Code" and change between versions ([sessions](https://code.claude.com/docs/en/sessions.md)) |
| `claude agents --json` | the sessions open now, with `pid`, `status`, `cwd` and `sessionId`; `--all` adds background ones that ended | promised ([agent view](https://code.claude.com/docs/en/agent-view.md)) |
| A `SessionStart` hook | sessions begun after it was installed | its fields are promised; it has to be written into the person's own settings |

- The SDK asks for no login and no model (seen: it lists in a configuration directory without a login, 113 sessions in 38 ms). It is a package
  for Node or Python, 70 MB installed with what it depends on and 5.6 MB alone; Reel's core is Go.
- The first and the last 64 KiB of each file, read in 92 ms for 118 files, told nearly the same: of the 113 sessions the SDK lists, the branch of
  all, the folder and the beginning of 110, the title of 109. Of the 5 files the SDK leaves out, 4 had no message of a person there.
- `claude agents --json` takes 0.06 s. Sessions open in other terminals are in it (seen; the documentation reads otherwise). Its `--cwd` narrows
  background sessions only, so whoever reads it compares the folders.

**Jig reads these files already** (1.7.0, `src/core/metrics/spend.ts`), for what the sessions of a project spent, and its way to tell whose a session is
is the one to port: the folders named by the checkout, by each worktree git lists and by each task Jig knows under the root of worktrees, so those of
removed worktrees too; then the first `cwd` in the first 64 KiB, which has to lie in one of those places. It honours `CLAUDE_CONFIG_DIR`.
Jig lists no sessions for a person and continues none: that part has nothing to port.

**Of a session is known**

- always its id (the file's name), when it was last written and its size;
- nearly always the folder it began in, the git branch, when it began, and a title: the person's, else the one Claude Code made, else a prompt;
- where it was begun, by `entrypoint`: `cli` and `claude-desktop` were seen, so sessions of the desktop app lie in the same folders; `sdk-cli`,
  `sdk-ts` and `sdk-py`, for one a program ran, are named by the SDK's types;
- whether it is open now, from `claude agents --json` alone.

Not known: which task it was about, what it cost (some files have a line for it, nothing promises one), and anything of a session in the cloud.

## Constraints

- A session's folder is named by its path with every character but letters and digits as `-`, so two paths may share a name. Whose a session is, is
  told by the `cwd` inside the file, never by the folder's name.
- The SDK finds the sessions of a worktree only while git knows the worktree. Once it is removed they stay on the disk, but asking for the project
  does not show them; asking for the removed path does (seen).
- Claude Code deletes sessions after `cleanupPeriodDays`, 30 by default (promised). The list is the last month, not a history.
- Titles and prompts are the person's words. Reel tells the topic of its own conversations only while they are open, with no known secret in it, and
  writes it nowhere. The same is owed here: read when the page is shown, kept in neither the database nor the journal.
- Reel's own conversations and stages are not among these sessions: each has a configuration directory of its own.
- `claude --resume <id>` finds a session from any folder and appends to its file, wherever it was begun (seen with `-p`). One open in two places is
  written by both, and messages of one may be missing later (promised). `--fork-session` begins a new id with the same history and leaves the first
  file as it was (seen).
- Reel's own way to go on, a copy in the conversation's configuration directory (`adapters/runtime/claude-code/session.go`), is such a fork: the
  person's file would only be read. Its bounds refuse a session over 32 MiB (14 of the 118 were; of the two of this project one had 324 MB) and one
  with text that looks like a secret (how many was not measured: that means reading what was said).
- A resumed session keeps the system prompt it began with. For these it is the person's own setup, not Reel's.

## Recommended for the page

Not decided: the task that changes the page decides.

- **List by reading the two ends of the files in Go**, in the runtime's adapter, as Jig reads them, each field absent when it is not there, so a
  changed format costs a title and not the page. The SDK is the promised way, but it brings Node and 70 MB to a Go program for five fields. A
  contract test over recorded lines shows when the format moved.
- **Tell whose a session is by Jig's rule** above, with the tasks and worktrees Reel knows.
- **Ask `claude agents --json` which are open**, and offer no "Continue" at one that is.
- **Continue only as a fork**, by the copy Reel already makes, and say on the row why a session cannot be continued.

That task has two things to put to the person: that the daemon reads `~/.claude/projects` at all; and whether a session begun with the person's full
rights goes on inside Reel's sandbox, where some of what it did before is refused.

## Known limits

- Not tried: one session open in two terminals at once, the sessions of the VS Code extension, and a folder name cut for being over 200 characters.
- A person who moved the configuration with `CLAUDE_CONFIG_DIR` has the sessions elsewhere, and a daemon started by launchd does not see what their shell sets.
