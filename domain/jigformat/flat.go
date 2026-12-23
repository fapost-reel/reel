package jigformat

import (
	"fmt"
	"slices"
	"strings"
)

// Flat is a file of "key: value" lines: a task's state and its review receipt. A key may repeat,
// and a line that is not a field is kept as it is.
type Flat struct{ lines lines }

// ParseFlat reads a flat file. Every file is one, so it cannot fail.
func ParseFlat(b []byte) *Flat { return &Flat{split(b)} }

func (f *Flat) find(key string) int {
	return f.lines.find(key, 0, len(f.lines))
}

// Get returns the value of the first line of key.
func (f *Flat) Get(key string) (string, bool) {
	i := f.find(key)
	if i < 0 {
		return "", false
	}
	_, rest, _ := field(f.lines[i].text)
	return strings.TrimLeft(rest, blanks), true
}

// Keys returns the key of every field line in file order, unknown and repeated keys included.
func (f *Flat) Keys() []string {
	return f.lines.keys(0, len(f.lines))
}

// Set changes the value on the first line of key. A key the file does not have goes before
// created_at, where Jig puts one, or else at the end.
func (f *Flat) Set(key, value string) error {
	// A line break or a NUL breaks the line format, and a leading blank is taken off on reading:
	// none of them would read back as written.
	if strings.ContainsAny(value, "\n\r\x00") || strings.TrimLeft(value, blanks) != value {
		return fmt.Errorf("jigformat: the value %q of %s would not read back", value, key)
	}
	i := f.find(key)
	if i < 0 {
		if !isKey(key) {
			return fmt.Errorf("jigformat: %q is not a key", key)
		}
		at := f.find("created_at")
		if at < 0 {
			at = len(f.lines)
		}
		f.lines.insert(at, key+": "+value)
		return nil
	}
	_, rest, _ := field(f.lines[i].text)
	lead := rest[:len(rest)-len(strings.TrimLeft(rest, blanks))]
	if lead == "" {
		lead = " "
	}
	f.lines[i].text = key + ":" + lead + value
	return nil
}

// Delete takes out every line of key.
func (f *Flat) Delete(key string) {
	for i := f.find(key); i >= 0; i = f.find(key) {
		f.lines = slices.Delete(f.lines, i, i+1)
	}
}

// Bytes returns the file.
func (f *Flat) Bytes() []byte { return f.lines.bytes() }
