package tracker

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/fapost-reel/reel/domain/artifacts"
)

// The most an issue may hold, in characters but for the comments.
const (
	MaxTitle    = 300
	MaxText     = 40_000
	MaxComments = 200
)

// Schema is the JSON schema of the agent's answer.
const Schema = `{"type":"object","additionalProperties":false,
"required":["status","number","title","link","text","comments","changed_at","attachments"],
"properties":{
"status":{"type":"string","enum":["found","not_found","no_access","login_needed","no_answer","too_long"]},
"number":{"type":"string"},"title":{"type":"string"},"link":{"type":"string"},"text":{"type":"string"},
"comments":{"type":"array","items":{"type":"object","additionalProperties":false,"required":["author","at","text","restricted"],
"properties":{"author":{"type":"string"},"at":{"type":"string"},"text":{"type":"string"},"restricted":{"type":"string","enum":["yes","no","unknown"]}}}},
"changed_at":{"type":"string"},"attachments":{"type":"integer"}}}`

//go:embed read-issue.md
var instruction string

// Prompt is what the step is told. The number is all of the person's words: a link is their text, or
// somebody else's.
func Prompt(req Request) []byte {
	return fmt.Appendf(nil, "%s\nThe number of the issue: %s\n\n<project-instructions>\n%s\n</project-instructions>\n",
		instruction, req.Number, req.Config.Instruction)
}

// Result is a text a named tool gave. Named says that the call asked for the issue by its number: a
// text of the issue may have talked the agent into reading another one.
type Result struct {
	Text  string
	Named bool
}

// Names reports whether what a tool was called with holds the number, as a word of its own.
func Names(input []byte, number string) bool {
	word, err := regexp.Compile(`(?i)(^|[^a-z0-9])` + regexp.QuoteMeta(number) + `($|[^a-z0-9])`)
	return err == nil && number != "" && word.Match(input)
}

// Check takes the agent's structured answer for a reading of the requested issue. results are those
// of the tool calls that succeeded. An issue is taken only when the agent asked for it and gives it
// within the limits; what it says of the tracker's refusal needs no more.
func Check(answer []byte, req Request, results []Result) Reading {
	var got struct {
		Status Outcome `json:"status"`
		Issue
	}
	decoder := json.NewDecoder(bytes.NewReader(answer))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&got) != nil {
		return Reading{Outcome: Malformed}
	}
	if _, err := decoder.Token(); !errors.Is(err, io.EOF) {
		return Reading{Outcome: Malformed}
	}
	switch got.Status {
	case Found:
	case NotFound, NoAccess, LoginNeeded, NoAnswer, TooLong:
		return Reading{Outcome: got.Status}
	default:
		return Reading{Outcome: Malformed}
	}
	i := got.Issue
	i.Number, i.Title, i.Link, i.ChangedAt = oneLine(i.Number), oneLine(i.Title), strings.TrimSpace(i.Link), oneLine(i.ChangedAt)
	i.Text = clean(i.Text)
	named := func(r Result) bool { return r.Named }
	if !slices.ContainsFunc(results, named) || i.Number != req.Number || i.Title == "" || i.Attachments < 0 || !linked(i.Link, req.Link) {
		return Reading{Outcome: Malformed}
	}
	size := func(texts ...string) (n int) {
		for _, text := range texts {
			n += utf8.RuneCountInString(text)
		}
		return n
	}
	total := size(i.Title, i.Link, i.Text, i.ChangedAt)
	for n := range i.Comments {
		c := &i.Comments[n]
		if !slices.Contains([]Visibility{Restricted, Public, Unknown}, c.Restricted) {
			return Reading{Outcome: Malformed}
		}
		c.Author, c.At, c.Text = oneLine(c.Author), oneLine(c.At), clean(c.Text)
		total += size(c.Author, c.At, c.Text)
	}
	if size(i.Title) > MaxTitle || len(i.Comments) > MaxComments || total > MaxText {
		return Reading{Outcome: TooLong}
	}
	i.Reworded, i.Doubts = checked(i, req, results)
	i.Answers, i.leaves = answersOf(results)
	return Reading{Outcome: Found, Issue: i}
}

// linked reports a link the page may show: none, or an https address, of the host the person named
// when they gave a link.
func linked(link, given string) bool {
	if link == "" {
		return true
	}
	u, err := url.Parse(link)
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || strings.ContainsFunc(link, unicode.IsSpace) {
		return false
	}
	if given == "" {
		return true
	}
	g, err := url.Parse(given)
	return err == nil && strings.EqualFold(u.Host, g.Host)
}

// clean is a text of the tracker without what a person cannot see and an agent reads: control
// characters but newlines and tabs, and marks of format, such as a turned direction, but the two
// joiners that some scripts and signs need.
func clean(s string) string {
	s = strings.ReplaceAll(strings.ReplaceAll(s, "\r\n", "\n"), "\r", "\n")
	return strings.Map(func(r rune) rune {
		switch {
		case r == '\n', r == '\t', r == '\u200c', r == '\u200d':
			return r
		case unicode.In(r, unicode.Cc, unicode.Cf):
			return -1
		}
		return r
	}, s)
}

func oneLine(s string) string { return strings.Join(strings.Fields(clean(s)), " ") }

// heard is what the tracker said: each text whole, and each string of the JSON in it.
type heard struct{ sources, values []string }

func (h *heard) add(text string) { h.see(text, 0) }

// A server answers with JSON, and often with JSON in a text of it.
func (h *heard) see(text string, depth int) {
	h.sources = append(h.sources, oneLine(text))
	if depth > 0 {
		h.values = append(h.values, oneLine(text))
	}
	var value any
	if depth > 4 || json.Unmarshal([]byte(text), &value) != nil {
		return
	}
	var walk func(any)
	walk = func(value any) {
		switch v := value.(type) {
		case string:
			h.see(v, depth+1)
		case []any:
			for _, item := range v {
				walk(item)
			}
		case map[string]any:
			for _, item := range v {
				walk(item)
			}
		}
	}
	walk(value)
}

func (h *heard) holds(text string) bool {
	return slices.ContainsFunc(h.sources, func(source string) bool { return strings.Contains(source, text) })
}

// goesOn reports a text that a value of the tracker's begins with and does not end with.
func (h *heard) goesOn(text string) bool {
	return !slices.Contains(h.values, text) && slices.ContainsFunc(h.values, func(value string) bool { return strings.HasPrefix(value, text) })
}

// checked names the parts of the issue that a person has to compare with it, and why: those that
// stand word for word, blanks aside, in no result of a call for this issue. The doubts are those of a
// later comparison, which is stricter about the title.
func checked(i Issue, req Request, results []Result) (reworded []string, doubts map[string]string) {
	var own, others heard
	for _, r := range results {
		if r.Named {
			own.add(r.Text)
		} else {
			others.add(r.Text)
		}
	}
	var out []string
	doubts = map[string]string{}
	part := func(key, name, text string) {
		text = oneLine(text)
		switch {
		case text == "":
		// A title may begin a longer text.
		case own.holds(text) && (key == "title" || !own.goesOn(text)):
			if key == "title" && own.goesOn(text) {
				doubts[key] = "may be cut short"
			}
		case own.holds(text):
			out, doubts[key] = append(out, name+" (cut short)"), "is cut short"
		case others.holds(text):
			from := "from a call that does not name " + i.Number
			out, doubts[key] = append(out, name+" ("+from+")"), "comes "+from
		default:
			out, doubts[key] = append(out, name+" (not word for word)"), "is not word for word the tracker's"
		}
	}
	part("title", "title", i.Title)
	if i.Link != req.Link {
		part("link", "link", i.Link)
	}
	part("description", "description", i.Text)
	for n, c := range i.Comments {
		key := fmt.Sprintf("comment %d", n+1)
		name := key
		if c.Author != "" {
			name += " by " + c.Author
		}
		part(key, name, c.Text)
	}
	return out, doubts
}

// answersOf is a digest of all the tracker answered, whatever the agent made of it, and the texts in
// it that are no JSON. A call that does not name the issue counts too: it may be the one of its
// comments. The order of the calls does not. Two equal answers are two: each may be a comment of its own.
func answersOf(results []Result) (digest string, leaves []string) {
	var all []string
	for _, r := range results {
		all = append(all, artifacts.Digest([]byte(r.Text)))
		leaves = append(leaves, leavesOf(r.Text, 0)...)
	}
	slices.Sort(all)
	return artifacts.Digest([]byte(strings.Join(all, "\n"))), leaves
}

// leavesOf are the texts of an answer that hold no further JSON, each on one line.
func leavesOf(text string, depth int) (out []string) {
	var value any
	if depth > 4 || json.Unmarshal([]byte(text), &value) != nil {
		return []string{oneLine(text)}
	}
	var walk func(any)
	walk = func(value any) {
		switch v := value.(type) {
		case string:
			out = append(out, leavesOf(v, depth+1)...)
		case []any:
			for _, item := range v {
				walk(item)
			}
		case map[string]any:
			for _, item := range v {
				walk(item)
			}
		}
	}
	switch value.(type) {
	case string, []any, map[string]any:
		walk(value)
		return out
	}
	// A text such as "12" or "null" reads as JSON too.
	return []string{oneLine(text)}
}

var fence = regexp.MustCompile("^ {0,3}(`{3,}|~{3,})(.*)$")

// quoted is a text of the card as the goal of a task takes it. Jig reads a heading of one or two "#"
// as a section of the task and a "Spec:" line, in code too, as its specification, so those are
// changed. A fence left open is closed, or it would take what follows for code.
func quoted(text string) string {
	lines := strings.Split(strings.TrimRight(strings.TrimLeft(clean(text), "\n"), " \t\n"), "\n")
	open := ""
	for n, line := range lines {
		m := fence.FindStringSubmatch(line)
		switch {
		case strings.HasPrefix(line, "Spec:"):
			lines[n] = "> " + line
		case m != nil && open == "" && !(m[1][0] == '`' && strings.Contains(m[2], "`")):
			open = m[1]
		case m != nil && open != "" && strings.HasPrefix(m[1], open) && strings.TrimSpace(m[2]) == "":
			open = ""
		case open == "":
			level := len(line) - len(strings.TrimLeft(line, "#"))
			if (level == 1 || level == 2) && (len(line) == level || line[level] == ' ' || line[level] == '\t') {
				lines[n] = "###" + line[level:]
			}
		}
	}
	if open != "" {
		lines = append(lines, open)
	}
	return strings.Join(lines, "\n")
}

func count(n int, thing string) string {
	if n != 1 {
		thing += "s"
	}
	return fmt.Sprintf("%d %s", n, thing)
}

// Draft is the goal of a task made of the issue, and what the person should know of what is not in
// it. A comment only some may see is left out: a brief goes into the pull request.
func Draft(i Issue) (goal string, notes []string) {
	first := "Issue " + i.Number
	if i.Link != "" {
		first += ": " + i.Link
	}
	parts := []string{first}
	if text := quoted(i.Text); text != "" {
		parts = append(parts, text)
	}
	var comments []string
	hidden, unsaid := 0, 0
	for _, c := range i.Comments {
		switch c.Restricted {
		case Public:
		case Unknown:
			unsaid++
		default:
			hidden++
			continue
		}
		head := oneLine(c.Author)
		if head == "" {
			head = "Somebody"
		}
		if at := oneLine(c.At); at != "" {
			head += ", " + at
		}
		// The author's name is somebody's text too.
		comments = append(comments, quoted(head+":\n"+c.Text))
	}
	if len(comments) > 0 {
		parts = append(append(parts, "Comments:"), comments...)
	}
	if hidden > 0 {
		notes = append(notes, count(hidden, "comment")+" with limited visibility left out: a brief goes into the pull request.")
	}
	if unsaid > 0 {
		notes = append(notes, "The tracker did not say who may see "+count(unsaid, "comment")+" in the text.")
	}
	if i.Attachments > 0 {
		notes = append(notes, count(i.Attachments, "attachment")+" not read, pictures included.")
	}
	if len(i.Reworded) > 0 {
		notes = append(notes, "Compare with the issue: "+strings.Join(i.Reworded, ", ")+".")
	}
	return strings.Join(parts, "\n\n"), append(notes, "Reel cannot tell whether something was left out: compare with the issue.")
}
