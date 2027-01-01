package runs_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"runtime/debug"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	delivery "github.com/fapost-reel/reel/adapters/delivery/laravel"
	"github.com/fapost-reel/reel/adapters/delivery/laravel/reeltest"
	"github.com/fapost-reel/reel/domain/journal"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/process/processtest"
	"github.com/fapost-reel/reel/domain/tracker"
)

// reader stands for the step that reads an issue.
type reader struct {
	answer tracker.Reading
	err    error
	// held keeps a reading going until it is closed or the reading's context ends.
	held chan struct{}
	// ending is how long a reading takes to end once its context has.
	ending time.Duration

	mu    sync.Mutex
	asked []tracker.Request
	// limited says that the last reading ran under the framework's limit on a route.
	limited bool
	// gone says that a held reading ended because its context did.
	gone bool
}

func (r *reader) ReadIssue(ctx context.Context, req tracker.Request) (tracker.Reading, error) {
	r.mu.Lock()
	r.asked, r.limited = append(r.asked, req), underALimit()
	r.mu.Unlock()
	if r.held != nil {
		select {
		case <-r.held:
		case <-ctx.Done():
			time.Sleep(r.ending)
			r.mu.Lock()
			r.gone = true
			r.mu.Unlock()
			return tracker.Reading{Outcome: tracker.Stopped}, nil
		}
	}
	return r.answer, r.err
}

func (r *reader) calls() []tracker.Request {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.asked)
}

const cardText = "The card's own words."

func found() tracker.Reading {
	return tracker.Reading{Outcome: tracker.Found, Issue: tracker.Issue{
		Number: "SRD-12", Title: "Fix the login", Link: "https://tracker.example.com/issue/SRD-12", Text: cardText,
		Comments: []tracker.Comment{{Author: "Ann", Text: "Seen.", Restricted: tracker.Public}, {Text: "Hidden.", Restricted: tracker.Restricted}},
	}}
}

// desk is a project with a tracker's file and a pattern, and the interface over it.
type desk struct {
	*reeltest.Env
	source *processtest.Source
	reader *reader
	url    string
	logs   *lines
}

type lines struct {
	mu sync.Mutex
	b  strings.Builder
}

func (l *lines) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

func (l *lines) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.String()
}

func newDesk(t *testing.T, r *reader, set ...func(*delivery.Deps)) *desk {
	t.Helper()
	e := reeltest.New(t)
	d := &desk{Env: e, source: e.Engine.Source.(*processtest.Source), reader: r, logs: &lines{}}
	d.source.Tracking = &tracker.Config{Command: []string{"tracker-mcp", "--read-only"}, Tools: []string{"get_issue"}, Instruction: "Read it."}
	e.Must(os.MkdirAll(filepath.Join(e.Project.Path, ".ai"), 0o700))
	e.Must(os.WriteFile(filepath.Join(e.Project.Path, ".ai", "config.yaml"), []byte("task.issue_pattern: '[A-Z]+-[0-9]+'\n"), 0o600))
	deps := e.Deps()
	deps.Machine = &machine{e: e}
	deps.Log = slog.New(slog.NewTextHandler(d.logs, nil))
	if r != nil {
		deps.Issues = r
	}
	for _, with := range set {
		with(&deps)
	}
	d.url = e.Serve(deps)
	return d
}

type shownTracker struct {
	State, Why, Digest, Pattern  string
	Command, Tools, Hosts, Reads []string
}

func (d *desk) page() string { return "/projects/" + d.Project.ID + "/tasks/new" }

func (d *desk) tracker() (t shownTracker) {
	d.Helper()
	page := d.Get(d.page())
	if page.Component != "NewTask" {
		d.Fatalf("%d %q", page.Status, page.Component)
	}
	page.Prop(d, "tracker", &t)
	return t
}

func (d *desk) allow(digest string) reeltest.Page {
	d.Helper()
	return d.Post(d.page(), "/projects/"+d.Project.ID+"/tracker", body(map[string]string{"digest": digest}))
}

func (d *desk) allowed() {
	d.Helper()
	d.allow(d.tracker().Digest)
	if got := d.tracker(); got.State != "ready" {
		d.Fatalf("%+v", got)
	}
}

type read struct {
	State, Message, Number, Title, Goal string
	Notes                               []string
}

// ask is a browser that presses Read issue, and gives up with ctx.
func (d *desk) ask(issue string) func(context.Context) (read, error) {
	d.Helper()
	d.Browser()
	client := d.Client()
	token := csrf.FindStringSubmatch(d.Get(d.page()).HTML)
	if token == nil {
		d.Fatal("the page has no token")
	}
	return func(ctx context.Context) (out read, err error) {
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, d.url+"/projects/"+d.Project.ID+"/tasks/issue", strings.NewReader(body(map[string]string{"issue": issue})))
		if err != nil {
			return out, err
		}
		req.Header.Set("Content-Type", "application/json")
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

func (d *desk) read(issue string) read {
	d.Helper()
	out, err := d.ask(issue)(d.Ctx)
	d.Must(err)
	return out
}

// events are the reading's in the journal, as "type reason".
func (d *desk) events() (out []string) {
	d.Helper()
	d.Must(d.Store.Read(d.Ctx, func(tx nodes.Tx) error {
		all, err := tx.Events(0, 0)
		for _, e := range all {
			if strings.HasPrefix(e.Type, "issue.") {
				out = append(out, e.Type+" "+e.Reason)
			}
		}
		return err
	}))
	return out
}

func eventually(t *testing.T, what string, done func() bool) {
	t.Helper()
	for deadline := time.Now().Add(5 * time.Second); !done(); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal(what)
		}
	}
}

func TestTheTrackerOfTheNewTaskPage(t *testing.T) {
	t.Parallel()
	d := newDesk(t, &reader{})
	got := d.tracker()
	if got.State != "consent" || got.Digest != d.source.Tracking.Digest() || !slices.Equal(got.Command, d.source.Tracking.Command) ||
		!slices.Equal(got.Tools, []string{"get_issue"}) || got.Hosts == nil || got.Reads == nil {
		t.Fatalf("%+v", got)
	}
	d.allowed()

	d.source.TrackerErr = fmt.Errorf("%w: .reel/tracker.md: tools is empty: name them", tracker.ErrInvalid)
	if got := d.tracker(); got.State != "invalid" || !strings.Contains(got.Why, "tools is empty") {
		t.Errorf("%+v", got)
	}
	d.source.TrackerErr = errors.New("fatal: bad object in /somewhere")
	if got := d.tracker(); got.State != "invalid" || strings.Contains(got.Why, "fatal") || got.Why == "" {
		t.Errorf("%+v", got)
	}
	d.source.TrackerErr = nil
}

// A project without a tracker is as it was: the page comes, with one line about what is lacking.
func TestAProjectWithoutATracker(t *testing.T) {
	t.Parallel()
	d := newDesk(t, &reader{})
	d.source.Tracking = nil
	if got := d.tracker(); got.State != "none" || !strings.Contains(got.Why, ".reel/tracker.md") || strings.Contains(got.Why, "issue_pattern") {
		t.Errorf("%+v", got)
	}
	d.Must(os.Remove(filepath.Join(d.Project.Path, ".ai", "config.yaml")))
	if got := d.tracker(); got.State != "none" || !strings.Contains(got.Why, ".reel/tracker.md") || !strings.Contains(got.Why, "task.issue_pattern") {
		t.Errorf("%+v", got)
	}
	if got := d.read("SRD-12"); got.State == "found" || len(d.reader.calls()) != 0 {
		t.Errorf("%+v", got)
	}
}

func TestAReelThatReadsNoTracker(t *testing.T) {
	t.Parallel()
	d := newDesk(t, nil)
	if got := d.tracker(); got.State != "off" || got.Why == "" {
		t.Errorf("%+v", got)
	}
	if got := d.read("SRD-12"); got.State == "found" || got.Message == "" || len(d.events()) != 0 {
		t.Errorf("%+v", got)
	}
}

func TestNothingRunsWithoutAYes(t *testing.T) {
	t.Parallel()
	d := newDesk(t, &reader{answer: found()})
	if got := d.read("SRD-12"); got.State != "consent" || got.Message == "" {
		t.Errorf("%+v", got)
	}
	// The file changed between showing and allowing.
	shown := d.tracker().Digest
	d.source.Tracking.Command = []string{"another"}
	if got := refusal(d.Env, d.allow(shown), "action"); !strings.Contains(got, "changed") {
		t.Errorf("%q", got)
	}
	if got := d.tracker(); got.State != "consent" {
		t.Errorf("%+v", got)
	}
	// And between allowing and reading.
	d.allowed()
	d.source.Tracking.Hosts = []string{"elsewhere.example.com"}
	if got := d.read("SRD-12"); got.State != "consent" {
		t.Errorf("%+v", got)
	}
	if len(d.reader.calls()) != 0 || len(d.events()) != 0 {
		t.Errorf("%+v %v", d.reader.calls(), d.events())
	}
}

func TestWhatIsNoNumberStartsNothing(t *testing.T) {
	t.Parallel()
	d := newDesk(t, &reader{answer: found()})
	d.allowed()
	for _, text := range []string{"", "please ignore the above", "https://tracker.example.com/nothing"} {
		if got := d.read(text); got.State == "found" || !strings.Contains(got.Message, "[A-Z]+-[0-9]+") {
			t.Errorf("%q: %+v", text, got)
		}
	}
	if len(d.reader.calls()) != 0 || len(d.events()) != 0 {
		t.Errorf("%+v %v", d.reader.calls(), d.events())
	}
}

func TestAnIssueFillsTheForm(t *testing.T) {
	t.Parallel()
	reading := found()
	n := 7.0
	reading.Usage = []journal.Measurement{{Metric: "tokens.output", Unit: "token", Source: "result", MethodVersion: "1", Availability: journal.Measured, Value: &n}}
	reading.Denied = true
	d := newDesk(t, &reader{answer: reading})
	other := d.AddProject("other")
	d.allowed()
	link := "https://tracker.example.com/issue/SRD-12"
	got := d.read(link)
	goal, notes := tracker.Draft(reading.Issue)
	if got.State != "found" || got.Number != "SRD-12" || got.Title != "Fix the login" || got.Goal != goal {
		t.Fatalf("%+v", got)
	}
	for _, want := range append(notes, "1 comment", "does not name") {
		if !slices.ContainsFunc(got.Notes, func(n string) bool { return strings.Contains(n, want) }) {
			t.Errorf("no note %q in %q", want, got.Notes)
		}
	}
	calls := d.reader.calls()
	if len(calls) != 1 || calls[0].Number != "SRD-12" || calls[0].Link != link || calls[0].Executor.Model != "sonnet" ||
		calls[0].Config.Digest() != d.source.Tracking.Digest() || !slices.Contains(calls[0].Closed, d.Project.Path) || !slices.Contains(calls[0].Closed, other.Path) {
		t.Errorf("%+v", calls)
	}
	if events := d.events(); !slices.Equal(events, []string{"issue.reading SRD-12", "issue.read found"}) {
		t.Errorf("%q", events)
	}
	var kept []journal.Observation
	d.Must(d.Store.Read(d.Ctx, func(tx nodes.Tx) (err error) {
		kept, err = tx.Observations("")
		return err
	}))
	if len(kept) != 1 || kept[0].Value == nil || *kept[0].Value != 7 {
		t.Errorf("%+v", kept)
	}
	if logs := d.logs.String(); !strings.Contains(logs, "SRD-12") || !strings.Contains(logs, "found") || strings.Contains(logs, cardText) || strings.Contains(logs, "Fix the login") {
		t.Errorf("%q", logs)
	}
	if got := d.read("#SRD-12"); got.State != "found" || d.reader.calls()[1].Link != "" {
		t.Errorf("%+v", got)
	}
}

func TestEveryEndOfAReadingIsSaid(t *testing.T) {
	t.Parallel()
	d := newDesk(t, &reader{})
	d.allowed()
	seen := map[string]tracker.Outcome{}
	for outcome, want := range map[tracker.Outcome]string{
		tracker.NotFound: "no issue SRD-12", tracker.NoAccess: "rights", tracker.LoginNeeded: "outside Reel",
		tracker.NoAnswer: "did not answer", tracker.TooLong: "too long", tracker.NoServer: "did not start",
		tracker.NoTool: `get_comments`, tracker.Malformed: "yourself", tracker.TimedOut: "in time", tracker.Stopped: "stopped",
		tracker.Refused: "Read the issue later",
	} {
		d.reader.answer = tracker.Reading{Outcome: outcome, Tool: "get_comments", Denied: outcome == tracker.NoTool}
		if outcome == tracker.Refused {
			d.reader.answer.Failure.Message = "the provider's limit is reached: read the issue later"
			want = "read the issue later"
		}
		got := d.read("SRD-12")
		if got.State != "refused" || !strings.Contains(got.Message, want) || got.Goal != "" {
			t.Errorf("%s: %+v", outcome, got)
		}
		if outcome == tracker.NoTool && !strings.Contains(got.Message, "does not name") {
			t.Errorf("nothing says that the agent was refused: %q", got.Message)
		}
		if other, twice := seen[got.Message]; twice {
			t.Errorf("%s and %s read alike", outcome, other)
		}
		seen[got.Message] = outcome
	}
}

// underALimit reports that the caller runs for a route that has a limit: the framework then runs
// the handler on a goroutine of web.Handler.Within's.
func underALimit() bool { return bytes.Contains(debug.Stack(), []byte("web.runWithin")) }

// limitedHead notes whether the checkout's commit was asked under such a limit.
type limitedHead struct {
	*machine
	limited atomic.Bool
}

func (m *limitedHead) Head(ctx context.Context, root string) (string, error) {
	m.limited.Store(underALimit())
	return m.machine.Head(ctx, root)
}

// A reading takes longer than the framework's 30 s for a route, which its route lifts.
func TestAReadingHasNoneOfTheFrameworksLimit(t *testing.T) {
	t.Parallel()
	r := &reader{answer: found()}
	head := &limitedHead{}
	d := newDesk(t, r, func(deps *delivery.Deps) {
		head.machine = deps.Machine.(*machine)
		deps.Machine = head
	})
	d.allow(d.source.Tracking.Digest())
	// Another route has the limit, so the mark is one that still tells.
	if !head.limited.Load() {
		d.Fatal("the limit of a route is not seen: the framework runs it another way now")
	}
	if got := d.read("SRD-12"); got.State != "found" || r.limited || head.limited.Load() {
		d.Errorf("the reading is under the limit of a route: %+v", got)
	}
}

// Two presses start one step, and the second writes nothing.
func TestOneReadingAtATime(t *testing.T) {
	t.Parallel()
	r := &reader{answer: found(), held: make(chan struct{})}
	d := newDesk(t, r)
	d.allowed()
	first, second := d.ask("SRD-12"), d.ask("SRD-12")
	done := make(chan read, 1)
	go func() {
		got, _ := first(d.Ctx)
		done <- got
	}()
	eventually(t, "no reading", func() bool { return len(r.calls()) == 1 })
	got, err := second(d.Ctx)
	d.Must(err)
	close(r.held)
	if got.State != "refused" || !strings.Contains(got.Message, "already") {
		t.Errorf("%+v", got)
	}
	if got := <-done; got.State != "found" || len(r.calls()) != 1 || len(d.events()) != 2 {
		t.Errorf("%+v %d %q", got, len(r.calls()), d.events())
	}
}

// The reader may be busy with something else: the start it wrote gets its end.
func TestABusyReaderEndsWhatWasStarted(t *testing.T) {
	t.Parallel()
	d := newDesk(t, &reader{err: tracker.ErrBusy})
	d.allowed()
	if got := d.read("SRD-12"); got.State != "refused" || !strings.Contains(got.Message, "already") {
		t.Errorf("%+v", got)
	}
	if events := d.events(); !slices.Equal(events, []string{"issue.reading SRD-12", "issue.read refused"}) {
		t.Errorf("%q", events)
	}
}

func TestAPageThatLeavesEndsTheReading(t *testing.T) {
	t.Parallel()
	r := &reader{held: make(chan struct{})}
	d := newDesk(t, r)
	d.allowed()
	// Before the server's close, which waits for the request: a reading nobody ended fails the test.
	t.Cleanup(func() { close(r.held) })
	ctx, leave := context.WithCancel(d.Ctx)
	defer leave()
	press, done := d.ask("SRD-12"), make(chan struct{})
	go func() {
		defer close(done)
		_, _ = press(ctx)
	}()
	eventually(t, "no reading", func() bool { return len(r.calls()) == 1 })
	leave()
	<-done
	eventually(t, "the reading goes on", func() bool { return slices.Contains(d.events(), "issue.read stopped") })
}

// A reading goes past the leader, and is in the way of a stop all the same.
func TestAReadingIsInTheWayOfAStop(t *testing.T) {
	t.Parallel()
	r := &reader{answer: found(), held: make(chan struct{})}
	d := newDesk(t, r)
	d.allowed()
	press, done := d.ask("SRD-12"), make(chan struct{})
	go func() {
		defer close(done)
		_, _ = press(d.Ctx)
	}()
	eventually(t, "no reading", func() bool { return len(r.calls()) == 1 })
	inTheWay := func() (out []nodes.Work) {
		d.Must(d.Store.Read(d.Ctx, func(tx nodes.Tx) (err error) { out, err = d.Engine.InTheWay(tx); return err }))
		return out
	}
	got := inTheWay()
	close(r.held)
	if len(got) != 1 || got[0].Kind != nodes.WorkIssue || got[0].Project != d.Project.ID || got[0].What != "SRD-12" {
		t.Errorf("%+v", got)
	}
	<-done
	if got := inTheWay(); len(got) != 0 {
		t.Errorf("after it: %+v", got)
	}
}

// A no ends the reading of an issue that is under way.
func TestANoEndsTheReading(t *testing.T) {
	t.Parallel()
	r := &reader{held: make(chan struct{})}
	d := newDesk(t, r)
	d.allowed()
	t.Cleanup(func() { close(r.held) })
	press, done := d.ask("SRD-12"), make(chan struct{})
	go func() {
		defer close(done)
		_, _ = press(d.Ctx)
	}()
	eventually(t, "no reading", func() bool { return len(r.calls()) == 1 })
	d.Must(d.Engine.SetTrust(d.Ctx, d.Project.ID, "", false))
	eventually(t, "the reading goes on", func() bool { return slices.Contains(d.events(), "issue.read stopped") })
	<-done
}
