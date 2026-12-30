package ship

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/forge"
	"github.com/fapost-reel/reel/domain/jigformat"
)

const (
	bodyLimit  = executors.TextLimit
	titleLimit = executors.TitleLimit
	// zeroWidth breaks what GitHub would act on and is not seen. An escape or an entity would not
	// do: GitHub looks for mentions and references in the text as it is rendered.
	zeroWidth = "\u200b"
	cutNote   = "_The text was cut at 60000 characters._"
)

// neutral makes a text of an agent call nobody: no person or team is notified, no issue is linked
// or closed, and no markup hides or rewrites what stands there. It breaks code as little as text:
// what is read stays as it was written.
func neutral(s string) string {
	var out strings.Builder
	for i := 0; i < len(s); i++ {
		c := s[i]
		out.WriteByte(c)
		next := func(is func(byte) bool) bool { return i+1 < len(s) && is(s[i+1]) }
		var split bool
		switch c {
		case '@': // one after a letter or a digit is part of an address
			split = next(alnum) && (i == 0 || !alnum(s[i-1]))
		case '#':
			split = next(digit)
		case '<': // the beginning of a tag, a comment or a declaration
			split = next(func(n byte) bool { return letter(n) || n == '!' || n == '/' || n == '?' })
		case '&':
			split = next(func(n byte) bool { return n == '#' }) || entity.MatchString(s[i:min(i+40, len(s))])
		case '-': // GH-1 names an issue
			split = next(digit) && i >= 2 && strings.EqualFold(s[i-2:i], "gh")
		case '/': // so does an address that ends in issues/1
			split = next(digit) && linked.MatchString(s[max(0, i-12):i+1])
		}
		if split {
			out.WriteString(zeroWidth)
		}
	}
	return out.String()
}

var (
	entity = regexp.MustCompile(`^&[A-Za-z][A-Za-z0-9]*;`)
	linked = regexp.MustCompile(`(?i)/(issues|pull|pulls|discussions)/$`)
	fence  = regexp.MustCompile("^ {0,3}(`{3,}|~{3,})(.*)$")
)

func digit(c byte) bool  { return c >= '0' && c <= '9' }
func letter(c byte) bool { return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' }
func alnum(c byte) bool  { return letter(c) || digit(c) }

// lines gives each line of a text and whether it stands in a fenced block, and returns the fence
// that is still open at the end.
func lines(text string, see func(line string, fenced bool)) (open string) {
	for line := range strings.SplitSeq(text, "\n") {
		m := fence.FindStringSubmatch(line)
		fenced := open != ""
		switch {
		case m == nil:
		case open == "" && !(m[1][0] == '`' && strings.Contains(m[2], "`")):
			open, fenced = m[1], true
		case open != "" && strings.HasPrefix(m[1], open) && strings.TrimSpace(m[2]) == "":
			open = ""
		}
		see(line, fenced)
	}
	return open
}

// closed ends a fenced block left open, which would take what follows for code.
func closed(text string) string {
	if open := lines(text, func(string, bool) {}); open != "" {
		return text + "\n" + open
	}
	return text
}

// document is a text without carriage returns and front matter.
func document(content []byte) string {
	text := strings.ReplaceAll(string(content), "\r\n", "\n")
	return string(jigformat.ParseDocument([]byte(text)).Body())
}

// named is a field of the front matter of the knowledge report, where the agent that consolidated
// names the work in the project's language. It is "" when the report leaves it out or blank.
func named(report, field string) string {
	value, _ := jigformat.ParseDocument([]byte(report)).Get(field)
	return strings.TrimSpace(value)
}

// goal is the brief's section "## Goal".
func goal(brief []byte) string {
	var out []string
	var in bool
	lines(document(brief), func(line string, fenced bool) {
		if !fenced && strings.HasPrefix(line, "## ") {
			in = strings.TrimSpace(line[3:]) == "Goal"
			return
		}
		if in {
			out = append(out, line)
		}
	})
	return strings.Join(out, "\n")
}

// ownText names Reel's own title and text, before the tracker's number, the foot and what the forge
// has broken: none of those changes what a person wrote over.
func ownText(title, text string) string {
	sum := sha256.New()
	fmt.Fprintf(sum, "%d:%s%d:%s", len(title), title, len(text), text)
	return hex.EncodeToString(sum.Sum(nil))
}

// titled is a title as it goes out, on one line.
func titled(title string) string {
	title = strings.Join(strings.Fields(title), " ")
	title = neutral(string(artifacts.Redact([]byte(title))))
	return cut(strings.ToValidUTF8(title, ""), titleLimit)
}

// worded is a person's text of a pull request, made as harmless as an agent's.
func worded(text string) string {
	text = strings.TrimSpace(strings.ReplaceAll(text, "\r\n", "\n"))
	text = closed(neutral(string(artifacts.Redact([]byte(text)))))
	return unsaid(strings.ToValidUTF8(text, ""))
}

// unbroken is a text as a person edits it, without what is not seen.
func unbroken(text string) string { return strings.ReplaceAll(text, zeroWidth, "") }

// pullTitle is the report's title, or the brief's first heading, or the task's id, on one line.
func pullTitle(brief []byte, report, task string) string {
	title := strings.Join(strings.Fields(named(report, "title")), " ")
	lines(document(brief), func(line string, fenced bool) {
		if rest, ok := strings.CutPrefix(line, "# "); ok && !fenced && title == "" {
			title = strings.Join(strings.Fields(rest), " ")
		}
	})
	if title == "" {
		title = task
	}
	return titled(title)
}

func cut(s string, characters int) string {
	for i := range s {
		if characters == 0 {
			return s[:i]
		}
		characters--
	}
	return s
}

// withIssue puts the run's issue into the title, which is the first line of the commit too. It comes
// after neutral, which would split the number's own "#": a number the title names already is split
// there and is not said twice.
func withIssue(title, issue string) string {
	if issue == "" {
		return title
	}
	room := titleLimit - utf8.RuneCountInString(issue) - len(" ")
	if strings.Trim(issue, "0123456789") == "" {
		room -= len("(#)")
	}
	title = cut(title, room)
	if plain := strings.ReplaceAll(title, zeroWidth, ""); jigformat.IssueSubject(plain, issue) == plain {
		return title
	}
	return jigformat.IssueSubject(title, issue)
}

type bodyParts struct {
	// through is the line that says how far a release's notes go, "" for other work.
	through                 string
	brief, verification     []byte
	changes, knowledge, run string
	leftOut                 []string
	// documents are the knowledge documents the work changes, named where the report says nothing.
	documents []string
	// notes are what the engine says about the route the run took.
	notes []string
	// deferred and dismissed are the findings of review that were left.
	deferred, dismissed []string
	// waived are the refusals of the project's scripts a person set aside.
	waived []string
	// defuse breaks what the forge of the repository acts on beyond neutral; nil breaks nothing.
	defuse func(string) string
}

// command is a line a forge may take for a command: whatever ends the name but what goes on a path.
var command = regexp.MustCompile(`^/[A-Za-z_]+([^A-Za-z0-9_/.-]|$)`)

// defused is a text that goes to the repository, with what its forge acts on broken too, outside
// fenced code: there nothing is acted on, and a broken path or shell line would not run. Only a line
// that looks like a command is broken there as well, since a forge may see the block end earlier, as
// one in a list does.
func (r *Runtime) defused(repository forge.Repository, text string) string {
	// At the level commit there may be no forge and no repository of one.
	if r.Forge == nil || repository.Host == "" {
		return text
	}
	var parts, open []string
	flush := func() {
		if len(open) > 0 {
			parts, open = append(parts, r.Forge.Defuse(repository, strings.Join(open, "\n"))), nil
		}
	}
	lines(text, func(line string, fenced bool) {
		if !fenced {
			open = append(open, line)
			return
		}
		flush()
		if command.MatchString(strings.ReplaceAll(line, "\r", "")) {
			line = r.Forge.Defuse(repository, line)
		}
		parts = append(parts, line)
	})
	flush()
	return strings.Join(parts, "\n")
}

// block is a titled list of texts, one line each whatever stands in them, or "".
func block(title string, texts []string) string {
	if len(texts) == 0 {
		return ""
	}
	return title + ":\n" + bullets(texts)
}

// bullets are the texts as items of a list, one line each.
func bullets(texts []string) string {
	out := make([]string, len(texts))
	for i, text := range texts {
		out[i] = "- " + strings.Join(strings.Fields(text), " ")
	}
	return strings.Join(out, "\n")
}

// What of an agent's words the text takes, so that they leave room for what a person has to see.
const (
	sentenceLimit = 1000
	itemLimit     = 500
	itemsShown    = 12
)

// short is a text of at most so many characters. A key is taken out before the cut, which would
// leave a part of one that nothing knows.
func short(text string, characters int) string {
	text = strings.TrimSpace(string(artifacts.Redact([]byte(text))))
	if utf8.RuneCountInString(text) <= characters {
		return text
	}
	return cut(text, characters-1) + "…"
}

// shortItems are the items of an agent's list as far as they are shown.
func shortItems(items []string) []string {
	var out []string
	for i, item := range items {
		if i == itemsShown {
			return append(out, fmt.Sprintf("and %d more in the run", len(items)-i))
		}
		out = append(out, short(item, itemLimit))
	}
	return out
}

// pullText is the text of the pull request as Reel writes it, without the lines at its end and before
// what the forge of the repository acts on is broken (closing). It says what changed and why, what was
// checked and what was not, and what a person has to see before the merge; the reports stay in Reel.
// What has no bound of an agent's words stands after Reel's own records.
func pullText(p bodyParts) string {
	var sections []string
	// add puts a section under its label, or nothing where it has no text.
	add := func(label, text string) {
		text = strings.TrimSpace(strings.ReplaceAll(text, "\r\n", "\n"))
		if text == "" {
			return
		}
		sections = append(sections, label+closed(neutral(string(artifacts.Redact([]byte(text))))))
	}
	list := func(label string, items []string) {
		if len(items) > 0 {
			add("**"+label+"**\n", bullets(items))
		}
	}

	add("", short(cmp.Or(named(p.knowledge, "goal"), strings.TrimSpace(goal(p.brief))), sentenceLimit))
	add("**Why.** ", short(named(p.knowledge, "why"), sentenceLimit))

	checked := artifacts.Listed(p.knowledge, "Checked")
	if len(checked) == 0 {
		for _, row := range artifacts.ProvenRows(p.verification) {
			checked = append(checked, row.What+": "+row.Proof)
		}
	}
	list("Checked", shortItems(checked))

	var open, accepted []string
	for _, row := range artifacts.CIRows(p.verification) {
		open = append(open, row.What+": proven only by the check `"+row.Check+"` of this pull request; Reel merges only once it passed")
	}
	unchecked := artifacts.Listed(p.knowledge, "Not checked")
	if len(unchecked) == 0 {
		unchecked = artifacts.Listed(string(p.verification), "Not checked")
	}
	list("Not checked", append(open, shortItems(unchecked)...))
	for _, row := range artifacts.AcceptedRows(p.verification) {
		accepted = append(accepted, row.What+": "+row.Words)
	}
	list("Accepted by the person", accepted)
	list("Deferred findings", p.deferred)
	list("Dismissed findings", p.dismissed)
	list("Hook waivers", p.waived)
	list("Route", p.notes)
	list("Left out", p.leftOut)

	// A release's notes are the text for the tag and the request (depths/release.md).
	if p.through != "" {
		if report, err := artifacts.ParseReleaseReport(p.changes); err == nil {
			add("**Release notes**\n\n", report.Section)
			var left []string
			for _, c := range report.Changes {
				if c.LeftOut != "" {
					left = append(left, cut(c.Commit, 12)+": "+c.LeftOut)
				}
			}
			list("Not in the notes", left)
		}
	}
	add("**Found and fixed outside the scope**\n\n", artifacts.Outside(p.changes))
	add("**Left for a person**\n\n", artifacts.LeftForPerson(p.knowledge))
	add("**Knowledge.** ", short(cmp.Or(named(p.knowledge, "knowledge"), strings.Join(p.documents, ", ")), itemLimit))
	return unsaid(strings.ToValidUTF8(strings.Join(sections, "\n\n"), ""))
}

// closing ends a text with Reel's own lines and cuts it to the limit of a body.
func closing(text, through, run string) string {
	foot := "\n\nReel run " + run + "\n"
	// In the foot, which no cut reaches.
	if through != "" {
		foot = "\n\n" + through + foot
	}
	room := bodyLimit - utf8.RuneCountInString(foot)
	if utf8.RuneCountInString(text) <= room {
		return text + foot
	}
	room -= utf8.RuneCountInString(cutNote) + 2
	for keep := room; ; {
		short := closed(cut(text, keep))
		over := utf8.RuneCountInString(short) - room
		if over <= 0 {
			return short + "\n\n" + cutNote + foot
		}
		keep -= over
	}
}

// described is a text as it goes to the forge: what the forge acts on broken, under Reel's last
// lines.
func (p bodyParts) described(text string) string {
	if p.defuse != nil {
		text = unsaid(p.defuse(text))
	}
	return closing(text, p.through, p.run)
}
