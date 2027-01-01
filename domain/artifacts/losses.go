package artifacts

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
)

// Loss is what of one file a resolution may have lost, What in words for a person. Sure says that the
// result only chose between the sides. Otherwise it holds words of neither where the edit would stand,
// or nothing could be counted, and a reader says whether the edit stands.
type Loss struct {
	Path, What string
	Sure       bool
}

// A word is a name, a number or a run of signs that change what code does. What only parts or
// brackets words is none, nor is the mark of a comment: two sentences joined lose nothing by it.
var (
	wordIn     = regexp.MustCompile(`[\p{L}\p{N}_]+|[!=<>+\-*/%&|^~?@$]+`)
	lineMarker = regexp.MustCompile(`^\s*(//+|/\*+|\*+/?|#+|--|[-+]\s|<!--)`)
)

func wordsIn(line string) []string {
	return wordIn.FindAllString(lineMarker.ReplaceAllString(line, ""), -1)
}

// lossesShown is how many lines of one file a loss names.
const lossesShown = 3

// What a line under "## Lost" says that names no loss: the whole of it, or its beginning with no
// exception after it.
var (
	nothingLost = regexp.MustCompile(`(?i)^[\W_]*((none|nothing|n/a)[\W_]*$|(no edits?|nothing) (is|are|was|were) lost\b)`)
	exception   = regexp.MustCompile(`(?i)\b(except|but|apart|only|other than|besides)\b`)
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
			if item && two && !blank(what) && (!nothingLost.MatchString(what) || exception.MatchString(what)) {
				out = append(out, Loss{Path: strings.Trim(strings.TrimSpace(path), "`"), What: oneLine(what), Sure: true})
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

// TakenOut are the lines of a resolution that hold an edit, of either side or of both in words of its
// own, and that what was written after its reading lacks. Every other line of a file may change.
func TakenOut(c ConflictContent, read, written ChangeContent) (out []string) {
	before, _ := patchParts(read.Patch)
	after, _ := patchParts(written.Patch)
	paths := []string{}
	for _, f := range c.Files {
		paths = append(paths, f.Path)
	}
	for _, f := range c.Both {
		if !slices.Contains(paths, f.Path) {
			paths = append(paths, f.Path)
		}
	}
	for _, path := range paths {
		var main fileLines
		for _, f := range c.Both {
			if f.Path == path {
				main = linesOf(f.Main)
			}
		}
		was, is := linesOf(before[path]), linesOf(after[path])
		for _, l := range slices.Concat(was.added, main.added) {
			// The date of the last look at a document is the stage's to set.
			edit := more(was, l.line) > 0 || more(main, l.line) > 0
			if edit && len(wordsIn(l.line)) > 0 && !strings.HasPrefix(l.line, "reviewed_at: ") && more(was, l.line) > more(is, l.line) {
				out = append(out, path+": "+shortened(strings.TrimSpace(l.line), lostLine))
			}
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// more is how much more often a line stands in a file after a change than before it.
func more(f fileLines, line string) (n int) {
	for _, l := range f.added {
		if l.line == line {
			n++
		}
	}
	for _, l := range f.removed {
		if l.line == line {
			n--
		}
	}
	return n
}

// lostWords compares how often each word stands in the result with how often the two sides together
// make it, all counted from the file they parted from: a loss that is sure, one in doubt, or none.
// others are lines added to other files.
func lostWords(path string, task, main, result fileLines, others []placed) (out []Loss) {
	mine, theirs, got := wordCount(task), wordCount(main), wordCount(result)
	shared := map[string]int{}
	for _, l := range task.added {
		if holds(main.added, l.line) {
			for _, w := range wordsIn(l.line) {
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
		if !holds(task.added, l.line) && !holds(main.added, l.line) && slices.ContainsFunc(wordsIn(l.line), func(w string) bool { return foreign[w] }) {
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
			words := wordsIn(l.line)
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
			sure := !holds(others, l.line) && !slices.ContainsFunc(own, func(line string) bool { return alike(words, wordsIn(line)) })
			said[sure] = append(said[sure], fmt.Sprintf(side.form, strings.TrimSpace(l.line)))
		}
	}
	// A word out of count that no line above holds is told by itself.
	var rest []string
	for w := range words {
		if !told[w] && (lacks[w] || back[w] && len(said) == 0) {
			rest = append(rest, w)
		}
	}
	if slices.Sort(rest); len(rest) > 0 {
		said[false] = append(said[false], fmt.Sprintf("these words do not stand as often as both sides make them: %q", strings.Join(rest, " ")))
	}
	for _, sure := range []bool{true, false} {
		lines := said[sure]
		if len(lines) == 0 {
			continue
		}
		slices.Sort(lines)
		lines = slices.Compact(lines)
		var shown []string
		cut := len(lines) > lossesShown
		for _, line := range lines[:min(len(lines), lossesShown)] {
			shown = append(shown, shortened(line, lostLine))
			cut = cut || shown[len(shown)-1] != line
		}
		what := strings.Join(shown, "; ")
		if n := len(lines) - lossesShown; n > 0 {
			what += fmt.Sprintf("; and %d more lines", n)
		}
		// A word on this loss is no word on another one that reads alike where it is cut.
		if cut {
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
func wordCount(f fileLines) map[string]int {
	out := map[string]int{}
	for _, l := range f.added {
		for _, w := range wordsIn(l.line) {
			out[w]++
		}
	}
	for _, l := range f.removed {
		for _, w := range wordsIn(l.line) {
			out[w]--
		}
	}
	return out
}
