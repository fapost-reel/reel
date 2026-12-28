# Research — what the trackers' APIs say

Read in their documentation on 2026-12-28. No live tracker was asked. "Not said" means that the pages read do not say it.
Three things come from a summary of the page and not from its text, so read them again before a design: how GitHub sets a status over REST, how GitLab changes
labels, and what YouTrack asks of a field under a state machine.

## YouTrack

- A project: `POST /api/admin/projects` with `name`, `shortName`, `leader`; the query `template` is `scrum` or `kanban`; needs the permission Create Project. <https://www.jetbrains.com/help/youtrack/devportal/resource-api-admin-projects.html>
- A board: `POST /api/agiles` with `name` and `projects`. <https://www.jetbrains.com/help/youtrack/devportal/resource-api-agiles.html>
- Values of a state: `/api/admin/customFieldSettings/bundles/state/{bundleID}/values`; adding one needs Update Project in every project that uses the set. How the set is found from a project's field: not said. <https://www.jetbrains.com/help/youtrack/devportal/resource-api-admin-customFieldSettings-bundles-state-bundleID-values.html>
- Who is asking: `GET /api/users/me`. <https://www.jetbrains.com/help/youtrack/devportal/resource-api-users-me.html>
- A field under a state machine takes the event of a transition. <https://www.jetbrains.com/help/youtrack/devportal/api-troubleshoot-incorrect-field-type.html>

## ClickUp

- A space: `POST /api/v2/team/{team_id}/space` with `name`, `multiple_assignees`, `features`. <https://developer.clickup.com/reference/createspace>
- A folder: `POST /api/v2/space/{space_id}/folder` with `name`. <https://developer.clickup.com/reference/createfolder>
- A list: `POST /api/v2/folder/{folder_id}/list`, or `/api/v2/space/{space_id}/list` without a folder, with `name`. Its `status` is a colour and no status of tasks. <https://developer.clickup.com/reference/createlist> <https://developer.clickup.com/reference/createfolderlesslist>
- Workspaces are listed by `GET /api/v2/team`; the documentation's index names no request that creates one. <https://developer.clickup.com/reference/getauthorizedteams>
- The statuses of a list: `statuses` in `GET /api/v2/list/{list_id}`. <https://developer.clickup.com/reference/getlist>
- A task: read by `GET /api/v2/task/{task_id}`, its column at `status.status`; changed by `PUT` with `status` as text. A custom id needs `custom_task_ids=true` and `team_id`. <https://developer.clickup.com/reference/gettask> <https://developer.clickup.com/reference/updatetask>
- A personal token begins with `pk_` and stands in `Authorization` with no `Bearer`. <https://developer.clickup.com/docs/authentication>
- 100 requests a minute for a token on Free, Unlimited and Business, more above; then 429 with `X-RateLimit-Reset`. <https://developer.clickup.com/docs/rate-limits>

## GitHub Projects

- A project is created over GraphQL (`createProjectV2`); the REST pages read list none that creates.
- A status is an option of a single-select field and is set by the option's id, over GraphQL and over REST, on the item of the project.
- `addProjectV2ItemById` answers with the item that exists when the issue is in the project already. Whether REST does the same: not said.
- `gh` needs the scope `project` to write, `read:project` to read.
- <https://docs.github.com/en/issues/planning-and-tracking-with-projects/automating-your-project/using-the-api-to-manage-projects> <https://docs.github.com/en/rest/projects/items> <https://docs.github.com/en/rest/projects/fields>

## GitLab

- A board: `POST /projects/:id/boards` with `name`; its lists: `POST /projects/:id/boards/:board_id/lists` with one of `label_id`, `status_id` and others. Lists by status are for Premium and Ultimate. <https://docs.gitlab.com/api/boards/>
- An issue moves by a change of its labels: `PUT /projects/:id/issues/:issue_iid` with `add_labels` and `remove_labels`. Both in one request: not said. An issue's `labels` is a list of texts. <https://docs.gitlab.com/api/issues/>
