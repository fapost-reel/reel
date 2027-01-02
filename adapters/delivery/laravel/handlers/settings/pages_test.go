package settings_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"strings"
	"testing"
	"time"

	"github.com/fapost-reel/reel/adapters/delivery/laravel/handlers/settings"
	"github.com/fapost-reel/reel/adapters/delivery/laravel/reeltest"
	"github.com/fapost-reel/reel/domain/jigformat"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/process/processtest"
	"github.com/fapost-reel/reel/domain/reach"
	rules "github.com/fapost-reel/reel/domain/settings"
)

type repository struct {
	present bool
	err     error
}

func (r repository) Base(context.Context, string) (string, error) { return "abc1234", r.err }
func (r repository) HasTeamFile(context.Context, string, string) (bool, error) {
	return r.present, nil
}

func kept(e *reeltest.Env) (p nodes.Project, m nodes.Machine) {
	e.Helper()
	e.Must(e.Store.Read(e.Ctx, func(tx nodes.Tx) (err error) {
		if p, err = tx.Project(e.Project.ID); err != nil {
			return err
		}
		m, err = tx.Machine()
		return err
	}))
	return p, m
}

func refusal(e *reeltest.Env, page reeltest.Page, field string) string {
	e.Helper()
	var errs map[string]string
	page.Prop(e, "errors", &errs)
	return errs[field]
}

// AC-02: each of a person's settings is saved on its own, and a value that is refused says why at
// its field and changes nothing.
func TestEachSettingIsSavedAndRefused(t *testing.T) {
	e := reeltest.New(t)
	e.Serve(e.Deps())
	project := "/projects/" + e.Project.ID
	at := project + "/settings"
	post := func(to, key, value string) reeltest.Page {
		b, err := json.Marshal(map[string]string{key: value})
		e.Must(err)
		return e.Post(at, to, string(b))
	}
	type own struct {
		Parallel, ChecksWait int
		Account              string
	}

	for _, c := range []struct {
		to, field string
		highest   int
		stored    func() int
	}{
		{at + "/parallel", "parallel", 64, func() int { p, _ := kept(e); return p.Parallel }},
		{at + "/checks_wait", "checks_wait", 1440, func() int { p, _ := kept(e); return p.ChecksWait }},
		{"/machine/parallel", "machine_parallel", 64, func() int { _, m := kept(e); return m.Parallel }},
	} {
		for _, n := range []int{1, 7, c.highest} {
			if page := post(c.to, "value", fmt.Sprint(n)); refusal(e, page, c.field) != "" || c.stored() != n {
				t.Errorf("%s to %d: %q, kept %d", c.field, n, refusal(e, page, c.field), c.stored())
			}
		}
		for _, value := range []string{"0", fmt.Sprint(c.highest + 1), "-1", "", "abc", "1.5"} {
			page := post(c.to, "value", value)
			if said := refusal(e, page, c.field); !strings.Contains(said, fmt.Sprint(c.highest)) || c.stored() != c.highest {
				t.Errorf("%s of %q: %q, kept %d", c.field, value, said, c.stored())
			}
		}
	}

	for _, c := range []struct {
		to, field string
		stored    func() string
	}{
		{"/machine/spoken-language", "spoken_language", func() string { _, m := kept(e); return m.Spoken }},
		{"/machine/documents-language", "documents_language", func() string { _, m := kept(e); return m.Documents }},
	} {
		for _, code := range []string{"ru", "", "de"} {
			if page := post(c.to, "value", code); refusal(e, page, c.field) != "" || c.stored() != code {
				t.Errorf("%s to %q: %q, kept %q", c.field, code, refusal(e, page, c.field), c.stored())
			}
		}
		if page := post(c.to, "value", "Klingon"); refusal(e, page, c.field) == "" || c.stored() != "de" {
			t.Errorf("%s of an unknown one: %q, kept %q", c.field, refusal(e, page, c.field), c.stored())
		}
	}

	var shown own
	e.Get(at).Prop(t, "own", &shown)
	if shown.Parallel != 64 || shown.ChecksWait != 1440 {
		t.Errorf("shown %+v", shown)
	}

	if page := post(project+"/reach", "level", "branch"); refusal(e, page, "autopilot") != "" {
		t.Error(refusal(e, page, "autopilot"))
	}
	if page := post(project+"/reach", "level", "release"); !strings.Contains(refusal(e, page, "autopilot"), "release") {
		t.Errorf("%q", refusal(e, page, "autopilot"))
	}
	if page := post(project+"/account", "login", "octocat"); refusal(e, page, "start") != "" {
		t.Error(refusal(e, page, "start"))
	}
	if page := post(project+"/account", "login", "two words"); !strings.Contains(refusal(e, page, "start"), "login") {
		t.Errorf("%q", refusal(e, page, "start"))
	}
	if p, _ := kept(e); p.Reach != reach.Branch || p.Account != "octocat" {
		t.Errorf("%+v", p)
	}

	if page := e.Get("/projects/nope/settings"); page.Status != 404 {
		t.Errorf("an unknown project: %d", page.Status)
	}
	if page := e.PostWithoutToken(at+"/parallel", `{"value":"2"}`); page.Status != 403 {
		t.Errorf("without the page's token: %d", page.Status)
	}
}

type shownTeam struct {
	State, Reason, Commit, Holds string
	FullRun                      string
	AskBase                      bool
	Rows                         []struct {
		Key, Value, Means, Kind string
		Set                     bool
		Now, Choices            []string
	}
}

// AC-07: the team's part says what the file sets, what is the default, why it cannot be shown and
// what of it holds runs back.
func TestTheTeamsPart(t *testing.T) {
	show := func(t *testing.T, repo *repository, team rules.Team, teamErr error, level reach.Level) (shownTeam, *reeltest.Env, string) {
		e := reeltest.New(t)
		source := processtest.New()
		source.Settings, source.TeamErr = team, teamErr
		e.Engine.Source = source
		e.Must(e.Engine.SetReach(e.Ctx, e.Project.ID, level))
		d := e.Deps()
		if repo != nil {
			d.Repository = *repo
		}
		d.DefaultBranch = func(context.Context, string, string) (string, error) { return "main", nil }
		url := e.Serve(d)
		var got shownTeam
		e.Get("/projects/"+e.Project.ID+"/settings").Prop(t, "team", &got)
		return got, e, url + "/projects/" + e.Project.ID
	}
	file := &repository{present: true}

	t.Run("values and defaults", func(t *testing.T) {
		got, _, _ := show(t, file, rules.Team{Carry: []string{"node_modules"}}, nil, reach.Merge)
		values := map[string]string{}
		for _, r := range got.Rows {
			values[r.Key] = fmt.Sprintf("%s %v", r.Value, r.Set)
		}
		if got.State != "read" || got.Holds != "" || got.Commit != "abc1234" || values["worktree.carry"] != "node_modules true" ||
			values["git.branch_template"] != "task/{id} false" || values["git.flow"] != "direct false" || values["hooks.ship"] != "none false" || values["hooks.timeout"] != "5m false" ||
			values["knowledge.require_frontmatter"] != "true false" || len(got.Rows) != 11 ||
			values["verify.full_run"] != "local false" || got.Rows[2].Key != "verify.full_run" || got.FullRun != "local" {
			t.Errorf("%+v", got)
		}
	})
	t.Run("how each key is changed", func(t *testing.T) {
		got, _, _ := show(t, file, rules.Team{HooksReady: []string{"a.sh", "b.sh"}, FrontmatterOptional: true}, nil, reach.Merge)
		fields := map[string]string{}
		for _, r := range got.Rows {
			fields[r.Key] = fmt.Sprintf("%s %q %q", r.Kind, r.Now, r.Choices)
		}
		if want := map[string]string{
			"git.branch_template": ` [] []`, "worktree.carry": ` [] []`, "verify.full_run": ` [] []`, "git.flow": ` [] []`,
			"git.base_branch": `text [""] []`, "forge": `choice ["auto"] ["auto" "github" "gitlab" "none"]`, "hooks.timeout": `text ["5m"] []`,
			"hooks.ready": `list ["a.sh" "b.sh"] []`, "hooks.consolidate": `list [] []`, "hooks.ship": `list [] []`,
			"knowledge.require_frontmatter": `choice ["false"] ["true" "false"]`,
		}; !maps.Equal(fields, want) {
			t.Errorf("%q", fields)
		}
		for _, r := range got.Rows {
			if r.Key == "git.flow" && !strings.Contains(r.Means, "git.staging_branch") {
				t.Errorf("git.flow does not say why it is not changed here: %q", r.Means)
			}
		}
	})
	t.Run("where the full set runs", func(t *testing.T) {
		const none = "no profile with checks"
		for profile, says := range map[string]bool{"go": false, "generic": true} {
			got, _, _ := show(t, file, rules.Team{FullRun: "ci", Profiles: []string{"generic", profile}}, nil, reach.Merge)
			row := got.Rows[2]
			if row.Value != "ci" || !row.Set || got.FullRun != "ci" || strings.Contains(row.Means, none) != says ||
				!strings.Contains(row.Means, "waits for your yes") || !strings.Contains(row.Means, "keeps the value it started with") || !strings.Contains(row.Means, "macOS") {
				t.Errorf("%s: %+v", profile, row)
			}
		}
	})
	t.Run("no file", func(t *testing.T) {
		if got, _, _ := show(t, &repository{}, rules.Team{}, nil, reach.Merge); got.State != "absent" || len(got.Rows) == 0 {
			t.Errorf("%+v", got)
		}
	})
	t.Run("unreadable", func(t *testing.T) {
		newer := fmt.Errorf("%w: %w: line 2 is not \"key: value\"", rules.ErrInvalid, jigformat.ErrNewerFormat)
		got, _, _ := show(t, file, rules.Team{}, newer, reach.Merge)
		if got.State != "unreadable" || got.Reason != "The format of .ai/config.yaml is newer than this Reel." || len(got.Rows) != 0 {
			t.Errorf("%+v", got)
		}
		if got, _, _ := show(t, &repository{err: errors.New("no commit")}, rules.Team{}, nil, reach.Merge); got.State != "unreadable" || !strings.Contains(got.Reason, "no commit") {
			t.Errorf("%+v", got)
		}
		if got, _, _ := show(t, nil, rules.Team{}, nil, reach.Merge); got.State != "unreadable" {
			t.Errorf("%+v", got)
		}
	})
	t.Run("what holds runs back", func(t *testing.T) {
		for name, c := range map[string]struct {
			team  rules.Team
			level reach.Level
			says  string
		}{
			"staging": {rules.Team{Flow: "staging"}, reach.Commit, "starts no run"},
			// The project's scripts hold no run: their gates answer them.
			"a hook":                   {rules.Team{HooksShip: []string{"a.sh"}}, reach.Merge, ""},
			"no forge":                 {rules.Team{Forge: "none"}, reach.PullRequest, "Commit or Branch"},
			"a template without an id": {rules.Team{BranchTemplate: "next"}, reach.Commit, "{id}"},
		} {
			got, _, _ := show(t, file, c.team, nil, c.level)
			if (c.says == "") != (got.Holds == "") || !strings.Contains(got.Holds, c.says) {
				t.Errorf("%s: %q", name, got.Holds)
			}
		}
	})
	t.Run("a script no gate can run", func(t *testing.T) {
		got, _, _ := show(t, file, rules.Team{HooksReady: []string{"ok.sh", "/abs.sh"}, HooksShip: []string{"../out.sh"}, HooksTimeout: "1m"}, nil, reach.Merge)
		means := map[string]string{}
		for _, r := range got.Rows {
			means[r.Key] = r.Value + " | " + r.Means
		}
		if !strings.Contains(means["hooks.ready"], "/abs.sh is absolute") || strings.Contains(means["hooks.ready"], "ok.sh is") ||
			!strings.Contains(means["hooks.ship"], "../out.sh leaves the project") || !strings.HasPrefix(means["hooks.timeout"], "1m ") {
			t.Errorf("%q", means)
		}
	})
	t.Run("another base branch", func(t *testing.T) {
		got, e, at := show(t, file, rules.Team{BaseBranch: "develop"}, nil, reach.Merge)
		if !got.AskBase || got.Holds != "" {
			t.Errorf("%+v", got)
		}
		// Asked after the page, as GitHub takes its time.
		response, err := e.Client().Get(at + "/settings/base")
		e.Must(err)
		defer response.Body.Close()
		var said struct{ Holds string }
		e.Must(json.NewDecoder(response.Body).Decode(&said))
		if !strings.Contains(said.Holds, "develop") || !strings.Contains(said.Holds, "Commit or Branch") {
			t.Errorf("%q", said.Holds)
		}
		if low, _, _ := show(t, file, rules.Team{BaseBranch: "develop"}, nil, reach.Commit); low.AskBase {
			t.Error("asked at a level that sends nothing")
		}
	})
}

func TestTheRouteDepthIsSavedAndRefused(t *testing.T) {
	e := reeltest.New(t)
	e.Serve(e.Deps())
	at := "/projects/" + e.Project.ID + "/settings"
	var shown struct{ Depth string }
	e.Get(at).Prop(t, "own", &shown)
	if shown.Depth != "full" {
		t.Errorf("unless set: %q", shown.Depth)
	}
	if page := e.Post(at, at+"/route_depth", `{"value":"lean"}`); page.Status != 200 || refusal(e, page, "route_depth") != "" {
		t.Errorf("%d %q", page.Status, refusal(e, page, "route_depth"))
	}
	for _, value := range []string{"hotfix", "", "deep"} {
		page := e.Post(at, at+"/route_depth", `{"value":"`+value+`"}`)
		if said := refusal(e, page, "route_depth"); !strings.Contains(said, "full or lean") {
			t.Errorf("%q: %q", value, said)
		}
	}
	e.Get(at).Prop(t, "own", &shown)
	if p, _ := kept(e); p.Depth != "lean" || shown.Depth != "lean" {
		t.Errorf("kept %q, shown %q", p.Depth, shown.Depth)
	}
}

func TestTheAccessOfTheChecksIsSavedAndRefused(t *testing.T) {
	e := reeltest.New(t)
	e.Serve(e.Deps())
	at := "/projects/" + e.Project.ID + "/settings"
	var shown struct{ Access string }
	e.Get(at).Prop(t, "own", &shown)
	if shown.Access != "closed" {
		t.Errorf("unless set: %q", shown.Access)
	}
	if page := e.Post(at, at+"/check_access", `{"value":"open"}`); page.Status != 200 || refusal(e, page, "check_access") != "" {
		t.Errorf("%d %q", page.Status, refusal(e, page, "check_access"))
	}
	for _, value := range []string{"", "wide"} {
		page := e.Post(at, at+"/check_access", `{"value":"`+value+`"}`)
		if said := refusal(e, page, "check_access"); !strings.Contains(said, "closed or open") {
			t.Errorf("%q: %q", value, said)
		}
	}
	e.Get(at).Prop(t, "own", &shown)
	if p, _ := kept(e); p.Access != nodes.Open || shown.Access != "open" {
		t.Errorf("kept %q, shown %q", p.Access, shown.Access)
	}
}

// "This Mac" says what a stop would cut off and the last copy of the records, and asks for both
// again on a live refresh.
func TestThisMacSaysWhatReelItselfIsAt(t *testing.T) {
	e := reeltest.New(t)
	r := e.Start("payments-retry")
	deps := e.Deps()
	at := time.Date(2026, 12, 25, 15, 58, 0, 0, time.UTC)
	deps.Backups = "/data/backups"
	deps.LastCopy = func() (settings.Copy, bool, error) { return settings.Copy{At: at, Size: 148_000}, true, nil }
	e.Serve(deps)
	var shown struct {
		Build    any
		InTheWay []struct{ Kind, Task, Run, Stage, Name string }
		Copy     struct {
			At   time.Time
			Size int64
		}
		Backups string
	}
	e.Get("/projects/"+e.Project.ID+"/machine").Prop(t, "reel", &shown)
	if len(shown.InTheWay) != 1 || shown.InTheWay[0].Task != "payments-retry" || shown.InTheWay[0].Run != r.ID ||
		shown.InTheWay[0].Stage == "" || shown.InTheWay[0].Name == "" {
		t.Errorf("in the way: %+v", shown.InTheWay)
	}
	if shown.Build != nil || !shown.Copy.At.Equal(at) || shown.Copy.Size != 148_000 || shown.Backups != "/data/backups" {
		t.Errorf("%+v", shown)
	}
}

func TestWhatConversationsRememberIsSavedAndRefused(t *testing.T) {
	e := reeltest.New(t)
	e.Serve(e.Deps())
	at := "/projects/" + e.Project.ID + "/settings"
	var shown struct{ Conversations string }
	e.Get(at).Prop(t, "own", &shown)
	if shown.Conversations != "one" {
		t.Errorf("unless set: %q", shown.Conversations)
	}
	if page := e.Post(at, at+"/conversations", `{"value":"new"}`); page.Status != 200 || refusal(e, page, "conversations") != "" {
		t.Errorf("%d %q", page.Status, refusal(e, page, "conversations"))
	}
	if said := refusal(e, e.Post(at, at+"/conversations", `{"value":"some"}`), "conversations"); !strings.Contains(said, "one or new") {
		t.Errorf("%q", said)
	}
	e.Get(at).Prop(t, "own", &shown)
	if p, _ := kept(e); p.Conversations != nodes.NewConversation || shown.Conversations != "new" {
		t.Errorf("kept %q, shown %q", p.Conversations, shown.Conversations)
	}
}
