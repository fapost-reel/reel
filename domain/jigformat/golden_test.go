package jigformat

import (
	"bytes"
	"flag"
	"os"
	"path/filepath"
	"testing"
)

// Run with -update after a change of what an edit writes, then have Jig read the result back before
// committing it: these files are the record that Jig reads what this package writes.
var update = flag.Bool("update", false, "rewrite testdata/golden")

func TestGolden(t *testing.T) {
	cases := []struct {
		name, from string
		edit       func([]byte) ([]byte, error)
	}{
		{"state-set-status", "sample/tasks/refund-limit/state", func(in []byte) ([]byte, error) {
			f := ParseFlat(in)
			err := f.Set("status", "ready")
			return f.Bytes(), err
		}},
		{"knowledge-set-summary", "sample/knowledge/conventions/money.md", func(in []byte) ([]byte, error) {
			d := ParseDocument(in)
			err := d.Set("summary", "Money: minor units only")
			return d.Bytes(), err
		}},
		{"findings-set-status", "sample/tasks/refund-limit/findings", func(in []byte) ([]byte, error) {
			tb := ParseTable(in)
			err := tb.SetCell(1, 2, "fixed")
			return tb.Bytes(), err
		}},
		{"queue-set-priority", "sample/queue", func(in []byte) ([]byte, error) {
			q, err := ParseQueue(in)
			if err != nil {
				return nil, err
			}
			err = q.SetPriority("task:export-orders", "0")
			return q.Bytes(), err
		}},
		{"roadmap-check", "reel/specs/reel/roadmap.md", func(in []byte) ([]byte, error) {
			r := ParseRoadmap(in)
			r.Check("jig-corpus")
			return r.Bytes(), nil
		}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			in := corpusFile(t, c.from)
			got, err := c.edit(in)
			if err != nil {
				t.Fatal(err)
			}
			if bytes.Equal(got, in) {
				t.Fatal("the edit changed nothing")
			}
			golden := filepath.Join("testdata", "golden", c.name, filepath.Base(c.from))
			if *update {
				if err := os.MkdirAll(filepath.Dir(golden), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(golden, got, 0o644); err != nil {
					t.Fatal(err)
				}
			}
			want, err := os.ReadFile(golden)
			if err != nil {
				t.Fatal(err)
			}
			same(t, want, got)
		})
	}
}
