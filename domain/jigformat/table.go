package jigformat

import (
	"errors"
	"fmt"
	"strings"
)

// Table is a file of tab-separated lines: a task's findings, journals and other records. A row is a
// line and a cell is what stands between tabs, so there is no quoting, and every line, one Jig
// would not write included, is a row.
type Table struct{ lines lines }

// ParseTable reads a table. Every file is one, so it cannot fail.
func ParseTable(b []byte) *Table { return &Table{split(b)} }

// Rows returns the cells of every line in file order.
func (t *Table) Rows() [][]string {
	rows := make([][]string, len(t.lines))
	for i, l := range t.lines {
		rows[i] = strings.Split(l.text, "\t")
	}
	return rows
}

func checkCells(cells ...string) error {
	for _, c := range cells {
		if strings.ContainsAny(c, "\t\n\r\x00") {
			return fmt.Errorf("jigformat: the cell %q would not read back", c)
		}
	}
	return nil
}

// checkRow refuses an empty row: as a last line without an ending it is no line at all.
func checkRow(text string) error {
	if text == "" {
		return errors.New("jigformat: a row cannot be empty")
	}
	return nil
}

// SetCell changes one cell of an existing row.
func (t *Table) SetCell(row, col int, value string) error {
	if err := checkCells(value); err != nil {
		return err
	}
	if row < 0 || row >= len(t.lines) {
		return fmt.Errorf("jigformat: no row %d", row)
	}
	cells := strings.Split(t.lines[row].text, "\t")
	if col < 0 || col >= len(cells) {
		return fmt.Errorf("jigformat: row %d has no column %d", row, col)
	}
	cells[col] = value
	text := strings.Join(cells, "\t")
	if err := checkRow(text); err != nil {
		return err
	}
	t.lines[row].text = text
	return nil
}

// Append adds a row at the end.
func (t *Table) Append(cells ...string) error {
	if len(cells) == 0 {
		return errors.New("jigformat: a row needs a cell")
	}
	if err := checkCells(cells...); err != nil {
		return err
	}
	text := strings.Join(cells, "\t")
	if err := checkRow(text); err != nil {
		return err
	}
	t.lines.insert(len(t.lines), text)
	return nil
}

// Bytes returns the file.
func (t *Table) Bytes() []byte { return t.lines.bytes() }
