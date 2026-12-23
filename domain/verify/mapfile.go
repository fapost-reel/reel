package verify

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
)

// A project's map, .ai/verify/<profile>.map, is read as Jig reads it: a line is a glob and its
// decision, "-", "ALL" or filters, and a # starts a comment.

// mapLines gives the words of every line of a map, under its number from 1.
func mapLines(text string) (out [][]string) {
	for line := range strings.SplitSeq(text, "\n") {
		line, _, _ = strings.Cut(strings.ReplaceAll(line, "\r", ""), "#")
		out = append(out, strings.FieldsFunc(line, func(r rune) bool { return r == ' ' || r == '\t' }))
	}
	return out
}

// checkMap is the first bad line of a map, "" when every line is usable.
func checkMap(text string) string {
	for i, words := range mapLines(text) {
		switch {
		case len(words) == 0:
		case len(words) == 1:
			return fmt.Sprintf("%d: no decision for %s", i+1, words[0])
		case len(words) > 2 && (slices.Contains(words[1:], "-") || slices.Contains(words[1:], "ALL")):
			return fmt.Sprintf("%d: '-' and 'ALL' stand alone: %s", i+1, strings.Join(words[1:], " "))
		}
	}
	return ""
}

type decision struct{ path, words string }

// decide gives each path the words of the first line of the map whose glob matches it, "?" without one.
func decide(text string, paths []string) (out []decision) {
	rules := slices.DeleteFunc(mapLines(text), func(words []string) bool { return len(words) == 0 })
	for _, path := range paths {
		if path == "" {
			continue
		}
		words := "?"
		for _, rule := range rules {
			if fnmatch(strings.ReplaceAll(rule[0], "**", "*"), path) {
				words = strings.Join(rule[1:], " ")
				break
			}
		}
		out = append(out, decision{path, words})
	}
	return out
}

// bracket is a class of a pattern, closed; its first character may be a ].
var bracket = regexp.MustCompile(`^\[([!^]?)(\]?(?:\[:[a-z]+:\]|\\.|[^\]\\])*)\]`)

// fnmatch matches as a word of a shell's case does: * and ? match a / too.
func fnmatch(pattern, text string) bool {
	var re strings.Builder
	re.WriteString("(?s)^")
	for i := 0; i < len(pattern); i++ {
		switch c := pattern[i]; {
		case c == '*':
			re.WriteString(".*")
		case c == '?':
			re.WriteString(".")
		case c == '\\' && i+1 < len(pattern):
			i++
			re.WriteString(regexp.QuoteMeta(pattern[i : i+1]))
		case c == '[' && bracket.MatchString(pattern[i:]):
			m := bracket.FindStringSubmatch(pattern[i:])
			negate := ""
			if m[1] != "" {
				negate = "^"
			}
			re.WriteString("[" + negate + m[2] + "]")
			i += len(m[0]) - 1
		case c >= 0x80:
			re.WriteByte(c)
		default:
			re.WriteString(regexp.QuoteMeta(pattern[i : i+1]))
		}
	}
	re.WriteString("$")
	compiled, err := regexp.Compile(re.String())
	return err == nil && compiled.MatchString(text)
}
