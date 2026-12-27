package external

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/tracker"
)

// BoardSection is where a project describes its team's board.
const BoardSection = "the section board of .reel/process.yaml"

// ErrBoard is a description of a board that no card can be moved by. The message says what to put right.
var ErrBoard = errors.New("the board cannot be used")

// Policy is how far Reel moves cards by itself. Each moves forward.
type Policy string

const (
	// Forward never goes back, Ask goes back after a person's yes, Free goes back by itself.
	Forward Policy = "forward"
	Ask     Policy = "ask"
	Free    Policy = "free"
)

// maxColumn is how long the name of a column may be, in letters.
const maxColumn = 100

// BoardServer is the program that opens the board, with a login of its own.
type BoardServer = tracker.Server

// StageMoves are the columns for the beginning and the end of an external stage, "" for none.
type StageMoves struct {
	Waiting string `yaml:"waiting" json:"waiting"`
	Ended   string `yaml:"ended" json:"ended"`
}

// BoardMoves are the columns for what happens to a run, "" for none.
type BoardMoves struct {
	Started string                `yaml:"started" json:"started"`
	Opened  string                `yaml:"opened" json:"opened"`
	Merged  string                `yaml:"merged" json:"merged"`
	Stages  map[string]StageMoves `yaml:"stages" json:"stages"`
}

// Call is one call of the server. In every text of Arguments "{issue}" and "{column}" stand for the two.
type Call struct {
	Tool      string         `yaml:"tool" json:"tool"`
	Arguments map[string]any `yaml:"arguments" json:"arguments"`
}

// Reading is the call that reads a card, and the Place of its column in the answer.
type Reading struct {
	Call   `yaml:",inline"`
	Column string `yaml:"column" json:"column"`
}

// DeclaredBoard is the section as it is written.
type DeclaredBoard struct {
	Server  BoardServer `yaml:"server" json:"server"`
	Columns []string    `yaml:"columns" json:"columns"`
	Policy  Policy      `yaml:"policy" json:"policy"`
	Moves   BoardMoves  `yaml:"moves" json:"moves"`
	Read    Reading     `yaml:"read" json:"read"`
	Move    Call        `yaml:"move" json:"move"`
}

// Setup is a board that was checked. Digest names all of it, and is what a person allows.
type Setup struct {
	DeclaredBoard
	Place  Place
	Digest string
}

// Leads are the columns of a board and what leads a card to them: by them it is known where a card belongs.
type Leads struct {
	Columns []string
	Moves   BoardMoves
}

func (s Setup) Leads() Leads { return Leads{Columns: s.Columns, Moves: s.Moves} }

var boardTool = regexp.MustCompile(`^[A-Za-z0-9_.-]{1,64}$`)

const (
	issueMark  = "{issue}"
	columnMark = "{column}"
)

// BuildBoard checks the section. stages are the external stages the project's process has.
func BuildBoard(d DeclaredBoard, stages []string) (Setup, error) {
	refused := func(format string, args ...any) (Setup, error) {
		return Setup{}, fmt.Errorf("%w: %s: "+format, append([]any{ErrBoard, BoardSection}, args...)...)
	}
	// Before anything whose message could quote the arguments.
	if kind := secretIn(d); kind != "" {
		return refused("it holds what looks like a secret (%s): take it out; the server gets its login from a file named in reads", kind)
	}
	if err := d.Server.Check(); err != nil {
		return refused("server: %w", err)
	}
	if len(d.Columns) < 2 {
		return refused("columns: list the columns of the board in their order, two at least")
	}
	for i, name := range d.Columns {
		switch {
		case strings.TrimSpace(name) != name || name == "":
			return refused("columns: %q is no name of a column", name)
		case utf8.RuneCountInString(name) > maxColumn:
			return refused("columns: a name is longer than %d letters", maxColumn)
		case slices.Contains(d.Columns[:i], name):
			return refused("columns: %q stands twice", name)
		}
	}
	named := map[string]string{"moves.started": d.Moves.Started, "moves.opened": d.Moves.Opened, "moves.merged": d.Moves.Merged}
	for stage, m := range d.Moves.Stages {
		if !slices.Contains(stages, stage) {
			return refused("moves.stages: the process has no external stage %q; those there are: %s", stage, orNone(stages))
		}
		if m == (StageMoves{}) {
			return refused("moves.stages.%s: name a column for waiting, ended or both", stage)
		}
		named["moves.stages."+stage+".waiting"], named["moves.stages."+stage+".ended"] = m.Waiting, m.Ended
	}
	some := false
	for _, at := range slices.Sorted(maps.Keys(named)) {
		if column := named[at]; column != "" && !slices.Contains(d.Columns, column) {
			return refused("%s: %q is not in columns", at, column)
		} else if column != "" {
			some = true
		}
	}
	if !some {
		return refused("moves: say which event leads to which column: started, opened, merged or stages")
	}
	if d.Policy != Forward && d.Policy != Ask && d.Policy != Free {
		return refused("policy: %q: write forward, ask or free", d.Policy)
	}
	for _, c := range []struct {
		name  string
		call  Call
		marks []string
	}{{"read", d.Read.Call, []string{issueMark}}, {"move", d.Move, []string{issueMark, columnMark}}} {
		if !boardTool.MatchString(c.call.Tool) {
			return refused("%s: tool %q: name one tool of the server", c.name, c.call.Tool)
		}
		if err := plainArguments(c.call.Arguments, c.name+".arguments"); err != nil {
			return refused("%w", err)
		}
		for _, mark := range []string{issueMark, columnMark} {
			if has, wants := holds(c.call.Arguments, mark), slices.Contains(c.marks, mark); wants && !has {
				return refused("%s.arguments: nothing holds %q, so the call would not say which", c.name, mark)
			} else if has && !wants {
				return refused("%s.arguments: %s has no meaning in a reading", c.name, mark)
			}
		}
	}
	place, err := ParsePlace(d.Read.Column)
	if err != nil {
		return refused("read.column: %w", err)
	}
	content, err := json.Marshal(d)
	if err != nil {
		return refused("%w", err)
	}
	var tree any
	if err := json.Unmarshal(content, &tree); err != nil {
		return refused("%w", err)
	}
	if text, bad := hidden(tree); bad {
		return refused("%q holds a character that cannot be seen: take it out", text)
	}
	sum := sha256.Sum256(append([]byte("board 1\n"), content...))
	return Setup{DeclaredBoard: d, Place: place, Digest: hex.EncodeToString(sum[:])}, nil
}

func orNone(names []string) string {
	if len(names) == 0 {
		return "none"
	}
	return strings.Join(names, ", ")
}

func secretIn(d DeclaredBoard) string {
	// What cannot be written as JSON is refused later, by its place.
	content, _ := json.Marshal(d)
	return strings.Join(artifacts.FindSecrets(content), ", ")
}

// plainArguments refuses what JSON has no word for, and a mark that YAML read as a map.
func plainArguments(v any, at string) error {
	switch v := v.(type) {
	case string, bool, int, int64, uint64, float64:
		return nil
	case []any:
		for i, x := range v {
			if err := plainArguments(x, fmt.Sprintf("%s.%d", at, i)); err != nil {
				return err
			}
		}
		return nil
	case map[string]any:
		for _, mark := range []string{issueMark, columnMark} {
			if x, ok := v[strings.Trim(mark, "{}")]; ok && x == nil && len(v) == 1 {
				return fmt.Errorf("%s: write %q in quotes", at, mark)
			}
		}
		for _, key := range slices.Sorted(maps.Keys(v)) {
			if err := plainArguments(v[key], at+"."+key); err != nil {
				return err
			}
		}
		return nil
	case nil:
		return fmt.Errorf("%s is null; leave it out instead", at)
	}
	return fmt.Errorf("%s: write it as a text in quotes, a number, true or false, a list or a map", at)
}

func hidden(v any) (string, bool) {
	switch v := v.(type) {
	case string:
		return v, strings.ContainsFunc(v, func(r rune) bool { return !unicode.IsPrint(r) })
	case []any:
		for _, x := range v {
			if text, bad := hidden(x); bad {
				return text, true
			}
		}
	case map[string]any:
		for key, x := range v {
			if text, bad := hidden(key); bad {
				return text, true
			}
			if text, bad := hidden(x); bad {
				return text, true
			}
		}
	}
	return "", false
}

func holds(v any, mark string) bool {
	switch v := v.(type) {
	case string:
		return strings.Contains(v, mark)
	case []any:
		return slices.ContainsFunc(v, func(x any) bool { return holds(x, mark) })
	case map[string]any:
		for _, x := range v {
			if holds(x, mark) {
				return true
			}
		}
	}
	return false
}

// ReadArguments are those of the call that reads the card of an issue.
func (s Setup) ReadArguments(issue string) map[string]any {
	return filled(s.Read.Arguments, strings.NewReplacer(issueMark, issue)).(map[string]any)
}

// MoveArguments are those of the call that moves it.
func (s Setup) MoveArguments(issue, column string) map[string]any {
	return filled(s.Move.Arguments, strings.NewReplacer(issueMark, issue, columnMark, column)).(map[string]any)
}

// filled is a copy with the marks replaced in every text, once: what was put in is not read again.
func filled(v any, with *strings.Replacer) any {
	switch v := v.(type) {
	case string:
		return with.Replace(v)
	case []any:
		out := make([]any, len(v))
		for i, x := range v {
			out[i] = filled(x, with)
		}
		return out
	case map[string]any:
		out := make(map[string]any, len(v))
		for key, x := range v {
			out[key] = filled(x, with)
		}
		return out
	}
	return v
}

// Place is where in the JSON of an answer the column stands: names joined by dots, and [key=value] for the
// element of a list whose key is that text.
type Place []step

type step struct{ name, key, value string }

func (s step) String() string {
	if s.key == "" {
		return s.name
	}
	return "[" + s.key + "=" + s.value + "]"
}

// ParsePlace reads a place such as customFields[name=State].value.name.
func ParsePlace(text string) (Place, error) {
	bad := func(why string) (Place, error) {
		return nil, fmt.Errorf("%q: %s; write names joined by dots, and [key=value] for an element of a list", text, why)
	}
	var out Place
	for rest, first := text, true; rest != "" || first; first = false {
		switch {
		case strings.HasPrefix(rest, "["):
			inside, after, closed := strings.Cut(rest[1:], "]")
			key, value, paired := strings.Cut(inside, "=")
			if !closed || !paired || key == "" || value == "" {
				return bad("a choice from a list is [key=value]")
			}
			if after != "" && after[0] != '.' && after[0] != '[' {
				return bad("a dot is missing after ]")
			}
			out, rest = append(out, step{key: key, value: value}), after
		default:
			if !first {
				rest = strings.TrimPrefix(rest, ".")
			}
			end := strings.IndexAny(rest, ".[]=")
			if end < 0 {
				end = len(rest)
			}
			if end == 0 || end < len(rest) && (rest[end] == ']' || rest[end] == '=') {
				return bad("a name is missing")
			}
			out, rest = append(out, step{name: rest[:end]}), rest[end:]
		}
	}
	return out, nil
}

// In is the text that stands there in an answer. An error names the step that led nowhere, and nothing of
// the answer.
func (p Place) In(answer any) (string, error) {
	at := ""
	for _, s := range p {
		if at != "" && s.key == "" {
			at += "."
		}
		at += s.String()
		var next any
		found := false
		if s.key == "" {
			object, _ := answer.(map[string]any)
			next, found = object[s.name]
		} else {
			list, _ := answer.([]any)
			for _, x := range list {
				if object, ok := x.(map[string]any); ok && object[s.key] == s.value {
					next, found = object, true
					break
				}
			}
		}
		if !found {
			return "", fmt.Errorf("the answer has nothing at %s", at)
		}
		answer = next
	}
	text, ok := answer.(string)
	if !ok || strings.TrimSpace(text) == "" {
		return "", fmt.Errorf("what the answer has at %s is no text", at)
	}
	return text, nil
}

// Board opens the team's board through the server a person allowed.
//
// It may refuse where the server does not start, does not answer or answers with no JSON. It makes the named
// calls alone, with the issue and the column put in, and never repeats one. It runs the server in a sandbox
// alone, with the named hosts and files. No error of it holds a word of the server, and none of its answers
// says that a card went: the next reading does.
type Board interface {
	// Sweep stops what an earlier Reel left. Nothing is read before it succeeds.
	Sweep(ctx context.Context) error
	// Open starts the server. closed are places it reads nothing of, such as the folders of projects.
	Open(ctx context.Context, what Setup, closed []string) (Cards, error)
}

// Cards are one conversation with the board.
type Cards interface {
	// Column is where the card of an issue is.
	Column(ctx context.Context, issue string) (string, error)
	// Move makes the call. An error of it does not say that the card stayed: servers give one of a call that
	// did its work too, when the tracker's answer came too late for them.
	Move(ctx context.Context, issue, column string) error
	// Close ends the server. An error says that it may still run.
	Close(ctx context.Context) error
}
