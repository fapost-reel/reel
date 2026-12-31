# Tracker connectors — a team's board through its API

Summary: When a project is connected, a person names its tracker, picks or creates the place of its issues there, and from then on Reel moves the cards itself over the tracker's HTTP API, with no server of the Model Context Protocol and no agent.

Depth: normal — the port of the board and the rules of moving a card are built; new are the way out over HTTP, the token and what Reel creates in a system it does not own.

## Idea

The owner, 2026-12-28, in the order the idea took shape (quoted, then translated):

> как бы нам сделать возможность подключать коннекторы к внешним системам. Например ютрек, или кликап или еще каким, не через МПС а через АПИ запросы

(How could we make it possible to connect connectors to outside systems, YouTrack, ClickUp or some other, not through MCP but through API requests.)

> при подключении нового проекта можно спросить каким трекером пользуешься, и подключиться. Если проект новый, нужно создать его на ютрек, на кликап еще сложение, там это может быть и воркспейс и спейс и фолдер и лист

(When a new project is connected we can ask which tracker you use, and connect. If the project is new, it has to be created in YouTrack; in ClickUp it is harder still, there it may be a workspace, a space, a folder and a list.)

> Сразу с созданием

(With the creation from the start.)

> еще коннектор это гитхаб или гитлаб

(A connector is GitHub or GitLab too.)

## Goal and problem

- Who is worse off without this, and how: a person whose tracker has no MCP server on stdio. YouTrack, Jira and Linear keep theirs on HTTP, so a program that passes the calls on is needed (adr-20261227-a-program-moves-the-card-and-never-twice). And everybody writes the section `board` of `.reel/process.yaml` by hand today.
- What is true when the work is done: a person connects a project to YouTrack, ClickUp, GitHub Projects or a GitLab board on the page alone, on a place that was there or one they created by a press, and its cards follow the work. A tracker Reel has no setup for is described by hand and works the same.

## Stress test

- Hidden assumptions — "this holds only if …": a card is read by one request and moved by one. That holds for YouTrack and ClickUp by their documentation; GitHub Projects and GitLab need more (see "Open questions").
- The main trade-off: code for each tracker comes back, though only for the setup. A tracker without it is no worse off than now.
- The weakest point: no live tracker was asked. All that is said of their APIs comes from their documentation of 2026-12-28.
- Failure modes — cause, what breaks, the signal that shows it:
  - a YouTrack project whose State follows a state machine wants the event of a transition and not the name of a column → the move does nothing → the reading after it shows the old column, and the person is asked, as after any failed move;
  - the token may not create → the tracker refuses → the page says which right is missing and offers a place that exists;
  - the person leaves the setup half way → a place nobody uses stays in the tracker → Reel keeps what it created and offers it the next time;
  - the answer to a creation is lost → a second place could be made → Reel looks for the first and asks where it cannot tell;
  - many cards on one ClickUp token → 429, at 100 requests a minute on most plans → Reel waits until the time the server names; a board not read for a day is said already;
  - a colleague has an older Reel → it does not know the new field → from 0.3.0 on it says so in the settings and moves no card, and its runs go on; one before that refuses the whole process file.
- Other shapes considered, and why this one: see "Decisions".

## Scope and non-goals

- In scope: a board over HTTP; the tracker's token on the page; the setup for YouTrack, ClickUp, GitHub Projects and GitLab boards, with creation; the setup in "Connect project" and in the settings of a connected project.
- Not doing: creating the repository on GitHub or GitLab; reading an issue into the New task form over an API; tools of an agent for a tracker; creating columns; removing anything in a tracker.

## Decisions

- **Work and setup are apart.** The work is one general adapter over HTTP behind the port `external.Board`, beside `mcp`: the project writes down two requests, one that reads a card and one that moves it, and where in the answer the column stands. The setup is a small module for each tracker that writes this section — rejected: an adapter for each tracker that does the work too, because every team would wait for its own (the owner, 2026-12-23).
- **The section `board` holds exactly one of `server` and `http`.** The yes to the whole text by its digest, the policy, the reading before and after a move, and that no move is made twice stay as they are — rejected: a file of its own for connectors, because the board already has its place.

  A sketch, not the final form:

  ```yaml
  board:
    http:
      address: https://team.youtrack.cloud
      auth: { header: Authorization, prefix: "Bearer " }
    read:
      get: /api/issues/{issue}?fields=customFields(name,value(name))
      column: customFields[name=State].value.name
    move:
      post: /api/issues/{issue}
      body:
        customFields:
          - { name: State, $type: StateIssueCustomField, value: { name: "{column}" } }
  ```

- **No OpenAPI document describes the work** — rejected: it says neither which call moves a card nor where this team's column stands, and nobody can read thousands of lines before a yes.
- **The setup of a tracker answers four questions**: who am I, what is inside this place, create a place here, which columns are here. The page draws a tree of places and knows no word such as space or folder. While YouTrack is the only tracker with a setup, the page speaks in its words, and the setup of the second tracker moves them into the modules (the owner, 2026-12-29, `youtrack-setup`). In YouTrack a project is the place. In ClickUp the tree is workspace, space, folder (may be left out), list, and a project of Reel stands on one list — rejected: a page for each tracker.
- **Creation is in the first version** (the owner, 2026-12-28). YouTrack: a project with its name, short name, leader and the template scrum or kanban, and a board: the one its template brings, for a board made by a second request could not be told apart after a lost answer (`youtrack-setup`). ClickUp: a space, a folder, a list; a workspace is only chosen, for its documentation has no request that creates one.
- **A place is created by a person's press alone**, after they saw what appears and where. No agent has a tool for it. "Creating" is written down before the request. After a lost answer Reel looks for the place and never sends the request again by itself; what cannot be told apart the person decides.
- **In "Connect project" the tracker is a block on "What changes", and not a question to everyone** (the owner, 2026-12-29, `connect-with-tracker`). Its section goes with the commit of the connection, and a person allows the moves in the project's settings after the merge, where adding the folder leads them.
- **Reel removes nothing in a tracker.** After "Take it back" what was created stays, and the page says so.
- **Reel creates no columns.** ClickUp takes no task statuses when a space, folder or list is created, so the person adds one there and presses "Read again". In YouTrack a set of values may be shared by projects, and a change would reach the others.
- **The token of a tracker is typed on the page and kept in the Keychain alone**, as that of Slack (adr-20261228-the-team-is-told-in-the-persons-name-after-each-yes): Reel asks the tracker whose it is before keeping it, reads it for each use and shows it nowhere. No agent gets it, nor does the step that reads an issue, whose login stays apart. The token is not in the section: a colleague enters their own.
- **For GitHub and GitLab the token comes from `gh` and `glab`**, as for the forge, and is kept nowhere. Where it lacks a right, the page gives the command that adds it.
- **The client holds the limits itself**, since Reel asks from its own process, outside a sandbox: https alone, no redirect followed, the token to the address of the allowed section or, in a setup, to the one the person typed with it, and to no other, a limit on the answer's size and on time, a wait after 429. No error holds a word of the server.
- **No epic**: the pull requests go into main one by one, each useful by itself (adr-20261222-reel-is-developed-with-jig-until-it-develops-itself).
- **The code is written by the developers of phase 4** of the spec `reel`; this spec and its ADR are what they get.

## Open questions

The first two are answered before the design of "Board over HTTP": they decide the form of the section, which that item fixes.

- GitHub Projects, answered from its documentation and its public schema by `github-projects-setup`, 2026-12-30, and not on a live one: one GraphQL request gives the item of an issue in the project and its status, and the section carries the item's id into the move (adr-20261230-a-board-of-github-projects-moves-with-the-token-of-gh). Left for a live GitHub: which status a project made over the API gives an added issue, and what it answers after a repository was renamed.
- GitLab, answered from its documentation and its public source by `REEL-44-gitlab-board-setup`, 2026-12-31, and not on a live one: labels are neither read nor changed. One GraphQL request asks each list of the board whether it holds the card, and one moves the card from the list it was read in to another (adr-20261231-a-board-of-gitlab-moves-between-its-lists-with-the-token-of-glab). A person makes the board, for Reel makes no lists. Left for a live GitLab: what it answers in all of this, and boards by status, which need Premium.
- ClickUp without custom ids: which `task.issue_pattern` is offered? With custom ids each request needs `custom_task_ids=true` and the id of the workspace.
- YouTrack, answered from its documentation by `youtrack-setup`, 2026-12-29, and not on a live one: the templates scrum and none bring a field State, kanban one that is called Stage, so the field is found by its type, and its values come with the field in one request. Left for a live YouTrack: whether a template brings its boards through the API too, whether a member who may not change a project may read its fields, and what a token that is no good gets.
- ClickUp: are names of lists unique in a folder? Whether a place can be found again after a lost answer depends on it.

## Set aside

- Reading an issue into the New task form over the API — set aside because comments, pages and hidden notes need a trial on real trackers first; it would spend no tokens and let no stranger's text reach an agent.
- State machines of YouTrack — set aside because a move there depends on the column the card leaves.
- Several lists for one repository, as with sprints — set aside because one place a project covers the first teams.
- An agent that writes the section from a tracker's OpenAPI document or its documentation — set aside because it changes nothing in the connector and can come later.
- Tools of an agent for any request of a tracker — set aside because it would write beside a stranger's text; it needs a person's press for every write.
- unexplored: setups for Jira and Linear.
- unexplored: a comment on the card with the link of the pull request.

## Assumptions left untested

The owner read the first three and the one about GitHub and GitLab before saying to write them down; the other two were not shown.

- One token for an address of a tracker on this Mac, not one for each project — taken at normal; a person with two ClickUp accounts would test it.
- The setup opens for a connected project too, from its settings, and sends the section as a pull request — taken at normal; without it no project of today would get the feature.
- The yes given in the setup holds after the merge while the text of the section on the default branch is the same; otherwise it is asked for again — taken at normal; settled by adr-20261229-a-board-is-set-up-on-the-page-with-the-token-before-the-text: the yes is to exactly the text that is sent, and nothing moves until the default branch holds it.
- A place is created before the commit of the connection, because the section holds its id — taken at normal; somebody who gives the connection up would test it. Since `connect-with-tracker` it is made only after the forge was asked whether the folder can be connected, and is remembered for the folder.
- "GitHub or GitLab" means them as trackers, since as forges Reel has them — taken at normal; the owner's use would test it.
- Next has neither the token nor the adapter, as with Slack — taken at normal.
