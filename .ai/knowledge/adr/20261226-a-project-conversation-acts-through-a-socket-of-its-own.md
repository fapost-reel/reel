---
id: adr-20261226-a-project-conversation-acts-through-a-socket-of-its-own
type: adr
status: accepted
date: 2026-12-26
domains: []
paths:
  - cmd/reel/sockets.go
  - domain/lead/converse.go
  - "adapters/delivery/laravel/handlers/conversations/**"
  - adapters/delivery/laravel/resources/js/pages/Conversations.vue
  - adapters/delivery/laravel/terminal/place.go
  - adapters/runtime/claude-code/paste.go
  - adapters/sandbox/seatbelt/profile_darwin.go
  - domain/process/defaults/conversation.md
summary: "A conversation about a project on the page has a stage's rights and one tools socket the daemon binds to its project and name; past ones are kept under conversations: one; an image is pasted into any terminal through the door."
reviewed_at: 2026-12-26
---
# A conversation about a project acts through Reel's tools on a socket of its own

## Context

The spec `reel` makes **Conversations** the main place where a person leads a project: a section of the page with a
list of sessions, a terminal with the real Claude Code working through Reel's tools, and "Waiting for you" beside it
(spec, "Leading a project by conversation"). adr-20261224-one-terminal-is-one-socket-and-one-agent gives an agent in a
terminal the rights of a stage and not one more, and leaves anything wider to the owner.
adr-20261226-an-agent-acts-through-reels-tools-on-a-socket-of-its-own gives the page's conversations none of the tools,
and says that before a sandboxed agent is given `tools.sock` its trust in the headers `X-Reel-Cwd`,
`X-Reel-Conversation` and `X-Reel-Client` has to be settled. The owner also asked that an image can be pasted into the
embedded terminal; the sandbox closes the pasteboard and the temporary folders. Approved at the gate by the agent of an
unattended run (`project-conversations`, 2026-12-26), on the owner's word to the coordinator to decide alone; the owner
has not yet seen the page.

## Decision

**A third kind of conversation**

- A conversation about a project (`lead.Converse`) is held as the dialog about a new task is: a throwaway copy of the
  project at the checkout's commit, the executor of the classify stage, no result file, an instruction of its own
  (`process.Conversation()`), a name that starts with `dialog-`, so the sweep after a killed daemon finds it.
- Its CLI is offered `Bash,Read,Glob,Grep` and no `Edit` or `Write`. It never changes the project's files: what it may
  write is its copy and its state directory, both thrown away. A change of code becomes a task or a small fix.
- Slash commands stay off. What tool to take when is said by the tools server's instructions and the conversation's
  instruction; skills committed into a project wait for `attach-and-detach`.
- One live conversation a project; its place is held from the used ticket to the end of its close. Several at once and
  a conversation that outlives its page are `conversations-live-on`'s; closing the page ends it, as before.

**Its rights: a stage's, and one socket**

- The sandbox is given neither `reel.sock` nor `tools.sock`. For each conversation the daemon opens a unix socket of its
  own, `<data>/c/<random>.sock` (0600, its folder 0700, the path short enough for a socket), behind the same tools handler (`tools.Handler.Bound`). The
  handler drops every `X-Reel-*` header of a request and sets them itself: the project's checkout, the conversation's
  name, the client `reel-conversation`. The project is pinned for reading tools too: another project is refused, and
  `projects` lists its own alone.
- `domain/lead` sees a port (`lead.ToolSockets`) and a path; `cmd/reel` binds it to the handler. `executors.ReelTools`
  carries the socket and the program, the running build's own executable, which the CLI starts as `reel mcp --socket
  <path>`; with `--socket` the data directory is not read.
- Seatbelt allows `network-outbound` to exactly those socket paths after its denial of the network
  (`workspace.Limits.Sockets`), and refuses a profile that asks for sockets and the loopback together.
- The socket is shut first in every close, also one whose agent could not be proved stopped, and what a killed daemon
  left in `c/` is removed at the next start.
- So the agent still reaches no page, token, cookie, data directory or other socket, and no tool presses for the person:
  `propose` lays a step ready in "Proposed by agents".

**What is kept**

- The journal has `conversation.started` (the person; the earlier name when it goes on from one) and
  `conversation.ended` (Reel; `closed` or `not cleaned up`, and `; not kept: <why>` when nothing was kept), scoped to the
  project and the conversation's name; a start with no end is a conversation cut off. Its cost is an observation of
  the project with no run, an estimate or "no data", so a run's cost never holds it. No new table.
- In the journal, the agent's actions carry the conversation's name as their conversation, so the page links what the
  conversation touched.
- What was said is kept only under the project's setting `conversations: one`, in `talks/<project>/conversation/<name>`,
  for 30 days or until the setting changes to `new`. "Continue" goes on from it under a new name; where it cannot, the
  page says why.

**An image pasted into any terminal**

- On a paste or a drop of an image, the page sends its bytes to `POST /terminal/{name}/paste`, behind the door and the
  token of the form, for a terminal open in that page; the body is limited to 10 MiB before it is read
  (`executors.PasteLimit`). The runtime takes png, jpeg, gif and webp by their content, writes the file into the
  conversation's own `<state>/tmp`, and the page pastes its path, which the CLI attaches. The pasteboard, `/tmp` and
  `/var/folders` stay closed to the sandbox.
- An image is not searched for secrets, as text given to an agent is: the person puts it into their own conversation.

It changes adr-20261224-one-terminal-is-one-socket-and-one-agent in two things: a conversation about a project has a
stage's rights and the socket above; and the page sends a terminal's images by a request of their own besides its typed
bytes and size. It changes of adr-20261226-an-agent-acts-through-reels-tools-on-a-socket-of-its-own that the page's
conversations get none of the tools (a conversation about a project gets them, one about a step and the dialog still do
not), and settles its consequence about the headers: a sandbox is given no socket whose headers it could set. It adds to
adr-20261225-a-person-talks-about-a-step-and-the-stage-runs-again that the setting `conversations` decides the keeping
of conversations about a project too. The rest of them stands.

## Alternatives

- `tools.sock` given to the sandbox, with the headers trusted — rejected: the agent would name any project and any
  conversation.
- `reel mcp` outside the sandbox — rejected: the CLI starts its MCP server itself, inside.
- A table of conversations — rejected for now: events and observations say it, and a migration would be one more thing
  an older Reel refuses.
- The agent in the person's checkout — rejected as before: one edit would refuse the next manual run.
- A chat of Reel's own, or a copy of the agent's application — rejected in the spec.
- Opening the pasteboard or the temporary folders to the sandbox for images — rejected: every item of the clipboard and
  other programs' temporary files would reach the agent.

## Consequences

- An agent inside Reel can file, order, start, pause and stop, as one outside can, and its journal is the same.
- Reading another project from a conversation is closed; the person asks in that project's section.
- A pasted image may hold what a text would be refused for.
- The client name `reel-conversation` is written in the tools handler and in the page's handler; a test holds them equal.
- The new reads (`ProjectEvents`, `ClientEvents`, `ProjectObservations`) are promises of the store's port.
