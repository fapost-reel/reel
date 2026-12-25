// Package notices is what Reel says of itself to the person, away from the page: the text of a message,
// what is cut out of it, and the two ports that carry it. Ported from Jig's notify, rule for rule.
package notices

import (
	"fmt"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/fapost-reel/reel/domain/artifacts"
)

const (
	// titleWidth and bodyWidth are Jig's cuts of the two lines that say something, outcomeWidth its cut
	// of what another program said. In characters: a cut never splits one.
	titleWidth, bodyWidth, outcomeWidth = 80, 300, 200
	mask                                = "********"
)

// Message is one message before it is put together.
type Message struct {
	Mark, Project, Task string
	Title, Body         string
	// Open and Deferred count the P2 and P3 findings an ended run leaves.
	Open, Deferred int
	URL            string
}

// Text is the message as it is sent: plain text, with no markup that a title could break.
func (m Message) Text() string {
	lines := []string{m.Mark + " " + m.Head()}
	for _, line := range []string{Cut(m.Title, titleWidth), m.Line()} {
		if line != "" {
			lines = append(lines, line)
		}
	}
	for _, count := range []struct {
		n    int
		what string
	}{{m.Open, "open"}, {m.Deferred, "deferred"}} {
		switch {
		case count.n == 1:
			lines = append(lines, "1 "+count.what+" finding")
		case count.n > 1:
			lines = append(lines, fmt.Sprintf("%d %s findings", count.n, count.what))
		}
	}
	if m.URL != "" {
		lines = append(lines, m.URL)
	}
	return strings.Join(lines, "\n")
}

// Head is the first line: what a macOS notification has as its title.
func (m Message) Head() string {
	if m.Task == "" {
		return m.Project
	}
	return m.Project + " · " + m.Task
}

// Line is the body as a macOS notification shows it.
func (m Message) Line() string { return Cut(m.Body, bodyWidth) }

// Cut is at most max characters of s, with "…" where anything was cut.
func Cut(s string, max int) string {
	if utf8.RuneCountInString(s) > max {
		s = string([]rune(s)[:max]) + "…"
	}
	return strings.TrimRight(s, "\n")
}

// path is an absolute path, or one of the person's home. A space goes on with it when what follows has a
// "/" of its own, as in "Application Support/Reel".
var path = regexp.MustCompile("(?:file://)?~?/[^\\s\"'`()\\[\\]<>,;]+(?: [^\\s\"'`()\\[\\]<>,;/]+/[^\\s\"'`()\\[\\]<>,;]*)*")

func cutPaths(s string) string {
	var out strings.Builder
	done := 0
	for _, at := range path.FindAllStringIndex(s, -1) {
		found := s[at[0]:at[1]]
		before, _ := utf8.DecodeLastRuneInString(s[:at[0]])
		switch {
		// "and/or" and "./x" are no absolute path, "//" is that of an address.
		case unicode.IsLetter(before) || unicode.IsDigit(before) || strings.ContainsRune("_.-", before):
			continue
		case strings.HasPrefix(found, "//"):
			continue
		// One name after a "/", as in "/health", says nothing of this machine.
		case strings.HasPrefix(found, "/") && !strings.Contains(found[1:], "/"):
			continue
		}
		out.WriteString(s[done:at[0]])
		out.WriteString("…")
		done = at[1]
	}
	out.WriteString(s[done:])
	return out.String()
}

// Clean is a text of a task as it may leave the machine: no known secret and no absolute path.
func Clean(s string) string { return cutPaths(string(artifacts.Redact([]byte(s)))) }

// OneLine is what another program said, as one line that may be shown and kept: the token it was given
// masked, whatever else is secret or a path cut out.
func OneLine(said, token string) string {
	if token != "" {
		said = strings.ReplaceAll(said, token, mask)
	}
	return Cut(Plain(Clean(said)), outcomeWidth)
}

// Plain is s on one line with no control character.
func Plain(s string) string {
	return strings.Join(strings.Fields(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, s)), " ")
}

// tokenForm is Jig's: digits, one colon, letters, digits, _ and -. It is what may be saved, and so what
// may stand in a command of security; the search for secrets looks for a narrower one.
var tokenForm = regexp.MustCompile(`^[0-9]{1,20}:[A-Za-z0-9_-]{1,100}$`)

// TokenOK reports whether value has the form of a bot token.
func TokenOK(value []byte) bool { return tokenForm.Match(value) }

// BotID is the part of a token that names the bot, "" of what is no token. It is not secret.
func BotID(token []byte) string {
	if !TokenOK(token) {
		return ""
	}
	id, _, _ := strings.Cut(string(token), ":")
	return id
}

var chatForm = regexp.MustCompile(`^(-?[0-9]{1,20}|@[A-Za-z0-9_]{1,64})$`)

// ChatOK reports whether chat is a chat id or a name of a channel.
func ChatOK(chat string) bool { return chatForm.MatchString(chat) }

var comment = regexp.MustCompile(`(?s)<!--.*?-->`)

// Title is what a task is called in a message: the heading of its brief when it says more than the id,
// else the first sentence of its goal, "" when there is neither.
func Title(id string, brief []byte) string {
	lines := strings.Split(comment.ReplaceAllString(string(brief), ""), "\n")
	for _, line := range lines {
		if head, ok := strings.CutPrefix(line, "# "); ok {
			if head = strings.TrimSpace(head); head != "" && head != id {
				return head
			}
			break
		}
	}
	var goal []string
	inside := false
	for _, line := range lines {
		switch {
		case strings.HasPrefix(line, "## "):
			inside = strings.TrimSpace(line) == "## Goal"
		case inside:
			goal = append(goal, line)
		}
	}
	first := strings.Join(strings.Fields(strings.Join(goal, " ")), " ")
	if before, _, found := strings.Cut(first, ". "); found {
		return before + "."
	}
	return first
}
