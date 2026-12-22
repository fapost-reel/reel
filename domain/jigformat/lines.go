// Package jigformat reads and writes the files Jig keeps in a project without losing anything.
//
// Jig's files are line formats that people also edit by hand. So nothing here parses a file into a
// structure and renders it again: a file is held as its lines, and an edit rewrites one of them.
// What this package does not understand it cannot damage.
package jigformat

import (
	"slices"
	"strings"
)

// blanks are the characters Jig's readers take off before a value.
const blanks = " \t\v\f\r"

// line is one line of a file: its text and the ending that followed it, "\n", "\r\n" or nothing
// for a last line. Keeping the ending with the line is what lets one edit leave every other byte
// where it was.
type line struct{ text, end string }

type lines []line

// split and bytes are inverse for any input, so there is no normalisation and no decoding here.
func split(b []byte) lines {
	var ls lines
	for s := string(b); s != ""; {
		text, rest, found := strings.Cut(s, "\n")
		end := ""
		if found {
			end = "\n"
			if t, crlf := strings.CutSuffix(text, "\r"); crlf {
				text, end = t, "\r\n"
			}
		}
		ls = append(ls, line{text, end})
		s = rest
	}
	return ls
}

func (ls lines) bytes() []byte {
	var b []byte
	for _, l := range ls {
		b = append(append(b, l.text...), l.end...)
	}
	return b
}

// insert puts a new line before index i, with the ending its neighbour has.
//
// A file without a final newline keeps that property: when the new line goes after an
// unterminated last line, that line gets the ending and the new one has none. It is the only case
// where an edit touches a second line.
func (ls *lines) insert(i int, text string) {
	all := *ls
	added := line{text, "\n"}
	switch {
	case i > 0 && all[i-1].end != "":
		added.end = all[i-1].end
	case i > 0:
		if i > 1 {
			added.end = all[i-2].end
		}
		all[i-1].end, added.end = added.end, ""
	case len(all) > 0 && all[0].end != "":
		added.end = all[0].end
	}
	*ls = slices.Insert(all, i, added)
}

// find returns the index of the first field line of key within [from, to), or -1.
func (ls lines) find(key string, from, to int) int {
	for i := from; i < to; i++ {
		if k, _, ok := field(ls[i].text); ok && k == key {
			return i
		}
	}
	return -1
}

// keys returns the key of every field line within [from, to), unknown and repeated ones included.
func (ls lines) keys(from, to int) []string {
	var keys []string
	for i := from; i < to; i++ {
		if k, _, ok := field(ls[i].text); ok {
			keys = append(keys, k)
		}
	}
	return keys
}

// isKey reports whether s can be the name of a field Reel adds: the spelling Jig's own keys have.
func isKey(s string) bool {
	for i, c := range []byte(s) {
		letter := c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z'
		if !letter && (i == 0 || c != '_' && (c < '0' || c > '9')) {
			return false
		}
	}
	return s != ""
}

// isName reports whether s is read as the name of a field. It is wider than isKey, so that a key
// somebody else spelled their own way, such as x-owner, is seen and not only kept.
func isName(s string) bool {
	for _, c := range []byte(s) {
		letter := c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z'
		if !letter && c != '_' && c != '-' && (c < '0' || c > '9') {
			return false
		}
	}
	return s != "" && s[0] != '-'
}

// field splits a "key: value" line. rest is everything after the colon, blanks included.
func field(text string) (key, rest string, ok bool) {
	key, rest, ok = strings.Cut(text, ":")
	if !ok || !isName(key) {
		return "", "", false
	}
	return key, rest, true
}
