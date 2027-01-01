package settings_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/fapost-reel/reel/adapters/delivery/laravel/reeltest"
	"github.com/fapost-reel/reel/domain/lead"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/process/processtest"
	"github.com/fapost-reel/reel/domain/reach"
	rules "github.com/fapost-reel/reel/domain/settings"
)

// changes stands for the leader.
type changes struct {
	err   error
	asked []rules.Values
	sent  []string
	// commit replaces the one the checkout knows.
	commit string
	// left is how long the last preview was given.
	left time.Duration
}

func (c *changes) PreviewTeam(ctx context.Context, _ string, want rules.Values) (lead.TeamPreview, error) {
	if until, ok := ctx.Deadline(); ok {
		c.left = time.Until(until)
	}
	c.asked = append(c.asked, want)
	return lead.TeamPreview{Old: "a", New: "b", Base: "abc", Digest: "d1", Level: reach.Merge, Keys: []string{"worktree.carry"},
		Paths: []rules.CarryPath{{Path: "node_modules", Ignored: true}}, CI: &lead.CI{Seen: lead.CINone, Looked: 2},
		Holds: "Reel starts no run."}, c.err
}

func (c *changes) SendTeam(_ context.Context, _ string, want rules.Values, base, digest string) (nodes.FileChange, error) {
	c.asked = append(c.asked, want)
	c.sent = append(c.sent, base+" "+digest)
	return nodes.FileChange{}, c.err
}

func (c *changes) TeamCommit(_ context.Context, _, known string) string {
	if c.commit != "" {
		return c.commit
	}
	return known
}

func (c *changes) FoundCarried(context.Context, string, string) ([]string, error) {
	return []string{"node_modules", "web/vendor"}, nil
}

type previewed struct {
	Preview *struct {
		Old, New, Base, Digest, Level, Holds string
		Created                              bool
		Keys                                 []string
		Paths                                []struct {
			Path             string
			Ignored, Present bool
		}
	}
	Field, Reason string
}

func served(t *testing.T, c *changes) (*reeltest.Env, string, string) {
	t.Helper()
	e := reeltest.New(t)
	source := processtest.New()
	source.Settings = rules.Team{BranchTemplate: "a/{id}", Carry: []string{"node_modules"}}
	e.Engine.Source = source
	d := e.Deps()
	d.Repository = repository{present: true}
	if c != nil {
		d.Changes = c
	} else {
		d.NoChanges = "Runs need macOS."
	}
	url := e.Serve(d)
	at := "/projects/" + e.Project.ID + "/settings"
	return e, at, url + at
}

func preview(e *reeltest.Env, url string) (out previewed) {
	e.Helper()
	response, err := e.Client().Get(url)
	e.Must(err)
	defer response.Body.Close()
	e.Must(json.NewDecoder(response.Body).Decode(&out))
	return out
}

// The preview takes the two values, answers what would change and says at which field one is refused.
func TestThePreviewOfATeamChange(t *testing.T) {
	c := &changes{}
	e, _, url := served(t, c)
	got := preview(e, url+"/team/preview?full_run=ci&branch_template=t%2F%7Bid%7D&carry=node_modules&carry=web%2Fvendor&carry=")
	if got.Preview == nil || got.Preview.New != "b" || got.Preview.Digest != "d1" || got.Preview.Level != "merge" || len(got.Preview.Paths) != 1 || got.Reason != "" {
		t.Errorf("%+v", got)
	}
	if want := (rules.Values{BranchTemplate: "t/{id}", Carry: []string{"node_modules", "web/vendor"}}); len(c.asked) != 1 || c.asked[0].BranchTemplate != want.BranchTemplate || !slices.Equal(c.asked[0].Carry, want.Carry) ||
		c.asked[0].FullRun != "ci" {
		t.Errorf("%+v", c.asked)
	}
	// The fetch and the look for a CI may take longer than the framework's 30 s.
	if c.left < time.Minute {
		t.Errorf("the preview was given %s", c.left)
	}
	for _, refused := range []struct {
		err           error
		field, reason string
	}{
		{&rules.FieldError{Field: rules.FieldCarry, Reason: "git does not ignore it."}, "carry", "git does not ignore it."},
		{fmt.Errorf("%w: git.flow is staging", nodes.ErrRefused), "", "git.flow is staging."},
		{errors.New("the forge was not reached"), "", "The forge was not reached."},
	} {
		c.err = refused.err
		if got := preview(e, url+"/team/preview"); got.Preview != nil || got.Field != refused.field || got.Reason != refused.reason {
			t.Errorf("%+v", got)
		}
	}
	_, _, url = served(t, nil)
	if got := preview(e, url+"/team/preview"); got.Preview != nil || got.Reason != "Runs need macOS." {
		t.Errorf("%+v", got)
	}
}

// A value a person left alone is not given, and a list that was emptied is: the file may be newer than the page.
func TestAListThatWasEmptiedIsNoListLeftAlone(t *testing.T) {
	c := &changes{}
	e, at, url := served(t, c)
	preview(e, url+"/team/preview?branch_template=&full_run=")
	preview(e, url+"/team/preview?branch_template=&full_run=&carry=")
	e.Post(at, at+"/team", `{"branch_template":"","carry":null,"full_run":"","keys":{},"base":"abc","digest":"d1"}`)
	e.Post(at, at+"/team", `{"branch_template":"","carry":[],"full_run":"","keys":{},"base":"abc","digest":"d1"}`)
	if len(c.asked) != 4 {
		t.Fatalf("%+v", c.asked)
	}
	for i, given := range c.asked {
		if given.BranchTemplate != "" || len(given.Carry) != 0 || (given.Carry != nil) != (i%2 == 1) {
			t.Errorf("%d: %#v", i, given)
		}
	}
}

// The yes carries the values, the base and the digest, and each refusal comes back under its key.
func TestAYesToATeamChange(t *testing.T) {
	c := &changes{}
	e, at, _ := served(t, c)
	send := func() reeltest.Page {
		return e.Post(at, at+"/team", `{"branch_template":"t/{id}","carry":["node_modules"],"full_run":"ci","base":"abc","digest":"d1"}`)
	}
	if page := send(); refusal(e, page, "team") != "" || !slices.Equal(c.sent, []string{"abc d1"}) || c.asked[0].BranchTemplate != "t/{id}" || c.asked[0].FullRun != "ci" {
		t.Errorf("%q %+v", c.sent, c.asked)
	}
	for _, refused := range []struct {
		err       error
		key, says string
	}{
		{fmt.Errorf("%w: .ai/config.yaml", nodes.ErrFileChanged), "changed", "The file has changed since."},
		{&rules.FieldError{Field: rules.FieldTemplate, Reason: "No {id}."}, "branch_template", "No {id}."},
		{fmt.Errorf("%w: a change is under way", nodes.ErrRefused), "team", "change is under way."},
	} {
		c.err = refused.err
		if page := send(); !strings.Contains(refusal(e, page, refused.key), strings.TrimSuffix(refused.says, ".")) {
			t.Errorf("%s: %q", refused.key, refusal(e, page, refused.key))
		}
	}
	if page := e.PostWithoutToken(at+"/team", `{}`); page.Status != 403 {
		t.Errorf("without the page's token: %d", page.Status)
	}
}

// The other keys reach the leader by their names in the file, with an empty list for one that was emptied and none at
// all for one the page did not name: a page of an older build names none. A refusal comes back under the key.
func TestTheOtherKeysOfATeamChange(t *testing.T) {
	c := &changes{}
	e, at, url := served(t, c)
	same := func(got map[string][]string, branch string) bool {
		want := map[string][]string{"hooks.ship": {}, "hooks.ready": {"a.sh", "b c.sh"}, "git.base_branch": {branch}}
		return maps.EqualFunc(got, want, func(a, b []string) bool { return slices.Equal(a, b) })
	}
	got := preview(e, url+"/team/preview?key=hooks.ship&key=hooks.ready&hooks.ready=a.sh&hooks.ready=b+c.sh&key=git.base_branch&git.base_branch=&forge=none")
	if got.Preview == nil || got.Preview.Holds != "Reel starts no run." || !same(c.asked[0].Keys, "") {
		t.Errorf("%+v %+v", got, c.asked)
	}
	send := func(keys string) reeltest.Page {
		return e.Post(at, at+"/team", `{"branch_template":"t/{id}","carry":[],"full_run":"",`+keys+`"base":"abc","digest":"d1"}`)
	}
	send(`"keys":{"hooks.ship":[],"hooks.ready":["a.sh","b c.sh"],"git.base_branch":["main"]},`)
	if len(c.asked) != 2 || !same(c.asked[1].Keys, "main") {
		t.Errorf("the yes: %+v", c.asked)
	}
	preview(e, url+"/team/preview?branch_template=t%2F%7Bid%7D&full_run=&hooks.ready=a.sh")
	send("")
	if len(c.asked) != 4 || len(c.asked[2].Keys)+len(c.asked[3].Keys) != 0 {
		t.Errorf("none named: %+v", c.asked)
	}
	// The framework lets no blank through, which the preview has refused before.
	if send(`"keys":{"git.base_branch":[""]},`); len(c.asked) != 4 {
		t.Errorf("a blank: %+v", c.asked)
	}
	c.err = &rules.FieldError{Field: "git.base_branch", Reason: "Name the branch."}
	if got := preview(e, url+"/team/preview?key=git.base_branch"); got.Field != "git.base_branch" || got.Reason != "Name the branch." {
		t.Errorf("%+v", got)
	}
	if page := send(""); refusal(e, page, "git.base_branch") != "Name the branch." {
		t.Errorf("%+v", page)
	}
}

// The team's part gives the form its values, and where a change got is a prop of its own, which a
// live refresh can ask for without asking git.
func TestTheSettingsPageHasTheTeamsFormAndChange(t *testing.T) {
	e, at, _ := served(t, &changes{commit: "landed"})
	var team struct {
		Template string
		Carry    []string
		Found    []string
		Editable bool
		Why      string
		Commit   string
	}
	page := e.Get(at)
	page.Prop(t, "team", &team)
	if team.Template != "a/{id}" || !slices.Equal(team.Carry, []string{"node_modules"}) || !slices.Equal(team.Found, []string{"node_modules", "web/vendor"}) ||
		!team.Editable || team.Commit != "landed" {
		t.Errorf("%+v", team)
	}
	var none *struct{}
	page.Prop(t, "teamChange", &none)
	if none != nil {
		t.Error("a change nobody made")
	}

	e.Must(e.Engine.RecordFileChange(e.Ctx, nodes.FileChange{
		ID: "one", Kind: nodes.TeamSettings, Project: e.Project.ID, Branch: "task/team-settings-1", Base: "abc", BaseBranch: "main", Level: reach.Commit,
		Keys: []string{"worktree.carry"}, Text: "x", Commit: "sha", At: time.Unix(1_800_000_000, 0), State: nodes.ChangeSending,
	}, nodes.Anew{}))
	type change struct {
		State, Reason, URL, Branch, Level, Command string
		Number                                     int
		Keys                                       []string
		UnderWay                                   bool
		At                                         time.Time
	}
	var got change
	e.Get(at).Prop(t, "teamChange", &got)
	if got.State != "sending" || !got.UnderWay || got.Branch != "task/team-settings-1" || got.Level != "commit" || got.Command != "" {
		t.Errorf("%+v", got)
	}
	e.Must(e.Store.Write(e.Ctx, func(tx nodes.Tx) error {
		c, err := tx.FileChange("one")
		if err != nil {
			return err
		}
		c.State = nodes.ChangeKept
		return tx.UpdateFileChange(c)
	}))
	e.Get(at).Prop(t, "teamChange", &got)
	if got.State != "kept" || got.UnderWay || got.Command != "git merge task/team-settings-1" {
		t.Errorf("%+v", got)
	}
	// A set of decisions on knowledge, sent later, is no change of the settings.
	e.Must(e.Engine.RecordFileChange(e.Ctx, nodes.FileChange{
		ID: "set", Kind: nodes.KnowledgeDecisions, Project: e.Project.ID, Branch: "task/knowledge-1", Base: "abc", BaseBranch: "main",
		Level: reach.Merge, Commit: "sha", At: time.Unix(1_800_000_100, 0), State: nodes.ChangeSending,
	}, nodes.Anew{}))
	e.Get(at).Prop(t, "teamChange", &got)
	if got.State != "kept" || got.Branch != "task/team-settings-1" {
		t.Errorf("a set is shown as the last change: %+v", got)
	}
}

// The page reads these names, in this case. Decoding into a struct would take any case, so the keys
// are read as they are sent.
func TestThePageReadsTheseNames(t *testing.T) {
	e, at, url := served(t, &changes{})
	names := func(what string, got any, want string) {
		t.Helper()
		object, _ := got.(map[string]any)
		if keys := strings.Join(slices.Sorted(maps.Keys(object)), " "); keys != want {
			t.Errorf("%s: %q, want %q", what, keys, want)
		}
	}
	first := func(list any) any {
		if all, ok := list.([]any); ok && len(all) > 0 {
			return all[0]
		}
		return nil
	}

	response, err := e.Client().Get(url + "/team/preview")
	e.Must(err)
	defer response.Body.Close()
	var said map[string]any
	e.Must(json.NewDecoder(response.Body).Decode(&said))
	names("the answer", said, "field preview reason")
	shown, _ := said["preview"].(map[string]any)
	names("preview", shown, "base ci created digest holds keys level new old paths")
	names("ci", shown["ci"], "looked seen why")
	names("a path", first(shown["paths"]), "ignored path present why")

	e.Must(e.Engine.RecordFileChange(e.Ctx, nodes.FileChange{
		ID: "one", Kind: nodes.TeamSettings, Project: e.Project.ID, Branch: "task/team-settings-1", Base: "abc", BaseBranch: "main", Level: reach.Commit,
		Keys: []string{"worktree.carry"}, Text: "x", Commit: "sha", At: time.Unix(1_800_000_000, 0), State: nodes.ChangeSending,
	}, nodes.Anew{}))
	page := e.Get(at)
	var team, change map[string]any
	page.Prop(t, "team", &team)
	names("team", team, "askBase carry commit editable found fullRun holds reason rows state template why")
	names("a row", first(team["rows"]), "choices key kind means now set value")
	page.Prop(t, "teamChange", &change)
	names("teamChange", change, "at branch command keys level number reason state underWay url")
}

// The page's names belong to the types the handler sends: what a domain record names or gains does
// not reach the page unseen.
func TestTheDomainNamesNothingForThePage(t *testing.T) {
	for _, record := range []any{lead.TeamPreview{}, rules.CarryPath{}} {
		kind := reflect.TypeOf(record)
		for i := range kind.NumField() {
			if name, tagged := kind.Field(i).Tag.Lookup("json"); tagged {
				t.Errorf("%s.%s is named %q for the page", kind, kind.Field(i).Name, name)
			}
		}
	}
}
