package artifacts

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
)

// Loss is what of one file a resolution may have lost, What in words for a person. Sure says that the
// result only chose between the sides. Otherwise it holds words of neither where the edit would stand,
// or nothing could be counted, and a reader says whether the edit stands. Named says that the writer of
// the resolution takes it for lost, which a reader judges too.
type Loss struct {
	Path, What  string
	Sure, Named bool
}

// A word is a name, a number or a run of signs that change what code does. What only parts or
// brackets words is none, nor is the mark of a comment: two sentences joined lose nothing by it.
var (
	wordIn     = regexp.MustCompile(`[\p{L}\p{N}_]+|[!=<>+\-*/%&|^~?@$]+`)
	lineMarker = regexp.MustCompile(`^\s*(//+|/\*+|\*+/?|#+|--|[-+]\s|<!--)|\s*(\*/|-->)\s*$`)
	blockMark  = regexp.MustCompile(`^(/\*+|\*+/|<!--|-->)$`)
	reviewedAt = regexp.MustCompile(`^reviewed_at: \d{4}-\d\d-\d\d$`)
)

func wordsIn(line string) []string {
	return wordIn.FindAllString(lineMarker.ReplaceAllString(line, ""), -1)
}

// lossesShown is how many lines of one file a loss names.
const lossesShown = 3

// What a line under "## Lost" says that names no loss, unless it goes on to name one. It may be read
// wrong: what Reel counts does not hang on it.
var (
	nothingLost = regexp.MustCompile(`(?i)^[\W_]*(no edits?|no loss(es)?|none|nothing|n/a|both( edits| sides)?( of .{1,40})? (stand|hold|are kept))\b`)
	yetLost     = regexp.MustCompile(`(?i)\b(except|but|although|though|however|apart|besides|other than|had to|gone|dropped|removed|remains?)\b`)
)

// NamedLosses are the edits a report says under "## Lost" are not in the result, one for each file.
func NamedLosses(summary string) (out []Loss) {
	for _, p := range parts(summary) {
		if p.name != "lost" {
			continue
		}
		for _, l := range p.lines[1:] {
			entry, item := strings.CutPrefix(l.text, "- ")
			path, what, two := strings.Cut(entry, "|")
			if item && two && !blank(what) && (!nothingLost.MatchString(what) || yetLost.MatchString(what)) {
				out = append(out, Loss{Path: strings.Trim(strings.TrimSpace(path), "`"), What: oneLine(what), Named: true})
			}
		}
	}
	return joined(out)
}

// joined has one loss for each file and certainty.
func joined(list []Loss) (out []Loss) {
	for _, l := range list {
		if i := slices.IndexFunc(out, func(x Loss) bool { return x.Path == l.Path && x.Sure == l.Sure }); i >= 0 {
			out[i].What += "; " + l.What
			continue
		}
		out = append(out, l)
	}
	return out
}

// Losses holds the resolved change against what each side did, word by word: a line both sides changed
// stands in the result as neither wrote it, so whole lines cannot tell an edit that is lost from one
// that was joined. It does not see the order of words, nor one that another edit added too.
func Losses(c ConflictContent, change ChangeContent) (out []Loss) {
	count := Unaccounted(c, change)
	patches, names := patchParts(change.Patch)
	// What a reader or a person says of a file nobody can count holds for the file as it is now.
	ask := func(path, what string) {
		digest := Digest([]byte(patches[path]))
		out = append(out, Loss{Path: path, What: what + " (asked of its change " + digest[len(digest)-8:] + ")"})
	}
	for _, path := range count.Dropped {
		ask(path, "what the task did to it is not in the result")
	}
	for _, path := range count.Modes {
		out = append(out, Loss{Path: path, What: "its mode is not the one the two sides make of it", Sure: true})
	}
	const uncounted = "its lines cannot be counted: do the edits of both sides stand?"
	for _, f := range c.Files {
		if !slices.ContainsFunc(c.Both, func(b BothChanged) bool { return b.Path == f.Path }) {
			ask(f.Path, uncounted)
		}
	}
	for _, f := range c.Both {
		// What git merged with no conflict and nobody touched since holds both.
		if !slices.Contains(count.Otherwise, f.Path) && !slices.ContainsFunc(c.Files, func(x ConflictFile) bool { return x.Path == f.Path }) {
			continue
		}
		if part, whole := cleanPart(patches[f.Path]); !countable(f, part, whole) {
			ask(f.Path, uncounted)
		} else {
			var others []placed
			for _, name := range names {
				if name != f.Path {
					others = append(others, linesOf(patches[name]).added...)
				}
			}
			out = append(out, lostWords(f.Path, linesOf(f.Task), linesOf(f.Main), linesOf(part), others)...)
		}
	}
	for _, path := range count.Outside {
		if !strings.Contains(headerOf(patches[path]), "\nnew file mode ") {
			ask(path, "the task did not change it and the resolution does: is an edit of the base branch undone?")
		}
	}
	return joined(out)
}

// reading gives the words of a line as the sides are compared by them. Where a side put a mark before a
// line or took it away, as one that makes code a comment does, the mark is a word of every line that
// begins as that one, and one that opens or closes a comment on a line of its own is a word always. A day
// a document was last looked at is none where the result has the later of two.
func reading(task, main, result fileLines) func(line string) []string {
	marked, latest := map[string]bool{}, ""
	for _, side := range []fileLines{task, main} {
		for _, a := range side.added {
			if reviewedAt.MatchString(a.line) {
				latest = max(latest, a.line)
			}
			words := wordsIn(a.line)
			if len(words) > 0 && slices.ContainsFunc(side.removed, func(r placed) bool {
				was := wordsIn(r.line)
				return len(was) > 0 && was[0] == words[0] && lineMark(r.line) != lineMark(a.line) && alike(was, words) && alike(words, was)
			}) {
				marked[words[0]] = true
			}
		}
	}
	dated := holds(result.added, latest) || holds(main.added, latest) && !holds(result.removed, latest)
	return func(line string) []string {
		words, mark := wordsIn(line), lineMark(line)
		switch {
		case dated && reviewedAt.MatchString(line):
			return nil
		case len(words) == 0 && blockMark.MatchString(mark):
			return []string{mark + " "}
		case len(words) > 0 && marked[words[0]]:
			return append(words, strings.TrimSpace(mark+" "+words[0])+" ")
		}
		return words
	}
}

func lineMark(line string) string { return strings.TrimSpace(lineMarker.FindString(line)) }

// lostWords compares how often each word stands in the result with how often the two sides together
// make it, all counted from the file they parted from: a loss that is sure, one in doubt, or none.
// others are lines added to other files.
func lostWords(path string, task, main, result fileLines, others []placed) (out []Loss) {
	read := reading(task, main, result)
	mine, theirs, got := wordCount(task, read), wordCount(main, read), wordCount(result, read)
	shared := map[string]int{}
	for _, l := range task.added {
		if holds(main.added, l.line) {
			for _, w := range read(l.line) {
				shared[w]++
			}
		}
	}
	words := map[string]bool{}
	lacks, back, foreign := map[string]bool{}, map[string]bool{}, map[string]bool{}
	for _, count := range []map[string]int{mine, theirs, got} {
		for w := range count {
			words[w] = true
			m, k := theirs[w], mine[w]
			low, high := m+k-shared[w], m+k
			switch {
			case m > 0 && k > 0:
				low = min(low, max(m, k))
			case m < 0 && k < 0:
				high = min(m, k)
			}
			stands := got[w] + m
			lacks[w] = stands < low
			back[w] = stands > high && (m < 0 || k < 0)
			foreign[w] = stands > high && !back[w]
		}
	}
	// Written by neither side, with a word of neither.
	var own []string
	for _, l := range result.added {
		if !holds(task.added, l.line) && !holds(main.added, l.line) && slices.ContainsFunc(read(l.line), func(w string) bool { return foreign[w] }) {
			own = append(own, l.line)
		}
	}
	said, told := map[bool][]string{}, map[string]bool{}
	for _, side := range []struct {
		lines          []placed
		words          map[string]bool
		added, neither bool
		form           string
	}{
		{main.added, lacks, true, false, "words of a line of the base branch are not in the result: %q"},
		{task.added, lacks, true, false, "words of a line of the task are not in the result: %q"},
		{main.removed, back, false, false, "the base branch took a line away and the result has its words: %q"},
		{task.removed, back, false, false, "the task took a line away and the result has its words: %q"},
		{result.removed, lacks, false, true, "the resolution took away what neither side did: %q"},
	} {
		for _, l := range side.lines {
			words := read(l.line)
			stands := holds(result.added, l.line) || holds(main.added, l.line) && !holds(result.removed, l.line)
			named := 0
			for _, w := range words {
				if side.words[w] {
					named++
				}
			}
			// A word that is gone may be all an edit was; a line that is back is so with most of its words.
			if named == 0 || !side.added && !side.neither && 2*named < len(words) || side.added && (stands || holds(main.removed, l.line) && holds(task.removed, l.line)) || side.neither && holds(main.added, l.line) {
				continue
			}
			for _, w := range words {
				told[w] = true
			}
			sure := !holds(others, l.line) && !slices.ContainsFunc(own, func(line string) bool { return alike(words, read(line)) })
			said[sure] = append(said[sure], fmt.Sprintf(side.form, strings.TrimSpace(l.line)))
		}
	}
	// A word out of count that no line above holds is told by itself, with what is sure where that is.
	var rest []string
	for w := range words {
		if !told[w] && (lacks[w] || back[w]) {
			rest = append(rest, w)
		}
	}
	if slices.Sort(rest); len(rest) > 0 {
		sure := len(said[true]) > 0
		said[sure] = append(said[sure], fmt.Sprintf("these words do not stand as often as both sides make them: %q", strings.Join(rest, " ")))
	}
	// An edit that changes no word, such as where a line stands or what brackets it, is asked about where
	// its very line stands in the result less often than both sides make it. Of lines alike that move
	// together git names only the first and the last, so what the result took away is looked at too.
	line := func(l string) []string { return []string{l} }
	both := fileLines{added: slices.Concat(main.added, task.added), removed: slices.Concat(main.removed, task.removed)}
	made, there, since := wordCount(both, line), wordCount(main, line), wordCount(result, line)
	was := map[string][]string{}
	for _, r := range slices.Concat(both.removed, result.added) {
		w := strings.Join(read(r.line), " ")
		was[w] = append(was[w], r.line)
	}
	for _, a := range slices.Concat(both.added, result.removed) {
		w := strings.Join(read(a.line), " ")
		if w != "" && there[a.line]+since[a.line] < made[a.line] && slices.ContainsFunc(was[w], func(r string) bool { return r != a.line }) {
			said[false] = append(said[false], fmt.Sprintf("this line stands in the result with other signs or in another place than the sides make it: %q", strings.TrimSpace(a.line)))
		}
	}
	for _, sure := range []bool{true, false} {
		lines := said[sure]
		if len(lines) == 0 {
			continue
		}
		slices.Sort(lines)
		lines = slices.Compact(lines)
		var shown []string
		for _, line := range lines[:min(len(lines), lossesShown)] {
			shown = append(shown, shortened(line, lostLine))
		}
		what := strings.Join(shown, "; ")
		if n := len(lines) - lossesShown; n > 0 {
			what += fmt.Sprintf("; and %d more lines", n)
		}
		// A word on this loss is no word on another one that reads alike where it is cut.
		if what != strings.Join(lines, "; ") {
			digest := Digest([]byte(strings.Join(lines, "\n")))
			what += " (all of it is " + digest[len(digest)-8:] + ")"
		}
		out = append(out, Loss{Path: path, What: what, Sure: sure})
	}
	return out
}

// alike says that a line holds at least half of the words.
func alike(words, line []string) bool {
	n := 0
	for _, w := range words {
		if slices.Contains(line, w) {
			n++
		}
	}
	return 2*n >= len(words)
}

func holds(lines []placed, line string) bool {
	return slices.ContainsFunc(lines, func(l placed) bool { return strings.TrimSpace(l.line) == strings.TrimSpace(line) })
}

// wordCount is how much more often each word stands in a file after a change than before it.
func wordCount(f fileLines, read func(string) []string) map[string]int {
	out := map[string]int{}
	for _, l := range f.added {
		for _, w := range read(l.line) {
			out[w]++
		}
	}
	for _, l := range f.removed {
		for _, w := range read(l.line) {
			out[w]--
		}
	}
	return out
}
