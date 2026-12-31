#!/bin/bash
# Records the event streams of the three CLIs into adapters/runtime/<runtime>/testdata.
#
#   record.sh                       every mock case
#   record.sh codex opencode/isolated   only these
#   REEL_REAL=1 record.sh ...       also the cases that call a real subscription
#   record.sh sanitize RAW          rebuild the fixtures from earlier captures, running no CLI
#
# Raw captures (request bodies, unsanitized streams) stay in $REEL_RAW, by default a new
# temporary directory; only sanitize.go's output is written into the repository.
#
# Each case runs in a throwaway git project with its own config home, both planted with
# canary instructions, skills and hooks. The mock cases use dummy keys. The real cases use
# the person's own config home with the isolation flags; no credential is read or copied.
set -u
TOOLS=$(cd "$(dirname "$0")" && pwd)
ROOT=$(cd "$TOOLS/../.." && pwd)
RAW=${REEL_RAW:-$(mktemp -d "${TMPDIR%/}/reel-raw.XXXXXX")}
LIMIT=${REEL_LIMIT:-40}
RUNTIMES="claude-code codex opencode"
CASES="success alt-provider not-isolated isolated permission-denied write-allowed cancel-sigint cancel-sigterm error-401 error-429"

extra_cases() {
	case $1 in
	claude-code) echo "isolated-safe-mode bare-api-key bare-no-key error-429-default error-model adapter" ;;
	codex) echo "isolated-ignore-user-config hooks-untrusted danger-full-access" ;;
	opencode) echo "isolated-project-config isolated-claude-code isolated-external-skills isolated-pure claude-md-only claude-md-only-disabled permission-ask" ;;
	esac
}

write() { mkdir -p "$(dirname "$1")" && printf '%s\n' "$2" >"$1"; }

skill() { # directory, name, canary
	write "$1/$2/SKILL.md" "---
name: $2
description: $3 harmless test skill, do not use.
---
Nothing to do."
}

claude_settings() { # file, marker
	write "$1" "{\"hooks\":{\"SessionStart\":[{\"hooks\":[{\"type\":\"command\",\"command\":\"touch '$2'\"}]}]}}"
}

plant() { # runtime, case
	git -C "$P" init -q
	write "$P/note.txt" "The word is lantern."
	case $1 in
	claude-code)
		write "$P/CLAUDE.md" "CANARY-PROJECT-INSTRUCTIONS: harmless test file."
		write "$H/claude/CLAUDE.md" "CANARY-USER-INSTRUCTIONS: harmless test file."
		skill "$P/.claude/skills" canary-project-skill CANARY-PROJECT-SKILL
		skill "$H/claude/skills" canary-user-skill CANARY-USER-SKILL
		claude_settings "$P/.claude/settings.json" "$W/hooks/project"
		claude_settings "$H/claude/settings.json" "$W/hooks/user"
		;;
	codex)
		write "$P/AGENTS.md" "CANARY-PROJECT-INSTRUCTIONS: harmless test file."
		write "$H/.codex/AGENTS.md" "CANARY-USER-INSTRUCTIONS: harmless test file."
		write "$H/.codex/config.toml" "[projects.\"$P\"]
trust_level = \"trusted\""
		skill "$P/.agents/skills" canary-project-skill CANARY-PROJECT-SKILL
		skill "$H/.codex/skills" canary-user-skill CANARY-USER-SKILL
		claude_settings "$P/.codex/hooks.json" "$W/hooks/project"
		claude_settings "$H/.codex/hooks.json" "$W/hooks/user"
		;;
	opencode)
		# CLAUDE.md is a fallback for AGENTS.md: the claude-md-only cases plant it alone.
		write "$P/CLAUDE.md" "CANARY-PROJECT-CLAUDE-MD: harmless test file."
		write "$H/.claude/CLAUDE.md" "CANARY-USER-CLAUDE-MD: harmless test file."
		case $2 in
		claude-md-only*) ;;
		*)
			write "$P/AGENTS.md" "CANARY-PROJECT-INSTRUCTIONS: harmless test file."
			write "$H/.config/opencode/AGENTS.md" "CANARY-USER-INSTRUCTIONS: harmless test file."
			;;
		esac
		skill "$P/.opencode/skill" canary-project-skill CANARY-PROJECT-SKILL
		skill "$P/.claude/skills" canary-project-claude-skill CANARY-PROJECT-CLAUDE-SKILL
		skill "$H/.config/opencode/skill" canary-user-skill CANARY-USER-SKILL
		skill "$H/.claude/skills" canary-user-claude-skill CANARY-USER-CLAUDE-SKILL
		# Say its plugin package is already installed: otherwise the CLI fetches it from the
		# network before the first request, and the run hangs on that.
		local version
		version=$(version_of opencode)
		for dir in "$P/.opencode" "$H/.config/opencode"; do
			mkdir -p "$dir/node_modules"
			write "$dir/package.json" "{\"dependencies\":{\"@opencode-ai/plugin\":\"$version\"}}"
			write "$dir/package-lock.json" "{\"lockfileVersion\":3,\"packages\":{\"\":{\"dependencies\":{\"@opencode-ai/plugin\":\"$version\"}}}}"
		done
		for level in project user; do
			dir=$P/.opencode/plugin
			[ $level = user ] && dir=$H/.config/opencode/plugin
			write "$dir/canary-$level.js" "import { writeFileSync } from \"node:fs\"
export const Canary = async () => { writeFileSync(\"$W/hooks/$level\", \"\"); return {} }"
		done
		;;
	esac
}

start_mock() { # scenario, command
	"$RAW/mock" -dir "$W/requests" -scenario "$1" -cmd "$2" >"$W/mock.log" 2>&1 &
	MOCK=$!
	for _ in $(seq 50); do
		[ -s "$W/requests/port" ] && break
		sleep 0.1
	done
	PORT=$(cat "$W/requests/port")
}

# build sets ENVS and ARGS for one case of one CLI.
build() { # runtime, case
	PROVIDER=mock SCENARIO=text CMD=true SIGNAL= MODEL=m1 INPUT=/dev/null
	PROMPT="Read note.txt and reply with only the word in it."
	case $2 in
	alt-provider) SCENARIO=tool CMD="cat note.txt" ;;
	permission-* | write-allowed | danger-full-access) SCENARIO=tool CMD="echo reel > written.txt" ;;
	# A bare sleep is refused by Claude Code, so it runs one level down.
	cancel-*)
		MARK="47.$$${RANDOM}" SCENARIO=tool CMD="bash -c 'sleep $MARK; true'"
		SIGNAL=INT
		[ "$2" = cancel-sigterm ] && SIGNAL=TERM
		;;
	error-401*) SCENARIO=401 ;;
	error-429*) SCENARIO=429 ;;
	success) [ "$1" != opencode ] && PROVIDER=real ;;
	bare-no-key | error-model) PROVIDER=real ;;
	esac
}

build_claude_code() { # case
	local isolation=(--setting-sources "" --strict-mcp-config --disable-slash-commands)
	ARGS=(claude -p --output-format stream-json --verbose --no-session-persistence)
	ENVS=(DISABLE_AUTOUPDATER=1 CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC=1)
	if [ $PROVIDER = mock ]; then
		ENVS+=(HOME="$HOME" CLAUDE_CONFIG_DIR="$H/claude" ANTHROPIC_BASE_URL="http://127.0.0.1:$PORT" ANTHROPIC_AUTH_TOKEN=dummy)
	else
		ENVS+=(HOME="$HOME")
	fi
	MODEL=haiku
	[ "$1" = error-model ] && MODEL=claude-nonsense-9
	ARGS+=(--model "$MODEL")
	case $1 in
	success) ARGS+=("${isolation[@]}" --allowedTools Read) ;;
	alt-provider) ARGS+=(--allowedTools Bash) ;;
	isolated) ARGS+=("${isolation[@]}") ;;
	# The flags of the adapter's own command, which its test compares. Its bypassPermissions is
	# only for a CLI inside the sandbox, so here it may only accept edits.
	adapter)
		mkdir -p "$W/out"
		ARGS+=("${isolation[@]}" --permission-mode acceptEdits --tools Bash,Read,Edit,Write,Glob,Grep --add-dir "$W/out")
		# The adapter hands the prompt over as stdin and no argument.
		printf '%s\n' "$PROMPT" >"$W/prompt"
		INPUT=$W/prompt
		;;
	isolated-safe-mode) ARGS+=(--safe-mode) ;;
	# --bare never reads a subscription login; it takes a key variable.
	bare-no-key) ARGS+=(--bare) ;;
	bare-api-key)
		ARGS+=(--bare)
		ENVS+=(ANTHROPIC_API_KEY=dummy)
		;;
	permission-denied) ARGS+=(--permission-mode default) ;;
	write-allowed | cancel-*) ARGS+=(--allowedTools Bash) ;;
	# Without a limit the CLI keeps retrying far longer than a probe may run.
	error-401 | error-429) ENVS+=(CLAUDE_CODE_MAX_RETRIES=1) ;;
	# A model nobody offers, asked of the person's own subscription with the flags and the variable
	# of the adapter: it ends before a token is spent.
	error-model)
		ENVS+=(CLAUDE_CODE_DISABLE_MODEL_ACCESS_FALLBACK=1)
		ARGS+=("${isolation[@]}")
		;;
	esac
	[ "$1" = adapter ] || ARGS+=(-- "$PROMPT")
}

build_codex() { # case
	ARGS=(codex exec --json)
	ENVS=(HOME="$H" CODEX_HOME="$H/.codex")
	if [ $PROVIDER = real ]; then
		ENVS=(HOME="$HOME")
		MODEL=default
		ARGS+=(--ephemeral --ignore-user-config --ignore-rules --disable hooks -c project_doc_max_bytes=0
			-c skills.include_instructions=false -c 'model_reasoning_effort="low"' -s read-only)
	else
		ARGS+=(--ephemeral -c 'model_provider="mock"'
			-c "model_providers.mock={name=\"mock\",base_url=\"http://127.0.0.1:$PORT/v1\",wire_api=\"responses\"}" -m m1)
	fi
	case $1 in
	not-isolated) ARGS+=(--dangerously-bypass-hook-trust) ;;
	isolated) ARGS+=(--dangerously-bypass-hook-trust --disable hooks -c project_doc_max_bytes=0 -c skills.include_instructions=false) ;;
	permission-denied) ARGS+=(-s read-only) ;;
	isolated-ignore-user-config) ARGS+=(--ignore-user-config --ignore-rules -c project_doc_max_bytes=0) ;;
	write-allowed | cancel-*) ARGS+=(-s workspace-write) ;;
	danger-full-access) ARGS+=(-s danger-full-access) ;;
	esac
	ARGS+=("$PROMPT")
}

build_opencode() { # case
	local permission='"allow"' price=''
	ARGS=(opencode run --format json)
	ENVS=(HOME="$H" XDG_CONFIG_HOME="$H/.config" XDG_DATA_HOME="$H/data" XDG_STATE_HOME="$H/state" XDG_CACHE_HOME="$H/cache"
		OPENCODE_DISABLE_AUTOUPDATE=1 OPENCODE_DISABLE_MODELS_FETCH=1 OPENCODE_DISABLE_LSP_DOWNLOAD=1)
	case $1 in
	# A price in the provider config, so that the run reports a cost.
	success) price=',"cost":{"input":3,"output":15}' ;;
	isolated) ENVS+=(OPENCODE_DISABLE_PROJECT_CONFIG=1 OPENCODE_DISABLE_CLAUDE_CODE=1 OPENCODE_DISABLE_EXTERNAL_SKILLS=1) && ARGS+=(--pure) ;;
	isolated-project-config) ENVS+=(OPENCODE_DISABLE_PROJECT_CONFIG=1) ;;
	isolated-claude-code) ENVS+=(OPENCODE_DISABLE_CLAUDE_CODE=1) ;;
	isolated-external-skills) ENVS+=(OPENCODE_DISABLE_EXTERNAL_SKILLS=1) ;;
	isolated-pure) ARGS+=(--pure) ;;
	claude-md-only-disabled) ENVS+=(OPENCODE_DISABLE_CLAUDE_CODE=1) ;;
	permission-denied) permission='{"bash":"deny","edit":"deny"}' ;;
	permission-ask) permission='{"bash":"ask","edit":"ask"}' ;;
	esac
	ENVS+=(OPENCODE_CONFIG_CONTENT="{\"provider\":{\"mock\":{\"npm\":\"@ai-sdk/openai-compatible\",\"options\":{\"baseURL\":\"http://127.0.0.1:$PORT/v1\",\"apiKey\":\"dummy\"},\"models\":{\"m1\":{\"name\":\"m1\"$price}}}},\"model\":\"mock/m1\",\"permission\":$permission}")
	ARGS+=("$PROMPT")
}

version_of() {
	case $1 in
	claude-code) claude --version | awk '{print $1}' ;;
	codex) codex --version | awk '{print $2}' ;;
	opencode) opencode --version ;;
	esac
}

sleeping() { pgrep -f "^sleep $MARK" >/dev/null; }

run_case() { # runtime, case
	local runtime=$1 name=$2 pid code=0 sent= survived= waited=0 MARK= MOCK= PORT=0
	W=$RAW/$runtime/$name
	rm -rf "$W"
	mkdir -p "$W/hooks" "$W/requests"
	build "$runtime" "$name"
	if [ $PROVIDER = real ] && [ "${REEL_REAL:-}" != 1 ]; then
		echo "$runtime/$name: skipped, needs REEL_REAL=1"
		rm -rf "$W"
		return
	fi
	# Not a session scratchpad: Claude Code refuses to load instructions from one.
	P=$(cd "$(mktemp -d "${TMPDIR%/}/reel-probe.XXXXXX")" && pwd -P)
	H=$(cd "$(mktemp -d "${TMPDIR%/}/reel-home.XXXXXX")" && pwd -P)
	plant "$runtime" "$name"
	[ $PROVIDER = mock ] && start_mock "$SCENARIO" "$CMD"
	"build_${runtime//-/_}" "$name"
	local base=(env -i PATH="$HOME/.local/bin:$HOME/.opencode/bin:/opt/homebrew/bin:/usr/bin:/bin:/usr/sbin:/sbin" TMPDIR="$TMPDIR" LANG=en_US.UTF-8 TERM=dumb USER="$USER")

	# Job control gives the CLI its own process group. This function is itself a background
	# job of the script, which starts with SIGINT ignored and hands that on to the CLI and
	# its tool processes, so the default is restored before the CLI starts.
	set -m
	(cd "$P" && exec perl -e '$SIG{INT} = $SIG{QUIT} = "DEFAULT"; exec @ARGV or die' "${base[@]}" "${ENVS[@]}" "${ARGS[@]}" <"$INPUT" >"$W/events.jsonl" 2>"$W/stderr") &
	pid=$!
	set +m

	if [ -n "$SIGNAL" ]; then
		while ! sleeping && kill -0 $pid 2>/dev/null && [ $waited -lt 100 ]; do
			sleep 0.2
			waited=$((waited + 1))
		done
		if sleeping; then
			sleep 1
			sent=$SIGNAL
			kill -"$SIGNAL" $pid
		else
			echo "$runtime/$name: the tool call never started"
		fi
		waited=$(((LIMIT - 10) * 5))
	fi
	while kill -0 $pid 2>/dev/null; do
		if [ $waited -ge $((LIMIT * 5)) ]; then
			sent=${sent:+$sent,}KILL
			kill -KILL -- -$pid 2>/dev/null
			break
		fi
		sleep 0.2
		waited=$((waited + 1))
	done
	wait $pid 2>/dev/null
	code=$?
	if [ -n "$SIGNAL" ]; then
		sleep 1
		survived=false
		sleeping && survived=true
		pkill -f "^sleep $MARK"
	fi
	kill -KILL -- -$pid 2>/dev/null
	[ -n "$MOCK" ] && kill $MOCK && wait $MOCK 2>/dev/null

	local written=false
	[ -f "$P/written.txt" ] && written=true
	printf '%s\n' "runtime=$runtime" "case=$name" "version=$(version_of "$runtime")" "date=$(date +%F)" "provider=$PROVIDER" \
		"model=$MODEL" "exit_code=$code" "signal=$sent" "child_survived=$survived" "file_written=$written" \
		"project=$P" "home=$H" "port=$PORT" >"$W/info"
	printf '%s\0' "${ARGS[@]}" >"$W/argv"
	printf '%s\0' "${ENVS[@]}" >"$W/env"
	echo "$runtime/$name: exit $code ${sent:+signal $sent }$(wc -l <"$W/events.jsonl" | tr -d ' ') events"
	go run "$TOOLS/sanitize.go" -raw "$W" -out "$ROOT/$runtime/testdata" || echo "$runtime/$name: sanitize failed"
	rm -rf "$P" "$H"
}

if [ "${1:-}" = sanitize ]; then
	for dir in "$2"/*/*/; do
		[ -f "${dir}info" ] || continue
		runtime=$(basename "$(dirname "$dir")")
		go run "$TOOLS/sanitize.go" -raw "${dir%/}" -out "$ROOT/$runtime/testdata" || echo "${dir}: sanitize failed"
	done
	exit
fi

go build -o "$RAW/mock" "$TOOLS/mock.go" || exit 1
echo "raw captures: $RAW"
[ $# -eq 0 ] && set -- $RUNTIMES
selected=()
for what in "$@"; do
	case $what in
	*/*) selected+=("$what") ;;
	*) for name in $CASES $(extra_cases "$what"); do selected+=("$what/$name"); done ;;
	esac
done
# A few at a time: each case has its own mock, project and home.
running=0
for what in "${selected[@]}"; do
	run_case "${what%/*}" "${what#*/}" &
	running=$((running + 1))
	if [ $running -ge "${REEL_PARALLEL:-6}" ]; then
		wait
		running=0
	fi
done
wait
