package settings

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"strings"

	"go.laravel.com/web"

	"github.com/fapost-reel/reel/adapters/delivery/laravel/handlers/frame"
	"github.com/fapost-reel/reel/domain/jigformat"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/reach"
	rules "github.com/fapost-reel/reel/domain/settings"
)

// team is what the page shows of the team's file.
type team struct {
	// State is "read", "absent" where the commit has no file, or "unreadable".
	State string `json:"state"`
	// Reason is why nothing can be shown.
	Reason string `json:"reason"`
	Commit string `json:"commit"`
	// Holds is why the team's rules keep a run of the project at its level from starting or from
	// being sent, "" when they do not.
	Holds string `json:"holds"`
	// AskBase says that only the forge can tell whether git.base_branch holds them.
	AskBase bool  `json:"askBase"`
	Rows    []row `json:"rows"`
	// Template, Carry and FullRun are what the form starts with, Found the folders of packages in the
	// project's folder that git ignores.
	Template string   `json:"template"`
	Carry    []string `json:"carry"`
	FullRun  string   `json:"fullRun"`
	Found    []string `json:"found"`
	// Editable says that a change can be asked for, and Why why not where Reel sends none.
	Editable bool   `json:"editable"`
	Why      string `json:"why"`
}

type row struct {
	Key   string `json:"key"`
	Value string `json:"value"`
	Means string `json:"means"`
	// Set says that the file names the value; else it is the default.
	Set bool `json:"set"`
	// Kind is how the page changes it, "" for a key with a field of its own or none; Now is what the field starts
	// with and Choices what it offers.
	Kind    rules.Kind `json:"kind"`
	Now     []string   `json:"now"`
	Choices []string   `json:"choices"`
}

// sentence is an error as the page writes it. A name of a key keeps its small letter.
func sentence(err error) string {
	text := strings.ReplaceAll(err.Error(), nodes.ErrRefused.Error()+": ", "")
	if first, _, _ := strings.Cut(text, " "); first == "the" || first == "this" || first == "there" {
		text = strings.ToUpper(text[:1]) + text[1:]
	}
	if !strings.HasSuffix(text, ".") {
		text += "."
	}
	return frame.Short(text)
}

// read is the team's file at the commit the page shows it from, as the engine understands it.
func (h *Handler) read(ctx context.Context, p nodes.Project) (commit string, t rules.Team, present bool, err error) {
	if h.Repository == nil {
		return "", t, false, errors.New("this Reel reads no repository")
	}
	if commit, err = h.Repository.Base(ctx, p.Path); err != nil {
		return "", t, false, err
	}
	// Right after a merge the checkout has not fetched it yet.
	if h.Changes != nil {
		commit = h.Changes.TeamCommit(ctx, p.ID, commit)
	}
	if t, err = h.Engine.Team(ctx, p.ID, commit); err != nil {
		return commit, t, false, err
	}
	present, err = h.Repository.HasTeamFile(ctx, p.Path, commit)
	return commit, t, present, err
}

// level is the project's, or the one that holds where it has none Reel knows.
func level(p nodes.Project) reach.Level {
	if !p.Reach.Valid() {
		return reach.Fallback
	}
	return p.Reach
}

func sends(level reach.Level) bool { return level != reach.Commit && level != reach.Branch }

// team reads what the page shows. No failure of it keeps a person from their own settings, so
// each one is a state of this part and not of the page.
func (h *Handler) team(ctx context.Context, p nodes.Project) team {
	commit, t, present, err := h.read(ctx, p)
	out := team{State: "read", Commit: commit, Rows: []row{}, Carry: []string{}, Found: []string{}}
	if h.Changes == nil {
		out.Why = h.noChanges()
	}
	switch {
	// The error says it twice over, with the line that was not read: the page says it once.
	case errors.Is(err, jigformat.ErrNewerFormat):
		out.State, out.Reason = "unreadable", "The format of "+rules.TeamFile+" is newer than this Reel."
		return out
	case errors.Is(err, rules.ErrInvalid):
		out.State, out.Reason = "unreadable", sentence(err)
		return out
	case err != nil:
		out.State, out.Reason = "unreadable", "The team's settings cannot be read: "+sentence(err)
		return out
	case !present:
		out.State = "absent"
	}
	if held := t.Permits(level(p), "", ""); held != nil {
		out.Holds = sentence(held)
	} else if _, held := t.Branch("task"); held != nil {
		out.Holds = sentence(held)
	} else {
		out.AskBase = t.BaseBranch != "" && sends(level(p)) && h.DefaultBranch != nil
	}
	request := "pull request"
	if h.Words != nil {
		request = frame.Words(ctx, h.Words, p.Path).Request
	}
	out.Rows = rows(t, request)
	out.Template = cmp.Or(t.BranchTemplate, rules.DefaultBranchTemplate)
	out.Carry = append(out.Carry, t.Carry...)
	out.FullRun = cmp.Or(t.FullRun, "local")
	if h.Changes != nil {
		out.Editable = true
		// Only a suggestion: a folder that cannot be searched suggests nothing.
		if found, err := h.Changes.FoundCarried(ctx, p.ID, commit); err == nil {
			out.Found = append(out.Found, found...)
		}
	}
	return out
}

// rows are the settings of the team that are read from a commit, in the order of the domain's list. request is
// what the forge calls a pull request.
func rows(t rules.Team, request string) []row {
	// Only what the file turns off is told as set.
	optional := ""
	if t.FrontmatterOptional {
		optional = "false"
	}
	said := map[string]struct{ value, unset, means string }{
		"branch_template": {t.BranchTemplate, "", "The name of a run's branch."},
		"carry":           {strings.Join(t.Carry, ", "), "nothing", "Ignored paths copied into the tree of an autopilot run, beside what the profiles name."},
		"full_run":        {t.FullRun, "", fullRun(t.Profiles)},
		"base_branch":     {t.BaseBranch, "the default branch of origin", "Where a " + request + " goes."},
		"flow":            {t.Flow, "", "With staging Reel starts no run here yet. It is not changed here: Jig needs git.staging_branch beside it, so edit the file and commit it."},
		"forge":           {t.Forge, "", "With none Reel opens no " + request + ". Else Reel goes by the address of origin, whatever is named here; Jig reads the name."},
		"hooks_ready": {strings.Join(t.HooksReady, ", "), "none", scripts(t.HooksReady,
			"Scripts Reel runs after the project's checks. One that refuses is repaired or waits for you.")},
		"hooks_consolidate": {strings.Join(t.HooksConsolidate, ", "), "none", scripts(t.HooksConsolidate,
			"Scripts Reel runs after the consolidation. One that refuses is repaired or waits for you.")},
		"hooks_ship": {strings.Join(t.HooksShip, ", "), "none", scripts(t.HooksShip,
			"Scripts Reel runs before it commits or sends. One that refuses waits for you.")},
		"hooks_timeout":       {t.HooksTimeout, "", "The limit of each script, 0 for none."},
		"require_frontmatter": {optional, "", "Whether every knowledge document that consolidation writes needs front matter."},
	}
	out := []row{}
	for _, s := range rules.All() {
		v, ok := said[s.Name]
		if !ok || s.Owner != rules.OfTeam {
			continue
		}
		field, _ := t.Field(s.Keys[0])
		r := row{Key: s.Keys[0], Value: v.value, Means: v.means, Set: v.value != "", Kind: field.Kind,
			Now: append([]string{}, field.Now...), Choices: append([]string{}, field.Choices...)}
		if !r.Set {
			r.Value = v.unset
			if s.Default != "" {
				r.Value = s.Default
			}
		}
		out = append(out, r)
	}
	return slices.Clip(out)
}

// fullRun is what verify.full_run means to a project of the profiles.
func fullRun(profiles []string) string {
	means := "Where the full set of the project's checks runs. On this Mac: Reel runs it here before the work is sent. " +
		"In CI: Reel runs here only what it can narrow to the change and leaves the full set to CI; code that nothing here checked waits for your yes before Reel merges it. " +
		"CI on Linux does not run macOS tests. " +
		"A run keeps the value it started with, so a change holds for later runs, and for those you start yourself once you have pulled it."
	if !slices.ContainsFunc(profiles, func(name string) bool { return name != "generic" }) {
		means += " This project names no profile with checks, so Reel runs none either way."
	}
	return means
}

// Base answers whether git.base_branch holds the project's runs, which takes asking the forge: the
// page asks after it is shown.
func (h *Handler) Base(r *web.Request) *web.Response {
	var p nodes.Project
	if err := h.Store.Read(r, func(tx nodes.Tx) (err error) {
		p, err = tx.Project(r.PathValue("project"))
		return err
	}); err != nil {
		return frame.Fail(err)
	}
	var out struct {
		Holds string `json:"holds"`
	}
	_, t, _, err := h.read(r, p)
	if err != nil || t.BaseBranch == "" || h.DefaultBranch == nil || !sends(level(p)) {
		return web.JSON(out)
	}
	base, err := h.DefaultBranch(r, p.Path, p.Account)
	if err != nil {
		out.Holds = "The default branch on " + h.service(r, p.Path) + " is not known, so git.base_branch cannot be compared with it and no run that sends work starts: " + sentence(err)
	} else if base != t.BaseBranch {
		if held := t.Permits(level(p), base, h.service(r, p.Path)); held != nil {
			out.Holds = sentence(held)
		}
	}
	return web.JSON(out)
}

// service is what the forge of the checkout's origin is called.
func (h *Handler) service(ctx context.Context, root string) string {
	if h.Words == nil {
		return "origin"
	}
	return h.Words(ctx, root).Service
}

// scripts is what a list of scripts means, with those named that no script can be run by. That a
// script is there takes the tree, which the gate has.
func scripts(paths []string, means string) string {
	means += " Each path counts from the root of the project."
	for _, path := range paths {
		if problem := rules.HookProblem(path); problem != "" {
			means += " " + path + " " + problem + ", so it refuses."
		}
	}
	return means
}
