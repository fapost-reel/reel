package git

import (
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"

	yaml "go.yaml.in/yaml/v4"

	"github.com/fapost-reel/reel/domain/knowledge"
	"github.com/fapost-reel/reel/domain/process"
)

// decode reads a process file, Reel's own and a project's alike. It refuses an unknown or
// repeated field, an empty file, a second document and a null.
func decode(name string, content []byte) (file process.File, err error) {
	// The file is a repository's: a fault of the library on it must not end the daemon.
	defer func() {
		if fault := recover(); fault != nil {
			err = fmt.Errorf("%w: %s: cannot be read: %v", process.ErrInvalid, name, fault)
		}
	}()
	// The library reads a null as an absent field, so "stages:" with nothing under it would
	// quietly say nothing.
	var tree any
	if err := yaml.Load(content, &tree); err != nil {
		return file, fmt.Errorf("%w: %s: %w", process.ErrInvalid, name, err)
	}
	// What these two sections say is read by Board and Channel alone, and a fault in it stops no run.
	if fields, ok := tree.(map[string]any); ok {
		delete(fields, "board")
		delete(fields, "channel")
	}
	if at, found := null(tree, ""); found {
		if at == "" {
			at = "the document"
		}
		return file, fmt.Errorf("%w: %s: %s is null; leave the field out instead", process.ErrInvalid, name, at)
	}
	if err := yaml.Load(content, &file, yaml.WithKnownFields()); err != nil {
		return file, fmt.Errorf("%w: %s: %w", process.ErrInvalid, name, err)
	}
	return file, nil
}

// null finds the first null of a decoded document and says where it is.
func null(v any, at string) (string, bool) {
	under := func(key string) string {
		if at == "" {
			return key
		}
		return at + "." + key
	}
	switch v := v.(type) {
	case nil:
		return at, true
	case []any:
		for i, x := range v {
			if found, ok := null(x, under(strconv.Itoa(i))); ok {
				return found, true
			}
		}
	case map[string]any:
		for _, key := range slices.Sorted(maps.Keys(v)) {
			if found, ok := null(v[key], under(key)); ok {
				return found, true
			}
		}
	case map[any]any:
		for key, x := range v {
			if found, ok := null(x, under(fmt.Sprint(key))); ok {
				return found, true
			}
		}
	}
	return "", false
}

// frontmatter reads the block between the fences of a knowledge document, as Jig's reader does:
// every scalar is text, and what YAML would silently take for something else refuses it. A line
// is the line of the file, where the block starts on the second one.
func frontmatter(block []byte) (out knowledge.YAML) {
	// The file is a repository's: a fault of the library on it must not end the daemon.
	defer func() {
		if fault := recover(); fault != nil {
			out = knowledge.YAML{Refused: []knowledge.Fault{{Reason: fmt.Sprintf("cannot be read: %v", fault)}}}
		}
	}()
	// Jig reads bytes that are not UTF-8 as the replacement character.
	lines := strings.Split(strings.ToValidUTF8(string(block), "\ufffd"), "\n")
	unquoted := quoteReserved(lines)
	var refused []knowledge.Fault
	var root *yaml.Node
	// The library stops at its first fault. The line of it is emptied to find the next one.
	for range maxFaults {
		var doc yaml.Node
		// Jig's reader ends a block text that runs to the fence with a line break.
		err := yaml.Load([]byte(strings.Join(lines, "\n")+"\n"), &doc)
		if err == nil {
			if len(doc.Content) > 0 {
				root = doc.Content[0]
			}
			break
		}
		var fault *yaml.LoadError
		if !errors.As(err, &fault) {
			refused = append(refused, knowledge.Fault{Reason: err.Error()})
			break
		}
		if fault.Message == "yaml: no documents in stream" {
			break
		}
		if fault.Mark.Line == 0 {
			refused = append(refused, knowledge.Fault{Reason: fault.Message})
			break
		}
		// What is never closed is noticed past its end, and begins on the line that is at fault.
		mend := fault.Mark.Line
		if strings.HasPrefix(fault.ContextMsg, "while parsing a flow") || strings.HasPrefix(fault.ContextMsg, "while scanning a quoted") {
			mend = fault.ContextMark.Line
		}
		refused = append(refused, knowledge.Fault{Line: min(fault.Mark.Line, len(lines)) + 1, Reason: fault.Message})
		if mend < 1 || mend > len(lines) || lines[mend-1] == "" {
			break
		}
		lines[mend-1] = ""
	}
	if root != nil {
		// Jig names what its parser finds, a repeated key too, before what it finds in the tree.
		var walked []knowledge.Fault
		inspect(root, &refused, &walked)
		slices.SortStableFunc(refused, func(a, b knowledge.Fault) int { return a.Line - b.Line })
		refused = append(refused, walked...)
		if len(refused) == 0 && root.Kind != yaml.MappingNode {
			refused = append(refused, knowledge.Fault{Reason: "not a map of text, lists and maps"})
		}
	}
	if len(refused) > 0 {
		return knowledge.YAML{Refused: onePerLine(append(refused, unquoted...))}
	}
	out.Unquoted = onePerLine(unquoted)
	if root == nil {
		return out
	}
	out.Scalars, out.Lists = map[string]string{}, map[string][]string{}
	for i := 0; i+1 < len(root.Content); i += 2 {
		key, value := root.Content[i].Value, root.Content[i+1]
		switch value.Kind {
		case yaml.ScalarNode:
			out.Scalars[key] = value.Value
		case yaml.SequenceNode:
			items := []string{}
			for _, item := range value.Content {
				items = append(items, item.Value)
			}
			out.Lists[key] = items
		}
	}
	return out
}

// maxFaults bounds the faults looked for in one document.
const maxFaults = 20

// inspect finds what the library reads without a word: a glob taken for a tag, an anchor or a map
// loses its text.
func inspect(n *yaml.Node, repeated, faults *[]knowledge.Fault) {
	add := func(n *yaml.Node, reason string) {
		*faults = append(*faults, knowledge.Fault{Line: n.Line + 1, Reason: reason})
	}
	switch {
	case n.Kind == yaml.AliasNode:
		add(n, "YAML reads '*"+n.Value+"' as the value of another key")
		return
	case n.Style&yaml.TaggedStyle != 0 || n.Tag == "!":
		add(n, "YAML reads a leading '!' as a tag: "+n.Tag)
	case n.Anchor != "":
		add(n, "YAML reads a leading '&' as an anchor: &"+n.Anchor)
	}
	seen := map[string]bool{}
	for i, child := range n.Content {
		switch {
		case n.Kind == yaml.MappingNode && i%2 == 0 && child.Kind == yaml.ScalarNode:
			if seen[child.Value] {
				*repeated = append(*repeated, knowledge.Fault{Line: child.Line + 1, Reason: "Map keys must be unique"})
			}
			seen[child.Value] = true
		case n.Kind == yaml.SequenceNode && (child.Kind == yaml.SequenceNode || child.Kind == yaml.MappingNode):
			add(child, "an item of a list is not plain text")
		}
		inspect(child, repeated, faults)
	}
}

// onePerLine keeps the first fault of each line: one mistake is often followed by another message
// about the same place.
func onePerLine(faults []knowledge.Fault) []knowledge.Fault {
	seen := map[int]bool{}
	return slices.DeleteFunc(faults, func(f knowledge.Fault) bool {
		again := f.Line != 0 && seen[f.Line]
		seen[f.Line] = true
		return again
	})
}

// valueStart is what comes before the value on a line: the indent, list dashes and a key.
var valueStart = regexp.MustCompile(`^\s*(?:-\s+)*(?:[^\s'"#\[{][^:#]*:(?:\s+|$))?`)

// quoteReserved puts quotes round a value that starts with a character YAML reserves, such as an
// unquoted glob, so that it is read whole. It changes the lines and says which values it quoted.
func quoteReserved(lines []string) []knowledge.Fault {
	var faults []knowledge.Fault
	all := strings.Join(lines, "\n")
	depth, literal := 0, -1
	for i, line := range lines {
		indent := len(line) - len(strings.TrimLeft(line, " "))
		if literal >= 0 && (strings.TrimSpace(line) == "" || indent > literal) {
			continue
		}
		literal = -1
		at := 0
		if depth == 0 {
			at = len(valueStart.FindString(line))
			if rest := line[at:]; rest != "" && (rest[0] == '|' || rest[0] == '>') {
				literal = indent
				continue
			} else if rest == "" || rest[0] != '[' {
				lines[i] = line[:at] + quoteOne(rest, " #", all, i, &faults)
				continue
			}
		}
		var out strings.Builder
		out.WriteString(line[:at])
		// Inside brackets a value starts after "[" or ",".
		for start := depth > 0; at < len(line); {
			switch c := line[at]; {
			case c == '[':
				depth, start = depth+1, true
			case c == ']':
				depth, start = depth-1, false
			case c == ',':
				start = true
			case c == ' ' || c == '\t':
			case c == '#' && at > 0 && line[at-1] == ' ':
				out.WriteString(line[at:])
				at = len(line)
				continue
			case c == '"' || c == '\'':
				if end := strings.IndexByte(line[at+1:], c); end >= 0 {
					out.WriteString(line[at : at+end+2])
					at, start = at+end+2, false
					continue
				}
				start = false
			case start && reserved(c):
				end := strings.IndexAny(line[at:], ",]")
				if end < 0 {
					end = len(line) - at
				}
				out.WriteString(quoteOne(line[at:at+end], " #", all, i, &faults))
				at, start = at+end, false
				continue
			default:
				start = false
			}
			out.WriteByte(line[at])
			at++
		}
		lines[i] = out.String()
	}
	// Jig names a reserved character before an alias, which it finds later.
	alias := func(f knowledge.Fault) int {
		if strings.HasPrefix(f.Reason, "YAML") {
			return 1
		}
		return 0
	}
	slices.SortStableFunc(faults, func(a, b knowledge.Fault) int { return alias(a) - alias(b) })
	return faults
}

func reserved(c byte) bool { return c == '*' || c == '@' || c == '%' || c == '`' }

// quoteOne quotes a value that starts with a reserved character, without its comment. An alias of
// an anchor the block has stays as it is, to be refused.
func quoteOne(value, comment, block string, line int, faults *[]knowledge.Fault) string {
	if value == "" || !reserved(value[0]) {
		return value
	}
	text, tail := value, ""
	if i := strings.Index(value, comment); i >= 0 {
		text, tail = value[:i], value[i:]
	}
	kept := strings.TrimRight(text, " \t")
	text, tail = kept, text[len(kept):]+tail
	reason := "Plain value cannot start with reserved character " + text[:1]
	if text[0] == '*' {
		if regexp.MustCompile(`&` + regexp.QuoteMeta(text[1:]) + `(\s|,|\]|$)`).MatchString(block) {
			return value
		}
		reason = "YAML reads '" + text + "' as an alias"
	}
	*faults = append(*faults, knowledge.Fault{Line: line + 2, Reason: reason})
	return "'" + strings.ReplaceAll(text, "'", "''") + "'" + tail
}
