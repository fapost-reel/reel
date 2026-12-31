# Roadmap — Tracker connectors

Destination: a person connects a project to YouTrack, ClickUp, GitHub Projects or a GitLab board on Reel's pages alone, on a place that exists or one they create by a press, and its cards follow the work over the tracker's API.

## Phase 1 — A board over HTTP, and YouTrack

Goal: cards move with no MCP server, and one tracker is set up without writing YAML. Done when: on a live YouTrack a person picks a project or creates one, gives a yes, and a run moves its card from the first column to the last.

- [x] `board-over-http` — Board over HTTP — the section `board` takes `http` in place of `server`; the token is typed on the page and kept in the Keychain; any tracker that reads and moves a card by one request each works, described by hand; its form leaves room for GitHub Projects and GitLab boards, which need more
- [x] `youtrack-setup` — YouTrack setup — from the settings of a connected project: sign in, pick a project or create one with its board, lead the events to the columns, a trial reading, the section sent as a pull request (after: Board over HTTP — it writes the section that item reads)

## Phase 2 — The other trackers, and the question when connecting

Goal: the tracker is asked about when a project is connected, and the other three are there. Done when: a new repository is connected together with a list created in ClickUp, and a card moves on a live board of each tracker.

- [x] `connect-with-tracker` — Tracker in Connect project — the same setup as a step of "Connect project", its section in the commit of the connection; what was created is remembered when the connection is given up (after: YouTrack setup — it is that setup, opened in another place)
- [ ] `clickup-setup` — ClickUp setup — the tree down to a list, creation of a space, folder or list, "Read again" for the columns, the wait after 429 (after: YouTrack setup — the second module behind the same port)
- [x] `github-projects-setup` — GitHub Projects setup — pick or create, with the token of `gh`; the section learns ids of columns and the item of an issue (after: YouTrack setup — a module behind the same port)
- [x] `REEL-44-gitlab-board-setup` — GitLab board setup — pick, with the token of `glab`; the section learns to know a column by its id and to name the one a card is moved from (after: YouTrack setup — a module behind the same port)
- [ ] fog: Issue over the API — reading an issue into the New task form; which of the four trackers says enough about comments and who may see them is not known

## Waves

1. Board over HTTP
2. YouTrack setup
3. Tracker in Connect project; ClickUp setup; GitHub Projects setup; GitLab board setup

<!--
Rules (jig-idea §8):
- An item is a finished slice that makes the product noticeably better, never a layer.
- A dependency without a one-line reason is not a dependency.
- A `task-id` appears when the item's task is filed; `[x]` is set when that task is closed.
- `fog:` items are not split or sized; they become real items once the fog lifts.
- No dates, no point estimates: order is the priority.
- `jig spec list` counts checkbox lines only: `[x]` done, a leading backticked task id
  followed by a dash (`—` or `-`) filed, a leading `fog:` fog. Keep waves as a numbered list.
- A wave entry names an item by its title (the text before its first ` — `) or its task id,
  entries separated by `;` — `jig spec plan` reports an entry that names no item or several.
-->
