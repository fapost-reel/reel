// Package settings is the pages "Settings" of a project and "This Mac": a person's own settings,
// which are saved one at a time, and what the team's file sets, which is only shown.
package settings

import (
	"context"
	"errors"
	"time"

	"go.laravel.com/inertia"
	"go.laravel.com/web"

	"github.com/fapost-reel/reel/adapters/delivery/laravel/handlers/frame"
	"github.com/fapost-reel/reel/domain/forge"
	"github.com/fapost-reel/reel/domain/lead"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/secrets"
	rules "github.com/fapost-reel/reel/domain/settings"
	"github.com/fapost-reel/reel/domain/workspace"
	"github.com/fapost-reel/reel/internal/buildinfo"
)

// Repository is what the page asks git about a project's checkout.
type Repository interface {
	// Base is the commit the team's settings are shown from.
	Base(ctx context.Context, root string) (string, error)
	// HasTeamFile reports whether the commit holds the team's file.
	HasTeamFile(ctx context.Context, root, commit string) (bool, error)
}

// Changes previews and sends a change of a project's team file; lead.Leader does.
type Changes interface {
	PreviewTeam(ctx context.Context, project string, want rules.Values) (lead.TeamPreview, error)
	SendTeam(ctx context.Context, project string, want rules.Values, base, digest string) (nodes.FileChange, error)
	// TeamCommit is the commit the team's file is shown from, given the one the checkout knows.
	TeamCommit(ctx context.Context, project, known string) string
	FoundCarried(ctx context.Context, project, commit string) ([]string, error)
}

// Tokens says when a secret was saved. The page is given nothing that could read its value.
type Tokens interface {
	SavedAt(context.Context, secrets.Name) (time.Time, error)
}

type Handler struct {
	Store  nodes.Store
	Engine *nodes.Engine
	Now    func() time.Time
	// Repository is nil where Reel reads none.
	Repository Repository
	// Changes is nil where Reel sends nothing, and NoChanges says why.
	Changes   Changes
	NoChanges string
	// DefaultBranch asks the forge for the default branch of a checkout; nil where there is none.
	DefaultBranch func(ctx context.Context, root, account string) (string, error)
	// Words are those of the forge of a checkout's origin; nil where there is none.
	Words func(ctx context.Context, root string) forge.Words
	// Programs says the versions of the programs Reel uses, and Missing which of them are not on
	// Reel's own PATH; where either is nil, the page has no list of them.
	Programs workspace.Programs
	Missing  func() []string
	// Accounts are the logins known for the forge of a checkout's origin; nil asks none.
	Accounts func(ctx context.Context, root string) ([]string, forge.Words, error)
	// Tokens is nil where no Keychain is read, and NoTokens says why.
	Tokens   Tokens
	NoTokens string
	// Messages is nil where Reel sends no message to the person, and NoMessages says why.
	Messages   Messages
	NoMessages string
	// Scripts is nil where Reel runs none, and NoScripts says why.
	Scripts   Scripts
	NoScripts string
	// Boards is nil where Reel moves no cards, for the reason NoScripts says.
	Boards Boards
	// Folder is the folder at a path by its real name, or why no board is set up for its connection.
	Folder func(ctx context.Context, path string) (string, error)
	// Places is nil where Reel looks for no container, and NoPlaces says why.
	Places   Places
	NoPlaces string
	// HomeTools is nil where no run is given a tool of the home folder.
	HomeTools HomeTools
	// Home is the person's home folder, written "~" on the page.
	Home string
	// Address and Data are where the daemon listens and keeps its data.
	Address, Data string
	// Build is the commit this Reel was built from, nil when it carries none.
	Build *buildinfo.Build
	// LastCopy is the newest copy of the records, ok false when there is none; Backups is the folder
	// of the copies. Without it the page says that there is no copy.
	LastCopy func() (c Copy, ok bool, err error)
	Backups  string
	// Builds is nil where there are no builds to switch between.
	Builds Builds
	// Login is nil where this Reel is not one to start at login: in next.
	Login Login
	// Stable says how the stable Reel stands beside this one; nil where this one is stable.
	Stable func(context.Context) Stable
	// ChecksClosed is why this Reel keeps the checks closed whatever a project says, "" where it does not.
	ChecksClosed string
}

type token struct {
	// State is "saved", "missing", "expired", "unreadable" or "unknown".
	State string `json:"state"`
	// Saved and Until are zero where the date is not known.
	Saved  *time.Time `json:"saved"`
	Until  *time.Time `json:"until"`
	Reason string     `json:"reason"`
	// Commands are what a person runs to save one, in their order.
	Commands []string `json:"commands"`
}

type machine struct {
	Parallel int    `json:"parallel"`
	Token    token  `json:"token"`
	Address  string `json:"address"`
	Data     string `json:"data"`
	// Spoken and Documents are codes of Languages, "" for none chosen.
	Spoken    string     `json:"spoken"`
	Documents string     `json:"documents"`
	Languages []language `json:"languages"`
}

type language struct {
	Code string `json:"code"`
	Name string `json:"name"`
	Own  string `json:"own"`
}

// Machine is the page "This Mac", inside a project's frame.
func (h *Handler) Machine(r *web.Request) *web.Response {
	var f frame.Frame
	var set nodes.Machine
	var messages notifications
	var running []nodes.Work
	if err := h.Store.Read(r, func(tx nodes.Tx) (err error) {
		if f, err = frame.Load(tx, r.PathValue("project"), h.Now()); err != nil {
			return err
		}
		if set, err = tx.Machine(); err != nil {
			return err
		}
		if messages, err = h.notifications(tx); err != nil {
			return err
		}
		running, err = h.Engine.InTheWay(tx)
		return err
	}); err != nil {
		return frame.Fail(err)
	}
	props := f.Props()
	props["notices"] = messages
	props["reel"] = h.reel(r, f.Projects, running)
	// Lazy, so that a live refresh of the frame asks the Keychain nothing.
	props["machine"] = inertia.Lazy(func(ctx context.Context) (machine, error) {
		out := machine{Parallel: set.Parallel, Token: h.token(ctx), Address: h.Address, Data: h.Data, Spoken: set.Spoken, Documents: set.Documents}
		for _, l := range rules.Languages() {
			out.Languages = append(out.Languages, language(l))
		}
		return out, nil
	})
	props["bot"], props["slack"], props["trackers"] = inertia.Lazy(h.bot), inertia.Lazy(h.slack), inertia.Lazy(h.trackers)
	if h.Programs != nil && h.Missing != nil {
		// Which programs are there is told at once. Their versions and accounts take a sandbox and may
		// take the network, so they are asked after the page is shown, and kept for a minute, so that a
		// setting saved on the page asks nothing again.
		props["programs"] = inertia.Lazy(func(context.Context) ([]program, error) { return h.programs(), nil })
		props["answers"] = inertia.Defer(func(ctx context.Context) (map[string]programAnswer, error) {
			return h.answers(ctx, f.Projects), nil
		}).For(time.Minute)
	}
	if login := h.login(); login != nil {
		// Lazy as the token is: launchd is asked when the page is loaded and after a press.
		props["login"] = inertia.Lazy(func(ctx context.Context) (AtLogin, error) { return login.Login(ctx), nil })
	}
	return inertia.Render("Machine", props)
}

func (h *Handler) token(ctx context.Context) token {
	t := token{State: "saved", Commands: []string{secrets.ClaudeCodeMake, secrets.ClaudeCodeSave}}
	if h.Tokens == nil {
		t.State, t.Reason, t.Commands = "unknown", h.NoTokens, []string{}
		if t.Reason == "" {
			t.Reason = "This Reel reads no Keychain."
		}
		return t
	}
	saved, err := h.Tokens.SavedAt(ctx, secrets.ClaudeCode)
	// What the store says of a failure goes nowhere: the words here are Reel's own, so that no
	// value of a secret can ever come through with them.
	switch now := h.Now(); {
	case errors.Is(err, secrets.ErrMissing):
		t.State, t.Reason = "missing", "No token is saved, so no agent of Reel can run."
	case err != nil:
		t.State, t.Reason = "unreadable", "The Keychain could not be asked. It may be locked: unlock it, then open this page again."
	case saved.After(now.Add(time.Hour)):
		t.State, t.Reason = "unreadable", "The saved token is dated in the future, so its age is not known. Save it again."
		t.Saved = &saved
	default:
		until := saved.Add(secrets.ClaudeCodeLife)
		t.Saved, t.Until = &saved, &until
		if !until.After(now) {
			t.State, t.Reason = "expired", "The token is taken for expired: a token lives a year."
		}
	}
	return t
}
