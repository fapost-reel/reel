package claudecode

import (
	"fmt"
	"path"
	"path/filepath"
	"strings"
	"unicode"

	"golang.org/x/text/width"
)

// drawing is the shell command that prints the status line of a conversation from the file the CLI's
// input was just kept in, under the state directory: where the project stands, which the CLI does
// not know, and what it told. It is sh and awk alone, in the command itself: every Mac has them, and
// the agent cannot rewrite them as it could a script in the state directory.
//
// The path and the branch are names from the project: they are cleaned here and reach awk through its
// environment, which reads no escape in them. A width is counted here too, since awk counts bytes.
func drawing(state, project, branch, home string) string {
	if home != "" && (project == home || strings.HasPrefix(project, home+"/")) {
		project = "~" + project[len(home):]
	}
	folder, branch := shown(project), shown(branch)
	// A narrow window is given the last folder alone, where that is shorter.
	short := folder
	if last := "…/" + path.Base(folder); strings.Contains(folder, "/") && columns(last) < columns(folder) {
		short = last
	}
	var env strings.Builder
	for _, v := range []struct{ name, value string }{{"PATH", folder}, {"SHORT", short}, {"BRANCH", branch}} {
		fmt.Fprintf(&env, "REEL_LINE_%[1]s=%[2]s REEL_LINE_%[1]s_WIDTH=%[3]d ", v.name, quoted(v.value), columns(v.value))
	}
	// A line that cannot be drawn is none: the cost is kept by then, and the command has not failed.
	return fmt.Sprintf("{ %sLC_ALL=C awk %s < %s 2>/dev/null || :; }", env.String(), quoted(drawLine), quoted(filepath.Join(state, statusFile)))
}

// shown is a name as a terminal may be given it: text, with nothing that moves the cursor, changes the
// colours or the direction, or breaks the line.
func shown(name string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || unicode.In(r, unicode.Cf, unicode.Zl, unicode.Zp) {
			return -1
		}
		return r
	}, strings.ToValidUTF8(name, ""))
}

// columns is how many columns of a terminal a cleaned name takes.
func columns(name string) int {
	n := 0
	for _, r := range name {
		switch kind := width.LookupRune(r).Kind(); {
		case unicode.In(r, unicode.Mn, unicode.Me):
		case kind == width.EastAsianWide || kind == width.EastAsianFullwidth:
			n += 2
		default:
			n++
		}
	}
	return n
}

// drawLine is the awk program. It reads the input token by token and remembers under which keys it
// stands: a figure is named like others, and text of the project could be written like one. A string
// that does not end stops the reading, so that nothing inside it is taken. It runs in the C locale,
// where the awks agree on what a byte is.
const drawLine = `
function take(value, text) {
	if (depth == 1 && text && key[1] == "session_id") session = value
	if (depth != 2) return
	if (text) said[key[1] "." key[2]] = value
	else if (value ~ /^-?[0-9]+(\.[0-9]+)?([eE][-+]?[0-9]+)?$/) num[key[1] "." key[2]] = value + 0
}
# The CLI's words are no names of the project: printable ASCII alone, and not long.
function plain(value) {
	gsub(/\\(u[0-9a-fA-F][0-9a-fA-F][0-9a-fA-F][0-9a-fA-F]|.)/, "", value)
	gsub(/[^ -~]/, "", value)
	return substr(value, 1, 40)
}
function paint(code, text) { return "\033[" code "m" text "\033[0m" }
function count(tokens) {
	if (tokens < 1000) return sprintf("%d", tokens)
	if (tokens < 999500) return sprintf("%dk", int(tokens / 1000 + 0.5))
	return sprintf("%.1fM", tokens / 1000000)
}
# add puts a part of so many columns on the line that is being built.
function add(part, columns) {
	if (part == "") return
	if (line != "") { line = line " " paint(2, "|") " "; wide += 3 }
	line = line part
	wide += columns
}
{ input = input $0 " " }
END {
	while (input != "") {
		if (match(input, /^[ \t\r]+/)) { input = substr(input, RLENGTH + 1); continue }
		c = substr(input, 1, 1)
		if (c == "\"") {
			if (!match(input, /^"([^"\\]|\\.)*"/)) break
			word = substr(input, 2, RLENGTH - 2)
			input = substr(input, RLENGTH + 1)
			if (match(input, /^[ \t\r]*:/)) { key[depth] = word; input = substr(input, RLENGTH + 1) }
			else take(word, 1)
		} else if (c == "{" || c == "[") {
			key[++depth] = ""
			input = substr(input, 2)
		} else if (c == "}" || c == "]") {
			depth--
			input = substr(input, 2)
		} else if (match(input, /^[-+.0-9a-zA-Z]+/)) {
			take(substr(input, 1, RLENGTH), 0)
			input = substr(input, RLENGTH + 1)
		} else input = substr(input, 2)
	}

	room = ENVIRON["COLUMNS"] + 0
	# Four columns are the CLI's own margin. A CLI that says no width cuts nothing.
	room = room > 0 ? room - 4 : 100000
	folder = ENVIRON["REEL_LINE_PATH"]
	branch = ENVIRON["REEL_LINE_BRANCH"]

	tokens = "context_window.total_input_tokens"
	size = "context_window.context_window_size"
	# The share is counted from the two figures that are shown: the CLI's own is of another size.
	if ((tokens in num) && (size in num) && num[tokens] >= 0 && num[size] > 0) {
		share = int(num[tokens] * 100 / num[size] + 0.5)
		colour = share >= 90 ? 91 : share >= 70 ? 93 : 92
		bar = "["
		for (i = 1; i <= 10; i++) bar = bar (i <= int(share / 10) ? "█" : "░")
		figures = count(num[tokens]) "/" count(num[size])
		percent = "(" share "%)"
		context = paint(2, "Context:") " " paint(colour, bar "]") " " figures " " paint(colour, percent)
		contextWide = 8 + 1 + 12 + 1 + length(figures) + 1 + length(percent)
		noBar = paint(2, "Context:") " " figures " " paint(colour, percent)
		noBarWide = 8 + 1 + length(figures) + 1 + length(percent)
	}
	session = substr(plain(session), 1, 8)
	if (session != "") { id = paint(2, "ID:") " " session; idWide = 4 + length(session) }

	# The first of these that fits: all, without the id, the last folder alone, and no bar.
	for (i = 1; i <= 4; i++) {
		line = ""; wide = 0
		name = i < 3 ? "PATH" : "SHORT"
		if (ENVIRON["REEL_LINE_" name] != "") add(paint(96, ENVIRON["REEL_LINE_" name]), ENVIRON["REEL_LINE_" name "_WIDTH"] + 0)
		if (i < 4) add(context, contextWide)
		else add(noBar, noBarWide)
		if (i == 1) add(id, idWide)
		if (wide <= room) break
	}
	if (line != "") print line

	model = plain(said["model.display_name"])
	effort = plain(said["effort.level"])
	cost = "cost.total_cost_usd"
	# All, or without the thinking; the CLI cuts the end of what is still too long.
	for (i = 1; i <= 2; i++) {
		line = ""; wide = 0
		if (model != "") add(paint("38;5;212", model), length(model))
		if (i == 1 && effort != "") add(paint(2, "Thinking:") " " paint(94, effort), 10 + length(effort))
		if ((cost in num) && num[cost] >= 0) {
			money = sprintf("$%.2f", num[cost])
			add(paint(2, "Cost:") " " paint(97, money), 6 + length(money))
		}
		if (branch != "") add(paint(92, "⎇ " branch), 2 + ENVIRON["REEL_LINE_BRANCH_WIDTH"])
		if (wide <= room) break
	}
	if (line != "") print line
}
`
