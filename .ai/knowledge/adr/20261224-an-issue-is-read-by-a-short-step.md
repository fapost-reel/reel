---
id: adr-20261224-an-issue-is-read-by-a-short-step
type: adr
status: accepted
date: 2026-12-24
domains: []
paths:
  - "domain/tracker/**"
  - "adapters/runtime/claude-code/**"
  - "adapters/delivery/laravel/handlers/runs/**"
  - adapters/delivery/laravel/resources/js/components/IssueField.vue
  - adapters/delivery/laravel/resources/js/components/IssueChange.vue
  - adapters/delivery/laravel/resources/js/components/TrackerConsent.vue
  - adapters/delivery/laravel/resources/js/reading.ts
summary: A project names its tracker's MCP server in .reel/tracker.md, a person allows it once, and one short step with no other tool reads an issue into the New task form.
---
# An issue is read by a short step of its own, with the project's tracker and nothing else

## Context

A team keeps its work in a tracker, and the person copied an issue by hand into the New task form. Every team has another
tracker, and most trackers have an MCP server already. The text of an issue is written by other people, so whoever reads it
with an agent gives them a way to speak to that agent. Approved at the gate by the agent that ran the task unattended,
2026-12-24, within the bounds the owner wrote into it: network and login for the reading step alone, only for the named server.

## Decision

- **A project names its tracker in `.reel/tracker.md`**: the server's command, its reading tools, its hosts and the files
  with its login, and below them, in words, how to read an issue. It is read from the checkout's commit. Reel knows no tracker.
- **A person allows it once on the page**, having seen the command, tools, hosts and files. The consent is a digest of these
  four, kept with the project in Reel's database. Any change of them asks again, and it is compared once more right before the
  start. The program may not lie in a project, where an agent could put another in its place. The words below them are not part of it: they change neither what is started nor what it reaches.
- **The step has no tool but the named ones of that one server.** It has no project tree and no built-in tool. The files and hosts
  are bounded by the sandbox's profile; which tool may be called is bounded by the CLI, with its permission checks on,
  unlike in a node. An instruction inside an issue finds nothing to carry it out with.
- **It is no node.** There is no task yet, and a node lives in a run. What the class's ADR wanted of a node stays: the journal
  has `issue.reading` before anything is spent and `issue.read` with the usage after it. It repeats nothing and asks nothing.
- **What it gives fills the form and starts nothing.** What a person typed is replaced only at their word.
- **The program checks what a model copied**: the number asked for, a call of a named tool that succeeded, and each text word for
  word against what the server answered to calls that name it, since a text of the issue may talk the agent into reading another
  one. What differs is named on the page. A comment left out cannot be seen, and the page says so.
- **Comments only some may see are left out**, because a brief goes into the pull request.
- **The number stays with the work as in Jig**: `task.issue_pattern` reads it off the task's id, `state` carries it, and the commit
  and the pull request name it. It is pinned to the run at its start, so that a repeated send gives the same commit.

It changes, and leaves the rest standing: of adr-20261222-a-node-runs-on-a-token-of-its-own, that the CLI's
own permission checks are switched off because the profile is the boundary: in this step they are on, and the profile lets the
tracker's hosts and files through; of
adr-20261221-the-external-contour-is-ports-for-board-channel-and-forge, that the board's first adapter is YouTrack with a token
in the Keychain, for reading an issue; of adr-20261223-the-teams-settings-stand-in-jigs-file-and-a-persons-own-in-reel, that
`checkout.busy_ttl` is the one setting read from the checkout: `task.issue_pattern` is too, as `jig task new` reads it; of
adr-20261224-the-agent-judges-the-class-and-writes-the-criteria, that only a node spends tokens.

## Alternatives

- An adapter for each tracker — rejected: every team would wait for its own, and Reel would hold their tokens.
- The person's MCP servers of Claude Code — rejected: their logins are in the Keychain or in the person's own settings, which
  nothing Reel starts may read, and all their tools would come along.
- Letting the server's tools through and telling the agent not to write — rejected: a request in words is no limit.
- Reading inside the run, after the start — rejected: the person would start on a text they have not seen.
- Calling the server without a model — rejected for now: each server names and shapes its answers in its own way.

## Consequences

- A server that signs in by OAuth, keeps its login in the Keychain or renews its token in a file does not work: the login is a
  file with a token that lasts, best of an account that may only read. A server's own writing tools are held back by the CLI
  alone, so a test calls the real CLI with a model that asks for them.
- The program is started by its real path, so a shim or a virtual environment that goes by the name it was called with does not work.
- For a number that is digits alone, a call that names it as something else, such as a page size, counts as a call for the issue.
- A new version of the CLI means running those tests again (feature-cli-capabilities).
- Whether an issue changed after the task was created is told only when a person asks, by the same step under the same consent. For
  that every reading that fills the form is kept in Reel's data as a card (feature-new-task-page), also when no task comes of it:
  contents have no removal yet. The step itself still writes nothing of it to the disk.
