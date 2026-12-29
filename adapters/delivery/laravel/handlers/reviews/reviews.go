// Package reviews shows what goes on with people outside Reel: the reviews asked of the person, the open pull requests
// of a project's runs and the cards of its issues on the team's board. It changes nothing: a question is answered on
// the page of its run.
package reviews

import (
	"context"
	"log/slog"
	"slices"
	"time"

	"go.laravel.com/inertia"
	"go.laravel.com/web"

	"github.com/fapost-reel/reel/adapters/delivery/laravel/handlers/frame"
	"github.com/fapost-reel/reel/adapters/delivery/laravel/handlers/queue"
	"github.com/fapost-reel/reel/adapters/delivery/laravel/handlers/runs"
	"github.com/fapost-reel/reel/domain/external"
	"github.com/fapost-reel/reel/domain/nodes"
)

// doneShown is how many of the requests that are over the page is given.
const doneShown = 20

type Handler struct {
	Store  nodes.Store
	Engine *nodes.Engine
	Now    func() time.Time
	Log    *slog.Logger
}

// view is the page. What others wrote in it, the titles of pull requests and the names of people and columns, is
// theirs.
type view struct {
	// Held says that git is held off the project, so that nothing here is read any more.
	Held     bool     `json:"held"`
	Requests requests `json:"requests"`
	Pulls    []pull   `json:"pulls"`
	Board    board    `json:"board"`
}

type requests struct {
	// Read says that the forge was read at least once as the account in use.
	Read   bool      `json:"read"`
	Silent []silence `json:"silent"`
	// Items are in the order of a group: the longest wait first and those of an unknown time last, but the ones that are
	// over by the newest word. Done counts all of these, also those that are left out.
	Items []request `json:"items"`
	Done  int       `json:"done"`
}

// silence is a source that is not read since then. Read says that it was before.
type silence struct {
	Source string    `json:"source"`
	Why    string    `json:"why"`
	Since  time.Time `json:"since"`
	Read   bool      `json:"read"`
}

type request struct {
	URL    string `json:"url"`
	Number int    `json:"number"`
	Title  string `json:"title"`
	Author string `json:"author"`
	// State is whose turn it is, "" when that is not known: Unread says why. Since is null when the time is not known.
	State  string     `json:"state"`
	Unread string     `json:"unread"`
	Since  *time.Time `json:"since"`
	// Named says that a message in the team's channel made it a request.
	Named bool `json:"named"`
}

type pull struct {
	URL  string `json:"url"`
	Run  string `json:"run"`
	Task string `json:"task"`
	// Waits are the stages outside Reel that go on.
	Waits  []runs.Outside `json:"waits"`
	Review *runs.Review   `json:"review"`
}

type board struct {
	Allowed bool `json:"allowed"`
	// Error says why the cards cannot be shown, "" when they can.
	Error   string   `json:"error"`
	Columns []string `json:"columns"`
	Cards   []card   `json:"cards"`
	// Over counts the cards that nothing leads further. They are left out.
	Over int `json:"over"`
	// Sent is the section that was sent last, while it may still come to the default branch.
	Sent *sent `json:"sent"`
}

// sent names the pull request, with "" and 0 where none was opened.
type sent struct {
	URL    string `json:"url"`
	Number int    `json:"number"`
}

type card struct {
	*runs.Card
	Run  string `json:"run"`
	Task string `json:"task"`
	// Idle says that nothing leads the card since the person allowed the board, so that it is not read.
	Idle bool `json:"idle"`
}

// Show is the page of a project's reviews and board.
func (h *Handler) Show(r *web.Request) *web.Response {
	var f frame.Frame
	var p nodes.Project
	var out view
	if err := h.Store.Read(r, func(tx nodes.Tx) (err error) {
		if f, err = frame.Load(tx, r.PathValue("project"), h.Now()); err != nil {
			return err
		}
		if p, err = tx.Project(f.Project.ID); err != nil {
			return err
		}
		out.Held = p.Tampered != ""
		if out.Requests, err = asked(tx, p); err != nil {
			return err
		}
		out.Pulls, err = pulls(tx, p, f.Now)
		return err
	}); err != nil {
		return frame.Fail(err)
	}
	// The files after the records, and the cards with them: a change in between is read here, or is told to the page.
	for _, one := range out.Pulls {
		runs.WithRounds(r, h.Engine, h.Log, one.Run, one.Review)
	}
	out.Board = h.board(r, p)
	props := f.Props()
	props["reviews"] = out
	return inertia.Render("Reviews", props)
}

// asked are the reviews asked of the person in the repository of a project.
func asked(tx nodes.Tx, p nodes.Project) (requests, error) {
	out := requests{Silent: []silence{}, Items: []request{}}
	here, err := nodes.IncomingHere(tx, p)
	if err != nil {
		return out, err
	}
	out.Read = here.Forge.Name != ""
	for _, source := range []nodes.Looked{here.Forge, here.Channel} {
		if !source.Unread.IsZero() {
			out.Silent = append(out.Silent, silence{Source: source.Last.Kind, Why: runs.Unread(source.Last.Why), Since: source.Unread, Read: source.Name != ""})
		}
	}
	for _, k := range slices.Backward(here.Known) {
		if k.State == external.Done {
			if out.Done++; out.Done > doneShown {
				continue
			}
		}
		one := request{URL: k.Pull, Number: k.Number, Title: k.Title, Author: k.Author, State: string(k.State), Unread: runs.Unread(k.Unread), Named: k.Mention != nil}
		if !k.Since.IsZero() {
			one.Since = &k.Since
		}
		out.Items = append(out.Items, one)
	}
	slices.SortStableFunc(out.Items, func(a, b request) int {
		switch {
		case a.Since != nil && b.Since != nil:
			return a.Since.Compare(*b.Since)
		case a.Since != nil:
			return -1
		case b.Since != nil:
			return 1
		}
		return 0
	})
	return out, nil
}

// pulls are the pull requests of a project's runs that are open as far as Reel knows, the newest first.
func pulls(tx nodes.Tx, p nodes.Project, now time.Time) ([]pull, error) {
	out := []pull{}
	all, err := nodes.PullTalks(tx, p.ID)
	if err != nil {
		return nil, err
	}
	for _, t := range slices.Backward(all) {
		if t.Ended {
			continue
		}
		outside, review, err := runs.OutsideOf(tx, t.Run, now)
		if err != nil {
			return nil, err
		}
		if review != nil && review.Over {
			continue
		}
		outside = slices.DeleteFunc(outside, func(o runs.Outside) bool { return o.Span == nil || !o.Span.Open })
		out = append(out, pull{URL: t.Pull, Run: t.Run.ID, Task: t.Run.Task, Waits: outside, Review: review})
	}
	return out, nil
}

// board are the cards by the board the person allowed. One that cannot be shown says why in its place.
func (h *Handler) board(ctx context.Context, p nodes.Project) board {
	out := board{Allowed: p.BoardDigest != "", Columns: []string{}, Cards: []card{}}
	if !out.Allowed {
		return out
	}
	// To Jig a folder that is gone has no tasks, and then every card would be over.
	if out.Error = queue.Missing(p.Path); out.Error != "" {
		return out
	}
	leads, err := nodes.BoardOf(p)
	var files nodes.BoardFiles
	if err == nil {
		files, err = h.Engine.BoardFiles(ctx, p)
	}
	var cards []nodes.IssueCard
	var changes []nodes.FileChange
	if err == nil {
		err = h.Store.Read(ctx, func(tx nodes.Tx) (err error) {
			if cards, err = nodes.BoardCards(tx, p, files); err != nil {
				return err
			}
			changes, err = tx.FileChanges(p.ID, nodes.BoardText)
			return err
		})
	}
	if err != nil {
		h.Log.Warn("the cards of a project cannot be read", "project", p.ID, "error", err)
		out.Error = "The cards cannot be shown. " + frame.Said(err) + " Mend that, then reload the page."
		return out
	}
	out.Columns = append(out.Columns, leads.Columns...)
	if n := len(changes); n > 0 && changes[n-1].State != nodes.ChangeMerged && changes[n-1].State != nodes.ChangeFailed {
		out.Sent = &sent{URL: changes[n-1].PullURL, Number: changes[n-1].PullNumber}
	}
	for _, c := range cards {
		if c.Over {
			out.Over++
			continue
		}
		one := card{Card: runs.CardOf(c.Issue, c.Card), Run: c.Run.ID, Task: c.Run.Task}
		one.Idle = one.Column == "" && c.Want.Column == ""
		out.Cards = append(out.Cards, one)
	}
	return out
}
