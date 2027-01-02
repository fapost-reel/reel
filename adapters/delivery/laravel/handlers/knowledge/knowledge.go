// Package knowledge shows what a person decides about in a project's knowledge and takes their
// decisions. The rules are the core's; the handler says them in words.
package knowledge

import (
	"cmp"
	"context"
	"errors"
	"log/slog"
	"path"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"go.laravel.com/inertia"
	"go.laravel.com/web"

	"github.com/fapost-reel/reel/adapters/delivery/laravel/handlers/frame"
	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/knowledge"
	"github.com/fapost-reel/reel/domain/lead"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/reach"
)

// Decisions is what the leader gives of a project's knowledge.
type Decisions interface {
	ReadKnowledge(ctx context.Context, project string) (lead.Knowledge, error)
	SendDecisions(ctx context.Context, project string, decisions []knowledge.Decision) (nodes.FileChange, error)
	ApprovedSource(ctx context.Context, project, commit, path string) ([]byte, bool, error)
}

type Handler struct {
	Store nodes.Store
	// Decisions is nil where nothing is read or sent, for the reason NoDecisions says.
	Decisions   Decisions
	NoDecisions string
	Now         func() time.Time
	Log         *slog.Logger
}

const (
	// filesShown is how many files of a glob go to the page; the rest are counted.
	filesShown = 200
	// within bounds a request over all, in place of the framework's 30 s.
	within = 2 * time.Minute
)

type bind struct {
	Glob  string   `json:"glob"`
	Count int      `json:"count"`
	Files []string `json:"files"`
}

// held is the earlier set that keeps a document from being decided.
type held struct {
	Set      string            `json:"set"`
	Verdict  knowledge.Verdict `json:"verdict"`
	State    nodes.ChangeState `json:"state"`
	UnderWay bool              `json:"underWay"`
	Reason   string            `json:"reason"`
	URL      string            `json:"url"`
	Number   int               `json:"number"`
	Branch   string            `json:"branch"`
}

type document struct {
	Path    string   `json:"path"`
	ID      string   `json:"id"`
	Type    string   `json:"type"`
	Title   string   `json:"title"`
	Domain  string   `json:"domain"`
	Domains []string `json:"domains"`
	// Link says that the document is in force and the file it links waits for a decision.
	Link   bool   `json:"link"`
	Source string `json:"source"`
	State  string `json:"state"`
	Text   string `json:"text"`
	Linked string `json:"linked"`
	// Old is the linked file as it was approved, where HadOld.
	Old      string              `json:"old"`
	HadOld   bool                `json:"hadOld"`
	Binds    []bind              `json:"binds"`
	Total    int                 `json:"total"`
	Replaces string              `json:"replaces"`
	Shown    string              `json:"shown"`
	Verdicts []knowledge.Verdict `json:"verdicts"`
	// Why says why a verdict is not offered.
	Why  string `json:"why"`
	Held *held  `json:"held"`
}

// kept is a document in force, to be read.
type kept struct {
	Path    string   `json:"path"`
	ID      string   `json:"id"`
	Type    string   `json:"type"`
	Title   string   `json:"title"`
	Domains []string `json:"domains"`
	Text    string   `json:"text"`
	// Source is the file it links, whose text stands in Linked, and State how that one stands: "ok", or
	// what waits for a decision.
	Source string `json:"source"`
	State  string `json:"state"`
	Linked string `json:"linked"`
	Binds  []bind `json:"binds"`
	Total  int    `json:"total"`
	// Shown is what an edit is compared with, Head the front matter as Text begins with it, Fixed why the
	// text cannot be edited here, and Held the earlier set that keeps it from being edited.
	Shown string `json:"shown"`
	Head  string `json:"head"`
	Fixed string `json:"fixed"`
	Held  *held  `json:"held"`
}

type answer struct {
	// Error says why nothing could be read.
	Error string `json:"error"`
	// Stale says that the forge did not answer and this is the main branch as it was last seen.
	Stale    bool        `json:"stale"`
	Why      string      `json:"why"`
	NoForge  bool        `json:"noForge"`
	UnderWay bool        `json:"underWay"`
	Level    reach.Level `json:"level"`
	// Holding are the earlier sets that are under way or still hold a document.
	Holding []string   `json:"holding"`
	Docs    []document `json:"docs"`
	// Kept are the documents in force.
	Kept []kept `json:"kept"`
}

// set is the last set of decisions, as the page shows it.
type set struct {
	ID       string            `json:"id"`
	State    nodes.ChangeState `json:"state"`
	UnderWay bool              `json:"underWay"`
	Reason   string            `json:"reason"`
	URL      string            `json:"url"`
	Number   int               `json:"number"`
	Branch   string            `json:"branch"`
	// Command merges a branch that stayed in the project's own repository, "" for any other.
	Command   string    `json:"command"`
	At        time.Time `json:"at"`
	ChangedAt time.Time `json:"changedAt"`
	Decisions []decided `json:"decisions"`
}

type decided struct {
	ID      string            `json:"id"`
	Path    string            `json:"path"`
	Verdict knowledge.Verdict `json:"verdict"`
	Shown   string            `json:"shown"`
	// Again and Text, the new text of an edit, are sent by the page alone.
	Again bool   `json:"again,omitempty"`
	Text  string `json:"text,omitempty"`
}

func last(all []nodes.FileChange) *set {
	if len(all) == 0 {
		return nil
	}
	c := all[len(all)-1]
	out := &set{ID: c.ID, State: c.State, UnderWay: c.State.UnderWay(), Reason: c.Reason, URL: c.PullURL, Number: c.PullNumber,
		Branch: c.Branch, At: c.At, ChangedAt: c.UpdatedAt, Decisions: []decided{}}
	if c.State == nodes.ChangeKept {
		// The name is one git took, and holds no blank.
		out.Command = "git merge " + c.Branch
	}
	for _, d := range c.Decisions {
		out.Decisions = append(out.Decisions, decided{ID: d.ID, Path: d.Path, Verdict: d.Verdict, Shown: d.Shown})
	}
	return out
}

// Show is the page of what a person decides about. The documents come after it: reading them asks
// git and GitHub.
func (h *Handler) Show(r *web.Request) *web.Response {
	var f frame.Frame
	var sets []nodes.FileChange
	if err := h.Store.Read(r, func(tx nodes.Tx) (err error) {
		if f, err = frame.Load(tx, r.PathValue("project"), h.Now()); err != nil {
			return err
		}
		sets, err = tx.FileChanges(f.Project.ID, nodes.KnowledgeDecisions)
		return err
	}); err != nil {
		return frame.Fail(err)
	}
	props := f.Props()
	props["set"] = last(sets)
	return inertia.Render("Knowledge", props)
}

// known refuses a project Reel does not know.
func (h *Handler) known(ctx context.Context, project string) error {
	return h.Store.Read(ctx, func(tx nodes.Tx) error {
		_, err := tx.Project(project)
		return err
	})
}

func (h *Handler) noDecisions() string {
	return cmp.Or(h.NoDecisions, "This Reel sends no decisions on knowledge.")
}

// Documents reads the main branch and answers with what waits for a decision and what is in force.
func (h *Handler) Documents(r *web.Request) *web.Response {
	project := r.PathValue("project")
	if err := h.known(r, project); err != nil {
		return frame.Fail(err)
	}
	out := answer{Holding: []string{}, Docs: []document{}, Kept: []kept{}}
	if h.Decisions == nil {
		out.Error = h.noDecisions()
		return web.JSON(out)
	}
	ctx, cancel := context.WithTimeout(r, within)
	defer cancel()
	read, err := h.Decisions.ReadKnowledge(ctx, project)
	if err != nil {
		h.Log.Warn("the knowledge cannot be read", "project", project, "error", err)
		out.Error = plain(err)
		return web.JSON(out)
	}
	out.Stale, out.Level, out.NoForge = read.Stale, read.Level, read.NoForge
	if read.Why != "" {
		out.Why = plain(errors.New(read.Why))
	}
	for _, s := range read.Waiting {
		out.Holding = append(out.Holding, s.ID)
		out.UnderWay = out.UnderWay || s.State.UnderWay()
	}
	for _, p := range knowledge.Proposed(read.Base) {
		d := h.document(read, p.Path, p.Source, false)
		if _, there := read.Base.Sources[path.Clean(p.Source)]; !there && p.Source != "" {
			d.State = "missing"
		}
		out.Docs = append(out.Docs, d)
	}
	states := map[string]string{}
	for _, s := range knowledge.SourceStates(read.Base) {
		states[s.Doc] = s.State
		if s.State != "changed" && s.State != "unrecorded" && s.State != "missing" {
			continue
		}
		d := h.document(read, s.Doc, s.Source, true)
		d.State = s.State
		if s.State == "changed" {
			old, had, err := h.Decisions.ApprovedSource(ctx, project, read.Commit, s.Doc)
			switch {
			case err != nil:
				h.Log.Warn("the approved text of a linked file cannot be read", "project", project, "document", s.Doc, "error", err)
			// Bytes that are no text would be changed on the way to the page.
			case had && utf8.Valid(old):
				d.Old, d.HadOld = string(old), true
			}
		}
		out.Docs = append(out.Docs, d)
	}
	for _, p := range knowledge.InForce(read.Base) {
		out.Kept = append(out.Kept, keeps(read, p, states[p]))
	}
	return web.JSON(out)
}

func text(s string) string { return strings.ToValidUTF8(s, "\uFFFD") }

// binds are the globs of a document with their files, and how many files they match in all.
func binds(b knowledge.Base, p string) (out []bind, total int) {
	out = []bind{}
	all := map[string]bool{}
	for _, g := range knowledge.Binds(b, p) {
		shown := []string{}
		for i, f := range g.Files {
			all[f] = true
			if i < filesShown {
				shown = append(shown, text(f))
			}
		}
		out = append(out, bind{Glob: text(g.Pattern), Count: len(g.Files), Files: shown})
	}
	return out, len(all)
}

// keeps is a document in force as the page shows it.
func keeps(read lead.Knowledge, p, state string) kept {
	b := read.Base
	card := knowledge.About(b, p)
	out := kept{Path: text(p), ID: text(card.ID), Type: text(card.Type), Title: text(card.Title), Domains: []string{},
		Text: text(string(b.Docs[p])), State: state, Shown: knowledge.Shown(b, p), Head: text(string(knowledge.Head(b.Docs[p])))}
	out.Held = holding(read.Waiting, p, out.Shown)
	if err := knowledge.Editable(b, p); err != nil {
		out.Fixed = plain(err)
	}
	for _, d := range card.Domains {
		out.Domains = append(out.Domains, text(d))
	}
	if source := knowledge.Source(b, p); source != "" {
		out.Source, out.Linked = text(source), text(string(b.Sources[path.Clean(source)]))
	}
	out.Binds, out.Total = binds(b, p)
	return out
}

// document is a document of the reading as the page shows it.
func (h *Handler) document(read lead.Knowledge, p, source string, link bool) document {
	b := read.Base
	card := knowledge.About(b, p)
	out := document{Path: p, ID: card.ID, Type: card.Type, Title: card.Title, Domains: append([]string{}, card.Domains...),
		Link: link, Source: source, Text: string(b.Docs[p]), Replaces: card.Replaces,
		Shown: knowledge.Shown(b, p), Verdicts: []knowledge.Verdict{}}
	if len(out.Domains) > 0 {
		out.Domain = out.Domains[0]
	}
	if source != "" {
		out.Linked = string(b.Sources[path.Clean(source)])
	}
	out.Binds, out.Total = binds(b, p)
	out.Verdicts, out.Why = h.verdicts(b, card, out, link)
	out.Held = holding(read.Waiting, p, out.Shown)
	return readable(out)
}

// holding is the newest of the sets that hold a document as it was shown: they do not come in the order
// they were made in.
func holding(sets []nodes.FileChange, p, shown string) (out *held) {
	var by nodes.FileChange
	for _, s := range sets {
		if s.Holds(knowledge.Decision{Path: p, Shown: shown}) && (out == nil || s.At.After(by.At)) {
			by = s
			i := slices.IndexFunc(s.Decisions, func(d knowledge.Decision) bool { return d.Path == p })
			out = &held{Set: s.ID, Verdict: s.Decisions[i].Verdict, State: s.State, UnderWay: s.State.UnderWay(), Reason: s.Reason,
				URL: s.PullURL, Number: s.PullNumber, Branch: s.Branch}
		}
	}
	return out
}

// readable is the document with what is no text replaced: the answer cannot hold such bytes, and one
// of them would cost the whole reading. What says them offers no approval.
func readable(d document) document {
	d.Path, d.ID, d.Type, d.Title, d.Domain = text(d.Path), text(d.ID), text(d.Type), text(d.Title), text(d.Domain)
	d.Source, d.Text, d.Linked = text(d.Source), text(d.Text), text(d.Linked)
	d.Replaces, d.Why = text(d.Replaces), text(d.Why)
	for i := range d.Domains {
		d.Domains[i] = text(d.Domains[i])
	}
	return d
}

// verdicts are those a sending takes of this document alone and that the page showed whole, with why
// the first one left out is.
func (h *Handler) verdicts(b knowledge.Base, card knowledge.Card, d document, link bool) (out []knowledge.Verdict, why string) {
	out = []knowledge.Verdict{}
	switch {
	case !utf8.ValidString(card.ID) || !utf8.ValidString(d.Path):
		return out, "Its id or path is not UTF-8 text, so it cannot be decided here."
	case card.ID == "":
		return out, "This document has no id, so it cannot be decided."
	case !card.Named:
		return out, "Its id, " + card.ID + ", belongs to another document, so it cannot be decided."
	}
	approves := knowledge.Accepted
	if link {
		approves = knowledge.Looked
	}
	// What is no text would be changed on the way to the page, so it was not shown word for word.
	whole := ""
	switch {
	case !utf8.ValidString(d.Text):
		whole = "It is"
	case !utf8.ValidString(d.Linked):
		whole = "The file it links is"
	}
	for _, v := range []knowledge.Verdict{approves, knowledge.Rejected} {
		_, err := knowledge.Decide(b, h.Now().Format(time.DateOnly), knowledge.Decision{Verdict: v, ID: card.ID, Path: d.Path})
		var no string
		switch {
		case v == approves && whole != "":
			no = whole + " not UTF-8 text, so the page cannot show it word for word and it cannot be accepted."
		case err != nil:
			words := command.ReplaceAllString(err.Error(), "")
			if rest, named := strings.CutPrefix(words, card.ID+" "); named {
				words = "this document " + rest
			}
			no = plain(errors.New(words))
		default:
			out = append(out, v)
			continue
		}
		why = cmp.Or(why, no)
	}
	return out, why
}

type sending struct {
	Decisions []decided `json:"decisions"`
}

// Send sends a person's decisions on the documents as they were shown. Documents that are another
// text by now come back under "changed", those an earlier set holds under "held", one id a line, and
// anything else under "decisions".
func (h *Handler) Send(r *web.Request) *web.Response {
	project := r.PathValue("project")
	if err := h.known(r, project); err != nil {
		return frame.Fail(err)
	}
	form, err := r.Bind[sending]()
	if err != nil {
		return web.Fail(err)
	}
	refuse := func(words string) *web.Response { return web.Invalid("decisions", words) }
	switch {
	case h.Decisions == nil:
		return refuse(h.noDecisions())
	case len(form.Decisions) == 0:
		return refuse("Nothing was sent: no decision was given.")
	}
	var decisions []knowledge.Decision
	for _, d := range form.Decisions {
		decisions = append(decisions, knowledge.Decision{Verdict: d.Verdict, ID: d.ID, Path: d.Path, Shown: d.Shown, Again: d.Again, Text: d.Text})
	}
	ctx, cancel := context.WithTimeout(r, within)
	defer cancel()
	_, err = h.Decisions.SendDecisions(ctx, project, decisions)
	var moved *lead.MovedError
	var kept *nodes.HeldError
	switch {
	case errors.As(err, &moved):
		return web.Invalid("changed", lines(moved.IDs))
	case errors.As(err, &kept):
		return web.Invalid("held", lines(kept.IDs))
	case err != nil:
		return refuse(plain(err))
	}
	return web.Back()
}

// lines are the ids one a line, no more than a refusal may take. The page reads the documents again
// after it and finds the others itself.
func lines(ids []string) string {
	out := strings.Join(ids, "\n")
	for frame.Short(out) != out {
		ids = ids[:len(ids)-1]
		out = strings.Join(ids, "\n")
	}
	return out
}

// command is the command of Jig that a refusal of the knowledge begins with.
var command = regexp.MustCompile(`^knowledge( [a-z]+)?: `)

// plain is an error as a person reads it, without the words it carries for the program.
func plain(err error) string {
	words := strings.ReplaceAll(strings.TrimPrefix(err.Error(), nodes.ErrFileChanged.Error()+": "), "ship: ", "")
	// Before the words are cut: half a key would not be known for one.
	return frame.Said(errors.New(string(artifacts.Redact([]byte(command.ReplaceAllString(words, ""))))))
}
