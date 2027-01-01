---
id: adr-20261226-an-agent-acts-through-reels-tools-on-a-socket-of-its-own
type: adr
status: accepted
date: 2026-12-26
domains: []
paths:
  - "adapters/delivery/tools/**"
  - "adapters/delivery/acts/**"
  - "adapters/delivery/daemon/**"
  - cmd/reel/mcp.go
  - domain/nodes/who.go
  - domain/nodes/file.go
  - domain/nodes/control.go
summary: An agent leads a project through a closed set of tools served by reel mcp on a socket with no way into the page, with the buttons' checks and the journal's actor agent.
reviewed_at: 2026-12-26
---
# An agent acts through Reel's tools on a socket of its own

## Context

A person leads a project in words from an ordinary session of Claude Code or Codex, and Reel does the work. Until now
everything was done on the page (adr-20261222-everything-is-done-on-the-page), and the daemon had one socket, which
gives a link into the page (adr-20261222-one-door-in-front-of-the-daemon). Outside Reel a press protects against a
mistake only: an agent with a terminal can get around it, and the owner accepts that. Inside Reel a later agent will be
sandboxed and given one socket. Approved by the owner at the gate, 2026-12-25, with four narrowings approved the same
day, after the implementation.

## Decision

**The way in**

- The daemon has a second unix socket, `tools.sock`, in the data directory, for its owner only, with a listener and a
  server of its own (`adapters/delivery/daemon`). It has no door and no `/open`, and no route of it gives a link, a code
  or a cookie of the page. Until this build may begin to work it is shut as the page is.
- `reel mcp` is an MCP server over standard input and output, written by hand in `adapters/delivery/tools/mcp`. An
  agent's client starts it, not a person. It answers the handshake and lists its tools without a daemon; a call then
  says that Reel is not running and how to start it. It starts no daemon.
- The text that says which tool to take when is built into the program (`adapters/delivery/tools/instructions.md`) and
  given as the server's `instructions`. It is at most 4000 characters, as a client cuts a longer one off.
- A session is of the project whose git common directory its folder has, both as real paths, so a working copy in
  another folder and a symlinked path find their project. Reading tools but `projects` may name another project.
  Actions are done in the session's project alone.

**The tools are a closed list** (`tools.All`)

- Reading: `projects`, `queue`, `runs`, `run`, `task`, `specs`, `spec`, `waiting`. Their text is untrusted data and says
  so. `projects` gives each project's `waiting`, the count of what waits for the person (`acts.ForPerson`): waiting
  runs but paused ones, merge questions, left pull requests and open proposals, so it may exceed `unfinished`; `waiting` lists them, with
  the proposals decided lately (adr-20261226-an-agent-proposes-and-only-a-persons-press-carries-it-out).
- Acting: `file_tasks`, `edit_task`, `change_queue`, `start_task`, `pause_run`, `resume_run`, `stop_stage`, `propose`.
  `change_queue` moves, adds a wait and takes one away, between tasks that are queued already.
- No tool does what only the person presses: a gate, an answer to a question, cancelling a run, merging or sending,
  taking a task out of the queue, the autopilot's switch. Of these, `propose` lays an answer, a cancel, a send, a merge,
  a task taken out and the switch turned on ready for the person's press, and changes nothing by itself
  (adr-20261226-an-agent-proposes-and-only-a-persons-press-carries-it-out). A gate, a level, a class, a waiver of a
  finding, a project's scripts, ports, the tracker, keys and accounts have neither a tool nor a proposal. The agent
  says so and gives the address of the run's page, with no code.

**The same checks as the buttons**

- `adapters/delivery/acts` holds the checks, the locks and the reading of a run that the page's handlers had. `cmd/reel`
  makes one instance for both, or a button and a tool would not see each other.
- `start_task` is the Start button: a manual run in the person's checkout, refused as the button is.
- `file_tasks` checks the whole batch first and writes nothing when anything is wrong. All its lines and waits go into
  the queue in one write (`Tasks.EnqueueAll`), so the autopilot takes none before the set is there. When it fails after
  folders were made, it names them, and `existing` files them later: only a task a tool made that was never queued, has
  no run and was not started in Jig.
- `edit_task` changes, in place, the brief of a task no run has read, against the digest that was read. A run that read
  the old text meanwhile keeps it, and the edit is taken back.
- A brief that holds what looks like a secret is not given to an agent, and the domain refuses an agent's edit of it,
  since the digest of a file can be computed without being told.

**Whose action it is**

- The journal's actor `agent` carries, on events and decisions, a *conversation*, the id one `reel mcp` process makes at
  its start, and a *client*, the name the MCP client gives itself. This is another sense of the word than the terminal
  conversation on the page.
- The actor travels in the context (`nodes.As`) and takes the place of `person` alone. What Reel, the autopilot or an
  executor writes during the same call stays theirs. A brief is the agent's only when the agent filed or edited it,
  not when it was the first to read it.
- Nothing that counts a person's decisions counts an agent's: an agent's pause opens no new window of the circle check
  and is no intervention of the person.
- An agent lifts only a pause that an agent set: not a person's, not one in Reel's name, not a conversation's. A person's
  pause is written over an agent's. An agent asks for no pause while a conversation about the run holds it.

**Connecting a session** is the person's, and nothing of it is written into the project. For Claude Code:
`claude mcp add --scope user reel -- reel mcp`. For Codex, in its config:

```toml
[mcp_servers.reel]
command = "reel"
args = ["mcp"]

[mcp_servers.reel.tools.queue]
approval_mode = "approve"
```

with one `[mcp_servers.reel.tools.<tool>]` block for each tool of the list above, `waiting` and `propose` included: by
default Codex asks before every call, and `codex exec` fails one it cannot ask about. What is hard to take back is not among the tools. This
repository has one line in its `AGENTS.md`, outside Jig's section, that sends an agent to Reel's tools while Reel runs
the project.

Stages and the page's conversations get none of these tools.

It replaces, of adr-20261222-everything-is-done-on-the-page, that the page alone starts runs and that `serve` is the
one command that does something; of adr-20261222-every-task-starts-with-an-immutable-brief, that a saved brief is
immutable, which now holds from the moment a run read it. It adds a second socket to
adr-20261222-one-door-in-front-of-the-daemon, and a second author of a pause to
adr-20261225-a-person-pauses-a-run-and-stops-a-stage. The rest of them stands.

## Alternatives

- A path prefix on `reel.sock` — rejected: a sandbox is given a socket by its path, and whoever has that one can ask for
  a link into the page.
- The `modelcontextprotocol/go-sdk` — rejected: four methods are needed, it brings dependencies of its own, and the
  protocol moves, so the behaviour is held by tests on the recorded handshakes of both clients.
- `reel mcp` starting the daemon — rejected: a long-lived process born of an agent's client is nothing the person
  asked for.
- A project or a path named by the agent for an action — rejected: an agent opened in one repository would file work in
  another.
- A run in a tree of its own for `start_task`, or no start at all — rejected for now: the button's run adds nothing new
  behind it.
- No edit, or never an edit, only a new task — rejected: immutability protects what a run read.
- `existing` for any folder outside the queue — rejected: it would queue a running task, or bring back one a person took
  out.
- One queue write a task, as Jig's commands do — rejected: the autopilot could take a task before what it waits for is
  written.
- `approve` for reading tools and `prompt` for acting ones in Codex — rejected: what is hard to take back is no tool.
- Committing the connection or a skill into the project — rejected until attach; writing nothing at all — rejected:
  `AGENTS.md` would keep sending an agent to Jig, one write at a time.

## Consequences

- A script or an agent can now file, order, start, pause and stop, which the page alone could.
- The daemon believes the headers `X-Reel-Cwd`, `X-Reel-Conversation` and `X-Reel-Client`. That is sound while only the
  owner's unsandboxed processes reach the socket. **Before a sandboxed agent is given `tools.sock`, the task
  `project-conversations` has to settle this**, or the agent names any folder and any conversation.
- While Jig stands in a project, its own instructions outweigh the server's: an agent that files through `jig` has no
  promise of the batch.
- A new tool goes through `acts`, or it checks less than a button, and a new thing only a person decides gets no tool.
- An agent's stop that comes after the attempt ended becomes a pause in Reel's name, which no agent lifts; the refusal
  says that the person paused it, which is then not so.
- The new columns are a migration (`0014_agents`), so an older Reel refuses these records (convention-core-ports).
