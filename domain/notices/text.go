// Package notices is what Reel says of itself to the person, away from the page: the text of a message,
// what is cut out of it, and the two ports that carry it. Ported from Jig's notify, rule for rule.
package notices

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/fapost-reel/reel/domain/artifacts"
)

const (
	// titleWidth and bodyWidth are Jig's cuts of the two lines that say something, outcomeWidth its cut
	// of what another program said. In characters: a cut never splits one.
	titleWidth, bodyWidth, outcomeWidth = 80, 300, 200
	// cleanWidth is what of a text is searched for paths: the search takes the square of the length, and
	// no more than bodyWidth of it is ever sent.
	cleanWidth = 2000
	mask       = "********"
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

// What is cut as a path. Too much is cut rather than too little: a title that lost a word says less, a
// path that stayed has left the machine.
const (
	// separators end a path.
	separators = `\s"'` + "`" + `()\[\]<>,;`
	// A space goes on with a path when what follows has a "/" of its own, as in "Application Support/Reel";
	// words before it that begin with a capital are a folder's name too, as in "My Secret Folder/".
	goesOn = `(?: (?:\p{Lu}[^` + separators + `/]* ){0,3}[^` + separators + `/]+/[^` + separators + `]*)*`
	// roots are the folders a path of this machine begins in.
	roots = `Users|users|private|Volumes|home|var|tmp|opt|etc|Library|Applications|System|usr|root|srv|mnt`
)

var (
	// address is one of the web: what stands in it is no path of this machine.
	address = regexp.MustCompile(`(?i)\bhttps?://[^/` + separators + `][^` + separators + `]*`)
	path    = regexp.MustCompile(`(?:file://)?~?/[^` + separators + `]+` + goesOn)
	// known is the beginning of a path that is cut whatever stands before it.
	known = regexp.MustCompile(`\$\{?HOME\}?/|~(?:[A-Za-z_][A-Za-z0-9._-]*)?/|/(?:` + roots + `)/`)
	tail  = regexp.MustCompile(`^[^` + separators + `]+` + goesOn)
	// encoded is a known one with its "/" written as %2F.
	encoded = regexp.MustCompile(`(?i)(?:~|%7E)?%2F(?:` + roots + `)%2F[^&` + separators + `]*`)
)

// strong are the roots cut even inside a relative path: a folder of a project is seldom named so.
var strong = []string{"~", "$", "/Users/", "/private/", "/Volumes/"}

// cutPaths cuts the paths of this machine out of what stands between the addresses of the web.
func cutPaths(s string) string {
	var out strings.Builder
	done := 0
	for _, at := range address.FindAllStringIndex(s, -1) {
		out.WriteString(cutBetween(s[done:at[0]]))
		out.WriteString(s[at[0]:at[1]])
		done = at[1]
	}
	out.WriteString(cutBetween(s[done:]))
	return out.String()
}

func cutBetween(s string) string {
	return cutOther(cutKnown(encoded.ReplaceAllString(s, "…")))
}

// cut replaces what find gives, from the start of s on. A find that is left is searched again from resume,
// since another path may begin inside it.
func cut(s string, find *regexp.Regexp, take func(at []int) (end, resume int)) string {
	var out strings.Builder
	done := 0
	for from := 0; from < len(s); {
		at := find.FindStringIndex(s[from:])
		if at == nil {
			break
		}
		at[0], at[1] = at[0]+from, at[1]+from
		end, resume := take(at)
		if end > 0 {
			out.WriteString(s[done:at[0]])
			out.WriteString("…")
			done, resume = end, end
		}
		from = resume
	}
	out.WriteString(s[done:])
	return out.String()
}

// wordBefore is what stands before at since the last separator.
func wordBefore(s string, at int) string {
	return s[strings.LastIndexAny(s[:at], " \t\r\n\"'`()[]<>,;=:")+1 : at]
}

func cutKnown(s string) string {
	return cut(s, known, func(at []int) (int, int) {
		root, word := s[at[0]:at[1]], wordBefore(s, at[0])
		if !slices.ContainsFunc(strong, func(r string) bool { return strings.HasPrefix(root, r) }) && relative(word) {
			return 0, at[0] + 1
		}
		// A quoted path goes on to its quote, whatever spaces it has.
		if start := at[0] - len(word); start > 0 && strings.IndexByte("\"'`", s[start-1]) >= 0 {
			line, _, _ := strings.Cut(s[at[0]:], "\n")
			if n := strings.IndexByte(line, s[start-1]); n > 0 {
				return at[0] + n, 0
			}
		}
		return at[0] + len(tail.FindString(s[at[0]:])), 0
	})
}

// relative reports whether word is the beginning of a path inside a folder, as "src" of "src/tmp/a.go".
func relative(word string) bool {
	if word == "" || strings.HasPrefix(word, "-") || strings.HasPrefix(word, "/") || strings.HasSuffix(word, "-") || strings.HasSuffix(word, "_") {
		return false
	}
	return !strings.ContainsFunc(word, func(r rune) bool { return r > unicode.MaxASCII })
}

// flag is an option of a compiler with its path against it, as "-I/work/include".
var flag = regexp.MustCompile(`^-[A-Za-z]{1,2}$`)

// cutOther cuts the absolute paths that begin in no known root.
func cutOther(s string) string {
	return cut(s, path, func(at []int) (int, int) {
		found := s[at[0]:at[1]]
		before, _ := utf8.DecodeLastRuneInString(s[:at[0]])
		switch {
		// "and/or" and "./x" are no absolute path, "//" is that of an address.
		case (unicode.IsLetter(before) || unicode.IsDigit(before) || strings.ContainsRune("_.-", before)) && !flag.MatchString(wordBefore(s, at[0])),
			strings.HasPrefix(found, "//"),
			// One name after a "/", as in "/health", says nothing of this machine.
			strings.HasPrefix(found, "/") && !strings.Contains(found[1:], "/"):
			next := strings.IndexAny(s[at[0]+1:], " \t\r\n\"'`()[]<>,;=:")
			if next < 0 {
				return 0, len(s)
			}
			return 0, at[0] + 1 + next
		}
		return at[1], 0
	})
}

// Clean is a text of a task as it may leave the machine: no known secret and no absolute path.
func Clean(s string) string { return cutPaths(Cut(string(artifacts.Redact([]byte(s))), cleanWidth)) }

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
