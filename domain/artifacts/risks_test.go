package artifacts

import (
	"slices"
	"strings"
	"testing"
)

func TestRiskTable(t *testing.T) {
	t.Parallel()
	table := func(header string, rows ...string) string {
		return "## What can break\n\n| " + header + " | Test |\n|---|:--|\n" + strings.Join(rows, "\n") + "\n"
	}
	for name, c := range map[string]struct {
		text  string
		paths []string
		found bool
	}{
		"no table":        {text: "Text that names `a_test.go`.\n"},
		"another table":   {text: table("What may break", "| x | `a_test.go` |")},
		"not first cell":  {text: "| Test | What can break |\n|---|---|\n| `a_test.go` | x |\n"},
		"empty":           {text: table("What can break"), found: true},
		"marked header":   {text: table("**What can break**", "| x | `a_test.go` |"), paths: []string{"a_test.go"}, found: true},
		"code header":     {text: table("`What_ can break`", "| x | `a_test.go` |"), paths: []string{"a_test.go"}, found: true},
		"every row, cell": {text: table("What can break", "| `b.go` | `a_test.go`, `c/c_test.go` |"), paths: []string{"b.go", "a_test.go", "c/c_test.go"}, found: true},
		"suffixes": {text: table("What can break", "| x | `a_test.go:12` |", "| x | `b_test.go::TestB` |", "| x | `c_test.go#anchor` |", "| x | `d_test.go TestD` |", "| x | `e_test.go#a:1` |"),
			paths: []string{"a_test.go", "b_test.go", "c_test.go", "d_test.go", "e_test.go"}, found: true},
		"cleaned, once":     {text: table("What can break", "| x | `./a//b_test.go` |", "| y | `a/b_test.go` |", "| z | `a/c/../b_test.go` |"), paths: []string{"a/b_test.go"}, found: true},
		"leaves the tree":   {text: table("What can break", "| x | `../x_test.go` `/etc/x` `a/../../x` `.` `..` `./` ` ` |"), found: true},
		"a flag stays text": {text: table("What can break", "| x | `-exec=x_test.go` |"), paths: []string{"-exec=x_test.go"}, found: true},
		"blank cuts":        {text: table("What can break", "| x | `a b_test.go` |"), paths: []string{"a"}, found: true},
		"ends at text":      {text: table("What can break", "| x | `a_test.go` |") + "\n| `b_test.go` | y |\n", paths: []string{"a_test.go"}, found: true},
		"two tables": {text: table("What can break", "| x | `a_test.go` |") + "\n" + table("What can break", "| y | `b_test.go` |"),
			paths: []string{"a_test.go", "b_test.go"}, found: true},
		"indented, crlf": {text: "  | What can break | T |\r\n  |---|---|\r\n  | x | `a_test.go` |\r\n", paths: []string{"a_test.go"}, found: true},
	} {
		paths, found := RiskTable([]byte(c.text))
		if !slices.Equal(paths, c.paths) || found != c.found {
			t.Errorf("%s: %q %v, want %q %v", name, paths, found, c.paths, c.found)
		}
	}
}

func TestSkips(t *testing.T) {
	t.Parallel()
	report := `## What changed

- a.go | not a skip

## Tests not seen red first

- ./b/b_test.go | a guard of what   holds already
- ` + "`a_test.go`" + ` | first
- c_test.go |
- d_test.go
- ../e_test.go | outside
- a_test.go | | a later line wins

` + "```\n- f_test.go | in code\n```" + `

## Noticed

- g_test.go | not a skip
`
	want := []Skip{{"b/b_test.go", "a guard of what holds already"}, {"a_test.go", "| a later line wins"}}
	if got := Skips(report); !slices.Equal(got, want) {
		t.Errorf("%q", got)
	}
	if got := SkipsText(report); got != "- a_test.go | | a later line wins\n- b/b_test.go | a guard of what holds already\n" {
		t.Errorf("%q", got)
	}
	same := "## Tests not seen red first\n- a_test.go | | a later line wins\n- b/b_test.go | a guard of what holds already\n"
	if SkipsText(same) != SkipsText(report) {
		t.Error("the order of the lines is taken for a difference")
	}
	for _, none := range []string{"", "## What changed\n\nx\n", "## Tests not seen red first\n\nNone.\n"} {
		if got := SkipsText(none); got != "" || Skips(none) != nil {
			t.Errorf("%q: %q", none, got)
		}
	}
}

// The reader of a change is given what the author skipped, or nobody would judge the reason.
func TestSkipsReachTheReader(t *testing.T) {
	t.Parallel()
	change, err := EncodeChange(ChangeContent{Base: strings.Repeat("a", 40), Tree: strings.Repeat("b", 40), Patch: "p\n",
		Summary: "## What changed\n\nstory\n\n## Tests not seen red first\n\n- a_test.go | why\n"})
	if err != nil {
		t.Fatal(err)
	}
	read, err := ForReader(change)
	if err != nil {
		t.Fatal(err)
	}
	if s := string(read); !strings.Contains(s, "- a_test.go | why") || strings.Contains(s, "story") {
		t.Errorf("%s", s)
	}
}

func TestEvidenceNotes(t *testing.T) {
	t.Parallel()
	doc := `---
result: passed
checks: passed
---

## Checks run by Reel

go: tests (go test): pass (go 1.27)
risk test: a_test.go: pass (red without the change: x_test.go:1: got (1); green with it)
risk test: b_test.go: skip (not seen red first: a guard (of a kind))
risk test: c_test.go: skip (not proved: go not found)
risk test: d_test.go: fail (never seen red)
bug test: e_test.go: pass (seen passing by itself)
bug test: f_test.go: skip (not seen passing by itself)

Output of risk test:

    risk test: g_test.go: skip (not proved: inside output)

## The agent's report

risk test: h_test.go: skip (not proved: the agent's word)
`
	want := []string{
		"Not seen red first: `b_test.go`: a guard (of a kind)",
		"Not seen red first: `c_test.go`: not proved: go not found",
		"Bug test: `e_test.go`, seen passing by itself.",
		"Bug test: `f_test.go`: not seen passing by itself",
	}
	if got := EvidenceNotes([]byte(doc)); !slices.Equal(got, want) {
		t.Errorf("%q", got)
	}
	if got := EvidenceNotes([]byte("risk test: a: skip (x)\n")); got != nil {
		t.Errorf("no section of Reel's: %q", got)
	}
}
