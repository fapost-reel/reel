package runs_test

import (
	"context"
	"encoding/json"
	"fmt"
	"html"
	"io"
	"io/fs"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/fapost-reel/reel/adapters/delivery/laravel/reeltest"
	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/journal"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/tracker"
)

// dated is found() with what the tracker answered, which "not changed" needs.
func dated() tracker.Reading {
	got := found()
	got.Issue.Answers = "one"
	return got
}

type checked struct {
	State, Message string
	Changes        []tracker.Change
	Unsure         []string
}

// card reads the issue into the form, and gives the digest of what was kept and the notes.
func (d *desk) card() (string, []string) {
	d.Helper()
	page := d.Post(d.page(), "/projects/"+d.Project.ID+"/tasks/issue", body(map[string]string{"issue": "SRD-12"}))
	var got struct {
		State, Card string
		Notes       []string
	}
	d.Must(json.Unmarshal([]byte(page.HTML), &got))
	if got.State != "found" {
		d.Fatal(page.HTML)
	}
	return got.Card, got.Notes
}

func (d *desk) create(id, card string, start bool) {
	d.Helper()
	page := d.Post(d.page(), "/projects/"+d.Project.ID+"/tasks", body(map[string]any{
		"id": id, "title": "A change", "goal": "It changes.", "priority": 4, "start": start, "card": card,
	}))
	var refused map[string]string
	if len(page.Props["errors"]) > 0 {
		page.Prop(d, "errors", &refused)
	}
	if len(refused) > 0 {
		d.Fatalf("%s: %v", id, refused)
	}
}

func (d *desk) cards(task string) (out []artifacts.Envelope) {
	d.Helper()
	d.Must(d.Store.Read(d.Ctx, func(tx nodes.Tx) error {
		all, err := tx.Artifacts(d.Project.ID, task)
		for _, a := range all {
			if a.Kind == artifacts.Issue {
				out = append(out, a)
			}
		}
		return err
	}))
	return out
}

func (d *desk) checkAt(task string) string {
	return "/projects/" + d.Project.ID + "/tasks/" + task + "/issue"
}

// askCheck is a browser that presses Check for changes, and gives up with ctx.
func (d *desk) askCheck(task string) func(context.Context) (checked, error) {
	d.Helper()
	d.Browser()
	client := d.Client()
	token := csrf.FindStringSubmatch(d.Get(d.page()).HTML)
	if token == nil {
		d.Fatal("the page has no token")
	}
	return func(ctx context.Context) (out checked, err error) {
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, d.url+d.checkAt(task), nil)
		if err != nil {
			return out, err
		}
		req.Header.Set("Accept", "application/json")
		req.Header.Set("X-CSRF-TOKEN", html.UnescapeString(token[1]))
		res, err := client.Do(req)
		if err != nil {
			return out, err
		}
		defer func() { _ = res.Body.Close() }()
		text, err := io.ReadAll(res.Body)
		if err == nil && res.StatusCode != http.StatusOK {
			err = fmt.Errorf("%d %s", res.StatusCode, text)
		}
		if err == nil {
			err = json.Unmarshal(text, &out)
		}
		return out, err
	}
}

func (d *desk) check(task string) checked {
	d.Helper()
	out, err := d.askCheck(task)(d.Ctx)
	d.Must(err)
	return out
}

type shownIssue struct {
	Number string
	ReadAt *time.Time
	Why    string
}

// runPage is the page of the run of a task, with its prop of the issue.
func (d *desk) runPage(run nodes.Run, header ...string) (*shownIssue, reeltest.Page) {
	d.Helper()
	page := d.Get("/projects/"+d.Project.ID+"/runs/"+run.ID, header...)
	if page.Component != "Project" {
		d.Fatalf("%d %q", page.Status, page.Component)
	}
	var issue *shownIssue
	if len(page.Props["issue"]) > 0 {
		page.Prop(d, "issue", &issue)
	}
	return issue, page
}

// files are all of the tasks' and the queue's.
func (d *desk) files() map[string]string {
	d.Helper()
	out := map[string]string{}
	d.Must(filepath.WalkDir(filepath.Join(d.Project.Path, ".ai"), func(path string, e fs.DirEntry, err error) error {
		if err != nil || e.IsDir() {
			return err
		}
		b, err := os.ReadFile(path)
		out[path] = string(b)
		return err
	}))
	return out
}

func TestTheCardGoesWithTheTask(t *testing.T) {
	t.Parallel()
	d := newDesk(t, &reader{answer: dated()})
	d.allowed()
	card, _ := d.card()
	if !artifacts.IsDigest(card) {
		t.Fatalf("%q", card)
	}
	content, err := d.Content.Get(d.Ctx, card)
	d.Must(err)
	kept, err := tracker.ParseCard(content)
	if err != nil || kept.Number != "SRD-12" || kept.Title.Text != "Fix the login" || strings.Contains(string(content), "Hidden.") {
		t.Fatalf("%+v %v", kept, err)
	}
	// Into the queue, and started at once.
	for _, c := range []struct {
		id    string
		start bool
	}{{"SRD-12-queued", false}, {"SRD-12-started", true}} {
		d.create(c.id, card, c.start)
		if got := d.cards(c.id); len(got) != 1 || got[0].Digest != card {
			t.Errorf("%s: %+v", c.id, got)
		}
	}
	// A card of another issue, a name of no card and a name of nothing refuse no task.
	brief, err := d.Content.Put(d.Ctx, []byte("# A brief\n\n"+cardText))
	d.Must(err)
	for id, name := range map[string]string{
		"SRD-13-other": card, "SRD-12-a-brief": brief, "SRD-12-nothing": strings.Repeat("0", 64), "SRD-12-odd": "../x", "plain": card,
	} {
		d.create(id, name, false)
		if got := d.cards(id); len(got) != 0 {
			t.Errorf("%s: %+v", id, got)
		}
	}
	if logs := d.logs.String(); !strings.Contains(logs, "card") || strings.Contains(logs, cardText) || strings.Contains(logs, "Fix the login") {
		t.Errorf("%q", logs)
	}
}

func TestACardWithAKeyIsNotKept(t *testing.T) {
	t.Parallel()
	reading := dated()
	// Put together here, so that no file holds one.
	key := "gh" + "p_" + strings.Repeat("aB3d", 10)
	reading.Issue.Comments[0].Text = "Use " + key
	d := newDesk(t, &reader{answer: reading})
	d.allowed()
	card, notes := d.card()
	if card != "" || !slices.ContainsFunc(notes, func(n string) bool {
		return strings.Contains(n, "not kept") && strings.Contains(n, "GitHub token") && !strings.Contains(n, key)
	}) {
		t.Errorf("%q %q", card, notes)
	}
}

func TestACheckChangesNothing(t *testing.T) {
	t.Parallel()
	r := &reader{answer: dated()}
	d := newDesk(t, r)
	d.allowed()
	card, _ := d.card()
	d.create("SRD-12-login", card, true)
	run := allRuns(d.Env)[0]
	files, cards, runs := d.files(), d.cards("SRD-12-login"), allRuns(d.Env)

	if got := d.check("SRD-12-login"); got.State != "same" || got.Message != "SRD-12 has not changed since it was read for this task." || got.Changes == nil || got.Unsure == nil {
		t.Errorf("%+v", got)
	}
	changed := dated()
	changed.Issue.Title, changed.Issue.Answers = "Fix the sign-in", "two"
	changed.Denied = true
	r.answer = changed
	got := d.check("SRD-12-login")
	if got.State != "changed" || !strings.HasPrefix(got.Message, "SRD-12 has changed since it was read for this task.") || !strings.Contains(got.Message, "does not name") ||
		len(got.Changes) != 1 || got.Changes[0].What != "Title" || got.Changes[0].Now != "Fix the sign-in" {
		t.Errorf("%+v", got)
	}
	unsure := dated()
	unsure.Issue.Answers = "three"
	r.answer = unsure
	if got := d.check("SRD-12-login"); got.State != "unsure" || got.Message != "No change of SRD-12 was found, but not all of it could be compared." || len(got.Unsure) != 1 {
		t.Errorf("%+v", got)
	}
	for _, outcome := range []tracker.Outcome{tracker.TooLong, tracker.Malformed, tracker.NotFound} {
		r.answer = tracker.Reading{Outcome: outcome, Denied: true}
		if got := d.check("SRD-12-login"); got.State != "refused" || strings.Contains(got.Message, "form") || strings.Contains(got.Message, "Check the number") || !strings.Contains(got.Message, "does not name") {
			t.Errorf("%+v", got)
		}
	}
	if !maps.Equal(files, d.files()) || !slices.EqualFunc(cards, d.cards("SRD-12-login"), func(a, b artifacts.Envelope) bool { return a.ID == b.ID }) ||
		!slices.EqualFunc(runs, allRuns(d.Env), func(a, b nodes.Run) bool { return a.ID == b.ID && a.Status == b.Status }) || run.ID == "" {
		t.Error("a check changed something")
	}
	calls := r.calls()
	if len(calls) != 7 || calls[1].Number != "SRD-12" || calls[1].Link != "" {
		t.Errorf("%+v", calls)
	}
	if events := d.events(); len(events) != 14 || events[2] != "issue.reading SRD-12" || events[3] != "issue.read found" {
		t.Errorf("%q", events)
	}
}

// publish puts an artifact of the card's kind that nobody checked beside the task.
func (d *desk) publish(task, digest string) {
	d.Helper()
	d.Must(d.Store.Write(d.Ctx, func(tx nodes.Tx) error {
		return tx.InsertArtifact(artifacts.Envelope{
			ID: uuid.NewV7().String(), Project: d.Project.ID, Task: task, Kind: artifacts.Issue,
			SchemaVersion: artifacts.SchemaVersion, Producer: artifacts.Producer{Actor: journal.Reel}, Digest: digest, Size: 1, CreatedAt: time.Now(),
		})
	}))
}

func TestATaskWithNoCard(t *testing.T) {
	t.Parallel()
	r := &reader{answer: dated()}
	d := newDesk(t, r)
	d.allowed()
	// Filed before cards were kept: its state names the issue all the same.
	old := d.Start("SRD-12-old")
	issue, page := d.runPage(old)
	if issue == nil || issue.Number != "SRD-12" || issue.ReadAt != nil || !strings.Contains(issue.Why, "not kept") {
		t.Errorf("%+v", issue)
	}
	if _, listed := page.Props["tracker"]; listed {
		t.Error("the tracker is looked at without being asked for")
	}
	if _, asked := d.runPage(old, "X-Inertia: true", "X-Inertia-Version: "+page.Version, "X-Inertia-Partial-Component: Project", "X-Inertia-Partial-Data: tracker"); len(asked.Props["tracker"]) == 0 {
		t.Errorf("%d %s", asked.Status, asked.HTML)
	}
	if got := d.check("SRD-12-old"); got.State != "refused" || !strings.Contains(got.Message, "not kept") {
		t.Errorf("%+v", got)
	}

	// Without an issue there is nothing to say.
	d.Must(d.Engine.Cancel(d.Ctx, old.ID, "cancelled by the test"))
	if issue, _ := d.runPage(d.Start("plain")); issue != nil {
		t.Errorf("%+v", issue)
	}

	// A card that is there and cannot be read.
	junk, err := d.Content.Put(d.Ctx, []byte("no card, secret words"))
	d.Must(err)
	for task, digest := range map[string]string{"SRD-12-junk": junk, "SRD-12-gone": strings.Repeat("0", 64)} {
		for _, run := range allRuns(d.Env) {
			if !run.Status.Finished() {
				d.Must(d.Engine.Cancel(d.Ctx, run.ID, "cancelled by the test"))
			}
		}
		run := d.Start(task)
		d.publish(task, digest)
		issue, _ := d.runPage(run)
		if issue == nil || issue.ReadAt != nil || !strings.Contains(issue.Why, "cannot be read") {
			t.Errorf("%s: %+v", task, issue)
		}
		if got := d.check(task); got.State != "refused" || !strings.Contains(got.Message, "cannot be read") {
			t.Errorf("%s: %+v", task, got)
		}
	}
	if got := d.check("nobody"); got.State != "refused" {
		t.Errorf("%+v", got)
	}
	if len(r.calls()) != 0 || len(d.events()) != 0 || strings.Contains(d.logs.String(), "secret words") {
		t.Errorf("%+v %q %q", r.calls(), d.events(), d.logs.String())
	}

	// With a card the page says when it was read.
	card, _ := d.card()
	for _, run := range allRuns(d.Env) {
		if !run.Status.Finished() {
			d.Must(d.Engine.Cancel(d.Ctx, run.ID, "cancelled by the test"))
		}
	}
	d.create("SRD-12-new", card, true)
	runs := allRuns(d.Env)
	if issue, _ := d.runPage(runs[len(runs)-1]); issue == nil || issue.ReadAt == nil || issue.Why != "" || issue.Number != "SRD-12" {
		t.Errorf("%+v", issue)
	}
}

func TestACheckNeedsTheYes(t *testing.T) {
	t.Parallel()
	r := &reader{answer: dated()}
	d := newDesk(t, r)
	d.allowed()
	card, _ := d.card()
	d.create("SRD-12-login", card, false)
	d.source.Tracking.Hosts = []string{"elsewhere.example.com"}
	before, events := len(r.calls()), len(d.events())
	if got := d.check("SRD-12-login"); got.State != "consent" || got.Message == "" {
		t.Errorf("%+v", got)
	}
	d.source.Tracking = nil
	if got := d.check("SRD-12-login"); got.State != "refused" {
		t.Errorf("%+v", got)
	}
	if len(r.calls()) != before || len(d.events()) != events {
		t.Errorf("%+v %q", r.calls(), d.events())
	}
}

// One reading at a time, of the form or of a check, and a check has none of the framework's limit.
func TestACheckIsOneReading(t *testing.T) {
	t.Parallel()
	r := &reader{answer: dated()}
	d := newDesk(t, r)
	d.allowed()
	card, _ := d.card()
	d.create("SRD-12-login", card, false)
	r.held = make(chan struct{})
	first, second := d.askCheck("SRD-12-login"), d.askCheck("SRD-12-login")
	form := d.ask("SRD-12")
	done := make(chan checked, 1)
	go func() {
		got, _ := first(d.Ctx)
		done <- got
	}()
	eventually(t, "no reading", func() bool { return len(r.calls()) == 2 })
	other, err := second(d.Ctx)
	d.Must(err)
	read, err := form(d.Ctx)
	d.Must(err)
	close(r.held)
	if other.State != "refused" || !strings.Contains(other.Message, "already") || read.State != "refused" || !strings.Contains(read.Message, "already") {
		t.Errorf("%+v %+v", other, read)
	}
	if got := <-done; got.State != "same" || len(r.calls()) != 2 || r.limited {
		t.Errorf("%+v %d, under a limit %t", got, len(r.calls()), r.limited)
	}
}

func TestLeavingEndsACheck(t *testing.T) {
	t.Parallel()
	r := &reader{answer: dated()}
	d := newDesk(t, r)
	d.allowed()
	card, _ := d.card()
	d.create("SRD-12-login", card, false)
	r.held = make(chan struct{})
	// Before the server's close, which waits for the request.
	t.Cleanup(func() { close(r.held) })
	ctx, leave := context.WithCancel(d.Ctx)
	defer leave()
	press, done := d.askCheck("SRD-12-login"), make(chan struct{})
	go func() {
		defer close(done)
		_, _ = press(ctx)
	}()
	eventually(t, "no reading", func() bool { return len(r.calls()) == 2 })
	leave()
	<-done
	eventually(t, "the check goes on", func() bool { return slices.Contains(d.events(), "issue.read stopped") })
}
