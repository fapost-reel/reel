package knowledge

import (
	"slices"
	"strings"
)

// The line reader of Jig. The decisions and the check read a document with it alone, and the
// choice of documents falls back to it for a block YAML refuses.

const spaces = " \t\n\v\f\r"

// scanBlock is the lines between the opening "---" and the first closing one, to the end of the
// text when none closes it. Blank lines at the end are not part of it.
func scanBlock(text []byte) (block string, opened, closed bool) {
	lines := strings.Split(string(text), "\n")
	if lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	for i := range lines {
		lines[i] = strings.TrimSuffix(lines[i], "\r")
	}
	if len(lines) == 0 || lines[0] != "---" {
		return "", false, false
	}
	body := lines[1:]
	if end := slices.Index(body, "---"); end >= 0 {
		body, closed = body[:end], true
	}
	for len(body) > 0 && body[len(body)-1] == "" {
		body = body[:len(body)-1]
	}
	return strings.Join(body, "\n"), true, closed
}

func unquote(s string) string {
	if len(s) >= 2 && s[0] == '"' && s[len(s)-1] == '"' {
		return s[1 : len(s)-1]
	}
	return s
}

// getScalar is the value of a key without its quotes and comment, "" for an absent key or a list.
func getScalar(block, key string) string {
	_, rest, found := strings.Cut("\n"+block, "\n"+key+":")
	if !found {
		return ""
	}
	value, _, _ := strings.Cut(rest, "\n")
	value, _, _ = strings.Cut(value, "#")
	value = strings.Trim(value, spaces)
	if strings.HasPrefix(value, "[") {
		return ""
	}
	return unquote(value)
}

// getList is the items of a key, written [a, b] or as "  - a" lines. A list in brackets wins.
// An item in brackets keeps a "#" and an empty one is dropped; an item on a line ends at its "#".
func getList(block, key string) []string {
	var items []string
	var inline, closed, listed bool
	var content string
	capture := false
	for line := range strings.SplitSeq(block, "\n") {
		rest, named := strings.CutPrefix(line, key+":")
		if named {
			rest = strings.Trim(rest, spaces)
			if strings.HasPrefix(rest, "[") {
				inline = true
				if end := strings.LastIndexByte(rest, ']'); !closed && end >= 0 {
					closed, content = true, rest[1:end]
				}
			}
		}
		switch {
		case capture:
			item, ok := strings.CutPrefix(line, "  - ")
			if !ok {
				capture, listed = false, true
				continue
			}
			item, _, _ = strings.Cut(item, "#")
			items = append(items, unquote(strings.Trim(item, spaces)))
		case !listed && named && (rest == "" || strings.HasPrefix(rest, "#")):
			capture = true
		}
	}
	if !inline {
		return items
	}
	items = nil
	for item := range strings.SplitSeq(content, ",") {
		if item = unquote(strings.Trim(item, spaces)); item != "" {
			items = append(items, item)
		}
	}
	return items
}

// document is a file as the line reader gives it. closed is false without front matter.
type document struct {
	path, block string
	closed      bool
}

func load(b Base, path string) document {
	block, _, closed := scanBlock(b.Docs[path])
	return document{path, block, closed}
}

func (d document) get(key string) string    { return getScalar(d.block, key) }
func (d document) list(key string) []string { return getList(d.block, key) }

// documents are those that can carry front matter, which the three global ones do not, by the
// bytes of their paths.
func documents(b Base) []string {
	var out []string
	for path := range b.Docs {
		if !slices.Contains(globals, path) {
			out = append(out, path)
		}
	}
	slices.Sort(out)
	return out
}
