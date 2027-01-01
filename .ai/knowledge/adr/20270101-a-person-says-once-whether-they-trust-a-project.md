---
id: adr-20270101-a-person-says-once-whether-they-trust-a-project
type: adr
status: accepted
date: 2027-01-01
domains: []
paths:
  - domain/nodes/trust.go
  - domain/nodes/inside.go
  - domain/nodes/gatekeeper.go
  - "internal/startgate/**"
summary: A project begins nothing until a person said once that they trust it; after that Reel never asks about its files.
---
# A person says once whether they trust a project, and without a yes nothing of it begins

## Context

A project tells Reel and its agents what to do: knowledge, stages, scripts at the gates, a tracker. Somebody else's project, sent or downloaded, does so too, and connecting a
folder had an agent read it at once. A design that asked for a yes to the content of each such file, and again on every change, was built and dropped on 2027-01-01: three
reviews each found one more way past the comparison, and it would have stopped the autopilot after the work of colleagues and of Reel itself. The owner: "We do not trust
other people's projects. In fact only when a project is added. While work goes on there is no sense in checking. Or make a setting: trust the project, yes or no."

## Decision

- **One answer for a project**, `yes` or `no`, asked when its folder is connected and before an agent reads anything of it, with nothing chosen beforehand. Beside it stand the
  folder, the repository's address and that Reel will run the project's scripts and follow its instructions. It is changed in the project's settings.
- **With a yes Reel never asks about files**, whoever changed them and however.
- **Without a yes, asked or not, nothing begins**: no run, conversation, reading, autopilot, check, script, message, merge or sending, and no loop asks a forge, a
  tracker, a board or a channel for it. The project is shown, and every refused button says why.
- **One function decides** (`Trust.Allows`), asked where a run's row is written and in `Engine.Enter`. A list of every place that starts work fails for a new one.
- Taking a connection back needs no yes: it undoes, and asks the forge about its own branch alone.
- **Only a person on the page answers**, no agent and no tool.
- **A no after a yes** pauses the runs after their stage, closes the conversations, switches the autopilot off, and holds merges, scripts and changes that wait, so that a later yes
  starts and sends nothing held by itself. A stage that sends asks again right before its push, so a no keeps the work on this Mac. A change of the
  project's files that was being sent at that moment, messages that wait, and the pull request of a push that has left may still go; a script that runs comes to its end.
- Projects connected before the question have a yes. One that was disconnected is asked about again.

It changes, of adr-20261227-a-project-without-jig-is-connected-with-documents-a-person-accepted, that an agent may read a folder at once: it reads after the yes. Of
adr-20261226-a-project-conversation-lives-in-the-daemon, what ends a conversation: a no does too. The rest of both stands.

## Alternatives

- A yes to the content of each file Reel obeys, with the difference on every change: see the context. Its branch is `task/project-instructions-need-a-yes`.
- Trusting whatever is in the default branch and asking about the rest: a colleague's work would still need proof, and a stranger's default branch is a stranger's too.

## Consequences

- A yes trusts everybody who can change that project, later too: a merged change that weakens the checks or the review is caught by CI and a review alone, as before, and the
  routes of T0 and T1 have no review.
- The permissions of their own (a container, ports, a board, scripts after a merge, tools of the home folder) stay as they are, beside the yes.
- An older build would start work without the answer, so it refuses the records.
