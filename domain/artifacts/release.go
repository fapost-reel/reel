package artifacts

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
)

// ReleaseContent is what a run that prepares a release is told, written by Reel at its start.
type ReleaseContent struct {
	// Last is the release before this one, empty where there is none.
	Last ReleaseLast `json:"last"`
	// Changes are the commits of the default branch that no release described, up to the run's base.
	Changes []ReleaseInputChange `json:"changes"`
	Rules   ReleaseRules         `json:"rules"`
	// Document is the text of the rules' document for the run to add as it is, "" where the default
	// branch has it.
	Document string `json:"document,omitempty"`
	// Earlier is what the run that wrote these notes before reported, nil for a first writing.
	Earlier *EarlierNotes `json:"earlier,omitempty"`
}

// EarlierNotes are the report of the run this one replaces, with the address of the pull request
// that run opened, "" where it sent nothing.
type EarlierNotes struct {
	Request string        `json:"request,omitempty"`
	Report  ReleaseReport `json:"report"`
}

// ChangedLines are the commits both reports name whose line, or the leaving out, is not the same.
func ChangedLines(earlier, now ReleaseReport) (changed []string) {
	said := map[string]ReleaseReportChange{}
	for _, c := range earlier.Changes {
		said[c.Commit] = c
	}
	for _, c := range now.Changes {
		if was, ok := said[c.Commit]; ok && was != c {
			// Another reason for leaving it out changes nothing a reader sees.
			if was.Line != "" || c.Line != "" {
				changed = append(changed, c.Commit)
			}
		}
	}
	return changed
}

// ReleaseLast is the last release: its number, its tag and the commit that brought it.
type ReleaseLast struct {
	Number string `json:"number"`
	Tag    string `json:"tag"`
	Commit string `json:"hash"`
}

// ReleaseInputChange is one commit the notes have to account for.
type ReleaseInputChange struct {
	Commit  string `json:"change"`
	Title   string `json:"title"`
	Request int    `json:"request,omitempty"`
	Task    string `json:"task,omitempty"`
}

// ReleaseRules are the lines of the project's rules that Reel reads. Number is the file that holds
// the number, "" where it is in the tag only; Notes the file of the notes, "" where none are kept; Tag
// what the rules say of the tag.
type ReleaseRules struct {
	Number string `json:"number"`
	Notes  string `json:"notes"`
	Tag    string `json:"tag"`
}

// ReleaseRulesFile is where the rules of a release are written, the knowledge document
// convention-releases.
const ReleaseRulesFile = ".ai/knowledge/conventions/releases.md"

// ReleaseReport is what the report of a release's change says under "## Release".
type ReleaseReport struct {
	Number  string                `json:"number"`
	Section string                `json:"section"`
	Changes []ReleaseReportChange `json:"changes"`
}

// ReleaseReportChange is one commit: the line of the section that tells it, or why it is left out.
type ReleaseReportChange struct {
	Commit  string `json:"change"`
	Line    string `json:"line,omitempty"`
	LeftOut string `json:"left_out,omitempty"`
}

// EncodeRelease writes a release artifact.
func EncodeRelease(c ReleaseContent) ([]byte, error) { return json.Marshal(c) }

// ParseRelease reads a release artifact.
func ParseRelease(content []byte) (ReleaseContent, error) {
	var c ReleaseContent
	if err := json.Unmarshal(content, &c); err != nil {
		return c, fmt.Errorf("artifacts: the release is not JSON: %w", err)
	}
	return c, nil
}

// ParseReleaseReport reads the one fenced JSON block under "## Release" of a change's summary.
func ParseReleaseReport(summary string) (ReleaseReport, error) {
	var out ReleaseReport
	lines := strings.Split(strings.ReplaceAll(summary, "\r\n", "\n"), "\n")
	var blocks []string
	under := false
	for i := 0; i < len(lines); i++ {
		switch line := strings.TrimRight(lines[i], " \t"); {
		case line == "## Release":
			under = true
		case strings.HasPrefix(line, "## "):
			under = false
		case under && line == "```json":
			end := slices.Index(lines[i+1:], "```")
			if end < 0 {
				return out, errors.New("artifacts: the block under ## Release is not closed")
			}
			blocks = append(blocks, strings.Join(lines[i+1:i+1+end], "\n"))
			i += end + 1
		}
	}
	if len(blocks) != 1 {
		return out, fmt.Errorf("artifacts: the report has to hold one ```json block under ## Release, and holds %d", len(blocks))
	}
	d := json.NewDecoder(bytes.NewReader([]byte(blocks[0])))
	d.DisallowUnknownFields()
	if err := d.Decode(&out); err != nil {
		return out, fmt.Errorf("artifacts: the block under ## Release is not the JSON asked for: %w", err)
	}
	if blank(out.Number) {
		return out, errors.New("artifacts: the block under ## Release names no number")
	}
	return out, nil
}

// ReleaseFiles reads a file of the project as the run leaves it and as it was at its base; false says
// that there is none, and an error that it could not be read, which refuses the report.
type ReleaseFiles struct {
	Now, Before func(path string) (string, bool, error)
}

// CheckRelease holds the report of a release to what the run was told, to the person's answer on the
// number and to the files: every commit is accounted for, the section stands word for word in the
// notes, the number stands in its file and did not before, and the rules' document is as given.
func CheckRelease(in ReleaseContent, out ReleaseReport, answer string, files ReleaseFiles) error {
	switch {
	case answer == "":
		return errors.New("artifacts: no person has answered the question of the number")
	case out.Number != answer:
		return fmt.Errorf("artifacts: the report names the number %s, and the person chose %s", out.Number, answer)
	case blank(out.Section):
		return errors.New("artifacts: the report gives no text of the section")
	}
	left := map[string]bool{}
	for _, c := range in.Changes {
		left[c.Commit] = true
	}
	told := map[string]bool{}
	for _, c := range out.Changes {
		switch {
		case told[c.Commit]:
			return fmt.Errorf("artifacts: the report names the commit %.12s twice", c.Commit)
		case !left[c.Commit]:
			return fmt.Errorf("artifacts: %.12s is not one of the commits of this release: name each by its full hash", c.Commit)
		case blank(c.Line) == blank(c.LeftOut):
			return fmt.Errorf("artifacts: the commit %.12s needs either its line or why it is left out", c.Commit)
		case !blank(c.Line) && !strings.Contains(out.Section, c.Line):
			return fmt.Errorf("artifacts: the line of the commit %.12s is not in the section", c.Commit)
		}
		told[c.Commit] = true
	}
	for _, c := range in.Changes {
		if !told[c.Commit] {
			return fmt.Errorf("artifacts: the report does not name the commit %.12s, %q", c.Commit, c.Title)
		}
	}
	var unread error
	read := func(from func(string) (string, bool, error), path string) (string, bool) {
		text, found, err := from(path)
		if err != nil && unread == nil {
			unread = fmt.Errorf("artifacts: %s cannot be read: %w", path, err)
		}
		return text, found && err == nil
	}
	wrong := checkReleaseFiles(in, out, func(path string) (string, bool) { return read(files.Now, path) },
		func(path string) (string, bool) { return read(files.Before, path) })
	// What a file that cannot be read would have said is not guessed.
	if unread != nil {
		return unread
	}
	return wrong
}

func checkReleaseFiles(in ReleaseContent, out ReleaseReport, now, before func(string) (string, bool)) error {
	if path := in.Rules.Notes; path != "" {
		if notes, ok := now(path); !ok || !strings.Contains(notes, out.Section) {
			return fmt.Errorf("artifacts: the section of the report does not stand word for word in %s", path)
		}
	}
	if path := in.Rules.Number; path != "" {
		if text, ok := now(path); !ok || !standsIn(text, out.Number) {
			return fmt.Errorf("artifacts: the number %s does not stand in %s", out.Number, path)
		}
		if text, ok := before(path); ok && standsIn(text, out.Number) {
			return fmt.Errorf("artifacts: the number %s stood in %s already before this run", out.Number, path)
		}
	}
	if in.Document != "" {
		if written, ok := now(ReleaseRulesFile); !ok || written != in.Document {
			return fmt.Errorf("artifacts: %s has to hold the text of the rules as it was given, and nothing else", ReleaseRulesFile)
		}
	}
	return nil
}

// standsIn reports whether the number stands in the text as a whole: not as a part of a longer one.
func standsIn(text, number string) bool {
	digit := func(i int) bool { return i >= 0 && i < len(text) && text[i] >= '0' && text[i] <= '9' }
	for at := 0; ; at++ {
		i := strings.Index(text[at:], number)
		if i < 0 {
			return false
		}
		at += i
		end := at + len(number)
		if !digit(at-1) && !(at > 0 && text[at-1] == '.') && !digit(end) && !(end < len(text) && text[end] == '.' && digit(end+1)) {
			return true
		}
	}
}
