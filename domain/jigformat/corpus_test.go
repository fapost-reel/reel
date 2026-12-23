package jigformat

import (
	"bytes"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

const corpusDir = "testdata/corpus"

// corpusSize is pinned: a fixture that git ignored or nobody copied would otherwise go unnoticed.
const corpusSize = 50

func corpusFile(t *testing.T, path string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(corpusDir, path))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// TestCorpus reads and writes every file Jig wrote, then changes each field that can be changed,
// one at a time. The first alone proves nothing: copying the bytes would pass it.
func TestCorpus(t *testing.T) {
	var files []string
	err := filepath.WalkDir(corpusDir, func(path string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			files = append(files, filepath.ToSlash(strings.TrimPrefix(path, filepath.FromSlash(corpusDir)+string(filepath.Separator))))
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != corpusSize {
		t.Errorf("%d files in the corpus, want %d", len(files), corpusSize)
	}

	seen, edits := map[string]int{}, map[string]int{}
	for _, path := range files {
		class := classify(path)
		seen[class]++
		t.Run(path, func(t *testing.T) {
			in := corpusFile(t, path)
			switch class {
			case "flat":
				edits[class] += editFlat(t, in)
			case "document":
				edits[class] += editDocument(t, in)
			case "table":
				edits[class] += editTable(t, in)
			case "queue":
				edits[class] += editQueue(t, in)
			case "roadmap":
				edits[class] += editRoadmap(t, in)
			case "opaque":
				same(t, in, split(in).bytes())
			default:
				t.Fatal("unclassified file: give it a format or say why it has none")
			}
		})
	}
	for _, class := range []string{"flat", "document", "table", "queue", "roadmap", "opaque"} {
		if seen[class] == 0 {
			t.Errorf("no %s file in the corpus", class)
		}
		if class != "opaque" && edits[class] == 0 {
			t.Errorf("no field of a %s file was edited", class)
		}
	}
}

func same(t *testing.T, in, out []byte) {
	t.Helper()
	if !bytes.Equal(in, out) {
		t.Errorf("bytes changed:\n%q\nbecame\n%q", in, out)
	}
}

// changed compares two files line by line with its own splitting, not the package's, and returns
// the indexes of the lines that differ. The number of lines must stay.
func changed(t *testing.T, before, after []byte) (at []int, old, new []string) {
	t.Helper()
	old, new = strings.SplitAfter(string(before), "\n"), strings.SplitAfter(string(after), "\n")
	if len(old) != len(new) {
		t.Fatalf("%d lines became %d: %q", len(old), len(new), after)
	}
	for i := range old {
		if old[i] != new[i] {
			at = append(at, i)
		}
	}
	return at, old, new
}

func ending(line string) string { return line[len(strings.TrimRight(line, "\r\n")):] }

func lineStarting(t *testing.T, b []byte, prefix string) int {
	t.Helper()
	for i, l := range strings.SplitAfter(string(b), "\n") {
		if strings.HasPrefix(l, prefix) {
			return i
		}
	}
	t.Fatalf("no line starts with %q", prefix)
	return -1
}

func oneLine(t *testing.T, before, after []byte, want int) (old, new string) {
	t.Helper()
	at, olds, news := changed(t, before, after)
	if !slices.Equal(at, []int{want}) {
		t.Fatalf("lines %v changed, want only %d", at, want)
	}
	return olds[want], news[want]
}

func distinct(keys []string) []string {
	var out []string
	for _, k := range keys {
		if !slices.Contains(out, k) {
			out = append(out, k)
		}
	}
	return out
}

func editFlat(t *testing.T, in []byte) (n int) {
	t.Helper()
	same(t, in, ParseFlat(in).Bytes())
	for _, key := range distinct(ParseFlat(in).Keys()) {
		f := ParseFlat(in)
		if err := f.Set(key, "edited-value"); err != nil {
			t.Fatal(err)
		}
		_, line := oneLine(t, in, f.Bytes(), lineStarting(t, in, key+":"))
		if want := key + ": edited-value" + ending(line); line != want {
			t.Errorf("line of %s became %q, want %q", key, line, want)
		}
		if got, _ := ParseFlat(f.Bytes()).Get(key); got != "edited-value" {
			t.Errorf("%s reads back %q", key, got)
		}
		n++
	}
	return n
}

func editDocument(t *testing.T, in []byte) (n int) {
	t.Helper()
	d := ParseDocument(in)
	same(t, in, d.Bytes())
	if bytes.HasPrefix(in, []byte("---\n")) != d.HasFrontmatter() {
		t.Fatalf("HasFrontmatter() = %v", d.HasFrontmatter())
	}
	for _, key := range distinct(d.Keys()) {
		d := ParseDocument(in)
		_, isScalar := d.Get(key)
		_, isList := d.List(key)
		if isScalar == isList {
			t.Fatalf("%s: scalar %v, list %v", key, isScalar, isList)
		}
		if isList {
			if err := d.Set(key, "edited value"); err == nil {
				t.Errorf("list %s was overwritten", key)
			}
			same(t, in, d.Bytes())
			continue
		}
		if err := d.Set(key, "edited value"); err != nil {
			t.Fatal(err)
		}
		old, line := oneLine(t, in, d.Bytes(), lineStarting(t, in, key+":"))
		want := key + ": edited value" + ending(old)
		if strings.HasPrefix(old, key+`: "`) {
			want = key + `: "edited value"` + ending(old)
		}
		if line != want {
			t.Errorf("line of %s became %q, want %q", key, line, want)
		}
		if got, _ := ParseDocument(d.Bytes()).Get(key); got != "edited value" {
			t.Errorf("%s reads back %q", key, got)
		}
		n++
	}
	return n
}

func editTable(t *testing.T, in []byte) (n int) {
	t.Helper()
	same(t, in, ParseTable(in).Bytes())
	for row, cells := range ParseTable(in).Rows() {
		for col := range cells {
			tb := ParseTable(in)
			if err := tb.SetCell(row, col, "edited"); err != nil {
				t.Fatal(err)
			}
			old, line := oneLine(t, in, tb.Bytes(), row)
			want := strings.Split(strings.TrimSuffix(old, ending(old)), "\t")
			want[col] = "edited"
			if w := strings.Join(want, "\t") + ending(old); line != w {
				t.Errorf("row %d column %d: line became %q, want %q", row, col, line, w)
			}
			if got := ParseTable(tb.Bytes()).Rows()[row][col]; got != "edited" {
				t.Errorf("row %d column %d reads back %q", row, col, got)
			}
			n++
		}
	}
	return n
}

func editQueue(t *testing.T, in []byte) (n int) {
	t.Helper()
	q, err := ParseQueue(in)
	if err != nil {
		t.Fatal(err)
	}
	same(t, in, q.Bytes())
	for i, item := range q.Items() {
		priority := "0"
		if item.Priority == priority {
			priority = "1"
		}
		q, _ := ParseQueue(in)
		if err := q.Put(item.Ref, item.Level, priority); err != nil {
			t.Fatal(err)
		}
		old, line := oneLine(t, in, q.Bytes(), lineStarting(t, in, "item\t"+item.Ref+"\t"))
		want := strings.Split(strings.TrimSuffix(old, ending(old)), "\t")
		// A new priority is a new place: the position is the only other cell that may change.
		want[3], want[4] = q.Items()[i].Position, priority
		if w := strings.Join(want, "\t") + ending(old); line != w {
			t.Errorf("%s: line became %q, want %q", item.Ref, line, w)
		}
		again, err := ParseQueue(q.Bytes())
		if err != nil || again.Items()[i].Priority != priority {
			t.Errorf("%s: priority does not read back", item.Ref)
		}
		n++
	}
	return n
}

func editRoadmap(t *testing.T, in []byte) (n int) {
	t.Helper()
	same(t, in, ParseRoadmap(in).Bytes())
	for _, item := range ParseRoadmap(in).Items() {
		if item.Checked || item.Task == "" {
			continue
		}
		var want []int
		for i, l := range strings.SplitAfter(string(in), "\n") {
			if s := strings.TrimLeft(l, " \t"); strings.HasPrefix(s, "- [ ] `"+item.Task+"` ") || strings.HasPrefix(s, "* [ ] `"+item.Task+"` ") {
				want = append(want, i)
			}
		}
		r := ParseRoadmap(in)
		if got := r.Check(item.Task); got != len(want) || got == 0 {
			t.Fatalf("Check(%s) = %d, want %d", item.Task, got, len(want))
		}
		at, old, new := changed(t, in, r.Bytes())
		if !slices.Equal(at, want) {
			t.Fatalf("Check(%s) changed lines %v, want %v", item.Task, at, want)
		}
		for _, i := range at {
			if w := strings.Replace(old[i], "[ ]", "[x]", 1); new[i] != w {
				t.Errorf("Check(%s): line became %q, want %q", item.Task, new[i], w)
			}
		}
		for _, again := range ParseRoadmap(r.Bytes()).Items() {
			if again.Task == item.Task && !again.Checked {
				t.Errorf("Check(%s) left an item unchecked", item.Task)
			}
		}
		n++
	}
	return n
}

// Known values, read off the fixtures by eye: a reader that loses or shifts a field would still
// round-trip it.
func TestCorpusKnownValues(t *testing.T) {
	const task = "sample/tasks/refund-limit/"

	state := ParseFlat(corpusFile(t, task+"state"))
	for key, want := range map[string]string{"gate": "approved", "paused_reason": "waiting for the bank", "executor_review_model": ""} {
		if got, ok := state.Get(key); !ok || got != want {
			t.Errorf("state %s = %q, %v; want %q", key, got, ok, want)
		}
	}
	docs := 0
	for _, key := range ParseFlat(corpusFile(t, task+"receipt")).Keys() {
		if key == "context_doc" {
			docs++
		}
	}
	if docs != 3 {
		t.Errorf("%d context_doc lines in the receipt, want 3", docs)
	}

	findings := ParseTable(corpusFile(t, task+"findings")).Rows()
	if len(findings) != 2 || len(findings[0]) != 7 || findings[0][6] != "" || findings[1][6] != "cosmetic: next pass" {
		t.Errorf("findings = %q", findings)
	}

	q, err := ParseQueue(corpusFile(t, "sample/queue"))
	if err != nil {
		t.Fatal(err)
	}
	dep := Dep{"task:export-orders", "task:refund-limit", "needs the refund amounts: gross and net"}
	if deps := q.Deps(); len(deps) != 2 || deps[0] != dep {
		t.Errorf("deps = %q", deps)
	}
	request := Request{"task:export-orders", "pause", "2026-12-22T12:17:29Z", "hold: the format changes"}
	if requests := q.Requests(); !slices.Equal(requests, []Request{request}) {
		t.Errorf("requests = %q", requests)
	}

	money := ParseDocument(corpusFile(t, "sample/knowledge/conventions/money.md"))
	if got, _ := money.Get("summary"); got != "Money: integers of minor units, never floats" {
		t.Errorf("summary = %q", got)
	}
	if got, _ := money.List("domains"); !slices.Equal(got, []string{"payments"}) {
		t.Errorf("domains = %q", got)
	}

	items := ParseRoadmap(corpusFile(t, "jig/specs/fast-tests/roadmap.md")).Items()
	if len(items) != 7 {
		t.Fatalf("%d roadmap items, want 7", len(items))
	}
	if first := items[0]; first.Phase != 1 || !first.Checked || first.Task != "test-layers-base" ||
		!strings.HasSuffix(first.Text, "local verify, whole suite, git processes per test)") {
		t.Errorf("first item = %+v", first)
	}
	if last := items[6]; last.Phase != 3 || !last.Fog || last.Checked || last.Task != "" {
		t.Errorf("last item = %+v", last)
	}
}
