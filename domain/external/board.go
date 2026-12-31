package external

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strconv"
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
	Waiting string `yaml:"waiting,omitempty" json:"waiting"`
	Ended   string `yaml:"ended,omitempty" json:"ended"`
}

// BoardMoves are the columns for what happens to a run, "" for none.
type BoardMoves struct {
	Started string                `yaml:"started,omitempty" json:"started"`
	Opened  string                `yaml:"opened,omitempty" json:"opened"`
	Merged  string                `yaml:"merged,omitempty" json:"merged"`
	Stages  map[string]StageMoves `yaml:"stages,omitempty" json:"stages"`
}

// Call is one call of the server, or one request over HTTP: a path under one method, and a Body. In every text of
// Arguments and Body, and in the path, "{issue}", "{column}" and "{column_id}" stand for the three.
type Call struct {
	Tool      string         `yaml:"tool,omitempty" json:"tool"`
	Arguments map[string]any `yaml:"arguments,omitempty" json:"arguments"`

	Get   string         `yaml:"get,omitempty" json:"get,omitempty"`
	Post  string         `yaml:"post,omitempty" json:"post,omitempty"`
	Put   string         `yaml:"put,omitempty" json:"put,omitempty"`
	Patch string         `yaml:"patch,omitempty" json:"patch,omitempty"`
	Body  map[string]any `yaml:"body,omitempty" json:"body,omitempty"`
}

// Reading is the call that reads a card, and the Place of its column in the answer. Over HTTP, Item is the Place of what
// the tracker moves in place of the issue: "{item}" stands for it in the move. None is then the column of a card that is
// on the board and has no value there. ColumnID is the Place of the id of the column, for a tracker that lists its
// columns and says which holds the card: a column is then known by that id, and "{from_id}" stands for it in the move.
type Reading struct {
	Call     `yaml:",inline"`
	Column   string `yaml:"column,omitempty" json:"column"`
	Item     string `yaml:"item,omitempty" json:"item,omitempty"`
	None     string `yaml:"none,omitempty" json:"none,omitempty"`
	ColumnID string `yaml:"column_id,omitempty" json:"column_id,omitempty"`
}

// DeclaredBoard is the section as it is written, with exactly one of Server and HTTP. The digest of a yes is made of
// its JSON: a field that comes later is left out of it while it is empty, or every yes would be asked for again.
// In YAML an empty field is left out, so that a section Reel writes reads as one a person wrote.
type DeclaredBoard struct {
	Server  BoardServer `yaml:"server,omitempty" json:"server"`
	Columns []string    `yaml:"columns,omitempty" json:"columns"`
	Policy  Policy      `yaml:"policy,omitempty" json:"policy"`
	Moves   BoardMoves  `yaml:"moves,omitempty" json:"moves"`
	Read    Reading     `yaml:"read,omitempty" json:"read"`
	Move    Call        `yaml:"move,omitempty" json:"move"`
	HTTP    *BoardHTTP  `yaml:"http,omitempty" json:"http,omitempty"`
	// IDs are what the tracker calls the columns by, for one that takes no name.
	IDs map[string]string `yaml:"ids,omitempty" json:"ids,omitempty"`
}

// Setup is a board that was checked. Digest names all of it, and is what a person allows. Account is the project's on
// its forge, by which a program is asked for a token: it is no part of what is described.
type Setup struct {
	DeclaredBoard
	Place     Place
	who, item Place
	columnID  Place
	Digest    string
	Account   string `json:"-"`
}

// Leads are the columns of a board and what leads a card to them: by them it is known where a card belongs. Address
// is the tracker's over HTTP, "" for a server: by it the projects are known that share a token, but for those whose
// token is From a program.
type Leads struct {
	Columns []string   `json:"columns"`
	Moves   BoardMoves `json:"moves"`
	Address string     `json:"address,omitempty"`
	From    string     `json:"from,omitempty"`
}

func (s Setup) Leads() Leads {
	out := Leads{Columns: s.Columns, Moves: s.Moves}
	if s.HTTP != nil {
		out.Address, out.From = s.HTTP.Address, s.HTTP.Auth.From
	}
	return out
}

var (
	boardTool = regexp.MustCompile(`^[A-Za-z0-9_.-]{1,64}$`)
	// itemID is the form of an id: the move takes nothing that somebody wrote, such as a title.
	itemID = regexp.MustCompile(`^[A-Za-z0-9_=:/.+-]{1,200}$`)
)

const (
	issueMark  = "{issue}"
	columnMark = "{column}"
	idMark     = "{column_id}"
	// itemMark means something only where the section reads an item.
	itemMark = "{item}"
	// fromMark means something only where the section reads the id of the column.
	fromMark = "{from_id}"
)

// BuildBoard checks the section. stages are the external stages the project's process has.
func BuildBoard(d DeclaredBoard, stages []string) (Setup, error) {
	refused := func(format string, args ...any) (Setup, error) {
		return Setup{}, fmt.Errorf("%w: %s: "+format, append([]any{ErrBoard, BoardSection}, args...)...)
	}
	// Before anything whose message could quote the arguments.
	if kind := secretIn(d); kind != "" {
		return refused("it holds what looks like a secret (%s): take it out; a server gets its login from a file named in reads, and a token is typed on the page", kind)
	}
	served := len(d.Server.Command)+len(d.Server.Hosts)+len(d.Server.Reads) > 0
	switch {
	case served == (d.HTTP != nil):
		return refused("write exactly one of server or http; a server has a command")
	case served:
		if err := d.Server.Check(); err != nil {
			return refused("server: %w", err)
		}
	default:
		if err := d.checkHTTP(); err != nil {
			return refused("%w", err)
		}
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
	if served {
		if err := d.checkCalls(); err != nil {
			return refused("%w", err)
		}
	}
	if err := d.checkIDs(); err != nil {
		return refused("%w", err)
	}
	place, err := ParsePlace(d.Read.Column)
	if err != nil {
		return refused("read.column: %w", err)
	}
	item, err := d.checkItem()
	if err != nil {
		return refused("%w", err)
	}
	columnID, err := d.checkColumnID()
	if err != nil {
		return refused("%w", err)
	}
	var who Place
	if d.HTTP != nil {
		if who, err = ParsePlace(d.HTTP.Who.Name); err != nil {
			return refused("http.who.name: %w", err)
		}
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
	s := Setup{DeclaredBoard: d, Place: place, who: who, item: item, columnID: columnID, Digest: hex.EncodeToString(sum[:])}
	for _, column := range d.Columns {
		if d.HTTP == nil {
			break
		}
		if _, err := s.MoveRequest("X-1", Standing{Item: "x", From: "x"}, column); err != nil {
			return refused("move to %q: %w", column, err)
		}
	}
	return s, nil
}

// checkItem is the place of the item, nil where the section names none.
func (d DeclaredBoard) checkItem() (Place, error) {
	switch {
	case d.HTTP == nil && d.Read.Item+d.Read.None != "":
		return nil, errors.New("read.item and read.none are those of http: a server has neither")
	case d.Read.Item == "":
		if d.Read.None != "" {
			return nil, errors.New("read.none: only read.item tells a card without a value from no card: write that too")
		}
		if d.moves(itemMark) {
			return nil, fmt.Errorf("read.item: move holds %q: write where it stands in the answer to read", itemMark)
		}
		return nil, nil
	case d.Read.None != "" && !slices.Contains(d.Columns, d.Read.None):
		return nil, fmt.Errorf("read.none: %q is not in columns", d.Read.None)
	}
	place, err := ParsePlace(d.Read.Item)
	if err != nil {
		return nil, fmt.Errorf("read.item: %w", err)
	}
	return place, nil
}

// checkColumnID is the place of the id of the column, nil where the section names none.
func (d DeclaredBoard) checkColumnID() (Place, error) {
	switch {
	case d.Read.ColumnID == "":
		if d.moves(fromMark) {
			return nil, fmt.Errorf("read.column_id: move holds %q: write where the id of the card's column stands in the answer to read", fromMark)
		}
		return nil, nil
	case d.HTTP == nil:
		return nil, errors.New("read.column_id is one of http: a server has none")
	case len(d.IDs) == 0:
		return nil, errors.New("read.column_id: a column is known by it, so write the id of each under ids")
	}
	place, err := ParsePlace(d.Read.ColumnID)
	if err != nil {
		return nil, fmt.Errorf("read.column_id: %w", err)
	}
	if place.choice() < 0 {
		return nil, fmt.Errorf("read.column_id: %q: choose the column that holds the card from their list by [key=value]", d.Read.ColumnID)
	}
	return place, nil
}

// moves says whether the move holds a mark that only a section of a later release reads. Inside a longer text it is
// what it was before there was one.
func (d DeclaredBoard) moves(mark string) bool {
	content, _ := json.Marshal(d.Move.Body)
	return strings.Contains(string(content), `"`+mark+`"`)
}

// checkCalls says what of the calls of a server cannot be taken.
func (d DeclaredBoard) checkCalls() error {
	for _, c := range []struct {
		name  string
		call  Call
		marks []string
	}{{"read", d.Read.Call, []string{issueMark}}, {"move", d.Move, allMarks}} {
		if method, _, err := c.call.method(); method != "" || err != nil || c.call.Body != nil {
			return fmt.Errorf("%s: a method and a body are those of http; a server has tool and arguments", c.name)
		}
		if !boardTool.MatchString(c.call.Tool) {
			return fmt.Errorf("%s: tool %q: name one tool of the server", c.name, c.call.Tool)
		}
		if err := plainArguments(c.call.Arguments, c.name+".arguments"); err != nil {
			return err
		}
		if err := c.call.checkMarks(c.name+".arguments", c.marks); err != nil {
			return err
		}
	}
	return nil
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
		for _, mark := range append(slices.Clone(allMarks), itemMark, fromMark) {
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

// Standing is where a card stands: its column, and what its move needs, "" where the section reads none. Item is what the
// tracker moves in place of the issue, From the id of the column.
type Standing struct{ Item, From, Column string }

// Unclear is why an answer that is whole gives a card no place: it stays so until a person puts that right. Board says
// that this is so for every card of the board.
type Unclear struct {
	Why   string
	Board bool
}

func (u Unclear) Error() string { return u.Why }

// Card is what an answer to the reading says of a card. One that is on the board without a value stands in the column
// the section names for that.
func (s Setup) Card(answer any) (Standing, error) {
	var at Standing
	var none nothing
	var err error
	if s.item != nil {
		if at.Item, err = s.item.In(answer); errors.As(err, &none) {
			return Standing{}, errors.New("the issue has no card on this board")
		} else if err != nil {
			return Standing{}, err
		} else if !itemID.MatchString(at.Item) {
			return Standing{}, errors.New("what stands at read.item is no id of a card")
		}
	}
	if s.columnID != nil {
		at.From, at.Column, err = s.listed(answer)
	}
	if err == nil && at.Column == "" {
		if at.Column, err = s.Place.In(answer); s.columnID != nil && slices.Contains(s.Columns, at.Column) {
			err = Unclear{Why: "the card stands in another column called " + at.Column + " than the one this section knows: rename it, or set the board up again"}
		}
	}
	if errors.As(err, &none) && s.Read.None != "" {
		at.Column, err = s.Read.None, nil
	}
	if err != nil {
		return Standing{}, err
	}
	return at, nil
}

// end is what a move takes of an id: its last part, where the answer gives an address of it.
func end(id string) string { return id[strings.LastIndex(id, "/")+1:] }

// listed finds the one column that holds the card among all those of the answer: from is the end of its id, column its
// name in the section, "" where the section does not have it.
func (s Setup) listed(answer any) (from, column string, err error) {
	last := s.columnID.choice()
	choice := s.columnID[last]
	v, at, err := s.columnID[:last].find(answer)
	if err != nil {
		return "", "", err
	}
	list, whole := v.([]any)
	if !whole {
		return "", "", fmt.Errorf("the answer has no list at %s", at)
	}
	names := map[string]string{}
	for _, name := range s.Columns {
		names[s.IDs[name]] = name
	}
	there, here, unsaid := map[string]bool{}, 0, false
	for _, element := range list {
		id, err := s.columnID[last+1:].In(element)
		if err != nil {
			return "", "", fmt.Errorf("a column in the answer has no id: %w", err)
		}
		name := cmp.Or(names[id], names[end(id)])
		there[name], unsaid = true, unsaid || choice.of(element) == nil
		if choice.chooses(element) {
			here, from, column = here+1, end(id), name
		}
	}
	for _, name := range s.Columns {
		if !there[name] {
			return "", "", Unclear{Why: "the board has no column " + name + " under the id this section knows: set the board up again", Board: true}
		}
	}
	switch {
	case unsaid:
		return "", "", errors.New("the answer does not say of each column whether the card is in it")
	case here == 0:
		return "", "", nothing("the issue has no card on this board")
	case here > 1:
		return "", "", Unclear{Why: "the card stands in several columns of the board at once: leave it one of them"}
	case !itemID.MatchString(from):
		return "", "", errors.New("what stands at read.column_id is no id of a column")
	}
	return from, column, nil
}

// ReadArguments are those of the call that reads the card of an issue.
func (s Setup) ReadArguments(issue string) map[string]any {
	return filled(s.Read.Arguments, strings.NewReplacer(issueMark, issue)).(map[string]any)
}

// MoveArguments are those of the call that moves it.
func (s Setup) MoveArguments(issue, column string) map[string]any {
	return filled(s.Move.Arguments, strings.NewReplacer(issueMark, issue, columnMark, column, idMark, s.IDs[column])).(map[string]any)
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
// element of a list whose key is that text. A key may lead inside the element: [field.id=value].
type Place []step

type step struct{ name, key, value string }

// nothing is what a place says of an answer that is whole and has no value there: the list it chooses from last lacks
// the element.
type nothing string

func (n nothing) Error() string { return string(n) }

// of is what an element of a list has at the key, nil where it has nothing.
func (s step) of(element any) any {
	object, _ := element.(map[string]any)
	if whole, there := object[s.key]; there {
		return whole
	}
	for name := range strings.SplitSeq(s.key, ".") {
		object, _ := element.(map[string]any)
		element = object[name]
	}
	return element
}

// chooses says whether an element of a list is the one, by a text or a number.
func (s step) chooses(element any) bool {
	v := s.of(element)
	if n, ok := v.(float64); ok {
		return strconv.FormatFloat(n, 'f', -1, 64) == s.value
	}
	return v == s.value
}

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
	answer, at, err := p.find(answer)
	if err != nil {
		return "", err
	}
	text, ok := answer.(string)
	if answer == nil {
		return "", nothing("what the answer has at " + at + " is no text")
	}
	if !ok || strings.TrimSpace(text) == "" {
		return "", fmt.Errorf("what the answer has at %s is no text", at)
	}
	return text, nil
}

// choice is the last step that chooses from a list, -1 where none does.
func (p Place) choice() int {
	for i, s := range slices.Backward(p) {
		if s.key != "" {
			return i
		}
	}
	return -1
}

// find is what stands there, and the place as far as it was followed.
func (p Place) find(answer any) (v any, at string, err error) {
	last := p.choice()
	for i, s := range p {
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
			list, whole := answer.([]any)
			if n := slices.IndexFunc(list, s.chooses); n >= 0 {
				next, found = list[n], true
			} else if whole && i == last {
				return nil, at, nothing("the answer has nothing at " + at)
			}
		}
		if !found {
			return nil, at, fmt.Errorf("the answer has nothing at %s", at)
		}
		answer = next
	}
	return answer, at, nil
}

// Board opens the team's board as a person allowed: through a server, or by requests to the tracker.
//
// It may refuse where the server or the tracker does not answer or answers with no JSON. It makes the named
// calls alone, with the issue and the column put in, and never repeats one. It runs a server in a sandbox
// alone, with the named hosts and files. No error of it holds a word of the server or of the tracker, and none
// of its answers says that a card went: the next reading does.
type Board interface {
	// Sweep stops what an earlier Reel left. Nothing is read before it succeeds.
	Sweep(ctx context.Context) error
	// Open starts the conversation, and the server where there is one. closed are places it reads nothing of, such
	// as the folders of projects.
	Open(ctx context.Context, what Setup, closed []string) (Cards, error)
}

// Cards are one conversation with the board.
type Cards interface {
	// Column is where the card of an issue is.
	Column(ctx context.Context, issue string) (string, error)
	// Move makes the call. An error of it does not say that the card stayed: servers give one of a call that
	// did its work too, when the tracker's answer came too late for them. It is made at once: what has to be waited
	// for, Column waits for, since a move is written down before it is made.
	Move(ctx context.Context, issue, column string) error
	// Close ends the server. An error says that it may still run.
	Close(ctx context.Context) error
}

// Tracker is the Board of what is asked over HTTP, by a token that Reel holds.
//
// The token goes in the named header to the allowed address alone, over https and after no redirect; no error, no
// column and no name it gives holds it. It keeps a distance between two requests to one address, and makes none
// before the time an address that was asked too often named, but for a move, which waits for nothing.
//
// A token that a program of the person's holds is asked for each time, as the Account of the Setup, and is kept nowhere.
// It goes with no section that Takes refuses.
type Tracker interface {
	Board
	// Lend is the token the program holds for the account at the address of a tracker, "" for the only one, for the
	// caller to clear. A token of another account is refused: where the program does not say whose it is, the tracker is
	// asked that in its turn, before the token does anything else.
	Lend(ctx context.Context, program, address, account string) ([]byte, error)
	// Takes says why the section may not have the token it asks for, nil where it may. It asks nobody.
	Takes(what Setup) error
	// Who is whose the token is, by the name the tracker gives.
	Who(ctx context.Context, what Setup, token []byte) (string, error)
}
