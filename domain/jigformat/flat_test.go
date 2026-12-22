package jigformat

import (
	"slices"
	"testing"
)

// hand holds the kinds of file a person's edit can leave behind.
var hand = []string{
	"",
	"\n",
	"a: 1",
	"a: 1\r\nb: 2\r\n",
	"a: 1\nb: 2\r\nc: 3",
	"# a comment\n\nnot a field\n  indented: x\na: 1\na: 2\n",
	"a:\t\t1  \nx-unknown: y\n",
	"\xff\xfe: \x80\x00\r\ra: 1\r",
}

func TestFlatRoundTrip(t *testing.T) {
	for _, in := range hand {
		if got := string(ParseFlat([]byte(in)).Bytes()); got != in {
			t.Errorf("ParseFlat(%q).Bytes() = %q", in, got)
		}
	}
}

func TestFlatReads(t *testing.T) {
	f := ParseFlat([]byte("# note\nstatus:  active \ndoc: a\ndoc: b\nnew_thing_2: x\r\nempty:\nx-owner: me\nnot a field: z\n"))

	for key, want := range map[string]string{"status": "active ", "doc": "a", "new_thing_2": "x", "empty": ""} {
		if got, ok := f.Get(key); !ok || got != want {
			t.Errorf("Get(%q) = %q, %v; want %q", key, got, ok, want)
		}
	}
	if _, ok := f.Get("absent"); ok {
		t.Error("Get(absent) found a value")
	}
	if want := []string{"status", "doc", "doc", "new_thing_2", "empty", "x-owner"}; !slices.Equal(f.Keys(), want) {
		t.Errorf("Keys() = %q, want %q", f.Keys(), want)
	}
}

func TestFlatSet(t *testing.T) {
	cases := []struct{ name, in, key, value, want string }{
		{"in place", "# c\nzz: 9\nstatus:  active\nlast: x", "status", "ready", "# c\nzz: 9\nstatus:  ready\nlast: x"},
		{"keeps CRLF", "a: 1\r\nb: 2\r\nc: 3\n", "b", "22", "a: 1\r\nb: 22\r\nc: 3\n"},
		{"first of repeats", "d: a\nd: b\n", "d", "z", "d: z\nd: b\n"},
		{"no blank after colon", "a:\n", "a", "1", "a: 1\n"},
		{"unknown spelling, in place", "x-owner: me\n", "x-owner", "you", "x-owner: you\n"},
		{"to empty", "a: 1\n", "a", "", "a: \n"},
		{"inner CR stays", "x: a\rb\na: 1\n", "a", "2", "x: a\rb\na: 2\n"},
		{"new before created_at", "a: 1\r\ncreated_at: d\r\n", "b", "2", "a: 1\r\nb: 2\r\ncreated_at: d\r\n"},
		{"new first", "created_at: d\n", "b", "2", "b: 2\ncreated_at: d\n"},
		{"new at end", "a: 1\n", "b", "2", "a: 1\nb: 2\n"},
		{"new at CRLF end", "a: 1\r\n", "b", "2", "a: 1\r\nb: 2\r\n"},
		// The one allowed second change: the old last line gets an ending, and the file still has no
		// final newline.
		{"new after unterminated line", "a: 1", "b", "2", "a: 1\nb: 2"},
		{"new after unterminated CRLF file", "a: 1\r\nz: 9", "b", "2", "a: 1\r\nz: 9\r\nb: 2"},
		{"new in empty file", "", "b", "2", "b: 2\n"},
		{"non UTF-8 neighbour", "x: \xff\xfe\n", "x2", "\x80", "x: \xff\xfe\nx2: \x80\n"},
	}
	for _, c := range cases {
		f := ParseFlat([]byte(c.in))
		if err := f.Set(c.key, c.value); err != nil {
			t.Errorf("%s: %v", c.name, err)
			continue
		}
		if got := string(f.Bytes()); got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
		if got, _ := f.Get(c.key); got != c.value {
			t.Errorf("%s: reads back %q, want %q", c.name, got, c.value)
		}
	}
}

func TestFlatSetRefuses(t *testing.T) {
	const in = "a: 1\r\ncreated_at: d"
	cases := []struct{ key, value string }{
		{"a", "x\ny"}, {"a", "x\r"}, {"a", "x\ry"}, {"a", "x\x00"},
		{"a", " x"}, {"a", "\tx"}, {"a", "\vx"}, {"a", "\fx"},
		{"", "x"}, {"a b", "x"}, {"a:b", "x"}, {"1a", "x"}, {"_a", "x"}, {"a-b", "x"}, {"new\nkey", "x"},
	}
	for _, c := range cases {
		f := ParseFlat([]byte(in))
		if err := f.Set(c.key, c.value); err == nil {
			t.Errorf("Set(%q, %q) was accepted", c.key, c.value)
		}
		if got := string(f.Bytes()); got != in {
			t.Errorf("Set(%q, %q) changed the file: %q", c.key, c.value, got)
		}
	}
}
