---
id: feature-process-file
type: feature
status: active
domains: []
paths:
  - "domain/process/**"
  - "domain/knowledge/**"
  - "adapters/project/**"
  - domain/lead/language.go
summary: How a project's process file and stage instructions are layered, versioned and pinned, and why they are read from a commit.
reviewed_at: 2026-12-31
---
# The process file and the stage instructions

## What

Reel ships a default process file with the routes T0 to T4, and a default instruction for every stage of them
but ship, which Reel carries out itself. A depth takes stages of T2 away and may add a few words to an instruction
(`defaults/depths/`). A project overrides them in
`.reel/`: `process.yaml` holds only the fields that differ, `instructions/<stage>.md` replaces a stage's text whole
and `instructions/<stage>.sections.md` replaces single `## ` sections. An instruction is the stage contract, the
form of the stage's output where Reel checks one, and the stage's text. Its version is the SHA-256 of the whole.
Over the executors of both files lies a person's own choice of models, which is in no file and no route
(adr-20261231-a-stage-takes-the-persons-model-as-it-starts); it may differ from class to class and in a release
(adr-20270101-a-choice-for-one-class-comes-before-a-choice-for-every-class). `Process.ProjectExecutors` says which executors the project's file named.

## Why

- The files are read from the commit a run starts from, not from disk. A manual run works in the main checkout, so
  an agent could edit `.reel/` there, and only a person may change instructions. The price is that a person's own
  edit counts only once it is committed.
- The text is kept under its version when the run starts. A run therefore finishes on the instructions it began
  with, whatever Reel or the project say by then.
- A project cannot replace the stage contract or the form of an output: Reel parses what they ask for. The form
  goes with the kind of artifact, so a stage that a project adds gets it too. A new check in `domain/artifacts`
  needs its form in `defaults/forms/`.
- What leads to the change and is read by the person, from a discovery to a plan and its check, and the questions, is in
  the language of the brief. What is sent out, the reports of a change, a review, a verification and the knowledge, is
  in the project's language. The project names it in its
  knowledge, as this one does in `RULES.md`. A person may choose both languages for their Mac (`spoken_language`, `documents_language`); they are
  told beside the instruction and never in it, so its digest stays, and the language the project names stands over the person's.
  Where the person chose none for documents, a stage that writes what is sent out is told the titles of what was merged
  into the repository lately and writes in their language when the knowledge names none; without them, in the brief's. Jig names it in `AGENTS.md`, which no stage
  agent of Reel is given.
- The texts are ported from Jig's skills: they keep how to think, check and write. The order of the stages, conditions,
  limits and the states of findings are the program's and stand in no text (convention-look-at-jig-first).
- A route written by a project loses stages by the kind of what they write, not by their name, so a depth works for a
  project's own names too.
- An agent is given one text and no parameter, and a route repeats no stage. So Jig's one review is three stages:
  `review-behaviour`, `review-standards` and `re-review`, and its check of a plan or a design is the stage `plan-check`.
- Reel marks every stage that writes a verification (`Checks`): there it runs the project's checks before the agent
  (adr-20261224-reel-runs-the-projects-checks-itself). `Evidence` beside it has the risk tests proven and the records asked
  (adr-20261224-reel-sees-a-risk-test-fail-without-the-change), and `Knowledge` asks that the documents the change binds were given
  (adr-20261224-work-is-ready-when-its-knowledge-was-given). `Stacks` has those checks run the profiles beyond `go` and the layers, and `Inert` has their plan told and a change of documents
  no check reads passed (adr-20261224-a-change-of-documents-no-check-reads-passes). `Access` has them run with the project's access and leaves
  what the sandbox refused to CI (adr-20261224-a-person-opens-this-macs-ports-to-the-checks). `Covers` has them follow `covers` and `requires`
  (adr-20261224-a-covered-check-runs-once). `Proves` has the risk tests of node, php and shell proven too
  (adr-20261224-a-test-of-another-stack-is-red-by-its-runners-report). `Compares` has a red `go test` repeated without the change
  (adr-20261226-a-check-red-without-the-change-is-for-a-person). `Grounds` has a verification name what its result rests on and lets it say `unproven`
  (adr-20261226-what-cannot-be-proven-here-is-no-fault). `Named` has its rows `unproven` and `ci` name a criterion or a risk of the task's documents
  (adr-20261230-a-row-left-open-names-what-the-task-asked-and-a-press-accepts-it). `Carries` has a green result recorded and carried over
  an edit of documents (adr-20261224-a-green-result-is-carried-over-documents). `Settles` marks the stages that write the knowledge:
  the program judges what they wrote, and the form of the knowledge report holds lines Reel reads (feature-knowledge).
  `Place` has Reel ask at each attempt where those checks run (adr-20261225-checks-run-in-the-container-a-person-allowed).
  No file sets a mark, and a run begun before one has none.
- It marks the stages that write a verification, the knowledge or the pull request with `Hooks` in the same way: the project's scripts guard
  them (adr-20261224-the-projects-scripts-guard-three-gates).
- `re-review` is described like any stage and stands in no route: Reel adds it to each route that writes a change and refuses a route that
  lists it. A repair may be read right after the first change, so of its inputs it keeps those written by then, and `change` has
  to be among them: a verification asked for there would stop the run for good.
- The severities and the lines Reel reads of a review and of a change stand in `defaults/forms/`. A project that replaced the section `Severity`
  of a review text has to take that section out, or its process does not build.
- What an agent decides stands in a field of its own with fixed values, and Reel believes that field alone (`fixedValue`). In the line of a verdict on a
  repaired finding it is the part between the two `|`; the words after the number and the evidence are for the person and are never read: lists of
  doubtful words were tried, and each let a partial repair read as repaired or refused a true one. A line that begins with a finding's
  number and has an empty field or another value, a finding with two verdicts and one with none are refused with the form shown, and never count as
  repaired. An indented line, or one that does not begin with the number, counts only when its field holds a verdict word for word; otherwise it
  is a detail nobody reads.
- A stage with the field `signal` happens outside Reel: it has no other field and no instruction, and stands in a route after ship, whatever
  the depth (adr-20261225-an-external-stage-is-events-after-a-completed-run). The check reads the stage as merged from both files, in a route
  or not, and refuses a signal on a stage of Reel's own. The signals are `person` and `approved`, and one stage of a route may wait for the second. The version of a route without such stages is what it was before there were any.
- The section `board` is no part of the process (adr-20261227-a-program-moves-the-card-and-never-twice): it is taken out before the check, so what it says wrong
  stops no run and changes no version of a route, and it is read apart, from the default branch. A fault of YAML in it, a key written twice included, stops the runs as anywhere in the file, and
  the likeliest one does not: `{issueId: {issue}}` without quotes is told by the settings. `moves.stages` names only stages with a `signal`.
  The section holds exactly one of `server` and `http`. Under `http` a call is a path under one method, with a `body` where the method takes one. A path holds only
  what a URL may hold, anything else as `%XX`, and no part that is `.` or `..`; what is put in place of a mark is escaped by Reel. A tracker that takes no name of a
  column gets `{column_id}`, and `ids` then names the id of every column. A new field of the section is left out of its JSON while it is empty, or every yes
  given before would be asked for again.
  Four fields say what a tracker as GitHub needs (adr-20261230-a-board-of-github-projects-moves-with-the-token-of-gh): `http.auth.from` names the program that holds the token, `http.page` where a
  person opens the board, `read.item` where the id of the card stands in the answer, which the move takes as `{item}`, and `read.none` the column of a card that is on the board without
  one. `read.none` needs `read.item`, which tells such a card from no card. A place in the answer may choose an element by a key inside it: `nodes[project.id=…]`, also by a number, `nodes[issuesCount=1]`.
  A fifth says what GitLab needs (adr-20261231-a-board-of-gitlab-moves-between-its-lists-with-the-token-of-glab): `read.column_id`, only beside `ids`, where the id of the column stands. The column is then known by that id and not by its name, and a
  move may name the one the card was read in, `{from_id}`. Where it stands the whole list is looked at: two elements that fit, one that does not say, or an id of `ids` that is not there leave the card unread. Without it the first element that fits is taken, as before.
- Reel changes a file that is there in one case alone (connecting a project adds one where there is none): a person sets a board up on the page, in the settings of a project
  (adr-20261229-a-board-is-set-up-on-the-page-with-the-token-before-the-text) or while they connect its folder
  (adr-20261229-a-tracker-set-up-while-a-folder-is-connected-goes-with-its-commit). The section is added after the last line and nothing before it is touched, comments and order included.
  Reel then reads the whole back: the rest has to mean what it did, and the section what was chosen. A file in braces, or with `...` at its end, fails that. In the
  settings the person is given the section to put in by hand. A folder is connected without a board then, with the reason on the page.
- The section `channel` is taken out and read apart in the same way (adr-20261228-the-team-is-told-in-the-persons-name-after-each-yes): the channel by its id, since
  a name changes, and a text for `opened`, `fixed` and `merged`, each of which may be left out, though not all three, and `fixed` needs `opened`, in whose
  thread it answers. In a text stand `{title}` and `{url}` and no other word in
  braces. A fault of it is shown under the runs that had something to say.
- The gate stands in no process file: Reel puts it before the first stage of a T3 or T4 route that writes a change. A route of
  such a class with no design before that still builds, so that it does not take the other routes with it, and is refused at every start.
- An agent is not told the class of its task, but for the first stage after a classification, which is given that. What Jig asks at T4 only, such as undoing a repair to see its test
  fail, the texts ask always.
- The title and the goal of a brief cannot be sent as they are when it is in another language, so consolidation, the
  last agent, writes both in the front matter of its report. Without them ship sends the brief's own words: a run that
  began on older instructions still ends well.

## Constraints

- Reel's own T4 gives way to a project's file: no T4 where the project's stages do not fit it, none that ships where the project's
  routes do not, and Reel's inputs of `specify` and `alternatives` are not laid under a project's stage of that name that gives an
  output (adr-20261224-the-gate-of-a-critical-task-holds-three-texts).
- Anything Reel would not act on is an error, never a fallback to the default: an unknown field, a null, a section
  that Reel's text no longer has, an instruction for no stage, any other file in `.reel/` but a
  `README.md`, `tracker.md`, which is no part of the process and is read when an issue is
  (adr-20261224-an-issue-is-read-by-a-short-step), and `hooks.yaml` with `hooks/`, read after a pull request is opened or merged
  (adr-20261225-a-projects-scripts-run-after-a-merge-once-allowed). A fault in either stops no run. The
  record `attached.json` is let through too: `reel attach` writes it, and it is no part of the process. A person would otherwise believe that their setting works.
- The headings of the default texts and the fields of the process file are an interface: projects refer to them.
  Renaming one breaks their overrides, with an error.
- A stage is given only those of its inputs that a stage of the same route writes before it. An input is left out only when
  another route has a writer of it before that stage; anything else is still an error, so a typing error is not lost.
- Every default text has an empty `## Project notes`, and those that run checks have `## Project checks`, so that a
  project can add its own without copying the rest.
- A project's process that describes a stage with the name of one of Reel's texts gets that text unless it writes its own.
- The route of a task with no class is `Process.Unclassed` and stands in no list of routes: pages go through those as classes. A project may
  give `classify` another executor or text. One that uses the name for a stage with another output keeps its stage, and Reel judges with its own.
- What a class is stands in two forms, `classification` and `specification`, word for word the same from T2 up, checked by a test.
- The criteria of a specification or a design are found by the heading `## Acceptance`, so both forms ask for it in these words in every language.
  The tests of the risks are found by a table whose first header cell is `What can break`, in a brief, discovery, design, specification,
  plan or change report, and the reasons for one not seen red by `## Tests not seen red first`.
  The questions of a design are found by `## Gate questions` and `Recommended:` in the same way. A brief's
  are found under the same words, in a heading or in a line of their own that is bold or ends in a colon.
- Several texts hold the same section, such as `## Findings` or `## A new state`. They stay word for word the same,
  because two agents have to judge alike. Checked by `TestSharedSectionsAreOne`.
- Instructions name no path for the result and give no order the sandbox refuses: a commit, a listening port, a
  download. The runtime adapter tells the agent where to write.
- Texts of instructions lie among the contents of artifacts and no artifact names them. Whoever cleans up contents
  has to count the versions in routes and nodes as well.
- The version of a route is computed from the finished route. A comment or another order of fields does not change it.
- The text of the knowledge in a stage request is not stored; the journal says which documents were given and why
  (feature-knowledge).

## Known limits

- Knowledge is chosen by Jig's name of a stage: `plan-check` counts as `plan`, or as `design` on a gated route; the three review
  stages count as `review`, a stage that writes a change as `implement` whatever its name, and `re-review` on a route of an architecture review as that.
- When Reel improves a section that a project has replaced, nothing tells the project.
- How well agents follow the texts is not tested. Nothing checks which language a report is in.

## Decisions and rejected alternatives

- The format of the file: convention-yaml-for-people-json-for-programs.
- Reading the working tree — rejected: an agent's edit would become an instruction without a person.
- Parsing the file in the domain — rejected: it would need a YAML parser of our own.
