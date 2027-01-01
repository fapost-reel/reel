package release

import (
	"context"
	"errors"
	"strings"
	"time"

	"go.laravel.com/web"

	"github.com/fapost-reel/reel/adapters/delivery/acts"
	"github.com/fapost-reel/reel/domain/lead"
	"github.com/fapost-reel/reel/domain/nodes"
	releasing "github.com/fapost-reel/reel/domain/release"
)

type held struct {
	// Until is zero while the release is being prepared.
	Until time.Time `json:"until"`
}

type failed struct {
	ID     string `json:"id"`
	Reason string `json:"reason"`
}

// said is a reason as the page shows it.
func said(reason string) string {
	if reason == "" {
		return ""
	}
	return plain(errors.New(reason))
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
	// Reason says more of the need, "" where nothing does.
	Reason string `json:"reason"`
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
	// Raises is what that document says raises the number.
	Raises string `json:"raises"`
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
		Document: r.Told.Document, Raises: releasing.Raises([]byte(r.Told.Document)), Request: r.Request, Left: r.Left, Merged: r.Merged, Again: r.Again, Open: r.Open, Branch: r.Run.Branch, Unknown: r.Unknown}
	if err := h.Store.Read(ctx, func(tx nodes.Tx) error {
		reason, err := acts.ReasonOf(tx, r.Run)
		if err != nil {
			return err
		}
		// The engine gives the need itself where it has no more to say.
		if reason != string(r.Run.Need) {
			out.Reason = said(reason)
		}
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

type prepareForm struct {
	// Prefix is the one chosen where the tags have several, From the commit a first release counts
	// from.
	Prefix *string `json:"prefix"`
	From   string  `json:"from"`
	// Answers are the person's answers to what the start offered to choose, by the choice's id.
	Answers map[string]string `json:"answers"`
}

// Prepare starts the run that prepares the planned release.
func (h *Handler) Prepare(r *web.Request) *web.Response {
	form, err := r.Bind[prepareForm]()
	if err != nil {
		return web.Fail(err)
	}
	ask := lead.ReleaseAsk{Prefix: form.Prefix, From: form.From, Answers: form.Answers}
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

type correctForm struct {
	Run  string `json:"run"`
	Node string `json:"node"`
	Stop int64  `json:"stop"`
	// Answers are by the id of the line of the rules.
	Answers map[string]string `json:"answers"`
}

// Correct starts the run again with the rules Reel found as the person corrected them.
func (h *Handler) Correct(r *web.Request) *web.Response {
	form, err := r.Bind[correctForm]()
	if err != nil {
		return web.Fail(err)
	}
	return h.begin(r, func(ctx context.Context, project string) error {
		// The tree is made with no lock held, as for a run that goes on from a fresh branch.
		at := acts.Named{Node: form.Node, Stop: form.Stop}
		if err := h.Acts.Act(ctx, project, form.Run, &at, func(context.Context, string) error { return nil }); err != nil {
			return err
		}
		_, err := h.Leader.CorrectRules(ctx, project, form.Run, form.Answers, h.Acts.Starting)
		return err
	})
}

type rules struct {
	// Why says why the rules cannot be corrected, "" where they can.
	Why     string    `json:"why"`
	Choices []offered `json:"choices"`
}

// Rules answers with the ready answers to each line of the rules Reel found for a run.
func (h *Handler) Rules(r *web.Request) *web.Response {
	project, refused := h.there(r)
	if refused != nil {
		return refused
	}
	ctx, cancel := context.WithTimeout(r, within)
	defer cancel()
	got, err := h.Leader.RulesToCorrect(ctx, project, r.URL.Query().Get("run"))
	if err != nil {
		h.Log.Warn("the rules of a release cannot be corrected", "project", project, "error", err)
		return web.JSON(rules{Why: plain(err), Choices: []offered{}})
	}
	return web.JSON(rules{Choices: offer(got)})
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
	if err == nil {
		return web.Back()
	}
	h.Log.Warn("the release cannot be prepared", "project", project, "error", err)
	return web.Invalid("action", plain(err))
}

type option struct {
	Value string `json:"value"`
	Label string `json:"label"`
}

type offered struct {
	ID          string   `json:"id"`
	Text        string   `json:"text"`
	Options     []option `json:"options"`
	Recommended string   `json:"recommended"`
}

type start struct {
	// Why says why a press would be refused, "" where it would not, Settings that the settings lift it.
	Why      string `json:"why"`
	Settings bool   `json:"settings"`
	// Found says that the rules were read from the project's files, which has no document of them.
	Found   bool      `json:"found"`
	Choices []offered `json:"choices"`
}

// Start answers with what a press that prepares a release would meet.
func (h *Handler) Start(r *web.Request) *web.Response {
	project, refused := h.there(r)
	if refused != nil {
		return refused
	}
	out := start{Choices: []offered{}}
	ctx, cancel := context.WithTimeout(r, within)
	defer cancel()
	var prefix *string
	query := r.URL.Query()
	if query.Has("prefix") {
		p := query.Get("prefix")
		prefix = &p
	}
	got, err := h.Leader.ReleaseStart(ctx, project, prefix, query.Get("from"))
	if err != nil {
		h.Log.Warn("what holds a release cannot be asked", "project", project, "error", err)
		out.Why = plain(err)
		return web.JSON(out)
	}
	out.Why, out.Settings, out.Found = said(got.Why), got.Settings, got.Found
	out.Choices = offer(got.Choices)
	return web.JSON(out)
}

func offer(choices []lead.ReleaseChoice) []offered {
	out := []offered{}
	for _, c := range choices {
		p := offered{ID: c.ID, Text: c.Text, Options: []option{}, Recommended: c.Recommended}
		for _, o := range c.Options {
			p.Options = append(p.Options, option{o.Value, o.Label})
		}
		out = append(out, p)
	}
	return out
}

// cutTag is the form of the tag a rule names, without who makes it.
func cutTag(rule string) (before, who string, ok bool) {
	form, who, ok := strings.Cut(rule, " by ")
	before, found := strings.CutSuffix(form, "X.Y.Z")
	return before, who, ok && found
}
