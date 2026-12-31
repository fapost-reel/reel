package settings

import (
	"bytes"
	"context"
	"encoding/json"
	"maps"
	"slices"
	"strings"
	"time"

	"go.laravel.com/web"

	"github.com/fapost-reel/reel/adapters/delivery/laravel/handlers/frame"
	"github.com/fapost-reel/reel/domain/external"
	"github.com/fapost-reel/reel/domain/lead"
	"github.com/fapost-reel/reel/domain/nodes"
)

// Boards reads the board a project's default branch describes, takes a person's yes to it and keeps the tokens of the
// trackers that are asked over HTTP; lead.Leader does.
type Boards interface {
	BoardSetup
	ReadBoard(ctx context.Context, project string) (lead.ProjectBoard, error)
	AllowBoard(ctx context.Context, project, digest string) error
	// KeepsTrackers says why this Reel keeps no tokens of trackers, nil when it does.
	KeepsTrackers() error
	SaveTracker(ctx context.Context, project, digest string, value []byte) error
	RemoveTracker(ctx context.Context, address string) error
	// BoardEffect is what a move of the board does besides moving the card, "" for nothing that is known.
	BoardEffect(what external.Setup) string
	// AskTracker is whose the kept token is, secrets.ErrMissing without one.
	AskTracker(ctx context.Context, project string) (as string, err error)
}

// BoardShown is all that the yes covers.
type BoardShown struct {
	Found   bool   `json:"found"`
	Problem string `json:"problem"`
	Digest  string `json:"digest"`
	// Allowed says that this very text is the one the person allowed, last at AllowedAt.
	Allowed   bool       `json:"allowed"`
	AllowedAt *time.Time `json:"allowedAt"`
	Command   []string   `json:"command"`
	Hosts     []string   `json:"hosts"`
	Reads     []string   `json:"reads"`
	// HTTP is a tracker that is asked over HTTP, in place of a program with its hosts and files.
	HTTP    *boardHTTP `json:"http"`
	Columns []string   `json:"columns"`
	// IDs are what the tracker calls the columns, by their names; empty where the name is enough.
	IDs    map[string]string `json:"ids"`
	Policy string            `json:"policy"`
	Moves  []boardMove       `json:"moves"`
	Read   boardCall         `json:"read"`
	// Item is where a reading says what the move takes in place of the issue, None the column of a card without a value,
	// and ColumnID where the id is that a column is known by.
	Item     string    `json:"item"`
	None     string    `json:"none"`
	ColumnID string    `json:"columnId"`
	Move     boardCall `json:"move"`
	// Effect is what a move does besides moving the card, in the words of the tracker.
	Effect string `json:"effect"`
}

// boardMove is where an event of a run leads its card: "started", "opened" or "merged", or "waiting" or
// "ended" of a stage outside.
type boardMove struct {
	Event  string `json:"event"`
	Stage  string `json:"stage"`
	Column string `json:"column"`
}

// boardCall is a call as it is made, but for the marks: of a Tool with its Arguments, or over HTTP a Request, such as
// "GET /api/issues/{issue}", with its body in Arguments, "" for none. Column is where a reading says the column is, and
// where the answer about a token has the name.
type boardCall struct {
	Tool      string `json:"tool"`
	Request   string `json:"request"`
	Arguments string `json:"arguments"`
	Column    string `json:"column"`
}

type boardAnswer struct {
	Board *BoardShown `json:"board"`
	// Standing says that a yes stands, to whatever text: it can be taken back also when the branch
	// holds another one or cannot be read.
	Standing bool `json:"standing"`
	// Setup is "free" where this Reel sets a board up, "asked" where it asked a tracker for a project and does not know
	// how that ended, "" where it sets none up.
	Setup string `json:"setup"`
	Error string `json:"error"`
}

func (h *Handler) noBoards() string {
	if h.NoScripts != "" {
		return h.NoScripts
	}
	return "This Reel moves no cards."
}

// ReadBoard answers what the default branch says of the board. It asks the forge, so the page asks for it
// on its own.
func (h *Handler) ReadBoard(r *web.Request) *web.Response {
	if h.Boards == nil {
		return web.JSON(boardAnswer{Error: h.noBoards()})
	}
	id := r.PathValue("project")
	var project nodes.Project
	var place nodes.TrackerPlace
	if err := h.Store.Read(r, func(tx nodes.Tx) (err error) {
		if project, err = tx.Project(id); err == nil {
			place, err = nodes.PlaceOf(tx, project.Path)
		}
		return err
	}); err != nil {
		return frame.Fail(err)
	}
	answer := boardAnswer{Standing: project.BoardDigest != ""}
	if h.Boards.KeepsTrackers() == nil {
		answer.Setup = "free"
		if place.State == nodes.PlaceAsked {
			answer.Setup = "asked"
		}
	}
	read, err := h.Boards.ReadBoard(r, id)
	if err != nil {
		answer.Error = plain(err)
		return web.JSON(answer)
	}
	out := &BoardShown{Found: read.Found, Problem: read.Problem}
	if read.Found && read.Problem == "" {
		if err := out.Show(read.Setup, h.Boards); err != nil {
			return frame.Fail(err)
		}
		switch {
		case out.HTTP == nil:
		case out.HTTP.From != "":
			// Whether the program gives its token is asked by the page on its own, as whose a saved one is.
			if err := h.Boards.KeepsTrackers(); err != nil {
				out.HTTP.Token.bot = bot{State: "unknown", Reason: sentence(err)}
			}
		default:
			if out.HTTP.Token, err = h.tokenOf(r, id, out.HTTP.Address); err != nil {
				return frame.Fail(err)
			}
		}
	}
	if out.Allowed = out.Digest != "" && project.BoardDigest == out.Digest; out.Allowed {
		at, err := h.Engine.BoardAllowedAt(r, id)
		if err != nil {
			return frame.Fail(err)
		}
		out.AllowedAt = &at
	}
	answer.Board = out
	return web.JSON(answer)
}

// Show takes the board as it is read back, with what the tracker's own words add.
func (b *BoardShown) Show(s external.Setup, of Boards) (err error) {
	b.Digest, b.Policy, b.Effect = s.Digest, string(s.Policy), of.BoardEffect(s)
	b.Command, b.Hosts, b.Reads, b.Columns, b.IDs = s.Server.Command, s.Server.Hosts, s.Server.Reads, s.Columns, s.IDs
	add := func(event, stage, column string) {
		if column != "" {
			b.Moves = append(b.Moves, boardMove{Event: event, Stage: stage, Column: column})
		}
	}
	add("started", "", s.Moves.Started)
	add("opened", "", s.Moves.Opened)
	for _, stage := range slices.Sorted(maps.Keys(s.Moves.Stages)) {
		add("waiting", stage, s.Moves.Stages[stage].Waiting)
		add("ended", stage, s.Moves.Stages[stage].Ended)
	}
	add("merged", "", s.Moves.Merged)
	if s.HTTP != nil {
		return b.showHTTP(s)
	}
	b.Read = boardCall{Tool: s.Read.Tool, Column: s.Read.Column}
	if b.Read.Arguments, err = written(s.Read.Arguments); err != nil {
		return err
	}
	b.Move = boardCall{Tool: s.Move.Tool}
	b.Move.Arguments, err = written(s.Move.Arguments)
	return err
}

// written is what a call is given, letter for letter.
func written(arguments map[string]any) (string, error) {
	var out bytes.Buffer
	to := json.NewEncoder(&out)
	to.SetEscapeHTML(false)
	to.SetIndent("", "  ")
	err := to.Encode(arguments)
	return strings.TrimSpace(out.String()), err
}

// AllowBoard is the yes to the text that was shown.
func (h *Handler) AllowBoard(r *web.Request) *web.Response {
	form, err := r.Bind[allowForm]()
	if err != nil {
		return web.Fail(err)
	}
	if h.Boards == nil {
		return web.Invalid("action", h.noBoards())
	}
	return scriptsDone(h.Boards.AllowBoard(r, r.PathValue("project"), form.Digest))
}

// BoardOff takes the yes back.
func (h *Handler) BoardOff(r *web.Request) *web.Response {
	return scriptsDone(h.Engine.TurnBoardOff(r, r.PathValue("project")))
}
