package verify

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
)

// profile is what a profile.yaml says, read by lines as Jig reads it: the first line of a key wins.
type profile struct{ text string }

func (p profile) get(key string) string {
	for line := range strings.SplitSeq(p.text, "\n") {
		if value, ok := strings.CutPrefix(line, key+":"); ok {
			value, _, _ = strings.Cut(value, "#")
			return strings.TrimSpace(value)
		}
	}
	return ""
}

// list is the items of an inline list; a scalar and an absent key have none.
func (p profile) list(key string) (out []string) {
	value, open := strings.CutPrefix(p.get(key), "[")
	value, closed := strings.CutSuffix(value, "]")
	if !open || !closed {
		return nil
	}
	for item := range strings.SplitSeq(value, ",") {
		item = strings.TrimSpace(item)
		if len(item) >= 2 && item[0] == '"' && item[len(item)-1] == '"' {
			item = item[1 : len(item)-1]
		}
		if item != "" {
			out = append(out, item)
		}
	}
	return out
}

// row is one line of a check table, checks.<role>.<field>.
type row struct{ role, field, value string }

const selection = "{selection}"

var roleName = regexp.MustCompile(`^[a-z0-9_-]+$`)

// table is the check table, or the first bad line of it as "<line>: <reason>". It is Jig's for a
// profile that extends nothing: one that does is not run.
func (p profile) table() (rows []row, bad string) {
	listed, seen := p.list("checks"), map[string]bool{}
	for i, line := range strings.Split(p.text, "\n") {
		line = strings.TrimSuffix(line, "\r")
		refuse := func(format string, args ...any) ([]row, string) {
			return nil, fmt.Sprintf("%d: %s", i+1, fmt.Sprintf(format, args...))
		}
		if strings.HasPrefix(strings.TrimSpace(line), "checks.") && !strings.HasPrefix(line, "checks.") {
			return refuse("an indented checks.* key is invisible to the reader; write it at column 0")
		}
		rest, ok := strings.CutPrefix(line, "checks.")
		if !ok {
			continue
		}
		key, value, colon := strings.Cut(rest, ":")
		role, field, dotted := strings.Cut(key, ".")
		value, _, _ = strings.Cut(value, "#")
		value = strings.TrimSpace(value)
		switch {
		case !colon:
			return refuse("no ':' after the key")
		case !dotted:
			return refuse("the key must be checks.<role>.<field>")
		case !roleName.MatchString(role):
			return refuse("role '%s' must be lowercase letters, digits, '_' and '-'", role)
		case !slices.Contains([]string{"command", "full", "narrowed", "drop"}, field):
			return refuse("unknown field '%s' (command, full, narrowed)", field)
		case !slices.Contains(listed, role):
			return refuse("role '%s' is not listed in checks:", role)
		case field == "drop":
			return refuse("field 'drop' removes the check of a base; role '%s' is not one of a base's", role)
		case seen[role+"."+field]:
			return refuse("checks.%s.%s is set twice", role, field)
		case strings.ContainsAny(value, "\"'$`\\"):
			return refuse("a value cannot contain quotes, $, backtick or backslash")
		case value == "":
			return refuse("empty value; write [] for no words")
		case value == "[]" && field == "command":
			return refuse("command cannot be []")
		case value != "[]" && strings.HasPrefix(value, "[") && strings.HasSuffix(value, "]"):
			return refuse("inline lists are not supported; write plain words separated by blanks")
		}
		seen[role+"."+field] = true
		if n := strings.Count(value, selection); field == "narrowed" {
			switch {
			case n < 1:
				return refuse("narrowed needs exactly one %s, found none", selection)
			case n > 1:
				return refuse("narrowed has more than one %s", selection)
			case !slices.Contains(strings.Fields(value), selection):
				return refuse("%s must be a whole word, not part of one", selection)
			}
		} else if n != 0 {
			return refuse("%s is only for narrowed, not %s", selection, field)
		}
		rows = append(rows, row{role, field, value})
	}
	return rows, ""
}

// handed is the table as a script reads it, JIG_VERIFY_CHECKS.
func (p profile) handed(rows []row) []byte {
	var out strings.Builder
	for _, role := range p.list("checks") {
		fmt.Fprintf(&out, "%s\tlisted\t\n", role)
	}
	for _, r := range rows {
		fmt.Fprintf(&out, "%s\t%s\t%s\n", r.role, r.field, r.value)
	}
	return []byte(out.String())
}

const carry = "carry your edits onto the stock profile's new profile.yaml"

// command is the command line of a check role: its command, or standard, and the arguments of the
// full set, or those of a narrowed run with the selection where {selection} stands. why says that
// the table cannot give one.
func command(rows []row, role, standard string, selected []string) (args []string, why string) {
	field := map[string]string{}
	for _, r := range rows {
		if r.role == role {
			field[r.field] = r.value
		}
	}
	mode := "full"
	if selected != nil {
		mode = "narrowed"
	}
	switch {
	case len(field) == 0:
		return nil, fmt.Sprintf("profile.yaml names no check '%s'; %s", role, carry)
	case selected != nil && field["narrowed"] == "":
		return nil, fmt.Sprintf("profile.yaml has no checks.%s.narrowed; %s", role, carry)
	}
	args = []string{standard}
	if c := field["command"]; c != "" {
		args = strings.Fields(c)
	}
	if words := field[mode]; words != "[]" {
		for _, word := range strings.Fields(words) {
			if word == selection {
				args = append(args, selected...)
			} else {
				args = append(args, word)
			}
		}
	}
	return args, ""
}
