---
id: adr-20261227-a-project-without-jig-is-connected-with-documents-a-person-accepted
type: adr
status: accepted
date: 2026-12-27
domains: []
paths:
  - domain/attach/begin.go
  - domain/attach/reading.go
  - domain/lead/reading.go
  - domain/process/defaults/reading.md
summary: A folder that never had Jig gets an empty .ai/ in one commit; an agent may propose the three shared documents, and each goes in only with a person's yes to the text shown.
---
# A project without Jig is connected with documents a person accepted

## Context

adr-20261227-connecting-a-folder-is-a-press-and-the-team-merges connects a folder that has Jig. One that never had it could only be added, and
took no task. The three shared documents are given to every stage whole, whatever their status says, so a text nobody read
would act at once. The owner approved the design on 2026-12-26.

## Decision

- **Reel writes the skeleton itself** (`attach.Begin`): Jig's empty forms of the glossary, the architecture and the rules, a config with the
  checks `jig init` would find, their profiles byte for byte as Jig 1.5.0 has them, the lines of `.gitignore`, `.reel/process.yaml` with nothing but its
  schema, and the parts `reel attach` puts. A file the project has is never written over. Any trace of Jig without a manifest is refused.
- **An agent reads and proposes, in a conversation** as adr-20261224-one-terminal-is-one-socket-and-one-agent has it, with less than others:
  no tool that writes files, none of Reel's, none of the home folder. It works in a copy that is a repository of its own. What it reads is
  data; its answer is three named texts, and Reel knows their paths. What it did not read and is unsure of is shown first and committed never.
- **A yes for each document, to the text that was shown.** The press carries a decision and a digest for each; Reel compares them with its own
  record and takes the text from there. One missing or changed, or another plan: nothing is done. A document left out is the empty form.
- **A text that cannot be shown as it is, is not taken**: unseen or turning characters, frontmatter, a known kind of key, a rule with no source.
  It is asked when the agent writes and again before the commit.
- **One folder, one thing at a time** (`Leader.HoldFolder`): while an agent reads, connecting, forgetting and adding the folder are refused, so an agent
  that ends writes nothing back after them.
- **The documents wait in Reel's records**, one reading for a folder, until the branch is made, the folder is added as it is or forgotten. A restart
  keeps them; a conversation that is cut off leaves nothing.
- **`reel detach` takes Reel's parts out and leaves `.ai/`**, and says that `jig init` runs the project in Jig. The command `reel attach` still
  refuses such a folder and names the page, where the documents are shown.

## Alternatives

- Proposed knowledge committed with a status — rejected: the shared documents are given to every stage whatever it says.
- Running `jig init` — rejected: Reel runs no Jig, and its scripts would come only to be taken out again.
- One yes to all three — rejected: a person who doubts one would refuse or swallow all.
- Descriptions of each domain at once — left for later: nobody reads that much at one sitting.

## Consequences

- What a reading costs is not known beforehand and the page says so. One of 94 files took 3 minutes and about 125 thousand tokens in the context.
- The forms and the profiles are copies: a newer Jig's are taken over by hand, with `kitJig`.
- That a rule's source is true Reel does not check; a person reads it.
- An older build refuses the records once migration `0025_readings` ran.
