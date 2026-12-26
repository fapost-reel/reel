package artifacts

import (
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/fapost-reel/reel/domain/jigformat"
)

// Finding is one thing a report of a review, or of a change, names.
type Finding struct{ Severity, Where, Summary string }

// Verdict is what a reader says of a finding that was repaired.
type Verdict struct {
	ID       string
	Repaired bool
	Evidence string
	// Label is what stands after the number to say which finding it is, "" for nothing. Names holds it
	// against the finding.
	Label string
}

// ReviewContent is what Reel reads of a review.
type ReviewContent struct {
	Findings      []Finding
	Verdicts      []Verdict
	Consolidation string
}

var (
	severities = []string{"P0", "P1", "P2", "P3"}
	statuses   = []string{"open", "fixed", "closed", "deferred", "dismissed"}
	// What a line starts with that is meant as a finding, or as a word on one.
	severityWord = regexp.MustCompile(`(?i)^P[0-3]($|[^0-9A-Za-z])`)
	noticedWord  = regexp.MustCompile(`(?i)^P[0-9]($|[^0-9A-Za-z])`)
	idWord       = regexp.MustCompile(`(?i)^F[0-9]+($|[^0-9A-Za-z])`)
	findingID    = regexp.MustCompile(`^F[0-9]+$`)
	numbered     = regexp.MustCompile(`^[0-9]+[.)]`)
	// An address without "://" that a browser or a mail program would follow.
	address = regexp.MustCompile(`(?i)^(javascript|vbscript|data|file|mailto|https?|ssh|git):`)
	// What an empty list of findings says.
	noneWord = regexp.MustCompile(`(?i)^[\W_]*(none|nothing|n/a|no (new |other |further )?(findings|issues))($|[^A-Za-z0-9])`)
	// A severity anywhere in a text, and the sentence that there is none of it.
	severityIn = regexp.MustCompile(`(?i)\bP[0-3]\b`)
	noSeverity = regexp.MustCompile(`(?i)\bno P[0-3]((, | or | and |/)P[0-3])*( (findings?|issues?|found))* *([.\n]|$)`)
	// The number of a finding in the line of its verdict, alone or followed by one label, set off by
	// brackets, a comma, a colon or a dash with spaces.
	judged = regexp.MustCompile("^(F[0-9]+)[*`]*(?: *\\((.*)\\)| *[,:](.*)| +[-–—] (.*))?$")
	// The line of a place in a file, whose number names no finding.
	placeLine = regexp.MustCompile(`([A-Za-z_]\.[A-Za-z]+):[0-9]+`)
	leadingID = regexp.MustCompile(`(?i)^F[0-9]+`)
	labelWord = regexp.MustCompile(`[A-Za-z0-9]+`)
	// The words of a label that may speak of the state of a finding, though the finding says them too.
	doubtWords = strings.Fields("not no never none cannot without unrepaired unfixed unresolved unchanged repair repairs repaired " +
		"fix fixes fixed open opened reopen reopened closed resolved still yet only part partly partial partially half almost mostly " +
		"nearly remain remains remaining broken fail fails failing failed failure failures persist persists pending todo wip " +
		"incomplete unclear unsure maybe probably except but deferred skipped dismissed wrong regression regressed " +
		"nothing unverified untested unchecked undone")
	// The words of a label that say nothing.
	smallWords = strings.Fields("a an the of in on at to for from by with vs versus and or is are was were when where its")
	// Words that take "repaired" back when it follows them: a denial within three words, a part at once.
	denials     = strings.Fields("not never no none cannot isnt wasnt arent werent hasnt havent hadnt doesnt didnt cant couldnt wont aint")
	sentenceEnd = regexp.MustCompile(`[.;]\s`)
	inPart      = strings.Fields("only part partly partial partially half almost mostly nearly")
)

// quotedLimit is how much of a line that was not taken its refusal quotes.
const quotedLimit = 300

// VerdictForm is how the verdict on a finding is written, told to whoever wrote one that was not taken.
func VerdictForm(id string) string {
	return fmt.Sprintf(`write the line as "- %s | repaired | what shows it", or "not repaired" in place of "repaired", with nothing but the number in the first part`, id)
}

// ParseReview reads a review. It refuses one that it cannot read in full: a finding passed over
// would read as a clean report. Verdicts are not held against the findings so far here.
func ParseReview(content []byte) (ReviewContent, error) {
	bad := func(format string, args ...any) (ReviewContent, error) {
		return ReviewContent{}, fmt.Errorf("artifacts: the review "+format, args...)
	}
	if err := Check(Review, content); err != nil {
		return ReviewContent{}, err
	}
	text := markdown(string(content))
	list, ok := under(text, "findings")
	if !ok {
		return bad("has no section ## Findings")
	}
	var out ReviewContent
	for _, l := range list {
		// What stands below a finding, indented or in a block of code, is its detail, unless it is a
		// finding itself outside the code: passed over, a nested P1 would read as clean.
		detail := l.fenced || indented(l.text)
		if !severityWord.MatchString(bare(l.text)) {
			continue
		}
		f, ok := findingLine(strings.TrimLeft(l.text, " \t"))
		if detail && len(out.Findings) > 0 && (l.fenced || !ok) {
			continue
		}
		if !ok || detail {
			return bad(`has a finding that is not in the form: %q; write it as "- P1 | src/cart.go:42 | what is wrong"`, Quoted(l.text))
		}
		out.Findings = append(out.Findings, f)
	}
	// Words in place of the list may hide a finding.
	if said := strings.TrimSpace(join(list)); len(out.Findings) == 0 && said != "" && (!noneWord.MatchString(said) || severityIn.MatchString(noSeverity.ReplaceAllString(said, ""))) {
		return bad("lists no finding in the form and does not say None: %q", said)
	}
	front := jigformat.ParseDocument(content)
	number, _ := front.Get("findings")
	if n, err := strconv.Atoi(number); err != nil || n != len(out.Findings) {
		return bad("names %q findings in its front matter and lists %d", number, len(out.Findings))
	}
	verdicts, _ := under(text, "each repaired finding")
	for _, l := range verdicts {
		word := bare(l.text)
		if l.fenced || indented(l.text) || !idWord.MatchString(word) || word == l.text && !strings.Contains(word, "|") {
			continue
		}
		v, ok := verdictLine(l.text)
		form := VerdictForm(strings.ToUpper(leadingID.FindString(word)))
		if !ok {
			return bad("has a verdict that is not in the form: %q; %s", Quoted(l.text), form)
		}
		if v.contradicted() {
			return bad("has a verdict whose evidence says the other one: %q; say there only what shows it, or judge the finding the other way", Quoted(l.text))
		}
		if slices.ContainsFunc(out.Verdicts, func(x Verdict) bool { return x.ID == v.ID }) {
			return bad("has a finding judged twice: %q; %s", Quoted(l.text), form)
		}
		out.Verdicts = append(out.Verdicts, v)
	}
	blocking := slices.ContainsFunc(out.Findings, func(f Finding) bool { return f.Severity == "P0" || f.Severity == "P1" }) ||
		slices.ContainsFunc(out.Verdicts, func(v Verdict) bool { return !v.Repaired })
	if DidNotPass(Review, content) != blocking {
		return bad("is failed exactly when it has a P0, a P1 or a finding that is not repaired")
	}
	kept, _ := under(text, "for consolidation")
	out.Consolidation = strings.TrimSpace(join(kept))
	if strings.EqualFold(strings.TrimSuffix(out.Consolidation, "."), "none") {
		out.Consolidation = ""
	}
	return out, nil
}

// item is what follows the mark of a list item that is not indented.
func item(line string) (string, bool) {
	rest, ok := strings.CutPrefix(line, "- ")
	if !ok {
		rest, ok = strings.CutPrefix(line, "* ")
	}
	return rest, ok
}

// findingLine reads "- <severity> | <place> | <summary>".
func findingLine(line string) (Finding, bool) {
	rest, ok := item(line)
	parts := strings.SplitN(rest, "|", 3)
	if !ok || len(parts) != 3 {
		return Finding{}, false
	}
	f := Finding{Severity: unmarked(parts[0]), Where: strings.TrimSpace(strings.Trim(strings.TrimSpace(parts[1]), "`")), Summary: oneLine(parts[2])}
	f.Where = oneLine(f.Where)
	return f, slices.Contains(severities, f.Severity) && f.Summary != "" && inProject(f.Where)
}

// verdictLine reads "- F<n> | repaired or not repaired | <why>", where a plain label may follow the
// number. What can be read two ways is not taken: an open finding must never read as repaired.
func verdictLine(line string) (Verdict, bool) {
	rest, ok := item(line)
	parts := strings.SplitN(rest, "|", 3)
	if !ok || len(parts) != 3 {
		return Verdict{}, false
	}
	first := judged.FindStringSubmatch(unmarked(parts[0]))
	if first == nil {
		return Verdict{}, false
	}
	label := oneLine(first[2] + first[3] + first[4])
	if !plain(label) {
		return Verdict{}, false
	}
	word := strings.ToLower(unmarked(parts[1]))
	v := Verdict{ID: first[1], Repaired: word == "repaired", Evidence: oneLine(parts[2]), Label: label}
	return v, (v.Repaired || word == "not repaired") && v.Evidence != ""
}

// Names reports whether the label only repeats words of the finding. Any other word may say how the
// finding stands, or be of another finding, and no list holds all of those.
func (v Verdict) Names(x LedgerEntry) bool {
	words := func(text string) []string { return labelWord.FindAllString(strings.ToLower(text), -1) }
	said := words(x.Where + " " + x.Summary)
	return !slices.ContainsFunc(words(v.Label), func(word string) bool {
		return !slices.Contains(smallWords, word) && !slices.Contains(said, word)
	})
}

// contradicted reports whether the evidence gives the other verdict too. It is read as words, whatever marks
// stand among them. "Repaired" is taken back by a denial wherever it stands: a line refused for
// nothing costs an attempt, and an open finding read as repaired costs the finding.
func (v Verdict) contradicted() bool {
	bare := strings.NewReplacer("'", "", "’", "", "`", "").Replace(strings.ToLower(v.Evidence))
	split := func(text string) []string {
		return strings.FieldsFunc(text, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
	}
	if !v.Repaired {
		return slices.Equal(split(bare), []string{"repaired"})
	}
	return slices.ContainsFunc(sentenceEnd.Split(bare, -1), func(sentence string) bool { return denied(split(sentence)) })
}

// denied reports whether the words of a sentence take "repaired" back.
func denied(words []string) bool {
	for i, word := range words {
		if word == "unrepaired" || word == "unfixed" {
			return true
		}
		if word != "repaired" && word != "fixed" {
			continue
		}
		before := words[:i]
		if slices.ContainsFunc(before[max(0, i-4):], func(w string) bool { return slices.Contains(denials, w) }) ||
			i > 0 && slices.Contains(inPart, before[i-1]) {
			return true
		}
	}
	return false
}

// plain reports whether a label speaks of one finding and not of how it stands, as far as the line
// alone tells.
func plain(label string) bool {
	if strings.ContainsAny(label, "?!;") || strings.Contains(strings.ToLower(label), "n't") ||
		strings.ContainsFunc(label, func(r rune) bool { return r > unicode.MaxASCII }) {
		return false
	}
	return !slices.ContainsFunc(labelWord.FindAllString(placeLine.ReplaceAllString(label, "$1"), -1), func(word string) bool {
		// A number of its own, or that of another finding.
		return word[0] >= '0' && word[0] <= '9' || findingID.MatchString(strings.ToUpper(word)) ||
			slices.Contains(doubtWords, strings.ToLower(word))
	})
}

// Quoted is the start of a line, as much of it as a refusal holds.
func Quoted(line string) string {
	if runes := []rune(line); len(runes) > quotedLimit {
		return string(runes[:quotedLimit])
	}
	return line
}

// inProject reports whether a place can be one in the project: it becomes text that people and
// agents follow, so not a path out of it and not an address.
func inProject(place string) bool {
	path, _, _ := strings.Cut(place, ":")
	parts := strings.FieldsFunc(path, func(r rune) bool { return r == '/' || r == '\\' })
	return place != "" && !strings.HasPrefix(place, "/") && !strings.HasPrefix(place, `\`) && !strings.HasPrefix(place, "~") &&
		!slices.Contains(parts, "..") && !strings.Contains(place, "://") && !address.MatchString(place)
}

func unmarked(s string) string { return strings.Trim(s, " \t*`") }

func oneLine(s string) string { return strings.Join(strings.Fields(s), " ") }

func indented(line string) bool { return strings.HasPrefix(line, " ") || strings.HasPrefix(line, "\t") }

// bare is a line without the marks that may stand before its first word.
func bare(line string) string {
	for {
		rest := numbered.ReplaceAllString(strings.TrimLeft(line, " \t-*+#|>_`[(~"), "")
		if rest == line {
			return line
		}
		line = rest
	}
}

// textLine is a line of a Markdown text, and whether it stands in a block of code.
type textLine struct {
	text   string
	fenced bool
}

// markdown cuts a text into its lines. A block of code that is never closed is none, so that it
// hides nothing.
func markdown(text string) []textLine {
	var out []textLine
	for line := range strings.SplitSeq(strings.ReplaceAll(text, "\r\n", "\n"), "\n") {
		out = append(out, textLine{text: line})
	}
	open, fence := 0, ""
	for i, l := range out {
		code := strings.TrimLeft(l.text, " ")
		marker := code[:len(code)-len(strings.TrimLeft(code, "`~"))]
		switch {
		case fence == "":
			if len(marker) >= 3 && strings.Count(marker, marker[:1]) == len(marker) &&
				(marker[0] == '~' || !strings.Contains(code[len(marker):], "`")) {
				open, fence = i, marker
			}
		case strings.HasPrefix(marker, fence) && strings.TrimSpace(code[len(marker):]) == "":
			for j := open; j <= i; j++ {
				out[j].fenced = true
			}
			fence = ""
		}
	}
	return out
}

// heading is the level of a heading and its name in lower case, or 0.
func (l textLine) heading() (int, string) {
	rest := strings.TrimLeft(l.text, "#")
	level := len(l.text) - len(rest)
	if l.fenced || level == 0 || !strings.HasPrefix(rest, " ") {
		return 0, ""
	}
	return level, strings.ToLower(strings.Trim(rest, " \t#:*"))
}

// under are the lines of every section of level two with the name, and whether there is one. A
// heading that reads as a finding does not end a section.
func under(text []textLine, name string) (out []textLine, found bool) {
	in := false
	for _, l := range text {
		if level, title := l.heading(); level > 0 && level <= 2 && !severityWord.MatchString(bare(l.text)) {
			in = level == 2 && title == name
			found = found || in
			continue
		}
		if in {
			out = append(out, l)
		}
	}
	return out, found
}

func join(lines []textLine) string {
	all := make([]string, len(lines))
	for i, l := range lines {
		all[i] = l.text
	}
	return strings.Join(all, "\n")
}

// The sections a change report is asked for, by whether a reader of the change is given them.
var reportSections = map[string]bool{
	"evidence": true, "repairs": true, "found and fixed outside the scope": true, "differences from the specification": true,
	skipSection:    true,
	"what changed": false, "assumptions": false, "unfinished": false, "noticed": false,
	nothingSection: false,
}

// nothingSection is where an author says why no change of the tree mends what they were sent back for.
const nothingSection = "nothing to repair"

// noReason is a section that says there is none, as the other sections of a report may.
var noReason = regexp.MustCompile(`(?i)^[\W_]*(none|nothing|n/a)[\W_]*$`)

// NothingToRepair is the reason a change report gives for having nothing to repair, "" for none. A
// section that only says None gives none.
func NothingToRepair(summary string) string {
	var said []string
	for _, p := range parts(summary) {
		if p.name != nothingSection {
			continue
		}
		for _, l := range p.lines[1:] {
			said = append(said, l.text)
		}
	}
	reason := oneLine(strings.Join(said, " "))
	if noReason.MatchString(reason) {
		return ""
	}
	return reason
}

// part is a section of a change report, of level two or three, with its heading. What stands
// before the first has no name.
type part struct {
	name  string
	lines []textLine
}

// parts cuts a change report. A deeper heading stays in its section, unless it names one of the
// report's own.
func parts(summary string) []part {
	out, depth := []part{{}}, 0
	for _, l := range markdown(summary) {
		level, title := l.heading()
		if _, known := reportSections[title]; level > 0 && level <= 3 && (level <= depth || depth == 0 || known) {
			p := part{}
			if level > 1 {
				p.name = title
			}
			out, depth = append(out, p), level
		}
		out[len(out)-1].lines = append(out[len(out)-1].lines, l)
	}
	return out
}

// Settled is what the author of a change says of one finding.
type Settled struct {
	ID        string
	Dismissed bool
	Reason    string
}

// AuthorLines are the lines of a change report that Reel acts on.
type AuthorLines struct {
	Settled []Settled
	Noticed []Finding
	Ignored []string
}

// ParseAuthor reads the lines of the sections Repairs and Noticed. It never fails: a line that
// begins like one of them and is not in the form is given back as ignored.
func ParseAuthor(summary string) AuthorLines {
	var out AuthorLines
	for _, p := range parts(summary) {
		word := map[string]*regexp.Regexp{"repairs": idWord, "noticed": noticedWord}[p.name]
		for _, l := range p.lines {
			line := strings.TrimSpace(l.text)
			start := bare(line)
			if word == nil || l.fenced || !word.MatchString(start) || start == line && !strings.Contains(start, "|") {
				continue
			}
			if p.name == "noticed" {
				if f, ok := findingLine(line); ok && (f.Severity == "P2" || f.Severity == "P3") {
					out.Noticed = append(out.Noticed, f)
					continue
				}
			} else if s, ok := settledLine(line); ok && !slices.ContainsFunc(out.Settled, func(x Settled) bool { return x.ID == s.ID }) {
				out.Settled = append(out.Settled, s)
				continue
			}
			out.Ignored = append(out.Ignored, line)
		}
	}
	return out
}

// settledLine reads "- F<n> | fixed or dismissed | <what shows it, or why>".
func settledLine(line string) (Settled, bool) {
	rest, ok := item(line)
	fields := strings.SplitN(rest, "|", 3)
	if !ok || len(fields) != 3 {
		return Settled{}, false
	}
	word := strings.ToLower(unmarked(fields[1]))
	s := Settled{ID: unmarked(fields[0]), Dismissed: word == "dismissed", Reason: oneLine(fields[2])}
	return s, findingID.MatchString(s.ID) && (s.Dismissed || word == "fixed") && s.Reason != ""
}

// withoutStory stands where a report has no section a reader is given.
const withoutStory = "The author's report has no section that is given to a reader."

// ForReader is a change as a reader of it is given it: of the author's report only the evidence,
// the repairs, what was fixed on the way and the differences, not the story that would lead the
// reader. The patch, the base and the tree are untouched.
func ForReader(change []byte) ([]byte, error) {
	c, err := ParseChange(change)
	if err != nil {
		return nil, err
	}
	var kept []string
	for _, p := range parts(c.Summary) {
		if reportSections[p.name] {
			kept = append(kept, strings.TrimSpace(join(p.lines)))
		}
	}
	c.Summary = strings.Join(kept, "\n\n")
	if c.Summary == "" {
		c.Summary = withoutStory
	}
	return EncodeChange(c)
}

// ChangedBetween are the files two patches treat differently, one that stands in only one of them
// included, sorted.
func ChangedBetween(before, after string) []string {
	a, b := byFile(before), byFile(after)
	var out []string
	for name := range a {
		if a[name] != b[name] {
			out = append(out, name)
		}
	}
	for name := range maps.Keys(b) {
		if _, had := a[name]; !had {
			out = append(out, name)
		}
	}
	slices.Sort(out)
	return out
}

// byFile is a patch of git cut at its files.
func byFile(patch string) map[string]string {
	out := map[string]string{}
	var one strings.Builder
	end := func() {
		if names := ChangedPaths(one.String()); len(names) == 1 {
			out[names[0]] += one.String()
		}
		one.Reset()
	}
	for line := range strings.SplitAfterSeq(patch, "\n") {
		if strings.HasPrefix(line, "diff --git ") {
			end()
		}
		one.WriteString(line)
	}
	end()
	return out
}

// LedgerEntry is a finding as the findings artifact lists it.
type LedgerEntry struct{ ID, Severity, Status, Where, Summary, Reason string }

// FindingsContent is what the findings artifact holds.
type FindingsContent struct {
	Entries []LedgerEntry
	Repeats []string
	// Previous says that the first change among the inputs is the reviewed one, the second the
	// change as it is now.
	Previous      bool
	Changed       []string
	Consolidation []string
	// Knowledge names the documents the change binds that no stage was given, with why.
	Knowledge []string
}

// EncodeFindings writes a findings artifact. Whatever stands below a list item is indented, so no
// text of a finding reads as another entry or as a heading.
func EncodeFindings(c FindingsContent) []byte {
	var b strings.Builder
	list := func(first, rest string) {
		b.WriteString("- " + first + "\n")
		if rest != "" {
			b.WriteString("  " + strings.ReplaceAll(rest, "\n", "\n  ") + "\n")
		}
	}
	b.WriteString("# Findings\n")
	if c.Previous {
		b.WriteString("\nThe first `change` input is the change that was reviewed, the second is the change as it is now.\n")
	}
	b.WriteString("\n## Findings\n\n")
	for _, e := range c.Entries {
		list(strings.Join([]string{e.ID, e.Severity, e.Status, field(e.Where), field(e.Summary)}, " | "), e.Reason)
	}
	if len(c.Entries) == 0 {
		b.WriteString("None.\n")
	}
	var unread []string
	for _, line := range c.Knowledge {
		unread = append(unread, line+"\nIt binds the change for the reason named, and no stage was given it. Check the change against it "+
			"and mend what breaks it. If nothing does, leave the change as it is and say so in your report.")
	}
	for _, section := range []struct {
		heading string
		items   []string
	}{{"What repeats", c.Repeats}, {"Files changed since the review", c.Changed}, {"For consolidation", c.Consolidation},
		{"Knowledge to check against", unread}} {
		if len(section.items) == 0 {
			continue
		}
		b.WriteString("\n## " + section.heading + "\n\n")
		for _, text := range section.items {
			first, rest, _ := strings.Cut(text, "\n")
			list(first, rest)
		}
	}
	return []byte(b.String())
}

// field keeps a value on its line: one that could not stand there is quoted.
func field(s string) string {
	if strings.ContainsAny(s, "\r\n") || strings.HasPrefix(s, `"`) {
		return strconv.Quote(s)
	}
	return s
}

// ParseFindings reads the entries of a findings artifact, as EncodeFindings writes them.
func ParseFindings(content []byte) ([]LedgerEntry, error) {
	bad := errors.New("artifacts: the findings are not in their form")
	_, list, ok := strings.Cut(string(content), "\n## Findings\n\n")
	if !ok || !utf8.Valid(content) {
		return nil, bad
	}
	list, _, _ = strings.Cut(list, "\n## ")
	var out []LedgerEntry
	var reason []string
	end := func() {
		if len(out) > 0 {
			out[len(out)-1].Reason = strings.Join(reason, "\n")
		}
		reason = nil
	}
	for line := range strings.SplitSeq(strings.TrimSuffix(list, "\n"), "\n") {
		if more, ok := strings.CutPrefix(line, "  "); ok && len(out) > 0 {
			reason = append(reason, more)
			continue
		}
		if line == "" || line == "None." {
			continue
		}
		rest, ok := strings.CutPrefix(line, "- ")
		fields := strings.SplitN(rest, " | ", 5)
		if !ok || len(fields) != 5 {
			return nil, bad
		}
		for i := 3; i < 5; i++ {
			if strings.HasPrefix(fields[i], `"`) {
				value, err := strconv.Unquote(fields[i])
				if err != nil {
					return nil, bad
				}
				fields[i] = value
			}
		}
		if !findingID.MatchString(fields[0]) || !slices.Contains(severities, fields[1]) || !slices.Contains(statuses, fields[2]) {
			return nil, bad
		}
		end()
		out = append(out, LedgerEntry{ID: fields[0], Severity: fields[1], Status: fields[2], Where: fields[3], Summary: fields[4]})
	}
	end()
	return out, nil
}
