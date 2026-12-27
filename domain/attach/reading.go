package attach

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/fapost-reel/reel/domain/artifacts"
)

// Reading is what an agent proposed for a folder, as it is kept.
type Reading struct {
	// Schema is the form it is kept in, readingSchema.
	Schema int `json:"schema"`
	// Commit is the one the agent read, Files those of it and Read the number the agent says it read.
	Commit string `json:"commit"`
	Files  int    `json:"files"`
	Read   int    `json:"read"`
	// NotRead and Unsure are shown and never committed.
	NotRead []string `json:"notRead"`
	Unsure  []string `json:"unsure"`
	// Documents are the proposed texts by path, only Glossary, Architecture and Rules.
	Documents map[string]string `json:"documents"`
	USD       float64           `json:"usd"`
	Priced    bool              `json:"priced"`
	Took      time.Duration     `json:"took"`
	At        time.Time         `json:"at"`
}

const readingSchema = 1

// Stored is the reading as it is kept, and StoredReading reads that.
func (r Reading) Stored() ([]byte, error) {
	r.Schema = readingSchema
	return json.Marshal(r)
}

func StoredReading(content []byte) (Reading, error) {
	var r Reading
	if err := json.Unmarshal(content, &r); err != nil {
		return Reading{}, err
	}
	if r.Schema > readingSchema {
		return Reading{}, errors.New("a newer Reel kept it")
	}
	return r, nil
}

// TextDigest names a text a person is shown, so that a yes holds for it alone.
func TextDigest(text string) string {
	sum := sha256.Sum256([]byte(text))
	return hex.EncodeToString(sum[:])
}

// The limits of what an agent writes: all of it, one document, and its notes.
const (
	answerLimit   = 256 << 10
	documentLimit = 64 << 10
	noteLimit     = 1 << 10
	notesLimit    = 100
)

// forms are the documents an agent may propose: its field for each and the heading the form begins with.
var documents = []struct{ path, field, heading string }{
	{Glossary, "glossary", "# Glossary"},
	{Architecture, "architecture", "# Architecture"},
	{Rules, "rules", "# Rules and Invariants"},
}

// ParseReading reads the agent's JSON: {"read": 58, "notRead": [..], "unsure": [..], "glossary": "..",
// "architecture": "..", "rules": ".."}. want are the paths of the documents asked for: each has to be
// there, and no other. An error quotes nothing of what the agent wrote.
func ParseReading(content []byte, want []string) (Reading, error) {
	var none Reading
	if len(content) > answerLimit {
		return none, fmt.Errorf("it is over %d KiB", answerLimit>>10)
	}
	if !utf8.Valid(content) {
		return none, errors.New("it is not UTF-8")
	}
	// By their exact names: Go would take a name in capitals too.
	var said map[string]json.RawMessage
	decoder := json.NewDecoder(bytes.NewReader(content))
	if err := decoder.Decode(&said); err != nil {
		return none, errors.New("it is not one JSON object")
	}
	if _, err := decoder.Token(); err != io.EOF {
		return none, errors.New("it holds more than one JSON object")
	}
	r := Reading{Read: -1, Documents: map[string]string{}}
	for name, value := range said {
		var into any
		var text *string
		at := slices.IndexFunc(documents, func(d struct{ path, field, heading string }) bool { return d.field == name })
		switch {
		case name == "read":
			into = &r.Read
		case name == "notRead":
			into = &r.NotRead
		case name == "unsure":
			into = &r.Unsure
		case at >= 0 && slices.Contains(want, documents[at].path):
			into = &text
		default:
			return none, errors.New(`it has a field that was not asked for: only "read", "notRead", "unsure" and the documents`)
		}
		if err := json.Unmarshal(value, into); err != nil || string(value) == "null" {
			return none, errors.New("a field is not of its kind: a number for \"read\", lists of strings for the notes, a string for a document")
		}
		if text == nil {
			continue
		}
		r.Documents[documents[at].path] = strings.TrimRight(*text, "\n") + "\n"
	}
	if r.Read < 0 {
		return none, errors.New(`"read" is the number of files you read`)
	}
	for _, path := range want {
		text, there := r.Documents[path]
		if !there {
			return none, fmt.Errorf("the document %s is missing", path)
		}
		if err := Sound(path, text); err != nil {
			return none, err
		}
	}
	for _, notes := range [][]string{r.NotRead, r.Unsure} {
		if len(notes) > notesLimit {
			return none, fmt.Errorf("a list has more than %d entries", notesLimit)
		}
		for _, note := range notes {
			if len(note) > noteLimit || !shown(note) || artifacts.FindSecrets([]byte(note)) != nil {
				return none, errors.New(`an entry of "notRead" or "unsure" is too long, has a key, or has characters that would not be seen`)
			}
		}
	}
	return r, nil
}

// Earlier is the reading as the next agent is given it: what an agent writes, by its own field names,
// with the documents that are asked for again.
func (r Reading) Earlier(want []string) ([]byte, error) {
	out := map[string]any{"read": r.Read, "notRead": append([]string{}, r.NotRead...), "unsure": append([]string{}, r.Unsure...)}
	for _, d := range documents {
		if text, there := r.Documents[d.path]; there && slices.Contains(want, d.path) {
			out[d.field] = text
		}
	}
	return json.Marshal(out)
}

// shown says that a text is seen as it is: nothing hides, turns around or is left unseen.
func shown(text string) bool {
	return utf8.ValidString(text) && !strings.ContainsFunc(text, func(r rune) bool {
		return r != '\n' && r != '\t' &&
			(!unicode.IsPrint(r) || unicode.In(r, unicode.Variation_Selector, unicode.Other_Default_Ignorable_Code_Point))
	})
}

var (
	// ruleItem is the start of a rule.
	ruleItem = regexp.MustCompile(`^- \S`)
	heading  = regexp.MustCompile(`^#{1,6} `)
)

// Sound says why a document cannot stand in a commit, nil when it can. It is asked when the agent's
// answer is read and again before the commit. An error quotes nothing of the text.
func Sound(path, text string) error {
	at := slices.IndexFunc(documents, func(d struct{ path, field, heading string }) bool { return d.path == path })
	refused := func(why string) error { return fmt.Errorf("%s: %s", path, why) }
	switch {
	case at < 0:
		return errors.New("an agent proposes the glossary, the architecture and the rules alone")
	case len(text) > documentLimit:
		return refused(fmt.Sprintf("it is over %d KiB", documentLimit>>10))
	case !shown(text):
		return refused("it has characters that would not be seen as they are: only text, line breaks (no carriage returns) and tabs")
	// Frontmatter or another first line could make Jig read it as another document.
	case !strings.HasPrefix(text, documents[at].heading+"\n"):
		return refused("it does not begin with the line \"" + documents[at].heading + "\"")
	case artifacts.FindSecrets([]byte(text)) != nil:
		return refused("it holds what looks like a key: " + artifacts.NameSecrets([]byte(text)))
	}
	// What stands below would look like the end of the document.
	if strings.Contains(text, "\n\n\n\n") {
		return refused("it has more than two empty lines in a row")
	}
	if path == Rules && !sourced(text) {
		return refused(`it holds headings and rules alone: a rule begins with "- " at the start of a line, its other lines are indented by two spaces, and it names where it was seen in a part "Source:"`)
	}
	return nil
}

// sourced holds the rules to one narrow form, so that nothing Markdown shows as a rule of its own is
// without a source: headings, items that begin with "- " at the start of a line, and under an item
// lines indented by two spaces or more. Each item has a source.
func sourced(text string) bool {
	item, has := false, true
	for line := range strings.Lines(text) {
		line = strings.TrimRight(line, " \t\n")
		starts := ruleItem.MatchString(line)
		switch {
		case line == "":
			continue
		case starts, heading.MatchString(line):
			if !has {
				return false
			}
			item, has = starts, !starts
		case !item || !strings.HasPrefix(line, "  "):
			return false
		}
		has = has || strings.Contains(line, "Source:")
	}
	return has
}

// manifests name what a project is built with; the agent is told where they are.
var manifests = []string{"package.json", "composer.json", "go.mod", "Cargo.toml", "pyproject.toml", "requirements.txt",
	"Gemfile", "pom.xml", "build.gradle", "build.gradle.kts", "Package.swift", "pubspec.yaml", "Makefile", "Dockerfile"}

// listLimit bounds each part of the overview, so that a huge project does not fill the agent's mind.
const listLimit = 500

// Briefing is the overview an agent is given: the documents asked for, then the files by name.
func Briefing(want []string, files map[string]File) []byte {
	var asked []string
	for _, d := range documents {
		if slices.Contains(want, d.path) {
			asked = append(asked, d.field)
		}
	}
	return append([]byte("Documents asked for: "+strings.Join(asked, ", ")+".\n\n"), Overview(files)...)
}

// Overview lists a commit for the agent: folders with their numbers of files, manifests and documents.
// Names only.
func Overview(files map[string]File) []byte {
	folders := map[string]int{}
	var built, written []string
	for _, file := range slices.Sorted(maps.Keys(files)) {
		parts := strings.Split(file, "/")
		if slices.ContainsFunc(parts[:len(parts)-1], func(dir string) bool { return slices.Contains(noSource, dir) }) {
			continue
		}
		folders[path.Dir(file)+"/"]++
		if slices.Contains(manifests, path.Base(file)) {
			built = append(built, file)
		}
		if ext := path.Ext(file); ext == ".md" || ext == ".rst" || ext == ".adoc" {
			written = append(written, file)
		}
	}
	var out bytes.Buffer
	list := func(title string, lines []string) {
		fmt.Fprintf(&out, "%s:\n", title)
		for _, line := range lines[:min(len(lines), listLimit)] {
			// A name with a line break or an unseen character is written out.
			if !shown(line) || strings.ContainsAny(line, "\n\t") {
				line = strconv.Quote(line)
			}
			fmt.Fprintf(&out, "%s\n", line)
		}
		if more := len(lines) - listLimit; more > 0 {
			fmt.Fprintf(&out, "and %d more\n", more)
		}
		out.WriteString("\n")
	}
	var counted []string
	for _, dir := range slices.Sorted(maps.Keys(folders)) {
		counted = append(counted, fmt.Sprintf("%s %d", dir, folders[dir]))
	}
	list("Folders, with the number of files in each", counted)
	list("Manifests", built)
	list("Documents", written)
	return out.Bytes()
}
