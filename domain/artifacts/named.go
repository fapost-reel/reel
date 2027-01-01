package artifacts

import (
	"cmp"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// What a verification may leave open is what the documents of the task asked to be proven, so that a row
// of the agent's own making stops no run. A name is compared and never read for what it says.

// theGoal stands for what a brief asks in prose, which Criteria does not read.
const theGoal = "The goal of the task"

var (
	// Marks of bold and code alone: an underscore or a star inside a name is a part of it.
	boldMarks = strings.NewReplacer("**", "", "__", "", "`", "")
	nameMarks = strings.NewReplacer(`\|`, "/", "|", "/", "*", "", "_", "", "`", "")
	// The box of an item of a task list is no part of what the item asks.
	taskBox = regexp.MustCompile(`^\[[ xX]\] *`)
	// A label with letters that a name begins with, such as "AC-02". Without a hyphen only punctuation may
	// follow it, so that "T1 routes wait" has none.
	nameLabel = regexp.MustCompile(`^(?:([a-z]{1,4}-\d+)(?:[^\w-]|$)|([a-z]{1,4}\d+)(?:[:.)]|$))`)
)

// Risks are the first cells of the rows of every table whose first header cell is "What can break".
func Risks(content []byte) (out []string) {
	in := false
	for raw := range strings.SplitSeq(string(content), "\n") {
		line := strings.TrimSpace(raw)
		switch {
		case !strings.HasPrefix(line, "|"):
			in = false
		case !in:
			in = strings.TrimSpace(riskMarks.Replace(cellsOf(line)[0])) == riskHeader
		case !riskRule.MatchString(line):
			if first := strings.TrimSpace(boldMarks.Replace(cellsOf(line)[0])); first != "" {
				out = append(out, first)
			}
		}
	}
	return out
}

// Names are what a verification may leave open: the criteria and the risks of the brief and of the other
// documents, and the goal where the brief names no criterion of its own. No name holds a bar, which no
// field of a row can.
func Names(brief []byte, others ...[]byte) (out []string) {
	add := func(name string) {
		name = taskBox.ReplaceAllString(oneLine(strings.ReplaceAll(strings.ReplaceAll(name, `\|`, "/"), "|", "/")), "")
		if name != "" && !slices.ContainsFunc(out, func(x string) bool { return nameKey(x) == nameKey(name) }) {
			out = append(out, name)
		}
	}
	for _, content := range append([][]byte{brief}, others...) {
		for _, name := range append(Criteria(content), Risks(content)...) {
			add(name)
		}
	}
	if len(Criteria(brief)) == 0 {
		add(theGoal)
	}
	return out
}

func nameKey(name string) string {
	return strings.ToLower(taskBox.ReplaceAllString(oneLine(nameMarks.Replace(name)), ""))
}

func labelOf(key string) string {
	m := nameLabel.FindStringSubmatch(key)
	if m == nil {
		return ""
	}
	return m[1] + m[2]
}

// listed is the one of names that what stands for, in the form names are compared in: by its words, or by
// a label that no other of them begins with.
func listed(names []string, what string) (string, bool) {
	key := nameKey(what)
	if slices.ContainsFunc(names, func(n string) bool { return nameKey(n) == key }) {
		return key, true
	}
	label, found := labelOf(key), ""
	if label == "" {
		return key, false
	}
	for _, n := range names {
		if other := nameKey(n); labelOf(other) == label {
			if found != "" && found != other {
				return key, false
			}
			found = other
		}
	}
	if found == "" {
		return key, false
	}
	return found, true
}

// Worded is the name of the documents that what stands for: by its words, else every one that has its
// label, else what itself.
func Worded(names []string, what string) string {
	key := nameKey(what)
	if i := slices.IndexFunc(names, func(n string) bool { return nameKey(n) == key }); i >= 0 {
		return names[i]
	}
	var all []string
	for _, n := range names {
		if label := labelOf(key); label != "" && labelOf(nameKey(n)) == label && !slices.Contains(all, n) {
			all = append(all, n)
		}
	}
	return cmp.Or(strings.Join(all, " / "), what)
}

// begun says that what has a label that some name begins with, one of them or several.
func begun(names []string, what string) bool {
	label := labelOf(nameKey(what))
	return label != "" && slices.ContainsFunc(names, func(n string) bool { return labelOf(nameKey(n)) == label })
}

// Mentions says that a text names a criterion: by its name, or by the label its name begins with, each as
// whole words, so that "AC-1" is not in "AC-10". It only suggests what a person may mean to take back.
func Mentions(text, name string) bool {
	in, key := nameKey(text), nameKey(name)
	return holdsWords(in, key) || holdsWords(in, labelOf(key))
}

func holdsWords(text, words string) bool {
	part := func(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }
	for at := 0; words != ""; {
		i := strings.Index(text[at:], words)
		if i < 0 {
			break
		}
		at += i
		before, _ := utf8.DecodeLastRuneInString(text[:at])
		after, _ := utf8.DecodeRuneInString(text[at+len(words):])
		if !part(before) && !part(after) {
			return true
		}
		_, size := utf8.DecodeRuneInString(text[at:])
		at += size
	}
	return false
}

// AcceptedRow is the row that says what a person accepted on the page, in their words.
func AcceptedRow(what, words string) string { return "- accepted | " + what + " | " + words }

// checkNamed holds rows to what a person accepted on the page and, where asked, to the names of the
// documents. It tells all that is wrong at once, since a stage has few attempts.
func checkNamed(rows []Row, asked Asked) error {
	// A press on a name the documents no longer list is still owed.
	known := slices.Clone(asked.Names)
	for _, p := range asked.Accepted {
		if _, ok := listed(known, p.What); !ok {
			known = append(known, p.What)
		}
	}
	same := func(a, b string) bool {
		x, _ := listed(known, a)
		y, _ := listed(known, b)
		return x == y
	}
	// A row is of the press of its very words, else of one its label stands for.
	of := func(p Accepted, r Row) bool {
		if nameKey(p.What) == nameKey(r.What) {
			return true
		}
		return !slices.ContainsFunc(asked.Accepted, func(x Accepted) bool { return nameKey(x.What) == nameKey(r.What) }) && same(p.What, r.What)
	}
	says := func(p Accepted, r Row) bool {
		return r.Word == "broken" || r.Word == "accepted" && r.Proof == oneLine(p.Words)
	}
	var owed, unnamed []string
	given := make([]bool, len(asked.Accepted))
	for _, r := range rows {
		pressed, fits := false, false
		for i, p := range asked.Accepted {
			if !of(p, r) {
				continue
			}
			pressed = true
			if says(p, r) {
				given[i], fits = true, true
			}
		}
		switch {
		case pressed && !fits:
			// Told below with the row to write.
			owed = append(owed, fmt.Sprintf("take out or rewrite the row `- %s` of %q", r.Word, r.What))
		case pressed:
		case r.Word == "accepted" && slices.ContainsFunc(asked.TakenBack, func(p Accepted) bool {
			return r.Proof == oneLine(p.Words) && (nameKey(p.What) == nameKey(r.What) || same(p.What, r.What))
		}):
			// An earlier report still says it, and that the person agreed something else would let it through.
			owed = append(owed, fmt.Sprintf("the person took back what they had accepted as %q: take out or rewrite that row, and judge it anew", r.What))
		case r.Word == "accepted" && !asked.Agreed:
			// Told with the rest: a pressed name worded anew lands here, and the row to write is told below.
			owed = append(owed, fmt.Sprintf("the row of %q says accepted, and no person agreed anything about it", r.What))
		case asked.Named && (r.Word == "unproven" || r.Word == "ci"):
			// A label that two documents word differently still names what they asked. A press is matched
			// more narrowly, above, so that it covers no other.
			if _, ok := listed(asked.Names, r.What); !ok && !begun(asked.Names, r.What) {
				unnamed = append(unnamed, fmt.Sprintf("%q", r.What))
			}
		}
	}
	for i, p := range asked.Accepted {
		if !given[i] || slices.ContainsFunc(rows, func(r Row) bool { return of(p, r) && !says(p, r) }) {
			owed = append(owed, fmt.Sprintf("the person accepted %q on the page: its row is `%s`, or `- broken` where a fault is shown", p.What, AcceptedRow(p.What, p.Words)))
		}
	}
	var why []string
	why = append(why, owed...)
	if len(unnamed) > 0 {
		why = append(why, "no document of the task named "+strings.Join(unnamed, ", ")+". What no criterion and no risk asks for gets no row at all, "+
			"`broken` included unless a fault is shown: write it under `## Not checked`. A row `unproven` or `ci` names one of these, by its words or its label: "+
			`"`+strings.Join(asked.Names, `", "`)+`"`)
	}
	if len(why) == 0 {
		return nil
	}
	return errors.New(NoGrounds + ": mend all of this, then make `result` and `judged` follow from the rows that stay. " + strings.Join(why, "; "))
}
