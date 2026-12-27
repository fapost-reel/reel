package report_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"testing"

	"github.com/fapost-reel/reel/adapters/delivery/laravel/reeltest"
	"github.com/fapost-reel/reel/domain/executors"
)

const (
	key  = "sk-ant-" + "api03-AbCdEf0123456789AbCdEf0123456789"
	path = "/Users/ann/Projects/secret-shop"
)

// trap notes every call that leaves the machine; the test's own requests go to loopback. It listens
// in Proxy, which the transports Laravel clones from the default one keep.
type trap struct {
	mu  sync.Mutex
	out []string
}

func (t *trap) note(r *http.Request) (*url.URL, error) {
	if h := r.URL.Hostname(); h != "127.0.0.1" && h != "localhost" && h != "::1" {
		t.mu.Lock()
		t.out = append(t.out, r.URL.String())
		t.mu.Unlock()
		return nil, errors.New("a test calls nothing outside this machine")
	}
	return nil, nil
}

type draft struct{ Text, Empty string }

type checked struct {
	Seq      int
	Warnings []string
	Title    string
	Link     string
}

type world struct {
	e    *reeltest.Env
	logs *bytes.Buffer
	trap *trap
}

func serve(t *testing.T) world {
	t.Helper()
	w := world{e: reeltest.New(t), logs: &bytes.Buffer{}}
	w.trap = &trap{}
	before := http.DefaultTransport
	caught := before.(*http.Transport).Clone()
	caught.Proxy = w.trap.note
	http.DefaultTransport = caught
	t.Cleanup(func() { http.DefaultTransport = before })
	d := w.e.Deps()
	d.Log = slog.New(slog.NewTextHandler(w.logs, &slog.HandlerOptions{Level: slog.LevelDebug}))
	d.OS, d.Home = "macOS 15", "/Users/ann"
	w.e.Serve(d)
	return w
}

func (w world) base() string { return "/projects/" + w.e.Project.ID }

func (w world) draft(query string) draft {
	w.e.Helper()
	got := w.e.Get(w.base()+"/report"+query, "X-Requested-With: XMLHttpRequest")
	var d draft
	if got.Status != 200 {
		w.e.Fatalf("status %d", got.Status)
	}
	w.e.Must(json.Unmarshal([]byte(got.HTML), &d))
	return d
}

func (w world) check(seq int, node, text string) checked {
	w.e.Helper()
	body, _ := json.Marshal(map[string]any{"seq": seq, "node": node, "text": text})
	got := w.e.Post(w.base()+"/machine", w.base()+"/report/check", string(body))
	var c checked
	if got.Status != 200 {
		w.e.Fatalf("status %d: %s", got.Status, got.HTML)
	}
	w.e.Must(json.Unmarshal([]byte(got.HTML), &c))
	return c
}

// failed makes a node whose attempts failed, each with a message full of what must not leave.
func (w world) failed(kinds ...executors.ErrorKind) string {
	w.e.Helper()
	run := w.e.Start("a")
	for _, kind := range kinds {
		a := w.e.Claim(run.ID)
		w.e.Must(w.e.Engine.Finish(w.e.Ctx, a.ID, executors.Result{Status: executors.Failed, RuntimeVersion: "2.1.3 " + path,
			Failure: executors.Failure{Kind: kind, Message: "denied " + key + " in " + path + " for the Contoso invoice"}}))
	}
	return w.e.Node(run.ID).ID
}

func TestTheDraftHoldsTheClosedFieldsAndSendsNothing(t *testing.T) {
	w := serve(t)
	d := w.draft("")
	c := w.check(1, "", d.Text+" and a note")
	if !strings.Contains(d.Text, "System: macOS 15") || !strings.HasPrefix(c.Title, "Fault report: Reel ") || !strings.HasPrefix(c.Link, "https://github.com/fapost-reel/reel/issues/new?") {
		t.Errorf("%+v %+v", d, c)
	}
	if len(w.trap.out) != 0 {
		t.Errorf("calls left the machine: %v", w.trap.out)
	}
}

// The button stands on the pages of no project too; a node is one of a project's.
func TestAReportNeedsNoProject(t *testing.T) {
	w := serve(t)
	if got := w.e.Get("/report", "X-Requested-With: XMLHttpRequest"); got.Status != 200 || !strings.Contains(got.HTML, "macOS 15") {
		t.Errorf("%d %s", got.Status, got.HTML)
	}
	node := w.failed(executors.Network)
	if got := w.e.Get("/report?node="+node, "X-Requested-With: XMLHttpRequest"); got.Status != 404 {
		t.Errorf("a node without its project: %d", got.Status)
	}
}

func TestNoRouteSendsAReport(t *testing.T) {
	w := serve(t)
	for _, p := range []string{"/report/send", "/report/submit", "/report/issue", "/report"} {
		got := w.e.Post(w.base()+"/machine", w.base()+p, `{"text":"x"}`)
		if got.Status != 404 && got.Status != 405 {
			t.Errorf("POST %s: %d", p, got.Status)
		}
	}
}

func TestTheDraftOfANodeTakesTheKindOfItsLastFailedAttemptAndNoMessage(t *testing.T) {
	w := serve(t)
	node := w.failed(executors.Network, executors.Timeout)
	d := w.draft("?node=" + node)
	c := w.check(1, node, d.Text)
	for _, trap := range []string{key, path, "Contoso", "denied"} {
		if strings.Contains(d.Text+c.Title+c.Link, trap) {
			t.Errorf("%q is in the draft: %+v", trap, d)
		}
	}
	if !strings.Contains(d.Text, "Error: timeout") || !strings.HasSuffix(c.Title, " timeout") {
		t.Errorf("%+v", d)
	}
	if strings.Contains(d.Text, "network") {
		t.Errorf("an older attempt's kind: %s", d.Text)
	}
	if !strings.Contains(d.Text, "Runtime: ") || strings.Contains(d.Text, "/Users") {
		t.Errorf("%s", d.Text)
	}
}

func TestANodeOfAnotherProjectIsNotFound(t *testing.T) {
	w := serve(t)
	node := w.failed(executors.Network)
	other := w.e.AddProject("other")
	got := w.e.Get("/projects/"+other.ID+"/report?node="+node, "X-Requested-With: XMLHttpRequest")
	if got.Status != 404 {
		t.Errorf("status %d", got.Status)
	}
}

func TestACheckWarnsAndBuildsTheLinkFromTheEditWithATitleOfItsOwn(t *testing.T) {
	w := serve(t)
	node := w.failed(executors.Crash)
	c := w.check(7, node, "it broke at "+path+" with "+key)
	if c.Seq != 7 || len(c.Warnings) < 2 || c.Link == "" {
		t.Fatalf("%+v", c)
	}
	if !strings.Contains(c.Link, "title=Fault+report%3A+") || strings.Contains(c.Link, "Contoso") {
		t.Errorf("%s", c.Link)
	}
	for _, warning := range c.Warnings {
		if strings.Contains(warning, "AbCdEf") || strings.Contains(warning, "secret-shop") {
			t.Errorf("a warning names it: %q", warning)
		}
	}
	if long := w.check(8, "", strings.Repeat("я", 4000)); long.Link != "" {
		t.Errorf("an over-long link was given: %d", len(long.Link))
	}
}

func TestTheBodyOfACheckIsNeverLogged(t *testing.T) {
	w := serve(t)
	w.check(1, "", "my key "+key+" at "+path)
	// Refused ones too: a node that is not there, a body that cannot be read and one too large.
	for _, body := range []string{`{"seq":1,"node":"none","text":"` + key + " " + path + `"}`, `{"seq":"` + key + `","text":"` + path + `"}`,
		`{"text":"` + key + " " + path, `{"text":"` + key + " " + path + strings.Repeat("x", 20<<20) + `"}`} {
		// A form that is refused leads back to the page, so the status alone does not tell.
		var c checked
		if got := w.e.Post(w.base()+"/machine", w.base()+"/report/check", body); got.Status == 200 && json.Unmarshal([]byte(got.HTML), &c) == nil {
			t.Errorf("%.40s: not refused: %+v", body, c)
		}
	}
	w.draft("")
	if strings.Contains(w.logs.String(), "AbCdEf") || strings.Contains(w.logs.String(), "secret-shop") {
		t.Errorf("the log holds the body:\n%s", w.logs.String())
	}
}
