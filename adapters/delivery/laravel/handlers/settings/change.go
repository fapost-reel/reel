package settings

import (
	"context"
	"errors"
	"strings"
	"time"

	"go.laravel.com/web"

	"github.com/fapost-reel/reel/adapters/delivery/laravel/handlers/frame"
	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/lead"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/reach"
	rules "github.com/fapost-reel/reel/domain/settings"
)

// The team's file is changed in two steps: the page shows what would change, and a person's yes to
// that sends it. What a yes carries is what was shown: the values, the base and the digest.

// change is the last change of the team's file, as the page shows it.
type change struct {
	State    nodes.ChangeState `json:"state"`
	UnderWay bool              `json:"underWay"`
	Reason   string            `json:"reason"`
	// URL and Number are of the pull request, "" and 0 where none was opened.
	URL    string      `json:"url"`
	Number int         `json:"number"`
	Branch string      `json:"branch"`
	Level  reach.Level `json:"level"`
	Keys   []string    `json:"keys"`
	// Command merges a branch that stayed in the project's own repository, "" for any other.
	Command string    `json:"command"`
	At      time.Time `json:"at"`
}

func shown(all []nodes.FileChange) *change {
	if len(all) == 0 {
		return nil
	}
	c := all[len(all)-1]
	out := &change{State: c.State, UnderWay: c.State.UnderWay(), Reason: c.Reason, URL: c.PullURL, Number: c.PullNumber,
		Branch: c.Branch, Level: c.Level, Keys: c.Keys, At: c.At}
	if c.State == nodes.ChangeKept {
		// The name is one git took, and holds no blank.
		out.Command = "git merge " + c.Branch
	}
	return out
}

// plain is why nothing was done, without what names a part of the program.
func plain(err error) string {
	// Before the words are cut: half a key would not be known for one.
	return sentence(errors.New(string(artifacts.Redact([]byte(strings.ReplaceAll(err.Error(), "ship: ", ""))))))
}

// teamPreview is what a change would do, as the page shows it to be said yes to.
type teamPreview struct {
	Old     string        `json:"old"`
	New     string        `json:"new"`
	Created bool          `json:"created"`
	Base    string        `json:"base"`
	Digest  string        `json:"digest"`
	Level   reach.Level   `json:"level"`
	Keys    []string      `json:"keys"`
	Paths   []carriedPath `json:"paths"`
	// CI is nil for a change that leaves nothing to CI.
	CI *ci `json:"ci"`
	// Holds is what will not go on once the change is in the file, "" for nothing.
	Holds string `json:"holds"`
}

// ci is whether checks run on the project's pull requests: "runs", "none" or "unknown", and why.
type ci struct {
	Seen   lead.CISeen `json:"seen"`
	Looked int         `json:"looked"`
	Why    string      `json:"why"`
}

type carriedPath struct {
	Path    string `json:"path"`
	Ignored bool   `json:"ignored"`
	Present bool   `json:"present"`
	Why     string `json:"why"`
}

type previewed struct {
	Preview *teamPreview `json:"preview"`
	// Field is where the refusal belongs, "" when it is of no one field; Reason says why there is no
	// preview.
	Field  string `json:"field"`
	Reason string `json:"reason"`
}

func (h *Handler) noChanges() string {
	if h.NoChanges != "" {
		return h.NoChanges
	}
	return "This Reel sends no change of the team's settings."
}

// known refuses a project Reel does not know.
func (h *Handler) known(ctx context.Context, project string) error {
	return h.Store.Read(ctx, func(tx nodes.Tx) error {
		_, err := tx.Project(project)
		return err
	})
}

// previewWithin bounds a preview over all, in place of the framework's 30 s.
const previewWithin = 2 * time.Minute

// Preview answers what the wanted values would make of the team's file. It changes nothing of the
// project.
func (h *Handler) Preview(r *web.Request) *web.Response {
	project := r.PathValue("project")
	if err := h.known(r, project); err != nil {
		return frame.Fail(err)
	}
	if h.Changes == nil {
		return web.JSON(previewed{Reason: h.noChanges()})
	}
	query := r.URL.Query()
	want := rules.Values{BranchTemplate: strings.TrimSpace(query.Get("branch_template")), FullRun: query.Get("full_run")}
	// A list that was emptied is given as one empty path.
	if query.Has("carry") {
		want.Carry = []string{}
	}
	for _, path := range query["carry"] {
		if path = strings.TrimSpace(path); path != "" {
			want.Carry = append(want.Carry, path)
		}
	}
	// Named apart from its values, so that a list a person emptied is told from one they left alone.
	for _, key := range query["key"] {
		if want.Keys == nil {
			want.Keys = map[string][]string{}
		}
		want.Keys[key] = query[key]
	}
	ctx, cancel := context.WithTimeout(r, previewWithin)
	defer cancel()
	got, err := h.Changes.PreviewTeam(ctx, project, want)
	var field *rules.FieldError
	switch {
	case errors.As(err, &field):
		return web.JSON(previewed{Field: field.Field, Reason: field.Reason})
	case err != nil:
		return web.JSON(previewed{Reason: plain(err)})
	}
	shown := teamPreview{Old: got.Old, New: got.New, Created: got.Created, Base: got.Base, Digest: got.Digest,
		Level: got.Level, Keys: got.Keys, Paths: []carriedPath{}, Holds: got.Holds}
	for _, p := range got.Paths {
		shown.Paths = append(shown.Paths, carriedPath{Path: p.Path, Ignored: p.Ignored, Present: p.Present, Why: p.Why})
	}
	if got.CI != nil {
		shown.CI = &ci{Seen: got.CI.Seen, Looked: got.CI.Looked, Why: frame.Short(got.CI.Why)}
	}
	return web.JSON(previewed{Preview: &shown})
}

type yes struct {
	BranchTemplate string              `json:"branch_template"`
	Carry          []string            `json:"carry"`
	FullRun        string              `json:"full_run"`
	Keys           map[string][]string `json:"keys"`
	Base           string              `json:"base"`
	Digest         string              `json:"digest"`
}

// Send is a person's yes to what was shown. A file that is another by now comes back under
// "changed", a value that is refused under its field, and anything else under "team".
func (h *Handler) Send(r *web.Request) *web.Response {
	project := r.PathValue("project")
	if err := h.known(r, project); err != nil {
		return frame.Fail(err)
	}
	form, err := r.Bind[yes]()
	if err != nil {
		return web.Fail(err)
	}
	if h.Changes == nil {
		return web.Invalid("team", h.noChanges())
	}
	want := rules.Values{BranchTemplate: strings.TrimSpace(form.BranchTemplate), Carry: form.Carry, FullRun: form.FullRun, Keys: form.Keys}
	_, err = h.Changes.SendTeam(r, project, want, form.Base, form.Digest)
	var field *rules.FieldError
	switch {
	case errors.Is(err, nodes.ErrFileChanged):
		return web.Invalid("changed", "The file has changed since.")
	case errors.As(err, &field):
		return web.Invalid(field.Field, field.Reason)
	case err != nil:
		return web.Invalid("team", plain(err))
	}
	return web.Back()
}
