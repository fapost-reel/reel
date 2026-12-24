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
type row struct {
	role, field, value string
	line               int
}

const selection = "{selection}"

var roleName = regexp.MustCompile(`^[a-z0-9_-]+$`)

// rows are the lines of the table as written, whether they can be used or not.
func (p profile) rows() (out []row) {
	for i, line := range strings.Split(p.text, "\n") {
		if m := tableLine.FindStringSubmatch(strings.TrimSuffix(line, "\r")); m != nil {
			value, _, _ := strings.Cut(m[3], "#")
			out = append(out, row{m[1], m[2], strings.TrimSpace(value), i + 1})
		}
	}
	return out
}

var tableLine = regexp.MustCompile(`^checks\.([a-z0-9_-]+)\.([a-z]+):(.*)`)

// table is the check table, or the first bad line of it as "<line>: <reason>". bases are the roles of
// a layer's bases it may write beside its own, chain names them in the refusal of any other.
func (p profile) table(bases []string, chain string) (rows []row, bad string) {
	listed, seen := p.list("checks"), map[string]bool{}
	dropped, touched := map[string]bool{}, map[string]bool{}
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
		case !slices.Contains(listed, role) && !slices.Contains(bases, role) && chain != "":
			return refuse("role '%s' is in no checks: of %s", role, chain)
		case !slices.Contains(listed, role) && !slices.Contains(bases, role):
			return refuse("role '%s' is not listed in checks:", role)
		case field == "drop" && !slices.Contains(bases, role):
			return refuse("field 'drop' removes the check of a base; role '%s' is not one of a base's", role)
		case seen[role+"."+field]:
			return refuse("checks.%s.%s is set twice", role, field)
		case dropped[role], field == "drop" && value == "true" && touched[role]:
			return refuse("checks.%s.drop cannot be combined with another field of %s", role, role)
		case field == "drop" && value != "true":
			return refuse("drop must be exactly true")
		case field == "drop":
			seen[role+".drop"], dropped[role] = true, true
			rows = append(rows, row{role, field, value, i + 1})
			continue
		case strings.ContainsAny(value, "\"'$`\\"):
			return refuse("a value cannot contain quotes, $, backtick or backslash")
		case value == "":
			return refuse("empty value; write [] for no words")
		case value == "[]" && field == "command":
			return refuse("command cannot be []")
		case value != "[]" && strings.HasPrefix(value, "[") && strings.HasSuffix(value, "]"):
			return refuse("inline lists are not supported; write plain words separated by blanks")
		}
		seen[role+"."+field], touched[role] = true, true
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
		rows = append(rows, row{role, field, value, i + 1})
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
		if r.field != "listed" {
			fmt.Fprintf(&out, "%s\t%s\t%s\n", r.role, r.field, r.value)
		}
	}
	return []byte(out.String())
}

const carry = "carry your edits onto the stock profile's new profile.yaml"

// command is the command line of a check role: its command, or standard, and the arguments of the
// full set, or those of a narrowed run with the selection where {selection} stands. why says that
// the table cannot give one.
func command(rows []row, role string, standard, selected []string) (args []string, why string) {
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
	args = slices.Clone(standard)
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
