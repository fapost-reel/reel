---
id: feature-process-file
type: feature
status: active
domains: []
paths:
  - "domain/process/**"
  - "domain/knowledge/**"
  - "adapters/project/**"
summary: How a project's process file and stage instructions are layered, versioned and pinned, and why they are read from a commit.
reviewed_at: 2026-12-23
---
# The process file and the stage instructions

## What

Reel ships a default process file and a default instruction for each stage of T1 but ship, which Reel carries out itself. A project overrides them in
`.reel/`: `process.yaml` holds only the fields that differ, `instructions/<stage>.md` replaces a stage's text whole
and `instructions/<stage>.sections.md` replaces single `## ` sections. An instruction is the stage contract, the
form of the stage's output where Reel checks one, and the stage's text. Its version is the SHA-256 of the whole.

## Why

- The files are read from the commit a run starts from, not from disk. A manual run works in the main checkout, so
  an agent could edit `.reel/` there, and only a person may change instructions. The price is that a person's own
  edit counts only once it is committed.
- The text is kept under its version when the run starts. A run therefore finishes on the instructions it began
  with, whatever Reel or the project say by then.
- A project cannot replace the stage contract or the form of an output: Reel parses what they ask for. The form
  goes with the kind of artifact, so a stage that a project adds gets it too. A new check in `domain/artifacts`
  needs its form in `defaults/forms/`.
- What a person reads, the specification and the questions, is in the language of the brief. What is sent out, the
  reports of a change, a verification and the knowledge, is in the project's language. The project names it in its
  knowledge, as this one does in `RULES.md`; there is no setting for it. Jig names it in `AGENTS.md`, which no stage
  agent of Reel is given.
- The title and the goal of a brief cannot be sent as they are when it is in another language, so consolidation, the
  last agent, writes both in the front matter of its report. Without them ship sends the brief's own words: a run that
  began on older instructions still ends well.

## Constraints

- Anything Reel would not act on is an error, never a fallback to the default: an unknown field, a null, a section
  that Reel's text no longer has, an instruction for no stage, any other file in `.reel/` but a
  `README.md`. A person would otherwise believe that their setting works.
- The headings of the default texts and the fields of the process file are an interface: projects refer to them.
  Renaming one breaks their overrides, with an error.
- Every default text has an empty `## Project notes`, and those that run checks have `## Project checks`, so that a
  project can add its own without copying the rest.
- Instructions name no path for the result and give no order the sandbox refuses: a commit, a listening port, a
  download. The runtime adapter tells the agent where to write.
- Texts of instructions lie among the contents of artifacts and no artifact names them. Whoever cleans up contents
  has to count the versions in routes and nodes as well.
- The version of a route is computed from the finished route. A comment or another order of fields does not change it.
- The knowledge of a stage request is not stored: the run's commit and Reel's version determine it. It holds the
  rules, the architecture and the glossary whole, and one line for each other document in force.

## Known limits

- When Reel improves a section that a project has replaced, nothing tells the project.
- The agent picks documents from the list by their paths itself.
- How well agents follow the texts is not tested. Nothing checks which language a report is in.

## Decisions and rejected alternatives

- The format of the file: convention-yaml-for-people-json-for-programs.
- Reading the working tree — rejected: an agent's edit would become an instruction without a person.
- Parsing the file in the domain — rejected: it would need a YAML parser of our own.
