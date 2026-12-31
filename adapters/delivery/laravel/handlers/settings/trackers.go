package settings

import (
	"context"
	"errors"
	"path/filepath"
	"strings"

	"go.laravel.com/web"

	"github.com/fapost-reel/reel/adapters/delivery/laravel/handlers/frame"
	"github.com/fapost-reel/reel/domain/external"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/secrets"
)

// The tokens of trackers that are asked over HTTP: saved in the settings of a project, taken out on "This Mac".

// boardHTTP is how a tracker is asked over HTTP. Page is where a person opens the board, "" where the section does not
// say. From is the program that holds the token, "" for one that was typed. Header is the line that carries it, with a
// word in its place.
type boardHTTP struct {
	Address string       `json:"address"`
	Page    string       `json:"page"`
	From    string       `json:"from"`
	Header  string       `json:"header"`
	Who     boardCall    `json:"who"`
	Token   trackerToken `json:"token"`
}

// trackerToken is what is known of a token without asking the tracker: As is whose it was when it was saved, Others
// the other projects it serves.
type trackerToken struct {
	bot
	As     string   `json:"as"`
	Others []string `json:"others"`
}

// keptTracker is a tracker with a token on this Mac.
type keptTracker struct {
	bot
	Address  string   `json:"address"`
	As       string   `json:"as"`
	Projects []string `json:"projects"`
}

// savedAt says whether the token for the address is saved.
func (h *Handler) savedAt(ctx context.Context, address string) bot {
	if h.Boards == nil || h.Tokens == nil {
		return bot{State: "unknown", Reason: h.noBoards()}
	}
	if err := h.Boards.KeepsTrackers(); err != nil {
		return bot{State: "unknown", Reason: sentence(err)}
	}
	return h.saved(ctx, secrets.Tracker(address))
}

func (h *Handler) tokenOf(ctx context.Context, project, address string) (out trackerToken, err error) {
	out.bot = h.savedAt(ctx, address)
	err = h.Store.Read(ctx, func(tx nodes.Tx) error {
		m, err := tx.Machine()
		if err != nil {
			return err
		}
		for _, t := range m.Trackers {
			if t.Address == address && out.State == "saved" {
				out.As = t.As
			}
		}
		users, err := nodes.TrackerUsers(tx, address)
		out.Others = names(users, project)
		return err
	})
	return out, err
}

func names(projects []nodes.Project, but string) []string {
	out := []string{}
	for _, p := range projects {
		if p.ID != but {
			out = append(out, filepath.Base(p.Path))
		}
	}
	return out
}

// trackers are the tokens "This Mac" lists. An address without one is not shown.
func (h *Handler) trackers(ctx context.Context) ([]keptTracker, error) {
	out := []keptTracker{}
	if h.Boards == nil || h.Boards.KeepsTrackers() != nil {
		return out, nil
	}
	err := h.Store.Read(ctx, func(tx nodes.Tx) error {
		m, err := tx.Machine()
		if err != nil {
			return err
		}
		for _, t := range m.Trackers {
			users, err := nodes.TrackerUsers(tx, t.Address)
			if err != nil {
				return err
			}
			out = append(out, keptTracker{Address: t.Address, As: t.As, Projects: names(users, "")})
		}
		return nil
	})
	there := out[:0]
	for _, t := range out {
		if t.bot = h.savedAt(ctx, t.Address); t.State != "missing" {
			there = append(there, t)
		}
	}
	return there, err
}

// showHTTP fills in what a board over HTTP has in place of a program.
func (b *BoardShown) showHTTP(s external.Setup) (err error) {
	h := s.HTTP
	whose := "<your token>"
	if h.Auth.From != "" {
		whose = "<the token of " + h.Auth.From + ">"
	}
	b.HTTP = &boardHTTP{Address: h.Address, Page: h.Page, From: h.Auth.From, Header: h.Auth.Header + ": " + h.Auth.Prefix + whose}
	b.Item, b.None, b.ColumnID = s.Read.Item, s.Read.None, s.Read.ColumnID
	if b.HTTP.Who, err = requested(h.Who.Call, h.Who.Name); err != nil {
		return err
	}
	if b.Read, err = requested(s.Read.Call, s.Read.Column); err != nil {
		return err
	}
	b.Move, err = requested(s.Move, "")
	return err
}

func requested(c external.Call, place string) (out boardCall, err error) {
	out = boardCall{Request: c.Line(), Column: place}
	if c.Body != nil {
		out.Arguments, err = written(c.Body)
	}
	return out, err
}

// SaveTracker keeps the person's token for the tracker of the board that was shown. Its field is named password, as
// that of the bot.
func (h *Handler) SaveTracker(r *web.Request) *web.Response {
	form, err := r.Bind[struct {
		Digest   string `json:"digest"`
		Password string `json:"password"`
	}]()
	if err != nil {
		return web.Fail(err)
	}
	return h.keep(form.Password, func(value []byte) error {
		return h.Boards.SaveTracker(r, r.PathValue("project"), form.Digest, value)
	})
}

// keep hands over a token as it was typed, for as long as it is saved.
func (h *Handler) keep(typed string, save func(value []byte) error) *web.Response {
	if h.Boards == nil {
		return web.Invalid("tracker_token", h.noBoards())
	}
	value := []byte(strings.TrimSpace(typed))
	defer clear(value)
	return ofTracker(save(value))
}

// RemoveTracker takes the token for an address out.
func (h *Handler) RemoveTracker(r *web.Request) *web.Response {
	form, err := r.Bind[struct {
		Address string `json:"address"`
	}]()
	if err != nil {
		return web.Fail(err)
	}
	if h.Boards == nil {
		return web.Invalid("tracker_token", h.noBoards())
	}
	return ofTracker(h.Boards.RemoveTracker(r, form.Address))
}

func ofTracker(err error) *web.Response {
	switch {
	case errors.Is(err, nodes.ErrNotFound):
		return frame.Fail(err)
	case errors.Is(err, nodes.ErrRefused):
		return web.Invalid("tracker_token", sentence(err))
	case err != nil:
		return web.Invalid("tracker_token", "Nothing was done. "+plain(err))
	}
	return web.Back()
}

// AskTracker answers whose the kept token is, as the tracker says it now. The page asks once the board is shown, so
// that a tracker that is silent holds nothing up.
func (h *Handler) AskTracker(r *web.Request) *web.Response {
	var out struct {
		As    string `json:"as"`
		Error string `json:"error"`
	}
	if h.Boards == nil {
		out.Error = h.noBoards()
		return web.JSON(out)
	}
	as, err := h.Boards.AskTracker(r, r.PathValue("project"))
	switch {
	case errors.Is(err, nodes.ErrNotFound):
		return frame.Fail(err)
	case errors.Is(err, secrets.ErrMissing):
		out.Error = "No token is saved."
	case errors.Is(err, nodes.ErrRefused):
		out.Error = sentence(err)
	case err != nil:
		out.Error = plain(err)
	}
	out.As = as
	return web.JSON(out)
}
