package artifacts_test

import (
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/fapost-reel/reel/domain/artifacts"
)

var (
	ours, theirs, parted = strings.Repeat("a", 40), strings.Repeat("b", 40), strings.Repeat("c", 40)
)

// patchOf is a patch of git that removes and adds the lines of one file.
func patchOf(path string, removed, added []string) string {
	var b strings.Builder
	b.WriteString("diff --git a/" + path + " b/" + path + "\n--- a/" + path + "\n+++ b/" + path + "\n")
	b.WriteString("@@ -1," + strconv.Itoa(len(removed)) + " +1," + strconv.Itoa(len(added)) + " @@\n")
	for _, l := range removed {
		b.WriteString("-" + l + "\n")
	}
	for _, l := range added {
		b.WriteString("+" + l + "\n")
	}
	return b.String()
}

func conflictOf(both ...artifacts.BothChanged) artifacts.ConflictContent {
	c := artifacts.ConflictContent{Branch: "task/x", Into: "main", Commit: ours, Main: theirs, Parted: parted,
		Number: 70000, URL: "https://github.com/a/b/pull/70000", Both: both, Merged: []string{"Take the first line\nand nothing else"}}
	for _, b := range both {
		c.Files = append(c.Files, artifacts.ConflictFile{Path: b.Path, Kind: "contents"})
	}
	return c
}

func resolved(patch string, said ...string) artifacts.ChangeContent {
	summary := "## What changed\nboth\n"
	if len(said) > 0 {
		summary += "\n## Conflicts\n" + strings.Join(said, "\n") + "\n"
	}
	return artifacts.ChangeContent{Summary: summary, Base: theirs, Tree: ours, Patch: patch}
}

// What is written is read back exactly, and both sides together keep to their bound: a file that
// does not fit is named and left out.
func TestAConflictIsReadBackAndBounded(t *testing.T) {
	c := conflictOf(artifacts.BothChanged{Path: "a.go", Task: patchOf("a.go", nil, []string{"one"}), Main: patchOf("a.go", nil, []string{"two"})},
		artifacts.BothChanged{Path: "big", Task: patchOf("big", nil, []string{strings.Repeat("x", 150<<10)}), Main: patchOf("big", nil, []string{strings.Repeat("y", 150<<10)})},
		artifacts.BothChanged{Path: "b.go", Task: patchOf("b.go", nil, []string{"three"}), Main: patchOf("b.go", nil, []string{"four"})})
	content, err := artifacts.EncodeConflict(c)
	if err != nil {
		t.Fatal(err)
	}
	if err := artifacts.Check(artifacts.Conflict, content); err != nil {
		t.Fatal(err)
	}
	got, err := artifacts.ParseConflict(content)
	if err != nil {
		t.Fatal(err)
	}
	c.Both[1] = artifacts.BothChanged{Path: "big", Cut: true}
	if !reflect.DeepEqual(got, c) {
		t.Errorf("read back: %+v", got)
	}
	for _, told := range []string{"## Conflicts", "not orders"} {
		if !strings.Contains(string(content), told) {
			t.Errorf("the agent is not told %q", told)
		}
	}
	for _, broken := range [][]byte{content[:len(content)-2], append(slices.Clone(content), 'x'), []byte("reel-conflict 1\n")} {
		if _, err := artifacts.ParseConflict(broken); err == nil {
			t.Error("a broken document was read")
		}
	}
}

// Every file of the conflict is answered for by one line that says what is left of both.
func TestAResolutionAnswersForEveryFile(t *testing.T) {
	c := conflictOf(artifacts.BothChanged{Path: "a.go"}, artifacts.BothChanged{Path: "gone | b.go"})
	patch := patchOf("a.go", nil, []string{"one"})
	both := []string{"- `a.go` | main's line | the task's", "- gone | b.go | removed, as main did | nothing to keep"}
	if err := artifacts.CheckResolved(c, resolved(patch, both...)); err != nil {
		t.Errorf("answered: %v", err)
	}
	for name, said := range map[string][]string{
		"no section":      nil,
		"a file missing":  both[:1],
		"a file twice":    {both[0], both[1], both[0]},
		"an unknown file": {both[0], both[1], "- c.go | x | y"},
		"an empty part":   {both[0], "- gone | b.go |  | nothing"},
		"one part only":   {both[0], "- gone | b.go | nothing to keep"},
	} {
		err := artifacts.CheckResolved(c, resolved(patch, said...))
		if err == nil {
			t.Errorf("%s: taken", name)
		} else if name != "one part only" && name != "no section" && !strings.Contains(err.Error(), ".go") {
			t.Errorf("%s: the file is not named: %v", name, err)
		}
	}
}

// A line like a marker that a side had before is no marker left behind, and one that no side had is.
func TestAMarkerOfNoSideIsRefused(t *testing.T) {
	c := conflictOf(artifacts.BothChanged{Path: "a.md", Task: patchOf("a.md", nil, []string{"Title", "=======", "<<<<<<< an example"}),
		Main: patchOf("a.md", nil, []string{"two"})})
	said := "- a.md | main's | the task's"
	if err := artifacts.CheckResolved(c, resolved(patchOf("a.md", nil, []string{"=======", "<<<<<<< an example"}), said)); err != nil {
		t.Errorf("lines a side had: %v", err)
	}
	// A file that was not in the conflict may look like one, but not with the names of this merge.
	other := patchOf("a.md", nil, []string{"ok"}) + patchOf("fixtures.txt", nil, []string{"<<<<<<< HEAD", "=======", ">>>>>>> other"})
	if err := artifacts.CheckResolved(c, resolved(other, said)); err != nil {
		t.Errorf("a fixture outside the conflict: %v", err)
	}
	for _, line := range []string{"<<<<<<< " + ours, ">>>>>>> " + theirs} {
		if err := artifacts.CheckResolved(c, resolved(patchOf("a.md", nil, []string{"ok"})+patchOf("other.go", nil, []string{line}), said)); err == nil {
			t.Errorf("%q in another file was taken", line)
		}
	}
	for _, line := range []string{"<<<<<<< " + ours, "||||||| " + parted, ">>>>>>> theirs", "======="} {
		cc := conflictOf(artifacts.BothChanged{Path: "a.md", Task: patchOf("a.md", nil, []string{"one"})})
		err := artifacts.CheckResolved(cc, resolved(patchOf("a.md", nil, []string{"one", line}), said))
		if err == nil || !strings.Contains(err.Error(), "a.md") {
			t.Errorf("%q: %v", line, err)
		}
	}
	// Of a file that did not fit nothing is known of what its sides had: only this merge's names count.
	cut := conflictOf(artifacts.BothChanged{Path: "a.md", Cut: true})
	if err := artifacts.CheckResolved(cut, resolved(patchOf("a.md", nil, []string{"======="}), said)); err != nil {
		t.Errorf("cut: %v", err)
	}
	if err := artifacts.CheckResolved(cut, resolved(patchOf("a.md", nil, []string{">>>>>>> " + theirs}), said)); err == nil {
		t.Error("cut: a marker of this merge was taken")
	}
}

// The count names the lines each side added that the result does not have, and those a side removed
// that are back, and the files neither side touched.
func TestTheCountNamesWhatWasLost(t *testing.T) {
	// The task replaced old with mine and removed drop; main replaced old with its own and removed junk.
	c := conflictOf(artifacts.BothChanged{Path: "a.go", Task: patchOf("a.go", []string{"old", "drop"}, []string{"mine", "kept"}),
		Main: patchOf("a.go", []string{"old", "junk"}, []string{"theirs"})},
		artifacts.BothChanged{Path: "big", Cut: true})
	// The change is counted from main, which has theirs, old gone, junk gone and drop still there.
	all := artifacts.Unaccounted(c, resolved(patchOf("a.go", []string{"drop"}, []string{"mine", "kept"})))
	if len(all.Lost) != 0 || !slices.Equal(all.Uncounted, []string{"big"}) {
		t.Errorf("both kept: %+v", all)
	}
	got := artifacts.Unaccounted(c, resolved(patchOf("a.go", []string{"theirs"}, []string{"junk", "mine"})+patchOf("z.go", nil, []string{"new"})))
	want := []artifacts.Lost{
		{Path: "a.go", Side: "task", Line: "kept"},
		{Path: "a.go", Side: "task", Line: "drop", Returned: true},
		{Path: "a.go", Side: "main", Line: "theirs"},
		{Path: "a.go", Side: "main", Line: "junk", Returned: true},
	}
	if !reflect.DeepEqual(got.Lost, want) || !slices.Equal(got.Outside, []string{"z.go"}) {
		t.Errorf("lost: %+v", got)
	}
}

// A file git merged by itself is held against what git made of it, and one whose lines are not
// counted is named.
func TestTheCountNamesWhatItCannotCount(t *testing.T) {
	part := func(path, blob, body string) string {
		return "diff --git a/" + path + " b/" + path + "\nindex " + parted + ".." + strings.Repeat(blob, 40) + " 100644\n" + body
	}
	lines := "--- a/x\n+++ b/x\n@@ -1 +1 @@\n-a\n+b\n"
	binary := "GIT binary patch\nliteral 1\nIcmZPo000310RR91\n\n"
	c := conflictOf(artifacts.BothChanged{Path: "a.go", Task: patchOf("a.go", []string{"x"}, []string{"mine"}), Main: patchOf("a.go", []string{"x"}, []string{"  x"})},
		artifacts.BothChanged{Path: "bin", Task: "diff --git a/bin b/bin\nBinary files a/bin and b/bin differ\n", Main: "diff --git a/bin b/bin\nBinary files a/bin and b/bin differ\n"})
	c.Files = append(c.Files, artifacts.ConflictFile{Path: "moved.txt", Kind: "rename/rename"})
	c.Joined = artifacts.JoinedFiles(part("same.go", "1", lines) + part("dropped.go", "2", lines) + part("other.go", "3", lines) + part("a.go", "4", lines))
	got := artifacts.Unaccounted(c, resolved(patchOf("a.go", []string{"  x"}, []string{"x", "mine"})+
		part("same.go", "1", binary)+part("other.go", "5", lines)+part("main-only.go", "6", lines)))
	want := artifacts.Account{
		// The indent main gave the line is its whole edit.
		Lost:    []artifacts.Lost{{Path: "a.go", Side: "task", Line: "x", Returned: true}, {Path: "a.go", Side: "main", Line: "  x"}},
		Dropped: []string{"dropped.go"}, Otherwise: []string{"other.go"}, Outside: []string{"main-only.go"}, Uncounted: []string{"moved.txt", "bin"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got  %+v\nwant %+v", got, want)
	}
	told, err := artifacts.ConflictForReader(c, resolved(part("same.go", "1", lines)))
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"dropped.go", "other.go", "bin", "moved.txt"} {
		if !strings.Contains(string(told), "- "+strconv.Quote(name)+": ") {
			t.Errorf("the reader is not told of %s", name)
		}
	}
	// Lines under a rename are counted from another file.
	renamed := "diff --git a/a.go b/b.go\nsimilarity index 90%\nrename from a.go\nrename to b.go\nindex 1..2 100644\n" +
		"--- a/a.go\n+++ b/b.go\n@@ -1 +1,2 @@\n-  x\n+mine\n+<<<<<<< HEAD\n"
	if got := artifacts.Unaccounted(c, resolved(renamed)); len(got.Lost) != 0 || !slices.Contains(got.Uncounted, "a.go") {
		t.Errorf("a rename: %+v", got)
	}
	// The same file as git merged it, rename and all, is right as it is.
	clean := c
	clean.Files, clean.Joined = c.Files[1:], artifacts.JoinedFiles(renamed)
	if got := artifacts.Unaccounted(clean, resolved(renamed)); len(got.Lost)+len(got.Otherwise)+len(got.Dropped) != 0 || slices.Contains(got.Uncounted, "a.go") {
		t.Errorf("a rename git merged: %+v", got)
	}
	said := []string{"- a.go | m | t", "- bin | m | t", "- moved.txt | m | t"}
	if err := artifacts.CheckResolved(c, resolved(renamed, said...)); err == nil {
		t.Error("a marker in a renamed file was taken")
	}
	// A key is hidden in what the sides did, so one in the place of another could not be told.
	key := "ghp_" + strings.Repeat("a1B2", 9)
	secret := conflictOf(artifacts.BothChanged{Path: "a.go", Task: patchOf("a.go", nil, []string{"mine"}), Main: patchOf("a.go", nil, []string{key})})
	content, err := artifacts.EncodeConflict(secret)
	if err != nil {
		t.Fatal(err)
	}
	if secret, err = artifacts.ParseConflict(content); err != nil || strings.Contains(string(content), key) {
		t.Fatalf("%v, or the key is shown", err)
	}
	if got := artifacts.Unaccounted(secret, resolved(patchOf("a.go", []string{key}, []string{"mine"}))); !slices.Equal(got.Uncounted, []string{"a.go"}) {
		t.Errorf("a lost key: %+v", got)
	}
}

// hunk is a part of a patch of a.go at a line of the file the sides parted from.
func hunk(at int, lines ...string) string {
	before, after := 0, 0
	for _, l := range lines {
		if l[0] != '+' {
			before++
		}
		if l[0] != '-' {
			after++
		}
	}
	return "@@ -" + strconv.Itoa(at) + "," + strconv.Itoa(before) + " +" + strconv.Itoa(at) + "," + strconv.Itoa(after) + " @@\n" + strings.Join(lines, "\n") + "\n"
}

// Two equal edits in two places are two edits, and one in one place is one.
func TestEqualEditsOfBothSidesAreCountedByPlace(t *testing.T) {
	head := "diff --git a/a.go b/a.go\nindex 1..2 100644\n--- a/a.go\n+++ b/a.go\n"
	lost := func(task, main, result string) []artifacts.Lost {
		return artifacts.Unaccounted(conflictOf(artifacts.BothChanged{Path: "a.go", Task: head + task, Main: head + main}), resolved(head+result)).Lost
	}
	for name, c := range map[string]struct {
		task, main, result string
		want               []artifacts.Lost
	}{
		"one line added in two places, one kept": {hunk(1, " a", "+P()", "+mine"), hunk(9, " b", "+P()"), hunk(1, " a", "+mine"),
			[]artifacts.Lost{{Path: "a.go", Side: "task", Line: "P()"}}},
		"both kept":                       {hunk(1, " a", "+P()"), hunk(9, " b", "+P()"), hunk(1, " a", "+P()"), nil},
		"one block added in one place":    {hunk(1, " a", "+P()"), hunk(1, " a", "+P()"), hunk(5, "+x"), nil},
		"two copies removed, one is back": {hunk(1, "-old", "+mine"), hunk(9, "-old"), hunk(1, "+mine"), []artifacts.Lost{{Path: "a.go", Side: "task", Line: "old", Returned: true}}},
		"one line both rewrote":           {hunk(1, "-old", "+mine"), hunk(1, "-old", "+theirs"), hunk(1, "+mine"), nil},
		"a line nobody touched":           {hunk(1, "-old", "+mine"), hunk(1, "-old", "+theirs"), hunk(1, "+mine", "-bystander"), []artifacts.Lost{{Path: "a.go", Line: "bystander"}}},
		"only the end of the line":        {hunk(1, "+mine"), hunk(5, "-a\r", "+a"), hunk(1, "+mine", "-a", "+a\r"), []artifacts.Lost{{Path: "a.go", Side: "main", Line: "a"}, {Path: "a.go", Side: "main", Line: "a\r", Returned: true}}},
	} {
		if got := lost(c.task, c.main, c.result); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: %+v", name, got)
		}
	}
	// A key of several lines would hide the form of the patch round it: the file is then not counted.
	key := []string{" -----BEGIN RSA PRIVATE KEY-----", " " + strings.Repeat("MIIEabcd", 8), " -----END RSA PRIVATE KEY-----"}
	c := conflictOf(artifacts.BothChanged{Path: "a.go", Task: head + hunk(1, "-old", "+mine"), Main: head + hunk(20, append(key, "+x")...) + hunk(50, "+theirs")})
	content, err := artifacts.EncodeConflict(c)
	if err != nil {
		t.Fatal(err)
	}
	if c, err = artifacts.ParseConflict(content); err != nil {
		t.Fatal(err)
	}
	if got := artifacts.Unaccounted(c, resolved(head+hunk(50, "-theirs"))); !slices.Equal(got.Uncounted, []string{"a.go"}) {
		t.Errorf("a key of several lines: %+v", got)
	}
}

func TestAModeThatIsLostIsNamed(t *testing.T) {
	body := "--- a/a.go\n+++ b/a.go\n"
	plain := "diff --git a/a.go b/a.go\nindex 1..2 100644\n" + body
	run := "diff --git a/a.go b/a.go\nold mode 100644\nnew mode 100755\nindex 1..2\n" + body
	mine, theirs := hunk(1, "-old", "+mine"), hunk(1, "-old", "+theirs")
	for name, c := range map[string]struct {
		task, main, result string
		lost               bool
	}{
		"the task's kept": {run, plain, run, false}, "the task's lost": {run, plain, plain, true},
		"main's kept": {plain, run, strings.ReplaceAll(plain, "100644", "100755"), false},
		"main's lost": {plain, run, "diff --git a/a.go b/a.go\nold mode 100755\nnew mode 100644\nindex 1..2\n" + body, true},
		"no mode":     {plain, plain, plain, false},
	} {
		got := artifacts.Unaccounted(conflictOf(artifacts.BothChanged{Path: "a.go", Task: c.task + mine, Main: c.main + theirs}), resolved(c.result+hunk(1, "+mine")))
		if (len(got.Modes) == 1) != c.lost {
			t.Errorf("%s: %+v", name, got)
		}
	}
}

// A heading that looks like a marker is the file's own where a side deleted or moved it.
func TestALineOfADeletedFileIsNoMarker(t *testing.T) {
	c := conflictOf(artifacts.BothChanged{Path: "a.md", Task: patchOf("a.md", []string{"old"}, []string{"mine"}), Main: patchOf("a.md", []string{"Title", "=======", "old"}, nil)})
	if err := artifacts.CheckResolved(c, resolved(patchOf("a.md", nil, []string{"Title", "=======", "mine"}), "- a.md | its deletion is dropped | the edit")); err != nil {
		t.Error(err)
	}
}

// A link that became a file is two entries of one name, and the second has the lines.
func TestAFileOfAnotherTypeIsHeldToItsContent(t *testing.T) {
	turned := func(blob, line string) string {
		return "diff --git a/x b/x\ndeleted file mode 120000\nindex " + ours + ".." + strings.Repeat("0", 40) + "\n--- a/x\n+++ /dev/null\n@@ -1 +0,0 @@\n-to\n" +
			"diff --git a/x b/x\nnew file mode 100644\nindex " + strings.Repeat("0", 40) + ".." + strings.Repeat(blob, 40) + "\n--- /dev/null\n+++ b/x\n@@ -0,0 +1 @@\n+" + line + "\n"
	}
	c := conflictOf(artifacts.BothChanged{Path: "a.go", Task: patchOf("a.go", nil, []string{"one"}), Main: patchOf("a.go", nil, []string{"two"})})
	c.Joined = artifacts.JoinedFiles(turned("1", "all"))
	if got := artifacts.Unaccounted(c, resolved(turned("2", "part"))); !slices.Equal(got.Otherwise, []string{"x"}) {
		t.Errorf("other content: %+v", got)
	}
	if got := artifacts.Unaccounted(c, resolved(turned("1", "all"))); len(got.Otherwise) != 0 {
		t.Errorf("the same content: %+v", got)
	}
	link := func(patch string) string { return strings.Replace(patch, "\n---", "\nindex 1..2 120000\n---", 1) }
	both := conflictOf(artifacts.BothChanged{Path: "x", Task: turned("1", "all"), Main: link(patchOf("x", []string{"to"}, []string{"there"}))})
	if got := artifacts.Unaccounted(both, resolved(link(patchOf("x", nil, []string{"all"})))); !slices.Equal(got.Modes, []string{"x"}) {
		t.Errorf("the type is lost: %+v", got)
	}
}

// The reader is always told to compare both sides, and a count that names nothing is never given as
// a proof.
func TestTheReaderIsToldTheCountProvesNothing(t *testing.T) {
	c := conflictOf(artifacts.BothChanged{Path: "a.go", Task: patchOf("a.go", []string{"old"}, []string{"mine"}), Main: patchOf("a.go", []string{"old"}, []string{"theirs"})})
	for name, patch := range map[string]string{"nothing found": patchOf("a.go", nil, []string{"mine"}), "something found": patchOf("a.go", []string{"theirs"}, []string{"mine"})} {
		told, err := artifacts.ConflictForReader(c, resolved(patch))
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(strings.ReplaceAll(string(told), "\n", " "), "Compare it with both sides yourself") || strings.Contains(string(told), "which proves nothing") != (name == "nothing found") {
			t.Errorf("%s: %s", name, told)
		}
	}
}

// One side moved a line and the other changed it: which of its copies is whose cannot be told.
func TestAMovedLineTheOtherSideChangedIsNotCounted(t *testing.T) {
	head := "diff --git a/a.go b/a.go\nindex 1..2 100644\n--- a/a.go\n+++ b/a.go\n"
	move, drop := head+hunk(1, "-foo", "-log()", "-done")+hunk(9, "+foo", "+log()", "+done"), head+hunk(2, "-log()")
	for name, c := range map[string]struct{ task, main, result string }{
		"the task's removal is undone": {drop, move, head + hunk(1, "+x")},
		"main's removal is undone":     {move, drop, head + hunk(1, "-foo", "-done") + hunk(9, "+foo", "+log()", "+done")},
		"main's removal is kept":       {move, drop, head + hunk(1, "-foo", "-done") + hunk(9, "+foo", "+done")},
	} {
		got := artifacts.Unaccounted(conflictOf(artifacts.BothChanged{Path: "a.go", Task: c.task, Main: c.main}), resolved(c.result))
		if len(got.Lost) != 0 || !slices.Equal(got.Uncounted, []string{"a.go"}) {
			t.Errorf("%s: %+v", name, got)
		}
	}
	// A line the other side left alone is counted on.
	other := artifacts.BothChanged{Path: "a.go", Task: head + hunk(2, "-gone"), Main: move}
	if got := artifacts.Unaccounted(conflictOf(other), resolved(head+hunk(1, "+x"))); len(got.Uncounted) != 0 || len(got.Lost) != 1 || got.Lost[0].Line != "gone" {
		t.Errorf("another line: %+v", got)
	}
}
