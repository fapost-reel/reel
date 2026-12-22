package jigformat

import (
	"errors"
	"fmt"
	"strings"
)

// Document is a Markdown file: knowledge, a spec or a task document. Its front matter is the small
// YAML subset of Jig's schemas/frontmatter.md. It is read by lines and not by a YAML library,
// which would reformat what it writes back.
type Document struct{ lines lines }

// ParseDocument reads a Markdown file. Front matter that is never closed is just text.
func ParseDocument(b []byte) *Document { return &Document{split(b)} }

// closing is the index of the line that ends the front matter, or -1 when there is none.
func (d *Document) closing() int {
	if len(d.lines) == 0 || d.lines[0].text != "---" {
		return -1
	}
	for i := 1; i < len(d.lines); i++ {
		if d.lines[i].text == "---" {
			return i
		}
	}
	return -1
}

// HasFrontmatter reports whether the file starts with front matter.
func (d *Document) HasFrontmatter() bool { return d.closing() >= 0 }

func (d *Document) find(key string) int {
	return d.lines.find(key, 1, d.closing())
}

// Keys returns the keys of the front matter in file order, unknown and repeated ones included.
func (d *Document) Keys() []string {
	return d.lines.keys(1, d.closing())
}

// parseValue cuts what follows a colon or a list dash into the blanks before the value, the value
// as written and the tail: trailing blanks and a comment, which an edit keeps.
//
// A "#" starts a comment at the start of the value or after a blank, as in YAML; one inside a word
// or inside quotes does not. Quotes count only when nothing but a comment follows the closing one.
func parseValue(rest string) (lead, value, tail string) {
	s := strings.TrimLeft(rest, blanks)
	lead = rest[:len(rest)-len(s)]
	if s != "" && (s[0] == '"' || s[0] == '\'') {
		if j := strings.IndexByte(s[1:], s[0]); j >= 0 {
			after := s[j+2:]
			t := strings.TrimLeft(after, blanks)
			if t == "" || t[0] == '#' && len(t) < len(after) {
				return lead, s[:j+2], after
			}
		}
	}
	end := len(s)
	for i := range len(s) {
		if s[i] == '#' && (i == 0 || strings.IndexByte(blanks, s[i-1]) >= 0) {
			end = i
			break
		}
	}
	value = strings.TrimRight(s[:end], blanks)
	return lead, value, s[len(value):]
}

func quoted(value string) bool {
	return len(value) >= 2 && value[0] == value[len(value)-1] && (value[0] == '"' || value[0] == '\'')
}

func unquote(value string) string {
	if quoted(value) {
		return value[1 : len(value)-1]
	}
	return value
}

// continuation returns the lines that belong to the value started on line i: indented lines and
// list items, up to the next key. Blank lines and comments between them are left out.
func (d *Document) continuation(i int) []string {
	var more []string
	end := d.closing()
	for i++; i < end; i++ {
		text := d.lines[i].text
		trimmed := strings.Trim(text, blanks)
		if trimmed == "" || trimmed[0] == '#' {
			continue
		}
		if strings.IndexByte(blanks, text[0]) < 0 && trimmed != "-" && !strings.HasPrefix(trimmed, "- ") {
			break
		}
		more = append(more, trimmed)
	}
	return more
}

// scalar returns the value of line i when the whole value is on that line and is not a list.
func (d *Document) scalar(i int) (string, bool) {
	_, rest, _ := field(d.lines[i].text)
	_, value, _ := parseValue(rest)
	if strings.HasPrefix(value, "[") || len(d.continuation(i)) > 0 {
		return "", false
	}
	return unquote(value), true
}

// Get returns a scalar of the front matter, without its quotes and comment. It reports false for
// an absent key and for a list or any other value that is not one line.
func (d *Document) Get(key string) (string, bool) {
	i := d.find(key)
	if i < 0 {
		return "", false
	}
	return d.scalar(i)
}

// List returns a list of the front matter, written inline ([a, b]) or as a block of items.
func (d *Document) List(key string) ([]string, bool) {
	i := d.find(key)
	if i < 0 {
		return nil, false
	}
	_, rest, _ := field(d.lines[i].text)
	_, value, _ := parseValue(rest)
	more := d.continuation(i)
	if inner, ok := strings.CutPrefix(value, "["); ok {
		inner, ok = strings.CutSuffix(inner, "]")
		if !ok || len(more) > 0 {
			return nil, false
		}
		return splitInline(inner), true
	}
	if value != "" || len(more) == 0 {
		return nil, false
	}
	items := []string{}
	for _, text := range more {
		item, ok := strings.CutPrefix(text, "-")
		if !ok {
			return nil, false
		}
		_, v, _ := parseValue(item)
		items = append(items, unquote(v))
	}
	return items, true
}

// splitInline splits the inside of [a, "b, c"] at the commas that are not inside quotes.
func splitInline(s string) []string {
	items := []string{}
	var quote byte
	start := 0
	for i := 0; i <= len(s); i++ {
		switch {
		case i == len(s) || s[i] == ',' && quote == 0:
			if item := strings.Trim(s[start:i], blanks); item != "" {
				items = append(items, unquote(item))
			}
			start = i + 1
		case s[i] == quote:
			quote = 0
		case quote == 0 && (s[i] == '"' || s[i] == '\'') && strings.Trim(s[start:i], blanks) == "":
			quote = s[i]
		}
	}
	return items
}

// Body returns what follows the front matter: the whole file when there is none.
func (d *Document) Body() []byte { return d.lines[d.closing()+1:].bytes() }

// needsQuotes reports whether YAML would read the plain value as something else.
func needsQuotes(v string) bool {
	if v == "" || strings.Contains(v, ": ") || strings.Contains(v, ":\t") || strings.HasSuffix(v, ":") {
		return true
	}
	if strings.IndexByte("*&!@%`[]{}'|>,", v[0]) >= 0 {
		return true
	}
	return strings.IndexByte("-?:", v[0]) >= 0 && (len(v) == 1 || v[1] == ' ' || v[1] == '\t')
}

// Set changes a scalar of the front matter. It keeps the comment on the line and the quotes the
// value had, and adds quotes when the new value needs them. A key the front matter does not have
// goes before its closing line. A list is not a scalar and is refused.
func (d *Document) Set(key, value string) error {
	end := d.closing()
	if end < 0 {
		return errors.New("jigformat: the document has no front matter")
	}
	// The grammar has no escape, so "#" and quotes cannot be written at all.
	if strings.ContainsAny(value, "\n\r\x00#\"") || strings.Trim(value, blanks) != value {
		return fmt.Errorf("jigformat: the value %q of %s would not read back", value, key)
	}

	lead, old, tail := " ", "", ""
	i := d.find(key)
	if i < 0 && !isKey(key) {
		return fmt.Errorf("jigformat: %q is not a key", key)
	}
	if i >= 0 {
		if _, ok := d.scalar(i); !ok {
			return fmt.Errorf("jigformat: %s is not a one-line scalar", key)
		}
		_, rest, _ := field(d.lines[i].text)
		lead, old, tail = parseValue(rest)
	}

	written := value
	// Inside double quotes YAML reads a backslash as an escape.
	escapes := strings.Contains(value, `\`)
	if needsQuotes(value) && escapes {
		return fmt.Errorf("jigformat: the value %q of %s needs quotes and has a backslash", value, key)
	}
	if needsQuotes(value) || quoted(old) && !escapes {
		written = `"` + value + `"`
	}
	if lead == "" {
		lead = " "
	}
	if strings.HasPrefix(tail, "#") {
		tail = " " + tail
	}
	text := key + ":" + lead + written + tail

	if i < 0 {
		d.lines.insert(end, text)
		return nil
	}
	d.lines[i].text = text
	return nil
}

// Bytes returns the file.
func (d *Document) Bytes() []byte { return d.lines.bytes() }
