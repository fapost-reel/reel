---
id: feature-cli-capabilities
type: feature
status: active
domains: []
paths:
  - "adapters/runtime/**"
  - "domain/executors/**"
summary: What Claude Code, Codex CLI and OpenCode do headless (events, usage, cancel, permissions, provider, isolation), per recorded stream, with versions.
reviewed_at: 2027-01-01
---
# CLI capabilities: Claude Code, Codex CLI, OpenCode

## What

What the three agent CLIs do when run headless, checked on **Claude Code 2.1.345**, **Codex CLI
0.167.0** and **OpenCode 1.4.3** on macOS, **2026-12-22**. Each recording is an event stream
(`<case>.jsonl`) and a `<case>.meta.json` under `adapters/runtime/<runtime>/testdata/`; they are the
fixtures of the adapters' contract tests.

`mock` in a cell means the CLI was real and the model's answers were scripted by a local provider
(`adapters/runtime/testdata/tools/mock.go`). Such a cell shows what the CLI does, not what a vendor's
service does. Cells without it come from a real subscription.

## Why

adr-20261221-an-executor-is-runtime-provider-and-model asks for these facts before the executor
contract and the sandbox are designed. A model's own account of what it was given proves nothing, so
isolation is read from the request the CLI sent: canary instructions and skills planted in the project
and in the config home, and hooks that leave a marker file.

## Matrix

| Topic | Claude Code | Codex CLI | OpenCode |
|---|---|---|---|
| Headless run with a JSON event stream | yes: [success stream](../../../adapters/runtime/claude-code/testdata/success.jsonl) | yes: [success stream](../../../adapters/runtime/codex/testdata/success.jsonl) | yes `mock`: [success stream](../../../adapters/runtime/opencode/testdata/success.jsonl) |
| Usage (tokens) in the stream | yes: [success](../../../adapters/runtime/claude-code/testdata/success.meta.json) | yes: [success](../../../adapters/runtime/codex/testdata/success.meta.json) | yes `mock`, per step (summed in meta): [success](../../../adapters/runtime/opencode/testdata/success.meta.json), [alt-provider stream](../../../adapters/runtime/opencode/testdata/alt-provider.jsonl) |
| Cost in the stream | yes, list-price estimate (`costBasis: list`): [success](../../../adapters/runtime/claude-code/testdata/success.meta.json) | unavailable: [success stream](../../../adapters/runtime/codex/testdata/success.jsonl) | yes `mock` only with a price in the provider config, else `0`: [success](../../../adapters/runtime/opencode/testdata/success.meta.json), [alt-provider stream](../../../adapters/runtime/opencode/testdata/alt-provider.jsonl) |
| Cancel with SIGINT stops the run and its tool process | yes `mock`: [cancel-sigint](../../../adapters/runtime/claude-code/testdata/cancel-sigint.meta.json) | yes `mock`: [cancel-sigint](../../../adapters/runtime/codex/testdata/cancel-sigint.meta.json) | no `mock`, the run stops, the process survives: [cancel-sigint](../../../adapters/runtime/opencode/testdata/cancel-sigint.meta.json) |
| Cancel with SIGTERM stops the run and its tool process | yes `mock`: [cancel-sigterm](../../../adapters/runtime/claude-code/testdata/cancel-sigterm.meta.json) | no `mock`, the run stops, the process survives: [cancel-sigterm](../../../adapters/runtime/codex/testdata/cancel-sigterm.meta.json) | no `mock`, the run stops, the process survives: [cancel-sigterm](../../../adapters/runtime/opencode/testdata/cancel-sigterm.meta.json) |
| Permission to write can be refused headless | yes `mock`: [permission-denied](../../../adapters/runtime/claude-code/testdata/permission-denied.meta.json) | yes `mock`, by the sandbox: [permission-denied](../../../adapters/runtime/codex/testdata/permission-denied.meta.json) | yes `mock`: [permission-denied](../../../adapters/runtime/opencode/testdata/permission-denied.meta.json), [permission-ask](../../../adapters/runtime/opencode/testdata/permission-ask.meta.json) |
| Permission refusal is visible in the stream | yes `mock`, `permission_denied` event and `result.permission_denials`: [permission-denied stream](../../../adapters/runtime/claude-code/testdata/permission-denied.jsonl) | no `mock`, no event for the refused command: [permission-denied stream](../../../adapters/runtime/codex/testdata/permission-denied.jsonl), [permission-denied](../../../adapters/runtime/codex/testdata/permission-denied.meta.json) | yes `mock`, as a `tool_use` event whose shape differs between `ask` and `deny` (below): [permission-ask stream](../../../adapters/runtime/opencode/testdata/permission-ask.jsonl), [permission-denied stream](../../../adapters/runtime/opencode/testdata/permission-denied.jsonl) |
| Alternative provider (local endpoint, dummy key) | yes `mock`: [alt-provider](../../../adapters/runtime/claude-code/testdata/alt-provider.meta.json) | yes `mock`: [alt-provider](../../../adapters/runtime/codex/testdata/alt-provider.meta.json) | yes `mock`: [alt-provider](../../../adapters/runtime/opencode/testdata/alt-provider.meta.json) |
| Start without project instructions | yes `mock`: [isolated](../../../adapters/runtime/claude-code/testdata/isolated.meta.json), [adapter](../../../adapters/runtime/claude-code/testdata/adapter.meta.json) | yes `mock`: [isolated](../../../adapters/runtime/codex/testdata/isolated.meta.json) | yes `mock`: [isolated](../../../adapters/runtime/opencode/testdata/isolated.meta.json) |
| Start without user instructions | yes `mock`: [isolated](../../../adapters/runtime/claude-code/testdata/isolated.meta.json), [adapter](../../../adapters/runtime/claude-code/testdata/adapter.meta.json) | no `mock`, not with any flag tried: [isolated](../../../adapters/runtime/codex/testdata/isolated.meta.json), [isolated-ignore-user-config](../../../adapters/runtime/codex/testdata/isolated-ignore-user-config.meta.json) | no `mock`, not with any switch tried: [isolated](../../../adapters/runtime/opencode/testdata/isolated.meta.json) |
| Skills of project and user can be left out | yes `mock`, both: [isolated](../../../adapters/runtime/claude-code/testdata/isolated.meta.json), [adapter](../../../adapters/runtime/claude-code/testdata/adapter.meta.json) | yes `mock`, both: [isolated](../../../adapters/runtime/codex/testdata/isolated.meta.json) | no `mock`, project and Claude-compatible ones yes, user skills of its own config no: [isolated](../../../adapters/runtime/opencode/testdata/isolated.meta.json) |
| Hooks (OpenCode: plugins) of project and user can be switched off | yes `mock`, both: [isolated](../../../adapters/runtime/claude-code/testdata/isolated.meta.json), [adapter](../../../adapters/runtime/claude-code/testdata/adapter.meta.json) | yes `mock`, both: [isolated](../../../adapters/runtime/codex/testdata/isolated.meta.json) | yes `mock`, both: [isolated](../../../adapters/runtime/opencode/testdata/isolated.meta.json) |

## Flags used

Each meta file holds its recording's command and the variables set for the case. Not in meta is the base
every CLI starts from: `env -i` with only `PATH` (the CLIs' directories, Homebrew and the system's),
`TMPDIR`, `LANG=en_US.UTF-8`, `TERM=dumb` and `USER`, with stdin from `/dev/null` and SIGINT at its default.

**Claude Code**
- Headless: `claude -p --output-format stream-json --verbose --no-session-persistence --model <m>`.
- Without instructions, skills and hooks: `--setting-sources "" --strict-mcp-config
  --disable-slash-commands`. Recorded as one set; which flag does what was not separated.
  `--safe-mode` also drops the canaries and hooks but keeps built-in skills
  ([isolated-safe-mode](../../../adapters/runtime/claude-code/testdata/isolated-safe-mode.meta.json)). Built-in plugins stay
  listed in both.
- The adapter's own flags add `--tools Bash,Read,Edit,Write,Glob,Grep`, `--add-dir` for its output directory and a
  permission mode. With them the request offers those tools and `DeferredToolPlaceholder`, and no canary of project or
  person ([adapter](../../../adapters/runtime/claude-code/testdata/adapter.meta.json), `mock`). The adapter passes
  `bypassPermissions`, which it says only to a CLI inside the sandbox; the recording, made without one, passes
  `acceptEdits`.
- `--bare` also drops them ([bare-api-key](../../../adapters/runtime/claude-code/testdata/bare-api-key.meta.json), `mock`), with
  only `Bash`, `Edit` and `Read` offered; it does not use a subscription login
  ([bare-no-key](../../../adapters/runtime/claude-code/testdata/bare-no-key.meta.json)).
- Permissions: the default mode refuses a writing command headless; `--allowedTools Bash` allows it
  ([write-allowed](../../../adapters/runtime/claude-code/testdata/write-allowed.meta.json), `mock`).
- Other provider: `ANTHROPIC_BASE_URL` with `ANTHROPIC_AUTH_TOKEN`.
- Models: the first line of the stream (`init`) only repeats the name that was asked for, an unknown one too. The model that answers
  stands in `message.model` of each `assistant` line; `<synthetic>` there is the CLI's own words. A model the person cannot use ends
  the run before a token is spent, with `"error":"model_not_found"` and status 404
  ([error-model](../../../adapters/runtime/claude-code/testdata/error-model.meta.json), 2.1.358).
  `CLAUDE_CODE_DISABLE_MODEL_ACCESS_FALLBACK=1` keeps the CLI from taking another model in its place, by its documentation. No command
  lists the models or checks a name.
- Retries: `CLAUDE_CODE_MAX_RETRIES`.
- A token of `claude setup-token` (a year, about 108 characters, `sk-ant-oat01-…`) is read from a descriptor named by
  `CLAUDE_CODE_OAUTH_TOKEN_FILE_DESCRIPTOR`. Anthropic's documentation does not name it; it works in 2.1.345 and is
  pinned by `TestTheCLITakesTheToken` with the real CLI. `CLAUDE_CODE_OAUTH_TOKEN` is the documented way, but it
  stands in the environment. The token is revoked at `claude.ai/settings/claude-code`, as the CLI itself says.
- `claude auth status --json` proves nothing about such a token: `loggedIn: true` and `loginExpiresAt: null` for a
  made-up one. Only the API's 401 says it is bad.
- In a terminal (no `-p`), as a conversation runs it, checked on 2.1.345 by `TestTheCLITalks`: the
  token comes from the descriptor as well. A new configuration directory (`CLAUDE_CONFIG_DIR`) is greeted with questions, answered
  beforehand by `hasCompletedOnboarding` (not documented) and `projects[<tree>].hasTrustDialogAccepted` in its `.claude.json`,
  and by `skipDangerousModePermissionPrompt` in `--settings`. `--add-dir` brings another such question and stops the first line, so it
  is left out. `--no-session-persistence` is for `-p` alone; `CLAUDE_CODE_SKIP_PROMPT_HISTORY=1` takes its place. The tokens spent
  are not reported, only how full the context is (below); the cost is, to the command of `statusLine` in `--settings`, as `cost.total_cost_usd`, and a resumed session counts from zero.
  Without that variable and with `--session-id` the session is one file, `projects/<tree path, each other character as ->/<id>.jsonl` in the configuration directory. It
  survives a SIGKILL and goes on with `--resume` under another configuration directory, tree and model, once it is copied there; its first system prompt
  stands whatever a later start passes (`TestATalkGoesOn`).
- The status line of a conversation (2.1.358, inside the sandbox, `mock`, 2026-12-30): the command of `statusLine` gets the session as
  JSON on its standard input and the width of the window in `COLUMNS`, and is run again when the window changes size; until it has,
  the old rows are drawn, cut. Each line it prints is a row of its own, and one too long is cut with `…`, never carried over
  (`TestTheCLITalks` holds that the line is shown, drawn anew on a resize and cut). Seen on the screen and held by no test: a row is
  indented by two and cut past `COLUMNS - 4`. Not checked on the CLI: `context_window.used_percentage` counts against another window
  than `context_window_size` and may be `null`, and `rate_limits` holds fields of the same name, so Reel counts the share from
  `total_input_tokens` and `context_window_size`.
- The short view of a conversation (2.1.358, `mock`, 2026-12-31): `viewMode: focus` in `--settings` leaves the person's messages, one line
  for the work of a turn and the answers. It needs the whole screen (`CLAUDE_CODE_NO_FLICKER=1`, a preview of the CLI); under
  `CLAUDE_CODE_DISABLE_ALTERNATE_SCREEN=1` it does nothing and says nothing. `/focus` is unknown under `--disable-slash-commands`, so the view
  changes with the next conversation. The CLI scrolls by the wheel events of SGR, and says "copied" though the sandbox and the page drop it.
- Whose turn it is in a terminal is told by hooks in `--settings` (2.1.345, `TestTheCLITalks`): `UserPromptSubmit`, with the message on its standard input, when the person
  sent one, `Stop` when the agent has answered, and `Notification` with `idle_prompt` after a minute of quiet. A turn broken off with Escape has no `Stop`.
- A conversation about a project (2.1.345, inside the sandbox, `mock`, 2026-12-26; held by `TestTheCLIUsesReelsTools` and
  `TestTheCLIAttachesAPastedImage` in `adapters/runtime/claude-code/`): with `--strict-mcp-config --mcp-config <state>/mcp.json`
  and `--tools Bash,Read,Glob,Grep` in a terminal, the CLI starts `reel mcp --socket <path>` without a question and calls its tools;
  no tool that writes files is offered. A path pasted as a bracketed paste is attached as an image, also when it has a space.
- `CLAUDE_CODE_SUBPROCESS_ENV_SCRUB=1` forces the permission mode back to `default`, so a headless write is refused.

**Codex CLI**
- Headless: `codex exec --json --ephemeral`.
- Without project instructions: `-c project_doc_max_bytes=0`; without the skill list:
  `-c skills.include_instructions=false`; without hooks: `--disable hooks`.
- Hooks, the project's and the user's, ran with `--dangerously-bypass-hook-trust` and did not run without
  it, although the project was trusted
  ([hooks-untrusted](../../../adapters/runtime/codex/testdata/hooks-untrusted.meta.json), `mock`).
- Permissions: `-s read-only` refuses the write, `-s workspace-write` and `-s danger-full-access` allow it
  ([write-allowed](../../../adapters/runtime/codex/testdata/write-allowed.meta.json),
  [danger-full-access](../../../adapters/runtime/codex/testdata/danger-full-access.meta.json), `mock`). Writes outside the
  workspace and network access per mode were not probed.
- Other provider: `-c model_provider=…` and `-c model_providers.<id>={…,wire_api="responses"}`.

**OpenCode**
- Headless: `opencode run --format json`.
- Switches, each recorded alone (`mock`):
  - `OPENCODE_DISABLE_PROJECT_CONFIG=1` drops the project's `AGENTS.md`, `.opencode` skills and plugin,
    not its `.claude` skills
    ([isolated-project-config](../../../adapters/runtime/opencode/testdata/isolated-project-config.meta.json)).
  - `OPENCODE_DISABLE_CLAUDE_CODE=1` and `OPENCODE_DISABLE_EXTERNAL_SKILLS=1` each drop `.claude` skills of
    project and user
    ([isolated-claude-code](../../../adapters/runtime/opencode/testdata/isolated-claude-code.meta.json),
    [isolated-external-skills](../../../adapters/runtime/opencode/testdata/isolated-external-skills.meta.json)); the first also
    drops `CLAUDE.md`
    ([claude-md-only-disabled](../../../adapters/runtime/opencode/testdata/claude-md-only-disabled.meta.json)).
  - `--pure` stops project and user plugins, nothing else
    ([isolated-pure](../../../adapters/runtime/opencode/testdata/isolated-pure.meta.json)).
- The first three switches and `--pure` together leave the user's `AGENTS.md` and own skills
  ([isolated](../../../adapters/runtime/opencode/testdata/isolated.meta.json)).
- `CLAUDE.md` is read only where there is no `AGENTS.md`, for the project and the user alike
  ([claude-md-only](../../../adapters/runtime/opencode/testdata/claude-md-only.meta.json),
  [not-isolated](../../../adapters/runtime/opencode/testdata/not-isolated.meta.json), `mock`).
- Permissions: `permission` in the config. `ask` is rejected by itself headless: the `tool_use` event
  names the tool and has `state.status: error` (`permission-ask`). `deny` takes the tool out of the
  request; the mock called it all the same, and the event is then tool `invalid` with
  `state.status: completed`, the refusal only in its input and output (`permission-denied`). Do not look
  for `status: error` alone.
- Other provider: a `provider` entry with `npm: @ai-sdk/openai-compatible` and `baseURL`, here given in
  `OPENCODE_CONFIG_CONTENT`.

## What an adapter must know

All `mock` unless said otherwise; the fixture names are under the CLI's `testdata`.

**Errors and exit codes**
- Claude ends a failed run with `result` whose `subtype` is `success`, with `is_error: true`, and
  exits 1 (`error-401`, `error-429`, `bare-no-key`). Read `is_error`, not `subtype`. `api_error_status`
  carries the HTTP status; with no credential it is `null` and `api_error: no_credential` says why
  (`bare-no-key`).
- Claude by default retries a 429 up to 10 times with growing delays, emitting `system/api_retry`; after
  40 s it was still retrying (`error-429-default`).
- Claude's `rate_limit_event` has in `rate_limit_info` the `status` of the whole and `resetsAt`, when the window it names is reset (`success`, real). The CLI's own
  description of the fields (2.1.358, not a recording) says that this status tells whether requests are refused, while `rejected` on one of `unifiedWindows`
  alone does not, and that there is no such event with an API key. Reel takes the reset only while that status is `rejected`.
- Codex retries 401 and 429 five times, emitting `error` events, then `turn.failed`; exit 1
  (`error-401`, `error-429`). An `error` item is also used for warnings in successful runs.
- OpenCode exits 0 on a 401 after one `error` event (`error-401`). On a 429 it sent more than 40 requests in 40 s
  and printed nothing at all (`error-429`): only a timeout of the adapter's own ends it.
- OpenCode exits 0 after an auto-rejected permission, the stream stopping at a `step_finish` with reason
  `tool-calls`, with the notice on stderr only (`permission-ask`).

**Cancel**
- Claude on SIGINT emits `result` with `subtype: error_during_execution` and usage, and exits **0**
  (`cancel-sigint`). On SIGTERM it exits 143 with no `result`, so no usage (`cancel-sigterm`).
- Codex exits 1 on SIGINT and 143 on SIGTERM; neither stream reports usage.
- OpenCode exits 130 on SIGINT and 143 on SIGTERM; neither stream reports usage.
- A surviving tool process (`child_survived`) has to be cleaned up by the adapter: kill the process tree,
  not only the CLI.

**Usage** (per call the mock sends 89 output tokens, 53 of them reasoning on the OpenAI protocols, and
4211 cached input tokens; its input is 1237 beside the cache on the Anthropic protocol and 5448 including
it on the OpenAI ones, as each protocol counts. It sends a cache-write count only on the Anthropic one)
- A CLI prints `0` for a figure the provider never sent: Codex fills `cache_write_input_tokens` with `0`
  itself, and OpenCode `tokens.cache.write` (`alt-provider`). An adapter treats such a `0` as
  unavailable, never as zero. It cannot tell it from a real zero, so meta records every `0` in usage and
  cost as `unavailable`; the stream stays as the CLI printed it.
- Claude and Codex show the other figures as the provider counted them, summed over the model calls of
  the run (Claude's `result`) or turn (Codex's `turn.completed`): neither moves cached or reasoning
  tokens in or out (`alt-provider`). So whether `input_tokens` contains the cached ones follows the
  provider's protocol.
- Claude, real subscription: `usage` in `assistant` events is not final; its `output_tokens` do not add up
  to the `result` total (`success`). Take the totals from `result`.
- OpenCode: `input` excludes cache reads and `output` excludes reasoning; figures are per step, so a run's
  total is the sum of its `step_finish` events, which is what meta holds (`aggregate: sum`, `alt-provider`).
- OpenCode reports `cost: 0` when the model has no configured price. That is unavailable, never zero.
- A failed run's zeros (Claude) are unavailable too (`error-401`, `error-429`, `bare-no-key`).

**Other**
- Codex emits no item for a command its sandbox refused: the model is told "operation not permitted", the
  stream shows only the next message and exit 0 (`permission-denied`).
- Claude's init event still lists built-in plugins when isolated.
- Claude's init reported `permissionMode: auto` in the `--bare` run on the real config home
  (`bare-no-key`) and `default` in the one on a fresh home (`bare-api-key`), with no permission flag in
  either. Pass `--permission-mode` explicitly.

**An MCP server for one headless step** (Claude Code 2.1.345, `mock`, 2026-12-24, inside the sandbox; held by
`adapters/runtime/claude-code/issue_darwin_test.go`)
- `--tools "" --strict-mcp-config --mcp-config <file> --permission-mode dontAsk --allowedTools mcp__<server>__<tool>` leaves the
  named tools alone callable. The server's other tools are still shown to the model; a call of one is refused by the CLI and
  never reaches the server.
- A server that fails or hangs has `status: failed` in `mcp_servers` of the init event, and the run goes on without it.
- With `CLAUDE_CODE_MCP_ALLOWLIST_ENV=1` the server gets a short environment and what `env` of its setting names; `${NAME}` is
  expanded there. It gets neither the CLI's token nor its descriptor.
- A process the server detached outlives the CLI, so the whole process tree has to be stopped.
- An answer over about 25,000 tokens does not reach the model (95,000 characters came whole, 101,000 did not). A text says instead
  `exceeds maximum allowed tokens`, or `[OUTPUT TRUNCATED` where there is a picture beside it.
- With `--json-schema` the answer is `structured_output` of `result`.

## Constraints

- Fixtures are never edited by hand: `adapters/runtime/testdata/tools/record.sh` rebuilds them, and
  `scripts/in-turn go test ./adapters/runtime/fixtures_test.go` checks them and this matrix.
- The sanitizer keeps keys and types; identifiers, paths, times (the provider's HTTP `date` header
  included), subscription state and init lists are replaced or cut. A time placeholder keeps its unit:
  Claude Code's `resetsAt` is in epoch **seconds** (`1000000000`), OpenCode's `timestamp` and
  `time.start`/`time.end` in **milliseconds** (`1000000000000`). One canned instruction Claude Code puts
  into a rejected tool result is removed.
- A new CLI version means recording again and revisiting this page.

## Re-recording

`adapters/runtime/testdata/tools/record.sh` records the cases on the mock; `REEL_REAL=1` adds the four
that use the person's own login (Claude `success`, `bare-no-key` and `error-model`, Codex `success`). Needs the three
CLIs and Go. Raw captures stay in a temporary directory; `record.sh sanitize <dir>` rebuilds the fixtures
from them.

## Not verified

- OpenRouter and Ollama, for any CLI: no key was entered and Ollama is not installed.
- OpenCode on a real provider: its login has expired and its free models refused; `success` is `mock`.
- What a real vendor service sends for 401 or 429, and how each CLI handles it.
- What Claude Code prints for a 403, a 5xx or a lost connection: the adapter takes an API error with no status for a
  lost connection.
- Isolation on a real subscription: requests are captured only on the mock, and `hook_fired` is
  unavailable for real runs. Claude's real `success` counts no skills or MCP servers in init, which is not
  what reached the model.
- Removing user instructions by a separate config home (`CODEX_HOME`, `XDG_CONFIG_HOME`) while keeping a
  subscription login.
- MCP servers over HTTP and with OAuth, plugins installed from a marketplace, organization-managed settings, auto-memory.
- Cancel while the model is streaming rather than during a tool call; process trees deeper than one level.
- Codex hooks run from recorded hook trust (only the bypass flag was tried).
- Resume, budgets and turn limits.

Seen while building the recorder, with no recording kept, so not to be relied on:
- Claude Code refused a bare `sleep N` tool call.
- OpenCode, finding a `.opencode` or config directory with plugins and no installed plugin package,
  appeared to install it from the network and printed nothing and sent no request for 40 s.
- OpenCode started with SIGINT ignored (as a background job of a non-interactive shell is) kept ignoring
  it, while Claude Code and Codex still stopped: start a CLI with the default disposition.
- OpenCode reported `input: -2974` when a provider's cached tokens exceeded its prompt tokens.
