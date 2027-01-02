package artifacts_test

import (
	"strings"
	"testing"

	"github.com/fapost-reel/reel/domain/artifacts"
)

// The edits of four pull requests Reel resolved in a live trial, and edits of the same kind in code.
func TestALostEditIsToldFromOneThatWasJoined(t *testing.T) {
	t.Parallel()
	const (
		level   = "// Level is one answer."
		text    = "// Level is one answer. It is kept as text."
		empty   = "// Level is one answer. The empty one is no level."
		chosen  = "// Default is the level of a project nobody chose one for."
		anyTime = "// Default is the level of a project nobody chose one for. A person may choose another at any time."
		inWhich = "// Default is the level of a project in which nobody chose one."
		joined  = "// Default is the level of a project in which nobody chose one. A person may choose another at any time."
	)
	for name, c := range map[string]struct {
		base, task, main, result string
		lost, sure               bool
	}{
		"both sentences are kept":           {level, text, empty, "// Level is one answer. It is kept as text. The empty one is no level.", false, false},
		"joined in other punctuation":       {level, text, empty, "// Level is one answer. It is kept as text; The empty one is no level", false, false},
		"wrapped onto two lines":            {level, text, empty, "// Level is one answer. It is kept as text.\n// The empty one is no level.", false, false},
		"the sentence of main is gone":      {level, text, empty, text, true, true},
		"the sentence of the task is gone":  {level, text, empty, empty, true, true},
		"a reworded line joined":            {chosen, anyTime, inWhich, joined, false, false},
		"the rewording is undone":           {chosen, anyTime, inWhich, anyTime, true, true},
		"one word of main is gone":          {"// Levels are all of them.", "// Levels are all of them. The order is fixed.", "// Levels are all five of them.", "// Levels are all of them. The order is fixed.", true, true},
		"one value, one side taken":         {"limit = 5", "limit = 7", "limit = 6", "limit = 7", true, true},
		"one value, a third written":        {"len(all) != 4", "len(all) != 5", "len(all) != 5 || bad", "len(all) != 6 || bad", true, false},
		"the same edit on both sides":       {"a := 1", "a := 2\nb := 3", "a := 2\nc := 4", "a := 2\nb := 3\nc := 4", false, false},
		"a sign of a comparison is gone":    {"if a < b {", "if a < b && ok {", "if a <= b {", "if a < b && ok {", true, true},
		"what main deleted is kept":         {"old(a, b)", "old(a, b, c)", "", "old(a, b, c)", true, true},
		"what the task changed is deleted":  {"old(a, b)", "old(a, b, c)", "", "", true, true},
		"a name that main changed is taken": {"x := foo(1)", "x := foo(1)\ny := foo(2)", "x := bar(1)", "x := bar(1)\ny := bar(2)", true, false},
		"the words stand in another sense":  {level, text, empty, "// Level is one answer, kept as text, and an empty one is no level.", true, false},
	} {
		t.Run(name, func(t *testing.T) {
			lines := func(s string) []string {
				if s == "" {
					return nil
				}
				return strings.Split(s, "\n")
			}
			both := artifacts.BothChanged{Path: "a.go", Task: patchOf("a.go", lines(c.base), lines(c.task)), Main: patchOf("a.go", lines(c.base), lines(c.main))}
			patch := ""
			if c.result != c.main {
				patch = patchOf("a.go", lines(c.main), lines(c.result))
			}
			got := artifacts.Losses(conflictOf(both), resolved(patch))
			if len(got) > 1 || len(got) == 1 != c.lost || c.lost && got[0].Sure != c.sure {
				t.Errorf("%+v", got)
			}
		})
	}
}

// What is named is the line, its side and the file, and a long list is cut.
func TestALossNamesTheLineAndItsSide(t *testing.T) {
	t.Parallel()
	both := artifacts.BothChanged{Path: "a.go", Task: patchOf("a.go", []string{"x"}, []string{"y"}),
		Main: patchOf("a.go", []string{"x"}, []string{"one", "two", "three", "four", "five"})}
	got := artifacts.Losses(conflictOf(both), resolved(patchOf("a.go", []string{"one", "two", "three", "four", "five"}, []string{"y"})))
	if len(got) != 1 || got[0].Path != "a.go" || strings.Count(got[0].What, "words of a line of the base branch are not in the result: ") != 3 || !strings.Contains(got[0].What, "; and 2 more lines (all of it is ") {
		t.Errorf("%+v", got)
	}
}

// Where lines say nothing a reader is asked, and a loss the writer names is one.
func TestWhatTheCountCannotSeeIsAskedAbout(t *testing.T) {
	t.Parallel()
	edit := patchOf("a.go", []string{"x"}, []string{"y"})
	other := patchOf("b.go", []string{"a", "b"}, []string{"a"})
	lone := conflictOf()
	lone.Files = []artifacts.ConflictFile{{Path: "a.go", Kind: "modify/delete"}}
	merged := conflictOf()
	merged.Files, merged.Joined = []artifacts.ConflictFile{{Path: "c.go"}}, []artifacts.JoinedFile{{Path: "a.go", Mark: "m"}}
	merged.Both = []artifacts.BothChanged{{Path: "c.go", Task: patchOf("c.go", []string{"x"}, []string{"y"}), Main: patchOf("c.go", []string{"x"}, []string{"y"})}}
	equal := conflictOf(artifacts.BothChanged{Path: "a.go", Task: edit, Main: patchOf("a.go", []string{"x"}, []string{"z"})})
	both := resolved(patchOf("a.go", []string{"z"}, []string{"y", "z"}))
	plainly := patchOf("b.go", []string{"a", "b"}, []string{"b"})
	clean := equal
	clean.Both = append([]artifacts.BothChanged{{Path: "b.go", Cut: true}}, equal.Both...)
	clean.Joined = artifacts.JoinedFiles(plainly)
	for name, c := range map[string]struct {
		conflict artifacts.ConflictContent
		change   artifacts.ChangeContent
		path     string
		sure     bool
	}{
		"a file one side deleted":          {lone, resolved(edit), "a.go", false},
		"a file of the task left out":      {merged, resolved(""), "a.go", false},
		"lines taken out of another file":  {equal, resolved(both.Patch + other), "b.go", false},
		"a large file git merged itself":   {clean, resolved(both.Patch + plainly), "", false},
		"a large file changed afterwards":  {clean, resolved(both.Patch + other), "b.go", false},
		"a line put back in another file":  {equal, resolved(both.Patch + patchOf("b.go", nil, []string{"old"})), "b.go", false},
		"a new file":                       {equal, resolved(both.Patch + "diff --git a/n.go b/n.go\nnew file mode 100644\n--- /dev/null\n+++ b/n.go\n@@ -0,0 +1 @@\n+new\n"), "", false},
		"an edit that went to other files": {equal, resolved(patchOf("a.go", []string{"z"}, []string{"y"}) + "diff --git a/d.go b/d.go\nnew file mode 100644\n--- /dev/null\n+++ b/d.go\n@@ -0,0 +1 @@\n+z\n"), "a.go", false},
	} {
		t.Run(name, func(t *testing.T) {
			got := artifacts.Losses(c.conflict, c.change)
			if c.path == "" && len(got) == 0 {
				return
			}
			if len(got) != 1 || got[0].Path != c.path || got[0].Sure != c.sure || got[0].What == "" {
				t.Errorf("%+v", got)
			}
		})
	}
}

func TestAQuestionOfAReadingIsFound(t *testing.T) {
	t.Parallel()
	const report = "---\nresult: passed\nfindings: 0\n---\n# Review\n## Findings\nNone\n"
	for more, want := range map[string]string{
		"": "", "\n## Questions\nNone.\n": "", "\n## Questions\n\n## Checks\nThe build passes.\n": "",
		"\n## Questions\n1. Is losing it\n   acceptable?\n":               "1. Is losing it acceptable?",
		"\n## Questions\nNone of main's edit remains, is that right?\n":   "None of main's edit remains, is that right?",
		"\n## Question for the person (not a finding)\nWhich is meant?\n": "Which is meant?",
		"\n### Open questions\nWhich?\n## Checks\nThe build passes.\n":    "Which?",
		"\n## Questions\n### About a.go\nIs it lost?\n## Checks\nPass.\n": "### About a.go Is it lost?",
	} {
		if got := artifacts.AskedIn([]byte(report + more)); got != want && !(want != "" && strings.HasSuffix(got, strings.TrimPrefix(want, "### About a.go "))) {
			t.Errorf("%q: %q", more, got)
		}
	}
}

// One loss in doubt makes no other of the same file doubtful: the two are told apart.
func TestASureLossStandsBesideOneInDoubt(t *testing.T) {
	t.Parallel()
	edit := func(from, to []string) string { return patchOf("a.go", from, to) }
	base, main := []string{"limit = 5", "// the limit of a day"}, []string{"limit = 6", "// the limit of each day and night"}
	both := artifacts.BothChanged{Path: "a.go", Task: edit(base[:1], []string{"limit = 7"}), Main: edit(base, main)}
	got := artifacts.Losses(conflictOf(both), resolved(edit(main, []string{"limit = 7", "// the limit of every day"})))
	if len(got) != 2 || !got[0].Sure || !strings.Contains(got[0].What, "limit = 6") || got[1].Sure || !strings.Contains(got[1].What, "each day and night") {
		t.Errorf("%+v", got)
	}
}

// A line that moved does not hide a side taken whole, and a mode that is lost is a loss.
func TestALossIsCountedBesideWhatIsNot(t *testing.T) {
	t.Parallel()
	moved := artifacts.BothChanged{Path: "a.go", Task: patchOf("a.go", []string{"}", "x"}, []string{"y", "}"}), Main: patchOf("a.go", []string{"x"}, []string{"kept by main", "}"})}
	got := artifacts.Losses(conflictOf(moved), resolved(patchOf("a.go", []string{"kept by main", "}"}, []string{"y", "}"})))
	if len(got) != 1 || !got[0].Sure || !strings.Contains(got[0].What, "kept by main") {
		t.Errorf("moved: %+v", got)
	}
	mode := artifacts.BothChanged{Path: "a.sh", Task: "diff --git a/a.sh b/a.sh\nindex 1..2 100644\n--- a/a.sh\n+++ b/a.sh\n@@ -1 +1 @@\n-x\n+y\n",
		Main: "diff --git a/a.sh b/a.sh\nold mode 100644\nnew mode 100755\nindex 1..3\n--- a/a.sh\n+++ b/a.sh\n@@ -1 +1 @@\n-x\n+x z\n"}
	got = artifacts.Losses(conflictOf(mode), resolved("diff --git a/a.sh b/a.sh\nold mode 100755\nnew mode 100644\nindex 3..4\n--- a/a.sh\n+++ b/a.sh\n@@ -1 +1 @@\n-x z\n+y z\n"))
	if len(got) != 1 || !got[0].Sure || !strings.Contains(got[0].What, "mode") {
		t.Errorf("mode: %+v", got)
	}
}

func TestOnlyALossIsNamed(t *testing.T) {
	t.Parallel()
	for line, want := range map[string]bool{
		"- `a.go` | the edit of main, for both cannot hold": true, "- a.go | nothing of main's edit remains": true,
		"- a.go | None: main's guard had to go": true, "- a.go | Nothing, except that the timeout of main is gone": true, "- a.go | Nothing is lost but the guard": true,
		"None": false, "- a.go | none": false, "- a.go | nothing was lost, both edits stand": false, "- a.go | No edit is lost.": false,
		"- a.go | Both edits stand": false, "- a.go | both edits of this line stand in the result": false, "- a.go | no loss": false,
		"- a.go | Both edits had to go": true, "- a.go | None, both edits stand": false, "- a.go | none (both edits stand)": false, "- a.go | nothing lost": false,
		"- a.go | No edit of either side is lost": false, "- a.go | nothing was lost, the only change is the order": false,
		"- a.go | No edits were lost, although the timeout of main had to go": true,
	} {
		got := artifacts.NamedLosses("report\n## Lost\n" + line + "\n")
		if len(got) == 1 != want || want && (got[0].Path != "a.go" || !got[0].Named) {
			t.Errorf("%q: %+v", line, got)
		}
	}
}

// A line one side only moved, and the result dropped, is named beside another loss of the file.
func TestAMovedLineThatIsDroppedIsNamed(t *testing.T) {
	t.Parallel()
	both := artifacts.BothChanged{Path: "a.go", Task: patchOf("a.go", []string{"name := old(1)"}, []string{"name := mine(1)"}),
		Main: patchOf("a.go", []string{"check(x)", "name := old(1)"}, []string{"name := theirs(1)", "check(x)"})}
	got := artifacts.Losses(conflictOf(both), resolved(patchOf("a.go", []string{"name := theirs(1)", "check(x)"}, []string{"name := ours(1)"})))
	if len(got) != 2 || !got[0].Sure || !strings.Contains(got[0].What, "check(x)") || got[1].Sure {
		t.Errorf("%+v", got)
	}
}

// A word a side took away and the result has again is told beside any other loss of the file.
func TestAWordThatIsBackIsNamed(t *testing.T) {
	t.Parallel()
	both := artifacts.BothChanged{Path: "a.go", Task: patchOf("a.go", []string{"retry twice never again", "name := old(1)"}, []string{"retry thrice never again", "name := mine(1)"}),
		Main: patchOf("a.go", []string{"retry twice never again", "name := old(1)"}, []string{"retry twice again", "name := theirs(1)"})}
	got := artifacts.Losses(conflictOf(both), resolved(patchOf("a.go", []string{"retry twice again", "name := theirs(1)"}, []string{"retry thrice never again", "name := ours(1)"})))
	var what string
	for _, l := range got {
		what += l.What
	}
	if !strings.Contains(what, "never") {
		t.Errorf("%+v", got)
	}
}

// A line that a side made a comment of, or took out of one, is another line than it was.
func TestAMarkOfACommentIsAnEdit(t *testing.T) {
	t.Parallel()
	for name, form := range map[string]string{"go": "// charge(card)", "shell": "# charge(card)", "c": "/* charge(card) */", "sql": "-- charge(card)", "html": "<!-- charge(card) -->", "list": "- charge(card)"} {
		const plain = "charge(card)"
		for way, two := range map[string][2]string{"put": {plain, form}, "taken away": {form, plain}} {
			was, is := two[0], two[1]
			both := artifacts.BothChanged{Path: "a.go", Task: patchOf("a.go", []string{was, "total = 1"}, []string{was, "total = 2"}), Main: patchOf("a.go", []string{was, "total = 1"}, []string{is, "total = 1"})}
			lost := artifacts.Losses(conflictOf(both), resolved(patchOf("a.go", []string{is, "total = 1"}, []string{was, "total = 2"})))
			if len(lost) != 1 || !lost[0].Sure || !strings.Contains(lost[0].What, "charge(card)") {
				t.Errorf("%s %s: %+v", name, way, lost)
			}
			if kept := artifacts.Losses(conflictOf(both), resolved(patchOf("a.go", []string{is, "total = 1"}, []string{is, "total = 2"}))); len(kept) != 0 {
				t.Errorf("%s %s, kept: %+v", name, way, kept)
			}
		}
	}
	// A block is commented out by marks on lines of their own, and a mark comes with another word.
	for name, c := range map[string]struct{ was, is, lost, kept []string }{
		"a block":           {[]string{"charge(card)", "total = 1"}, []string{"/*", "charge(card)", "*/", "total = 1"}, []string{"charge(card)", "total = 2"}, []string{"/*", "charge(card)", "*/", "total = 2"}},
		"a mark and a word": {[]string{"charge(card)", "total = 1"}, []string{"// charge(card, now)", "total = 1"}, []string{"charge(card, now)", "total = 2"}, []string{"// charge(card, now)", "total = 2"}},
	} {
		both := artifacts.BothChanged{Path: "a.go", Task: patchOf("a.go", c.was, []string{"charge(card)", "total = 2"}), Main: patchOf("a.go", c.was, c.is)}
		if got := artifacts.Losses(conflictOf(both), resolved(patchOf("a.go", c.is, c.lost))); len(got) == 0 {
			t.Errorf("%s: nothing named", name)
		}
		if got := artifacts.Losses(conflictOf(both), resolved(patchOf("a.go", c.is, c.kept))); len(got) != 0 {
			t.Errorf("%s, kept: %+v", name, got)
		}
	}
	// The task edits the very line that main made a comment of.
	both := artifacts.BothChanged{Path: "a.go", Task: patchOf("a.go", []string{"charge(card)"}, []string{"charge(card, sum)"}), Main: patchOf("a.go", []string{"charge(card)"}, []string{"// charge(card)"})}
	for line, want := range map[string]bool{"charge(card, sum)": true, "// charge(card, sum)": false} {
		if got := artifacts.Losses(conflictOf(both), resolved(patchOf("a.go", []string{"// charge(card)"}, []string{line}))); len(got) > 0 != want {
			t.Errorf("%s: %+v", line, got)
		}
	}
}

// The later of two days stands for both, the earlier one does not.
func TestTwoDaysOfAReviewAreNoLoss(t *testing.T) {
	t.Parallel()
	day := func(d string) []string { return []string{"reviewed_at: 2026-12-" + d} }
	for name, c := range map[string]struct {
		task, main, result string
		lost               bool
	}{"the task's is later": {"30", "20", "30", false}, "main's is later": {"20", "30", "30", false}, "the earlier is taken": {"20", "30", "20", true}, "the old one is back": {"20", "30", "01", true}} {
		both := artifacts.BothChanged{Path: "a.md", Task: patchOf("a.md", day("01"), day(c.task)), Main: patchOf("a.md", day("01"), day(c.main))}
		change := ""
		if c.main != c.result {
			change = patchOf("a.md", day(c.main), day(c.result))
		}
		if got := artifacts.Losses(conflictOf(both), resolved(change)); len(got) > 0 != c.lost {
			t.Errorf("%s: %+v", name, got)
		}
	}
}

// Where a line stands, what brackets or quotes it, or a sign that is no word may be all an edit was.
func TestAnEditThatChangesNoWordIsAsked(t *testing.T) {
	t.Parallel()
	// The patches hold only what changed: a line a side left alone is in none of them.
	hunk := func(lines ...string) string {
		return "diff --git a/a.go b/a.go\n--- a/a.go\n+++ b/a.go\n@@ -1,9 +1,9 @@\n" + strings.Join(lines, "\n") + "\n"
	}
	const five, six = "-limit = 5", "+limit = 6"
	for name, c := range map[string][3]string{
		"an indent": {"        return total", "    return total", "        return total + tax"}, "quotes": {"version: 1.10", `version: "1.10"`, "version: 1.10 beta"},
		"brackets": {"(a + b) * c", "a + (b * c)", "(a + b) * c + d"}, "a sign": {";extension=curl", "extension=curl", ";extension=curl.so"},
	} {
		was, signs, other := c[0], c[1], c[2]
		for where, x := range map[string]struct {
			task, main, result string
			asked              bool
		}{
			"main's is dropped":                 {hunk(five, six), hunk("-"+was, "+"+signs), hunk("-"+signs, "+"+was, five, six), true},
			"main's is dropped in one line":     {hunk("-"+was, "+"+other), hunk("-"+was, "+"+signs), hunk("-"+signs, "+"+other), true},
			"the task's is dropped":             {hunk("-"+was, "+"+signs), hunk(five, six), "", true},
			"the task's is dropped in one line": {hunk("-"+was, "+"+signs, five, six), hunk("-"+was, "+"+other), hunk(five, six), true},
			"main's stands":                     {hunk(five, six), hunk("-"+was, "+"+signs), hunk(five, six), false},
			"the task's stands":                 {hunk("-"+was, "+"+signs), hunk(five, six), hunk("-"+was, "+"+signs), false},
		} {
			got := artifacts.Losses(conflictOf(artifacts.BothChanged{Path: "a.go", Task: x.task, Main: x.main}), resolved(x.result))
			if len(got) > 0 != x.asked {
				t.Errorf("%s, %s: %+v", name, where, got)
			}
		}
	}
}

// Lines with the same words stand in one file more than once: each of them is counted.
func TestASignIsAskedOfEachOfTwoLinesAlike(t *testing.T) {
	t.Parallel()
	hunk := func(lines ...string) string {
		return "diff --git a/a.go b/a.go\n--- a/a.go\n+++ b/a.go\n@@ -1,9 +1,9 @@\n" + strings.Join(lines, "\n") + "\n"
	}
	const r4, r8, r12 = "    return total", "        return total", "            return total"
	limit := []string{"-limit = 5", "+limit = 6"}
	moved := hunk("-"+r8, "+"+r12, "-"+r4, "+"+r8)
	twice := hunk("-"+r8, "+"+r12, "-"+r8, "+"+r12)
	for name, c := range map[string]struct {
		task, main, result string
		asked              bool
	}{
		"main's second is dropped":        {hunk(limit...), moved, hunk(append([]string{"-" + r8, "+" + r4}, limit...)...), true},
		"the task's second is dropped":    {moved, hunk(limit...), hunk("-"+r8, "+"+r12), true},
		"one of two the same, main's":     {hunk(limit...), twice, hunk(append([]string{"-" + r12, "+" + r8}, limit...)...), true},
		"one of two the same, the task's": {twice, hunk(limit...), hunk("-"+r8, "+"+r12), true},
		// git names no change of the line in the middle.
		"main's, beside each other":       {hunk(limit...), hunk("+"+r12, " "+r8, "-"+r4), hunk(append([]string{"-" + r8, "+" + r4}, limit...)...), true},
		"the task's, beside each other":   {hunk("+"+r12, " "+r8, "-"+r4), hunk(limit...), hunk("-"+r8, "+"+r12), true},
		"main's stand, beside each other": {hunk(limit...), hunk("+"+r12, " "+r8, "-"+r4), hunk(limit...), false},
		"both of main stand":              {hunk(limit...), moved, hunk(limit...), false},
		"both of the task stand":          {moved, hunk(limit...), moved, false},
		"both of the two the same stand":  {twice, hunk(limit...), twice, false},
	} {
		got := artifacts.Losses(conflictOf(artifacts.BothChanged{Path: "a.go", Task: c.task, Main: c.main}), resolved(c.result))
		if len(got) > 0 != c.asked {
			t.Errorf("%s: %+v", name, got)
		}
	}
}
