package jigformat

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
)

// Jig's config files are "dotted.key: value" lines with "#" comments and inline lists: a part of
// YAML. Jig does not parse them: it takes the first line that begins with "key:" and skips what it
// does not look for. So this file reads and edits them the same way (configValue and inlineList of
// Jig 1.4.0).

// ErrNewerFormat reports a config file that is no list of such lines, such as one with nested
// sections. Read by Jig's rule it would seem to set nothing, and a rule of the team would be
// passed over.
var ErrNewerFormat = errors.New("jigformat: the format of the file is newer than this Reel")

var (
	configKey  = regexp.MustCompile(`^[A-Za-z0-9_.-]+$`)
	configLine = regexp.MustCompile(`^[A-Za-z0-9_.-]+:`)
)

// Config is a config file of Jig in the flat format.
type Config struct{ lines lines }

// ParseConfig reads a config file. It refuses one in another format with ErrNewerFormat.
func ParseConfig(b []byte) (*Config, error) {
	c := &Config{split(b)}
	for i, l := range c.lines {
		text := l.text
		if i == 0 {
			text = strings.TrimPrefix(text, "\ufeff")
		}
		bare := strings.Trim(text, blanks)
		if bare == "" || bare[0] == '#' || bare == "---" || bare == "..." {
			continue
		}
		// An indented line belongs to a section above it, and so does a list written in lines.
		key := configLine.FindString(text)
		value, _, _ := strings.Cut(text[len(key):], "#")
		value = strings.Trim(value, blanks)
		if key == "" || strings.HasPrefix(value, "{") && strings.Contains(value, ":") {
			return nil, fmt.Errorf("%w: line %d is not \"key: value\"", ErrNewerFormat, i+1)
		}
	}
	return c, nil
}

// findConfig returns the index of the line Jig reads for a key and where its value starts, or -1. As in
// Jig, a dot of the key stands for any character.
func (ls lines) findConfig(key string) (at, value int) {
	if !configKey.MatchString(key) {
		return -1, 0
	}
	line := regexp.MustCompile(`^` + key + `:[ \t\v\f\r]*`)
	for i, l := range ls {
		if m := line.FindStringIndex(l.text); m != nil {
			return i, m[1]
		}
	}
	return -1, 0
}

// configValue is the value of a key as Jig reads it, and whether a line names the key.
func (ls lines) configValue(key string) (string, bool) {
	at, from := ls.findConfig(key)
	if at < 0 {
		return "", false
	}
	value, _, _ := strings.Cut(ls[at].text[from:], "#")
	return strings.TrimRight(value, blanks), true
}

// Value is the value of a key, "" when the file sets none.
func (c *Config) Value(key string) string {
	value, _ := c.lines.configValue(key)
	return value
}

// Set writes the value of one key: on the line Jig reads, keeping its comment, or else on a new
// line at the end. Every other byte stays.
func (c *Config) Set(key, value string) error {
	switch {
	case !configKey.MatchString(key):
		return fmt.Errorf("jigformat: %q is not a config key", key)
	case value == "" || strings.ContainsAny(value, "\n\r\x00#") || strings.Trim(value, blanks) != value:
		return fmt.Errorf("jigformat: the value %q of %s would not read back", value, key)
	}
	at, _ := c.lines.findConfig(key)
	if at < 0 {
		c.lines.insert(len(c.lines), key+": "+value)
		return nil
	}
	rest, named := strings.CutPrefix(c.lines[at].text, key+":")
	if !named {
		return fmt.Errorf("jigformat: the line Jig reads for %s is %q: change it by hand", key, c.lines[at].text)
	}
	body, comment := rest, ""
	if hash := strings.IndexByte(rest, '#'); hash >= 0 {
		body, comment = rest[:hash], rest[hash:]
	}
	lead := body[:len(body)-len(strings.TrimLeft(body, blanks))]
	trail := body[len(strings.TrimRight(body, blanks)):]
	// An empty value has only blanks, which then stand before the comment.
	if strings.Trim(body, blanks) == "" {
		lead, trail = " ", body
		if trail == "" && comment != "" {
			trail = " "
		}
	}
	if lead == "" {
		lead = " "
	}
	c.lines[at].text = key + ":" + lead + value + trail + comment
	return nil
}

// Bytes is the file.
func (c *Config) Bytes() []byte { return c.lines.bytes() }

// InlineList is the items of a list as Jig reads it: commas between them, brackets around the
// whole and double quotes around an item both optional.
func InlineList(value string) []string {
	if strings.HasPrefix(value, "[") && strings.HasSuffix(value, "]") {
		value = value[1 : len(value)-1]
	}
	var items []string
	for item := range strings.SplitSeq(value, ",") {
		item = strings.Trim(item, blanks+"\n")
		if len(item) >= 2 && item[0] == '"' && item[len(item)-1] == '"' {
			item = item[1 : len(item)-1]
		}
		if item != "" {
			items = append(items, item)
		}
	}
	return items
}

// ConfigList writes items as a list that InlineList reads back.
func ConfigList(items []string) (string, error) {
	for _, item := range items {
		if item == "" || strings.ContainsAny(item, ",#\"[]\n\r\x00") || strings.Trim(item, blanks) != item {
			return "", fmt.Errorf("jigformat: %q cannot be an item of a list", item)
		}
	}
	return "[" + strings.Join(items, ", ") + "]", nil
}
