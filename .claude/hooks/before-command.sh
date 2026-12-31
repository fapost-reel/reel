#!/bin/bash
# The PreToolUse hook of Claude Code on Bash. Exit 2 refuses the command and shows the agent why:
# a bare `go test`, which takes no turn, and `jig task ship` of code that needs tests of a Mac on which
# `make mac` did not pass; where only tests changed since a pass, until `scripts/mac-passed tests` passed on them.
# Whatever goes wrong here lets the command through, but a ship whose code cannot be judged.
input=$(cat) || exit 0

# The command as the JSON writes it, without what it quotes: a message or a search may name anything.
line=$(printf '%s' "$input" | grep -oE '"command"[[:space:]]*:[[:space:]]*"([^"\\]|\\.)*"' |
	sed -E -e 's/^"command"[[:space:]]*:[[:space:]]*"//' -e 's/"$//' -e 's/\\"([^\\]|\\[^"])*\\"//g' -e "s/'[^']*'//g")

# A command starts the line, follows ; & | ( a new line or a word of the shell, after any VAR=value.
start='(^|[;&|(]|\\n)[[:space:]]*((then|do|else|time|if|while|!|env|bash|sh|[A-Za-z_][A-Za-z0-9_]*=[^[:space:]]*)[[:space:]]+)*'
starts() { printf '%s' "$2" | grep -qE "$start$1([^A-Za-z0-9_-]|\$)"; }

go_test=0 ship=0
# Not after <<: a text that is written to a file may name anything. A ship is looked for there too.
starts '([^[:space:]]*/)?go[[:space:]]+test' "${line%%<<*}" && go_test=1
starts '([^[:space:]]*/)?jig[[:space:]]+task[[:space:]]+ship' "$line" && ship=1
[ "$go_test$ship" = 00 ] && exit 0

# The checkout the command runs in: the one of its folder, or the project's where that is none.
project=${CLAUDE_PROJECT_DIR:-$(cd "$(dirname "$0")/../.." && pwd)}
cwd=$(printf '%s' "$input" | grep -oE '"cwd"[[:space:]]*:[[:space:]]*"[^"\\]*"' | head -1 | sed -E -e 's/^"cwd"[[:space:]]*:[[:space:]]*"//' -e 's/"$//')
# `cd <folder> &&` at the start of the command: it runs there.
moved=$(printf '%s' "$line" | sed -nE 's/^[[:space:]]*cd[[:space:]]+(\/[^[:space:];&|]+)[[:space:]]*(&&|;).*/\1/p')
cwd=${moved:-$cwd}
common() { (cd "$1" 2>/dev/null && d=$(git rev-parse --git-common-dir 2>/dev/null) && cd "$d" && pwd -P); }
tree=$project
if [ -n "$cwd" ] && there=$(common "$cwd"); then
	# Another repository is none of this project's business.
	[ "$there" = "$(common "$project")" ] || exit 0
	tree=$(git -C "$cwd" rev-parse --show-toplevel 2>/dev/null) || exit 0
fi

if [ "$go_test" = 1 ] && [ -x "$tree/scripts/in-turn" ]; then
	echo "Run tests through scripts/in-turn: scripts/in-turn go test ./<package>/ -run '<Test>'. It leaves room for the person at this Mac." >&2
	exit 2
fi
if [ "$ship" = 1 ] && [ -x "$tree/scripts/mac-passed" ]; then
	said=$(cd "$tree" && scripts/mac-passed check 2>&1) || { echo "not shipped: $said" >&2; exit 2; }
fi
exit 0
