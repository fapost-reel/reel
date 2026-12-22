package jigformat

import (
	"slices"
	"testing"
)

const findings = "F1\tP1\topen\ta.go:1\tfirst\t2026-12-22\t\r\n" +
	"# not a row Jig knows\n" +
	"F2\tP3\tdeferred\t-\tsecond\t2026-12-22\twhy\textra\n" +
	"\n" +
	"F3\tP2\topen\t-\t\xff\t2026-12-22\t"

func TestTableRoundTrip(t *testing.T) {
	for _, in := range append(slices.Clone(hand), findings, "\t\t\n") {
		if got := string(ParseTable([]byte(in)).Bytes()); got != in {
			t.Errorf("ParseTable(%q).Bytes() = %q", in, got)
		}
	}
}

func TestTableRows(t *testing.T) {
	rows := ParseTable([]byte(findings)).Rows()
	if len(rows) != 5 {
		t.Fatalf("%d rows", len(rows))
	}
	if want := []string{"F1", "P1", "open", "a.go:1", "first", "2026-12-22", ""}; !slices.Equal(rows[0], want) {
		t.Errorf("row 0 = %q", rows[0])
	}
	if len(rows[2]) != 8 || rows[2][7] != "extra" {
		t.Errorf("row 2 = %q", rows[2])
	}
	if got := ParseTable(nil).Rows(); len(got) != 0 {
		t.Errorf("empty file has rows %q", got)
	}
}

func TestTableSetCell(t *testing.T) {
	cases := []struct {
		name, in string
		row, col int
		value    string
		want     string
	}{
		{"keeps the empty last cell and CRLF", "a\tb\t\r\nc\td\t\r\n", 0, 1, "B", "a\tB\t\r\nc\td\t\r\n"},
		{"fills the empty last cell", "a\tb\t\n", 0, 2, "why", "a\tb\twhy\n"},
		{"empties the last cell", "a\tb", 0, 1, "", "a\t"},
		{"keeps extra cells", "x\na\tb\tc\td\nz", 1, 0, "A", "x\nA\tb\tc\td\nz"},
	}
	for _, c := range cases {
		tb := ParseTable([]byte(c.in))
		if err := tb.SetCell(c.row, c.col, c.value); err != nil {
			t.Errorf("%s: %v", c.name, err)
			continue
		}
		if got := string(tb.Bytes()); got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
		if rows := tb.Rows(); len(rows) <= c.row || len(rows[c.row]) <= c.col || rows[c.row][c.col] != c.value {
			t.Errorf("%s: does not read back: %q", c.name, rows)
		}
	}
}

func TestTableAppend(t *testing.T) {
	cases := []struct{ name, in, want string }{
		{"empty file", "", "x\t\n"},
		{"after LF", "a\n", "a\nx\t\n"},
		{"after CRLF", "a\r\n", "a\r\nx\t\r\n"},
		{"mixed takes the neighbour", "a\r\nb\n", "a\r\nb\nx\t\n"},
		// The new row must not glue onto the last one.
		{"no final newline", "a", "a\nx\t"},
		{"no final newline, CRLF", "a\r\nb", "a\r\nb\r\nx\t"},
	}
	for _, c := range cases {
		tb := ParseTable([]byte(c.in))
		if err := tb.Append("x", ""); err != nil {
			t.Errorf("%s: %v", c.name, err)
		}
		if got := string(tb.Bytes()); got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
}

func TestTableRefuses(t *testing.T) {
	const in = "a\tb\r\nc"
	edits := map[string]func(*Table) error{
		"tab":             func(tb *Table) error { return tb.SetCell(0, 0, "x\ty") },
		"newline":         func(tb *Table) error { return tb.SetCell(0, 0, "x\ny") },
		"carriage return": func(tb *Table) error { return tb.SetCell(0, 1, "x\r") },
		"NUL":             func(tb *Table) error { return tb.SetCell(0, 0, "x\x00") },
		"row below":       func(tb *Table) error { return tb.SetCell(-1, 0, "x") },
		"row above":       func(tb *Table) error { return tb.SetCell(2, 0, "x") },
		"column below":    func(tb *Table) error { return tb.SetCell(0, -1, "x") },
		"column above":    func(tb *Table) error { return tb.SetCell(1, 1, "x") },
		"no cells":        func(tb *Table) error { return tb.Append() },
		"tab in row":      func(tb *Table) error { return tb.Append("ok", "x\ty") },
		"newline in row":  func(tb *Table) error { return tb.Append("x\n") },
		"CR in row":       func(tb *Table) error { return tb.Append("x\r") },
		"NUL in row":      func(tb *Table) error { return tb.Append("\x00") },
		// An empty last line without an ending is no line at all: the row would vanish.
		"empty row":   func(tb *Table) error { return tb.Append("") },
		"emptied row": func(tb *Table) error { return tb.SetCell(1, 0, "") },
	}
	for name, edit := range edits {
		tb := ParseTable([]byte(in))
		if err := edit(tb); err == nil {
			t.Errorf("%s: accepted", name)
		}
		if got := string(tb.Bytes()); got != in {
			t.Errorf("%s: changed the file: %q", name, got)
		}
	}
}
