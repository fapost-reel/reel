package release

import (
	"context"
	"errors"
	"strings"
	"time"

	"go.laravel.com/web"

	"github.com/fapost-reel/reel/adapters/delivery/acts"
	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/lead"
	"github.com/fapost-reel/reel/domain/nodes"
	releasing "github.com/fapost-reel/reel/domain/release"
)

type held struct {
	// Until is zero while the release is being prepared.
	Until time.Time `json:"until"`
}

type question struct {
	ID      string   `json:"id"`
	Text    string   `json:"text"`
	Options []string `json:"options"`
	// Steps say of each option which part of the last number it raises by one, "" for none.
	Steps       []string `json:"steps"`
	Recommended string   `json:"recommended"`
	Reason      string   `json:"reason"`
}

// told is a change as the run was told it, which outlasts the branch's own list of it.
type told struct {
	Commit  string `json:"commit"`
	Title   string `json:"title"`
	Task    string `json:"task"`
	Request int    `json:"request"`
}

type line struct {
	Commit string `json:"commit"`
	// Line is what the notes say of the change, LeftOut why they say nothing.
	Line    string `json:"line"`
	LeftOut string `json:"leftOut"`
	// Changed says that the line reads otherwise than the one a person has read.
	Changed bool `json:"changed"`
}

type run struct {
	ID string `json:"id"`
	// Node and Stop name where the run stands, which a press sends back.
	Node   string `json:"node"`
	Stop   int64  `json:"stop"`
	Status string `json:"status"`
	Need   string `json:"need"`
	Stage  string `json:"stage"`
	// Base is the commit the notes are written from, Last the number before them.
	Base      string     `json:"base"`
	Last      string     `json:"last"`
	Told      []told     `json:"told"`
	Number    string     `json:"number"`
	Questions []question `json:"questions"`
	// Section is the text of the notes, "" while none are written.
	Section string `json:"section"`
	Lines   []line `json:"lines"`
	// NumberFile and NotesFile are "" where the project keeps none, TagRule where it tags nothing,
	// Tag the name the tag of this release gets.
	NumberFile string `json:"numberFile"`
	NotesFile  string `json:"notesFile"`
	TagRule    string `json:"tagRule"`
	Tag        string `json:"tag"`
	// Document is the whole text of the rules the run adds, "" where the project has them.
	Document string `json:"document"`
	// Earlier is the request of the notes these were written again from, to be closed by hand.
	Earlier string `json:"earlier"`
	Request string `json:"request"`
	Left    string `json:"left"`
	Merged  bool   `json:"merged"`
	Again   bool   `json:"again"`
	// Open says that the request waits for Reel to merge it; Branch is the one the work goes out on.
	Open   bool   `json:"open"`
	Branch string `json:"branch"`
	// Unknown says that it is not known whether the request was merged.
	Unknown bool `json:"unknown"`
}

// runShown is the run of a release as the page takes it.
func (h *Handler) runShown(ctx context.Context, r *lead.ReleaseRun) (*run, error) {
	out := &run{ID: r.Run.ID, Status: string(r.Run.Status), Need: string(r.Run.Need), Stage: r.Stage,
		Base: r.Run.BaseCommit, Last: r.Told.Last.Number, Told: []told{}, Number: r.Number, Questions: []question{}, Lines: []line{},
		NumberFile: r.Told.Rules.Number, NotesFile: r.Told.Rules.Notes, TagRule: r.Told.Rules.Tag,
		Document: r.Told.Document, Request: r.Request, Left: r.Left, Merged: r.Merged, Again: r.Again, Open: r.Open, Branch: r.Run.Branch, Unknown: r.Unknown}
	if err := h.Store.Read(ctx, func(tx nodes.Tx) error {
		at, err := acts.StopOf(tx, r.Run)
		out.Node, out.Stop = at.Node, at.Stop
		return err
	}); err != nil {
		return nil, err
	}
	for _, c := range r.Told.Changes {
		out.Told = append(out.Told, told{c.Commit, c.Title, c.Task, c.Request})
	}
	for _, q := range r.Questions {
		steps := make([]string, len(q.Options))
		for i, option := range q.Options {
			steps[i] = releasing.Step(r.Told.Last.Number, option)
		}
		out.Questions = append(out.Questions, question{q.ID, q.Text, append([]string{}, q.Options...), steps, q.Recommended, q.Reason})
	}
	out.Earlier = r.Close
	if r.Told.Earlier != nil {
		out.Earlier = r.Told.Earlier.Request
	}
	if r.Report != nil {
		out.Section = r.Report.Section
		changed := map[string]bool{}
		for _, c := range r.Changed {
			changed[c] = true
		}
		for _, c := range r.Report.Changes {
			out.Lines = append(out.Lines, line{c.Commit, c.Line, c.LeftOut, changed[c.Commit]})
		}
	}
	// The rules say "vX.Y.Z by a person": the name is what stands before the space.
	if form, _, ok := cutTag(r.Told.Rules.Tag); ok && r.Number != "" {
		out.Tag = form + r.Number
	}
	return out, nil
}

type rulesForm struct {
	Number string `json:"number"`
	Notes  string `json:"notes"`
	Tag    string `json:"tag"`
}

type prepareForm struct {
	// Prefix is the one chosen where the tags have several, From the commit a first release counts
	// from.
	Prefix *string `json:"prefix"`
	From   string  `json:"from"`
	// Rules and Raises are the person's answers where the project has no rules.
	Rules  *rulesForm `json:"rules"`
	Raises string     `json:"raises"`
}

// Prepare starts the run that prepares the planned release.
func (h *Handler) Prepare(r *web.Request) *web.Response {
	form, err := r.Bind[prepareForm]()
	if err != nil {
		return web.Fail(err)
	}
	ask := lead.ReleaseAsk{Prefix: form.Prefix, From: form.From, Raises: form.Raises}
	if f := form.Rules; f != nil {
		ask.Rules = &releasing.Rules{Number: f.Number, Notes: f.Notes, Tag: f.Tag}
	}
	return h.begin(r, func(ctx context.Context, project string) error {
		_, err := h.Leader.PrepareRelease(ctx, project, ask, h.Acts.Starting)
		return err
	})
}

type addForm struct {
	Run string `json:"run"`
}

// Add has the notes of the run written again, with what was merged since.
func (h *Handler) Add(r *web.Request) *web.Response {
	form, err := r.Bind[addForm]()
	if err != nil {
		return web.Fail(err)
	}
	return h.begin(r, func(ctx context.Context, project string) error {
		_, err := h.Leader.AddToNotes(ctx, project, form.Run, h.Acts.Starting)
		return err
	})
}

// begin starts a run of a release. Unlike a change of the plan it is not held against other starts
// as a whole, for the forge is asked and a tree made: the leader holds them off where it must.
func (h *Handler) begin(r *web.Request, do func(ctx context.Context, project string) error) *web.Response {
	project, refused := h.there(r)
	if refused != nil {
		return refused
	}
	ctx, cancel := context.WithTimeout(r, within)
	defer cancel()
	err := do(ctx, project)
	switch {
	case err == nil:
		return web.Back()
	// The rules are asked for in their own place on the page, and a project that has none yet has
	// done nothing wrong.
	case errors.Is(err, lead.ErrNoReleaseRules):
		return web.Invalid("rulesFirst", "Reel asks this once. The answers go into "+artifacts.ReleaseRulesFile+" with this release.")
	case errors.Is(err, lead.ErrReleaseRules):
		return web.Invalid("rules", plain(err))
	}
	h.Log.Warn("the release cannot be prepared", "project", project, "error", err)
	return web.Invalid("action", plain(err))
}

type found struct {
	Error  string   `json:"error"`
	Number []string `json:"number"`
	Notes  []string `json:"notes"`
	// Tag is the form of the last tag, "" where the project has no tag.
	Tag    string   `json:"tag"`
	Hints  []string `json:"hints"`
	Looked []string `json:"looked"`
}

// Found answers with what the project shows of how it releases, for the form of its rules.
func (h *Handler) Found(r *web.Request) *web.Response {
	project, refused := h.there(r)
	if refused != nil {
		return refused
	}
	out := found{Number: []string{}, Notes: []string{}, Hints: []string{}, Looked: []string{}}
	ctx, cancel := context.WithTimeout(r, within)
	defer cancel()
	var prefix *string
	if query := r.URL.Query(); query.Has("prefix") {
		p := query.Get("prefix")
		prefix = &p
	}
	got, err := h.Leader.ReleaseFound(ctx, project, prefix)
	if err != nil {
		h.Log.Warn("how the project releases cannot be looked at", "project", project, "error", err)
		out.Error = plain(err)
		return web.JSON(out)
	}
	out.Number, out.Notes = append(out.Number, got.Number...), append(out.Notes, got.Notes...)
	out.Looked = append(out.Looked, got.Looked...)
	for _, hint := range got.Hints {
		out.Hints = append(out.Hints, plain(errors.New(hint)))
	}
	if got.Tagged {
		out.Tag = got.Prefix + "X.Y.Z"
	}
	return web.JSON(out)
}

// cutTag is the form of the tag a rule names, without who makes it.
func cutTag(rule string) (before, who string, ok bool) {
	form, who, ok := strings.Cut(rule, " by ")
	before, found := strings.CutSuffix(form, "X.Y.Z")
	return before, who, ok && found
}
