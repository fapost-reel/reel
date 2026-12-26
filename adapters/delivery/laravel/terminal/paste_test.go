package terminal_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"regexp"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/fapost-reel/reel/adapters/delivery/laravel/reeltest"
	"github.com/fapost-reel/reel/adapters/delivery/laravel/terminal"
	"github.com/fapost-reel/reel/domain/executors"
)

const png = "\x89PNG\r\n\x1a\n rest"

type pasting struct {
	*reeltest.Env
	url, token, name string
	agent            *conversation
	socket           *websocket.Conn
}

// newPasting is a page with an open terminal.
func newPasting(t *testing.T) *pasting {
	t.Helper()
	e := reeltest.New(t)
	deps := e.Deps()
	opened := make(chan *conversation, 1)
	deps.Talk = func(_ context.Context, what terminal.What) (executors.Conversation, error) {
		c := newConversation()
		c.what = what
		opened <- c
		return c, nil
	}
	p := &pasting{Env: e, url: e.Serve(deps)}
	from := "/projects/" + e.Project.ID + "/tasks/new"
	var ticket struct{ ID, Talk string }
	if err := json.Unmarshal([]byte(e.Post(from, "/projects/"+e.Project.ID+"/tasks/dialog", `{"title":"","id":"","goal":""}`).HTML), &ticket); err != nil || ticket.ID == "" {
		t.Fatal(err)
	}
	p.name = ticket.Talk
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	conn, _, err := websocket.Dial(ctx, p.url+"/terminals/"+ticket.ID, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.CloseNow() })
	p.socket = conn
	p.agent = <-opened
	if _, frame, err := conn.Read(ctx); err != nil || string(frame) != `{"type":"started"}` {
		t.Fatalf("%v %s", err, frame)
	}
	found := regexp.MustCompile(`<meta name="csrf-token" content="([^"]*)">`).FindStringSubmatch(e.Get(from).HTML)
	if found == nil {
		t.Fatal("no token")
	}
	p.token = found[1]
	return p
}

type pasted struct{ Path, Error string }

func (p *pasting) paste(name, token string, body io.Reader) (int, pasted) {
	p.Helper()
	req, err := http.NewRequest(http.MethodPost, p.url+"/terminal/"+name+"/paste", body)
	p.Must(err)
	req.Header.Set("Content-Type", "image/png")
	req.Header.Set("Accept", "application/json")
	if token != "" {
		req.Header.Set("X-CSRF-TOKEN", token)
	}
	res, err := p.Client().Do(req)
	if err != nil {
		p.Fatal(err)
	}
	defer res.Body.Close()
	var out pasted
	_ = json.NewDecoder(res.Body).Decode(&out)
	return res.StatusCode, out
}

func (p *pasting) laid() []string {
	p.agent.mu.Lock()
	defer p.agent.mu.Unlock()
	return p.agent.pasted
}

// An image goes to the agent of the open terminal it names, through the door and the page's token,
// and the path it was laid at comes back.
func TestAnImageIsPasted(t *testing.T) {
	p := newPasting(t)
	status, out := p.paste(p.name, p.token, strings.NewReader(png))
	if status != http.StatusOK || out.Error != "" || !strings.HasSuffix(out.Path, "/tmp/paste-1.png") {
		t.Fatalf("%d %+v", status, out)
	}
	if got := p.laid(); len(got) != 1 || got[0] != png {
		t.Errorf("laid %q", got)
	}
	// The whole limit is taken.
	full := append([]byte(png), bytes.Repeat([]byte{'a'}, executors.PasteLimit-len(png))...)
	if status, out := p.paste(p.name, p.token, bytes.NewReader(full)); status != http.StatusOK || out.Path == "" {
		t.Errorf("an image of the limit: %d %+v", status, out)
	}
}

// What is refused is told and lays nothing: no token, a name that is no open terminal, what the
// runtime does not take, and a terminal that has ended.
func TestAPasteThatIsNotTaken(t *testing.T) {
	p := newPasting(t)
	for _, token := range []string{"", "wrong"} {
		if status, out := p.paste(p.name, token, strings.NewReader(png)); status == http.StatusOK || out.Path != "" {
			t.Errorf("with the token %q: %d %+v", token, status, out)
		}
	}
	if status, out := p.paste("dialog-nobody", p.token, strings.NewReader(png)); status != http.StatusOK || out.Path != "" || out.Error == "" {
		t.Errorf("an unknown name: %d %+v", status, out)
	}
	if got := p.laid(); len(got) != 0 {
		t.Fatalf("laid %q", got)
	}
	p.agent.mu.Lock()
	p.agent.refuses = errors.New("Only png, jpeg, gif and webp images can be pasted.")
	p.agent.mu.Unlock()
	if status, out := p.paste(p.name, p.token, strings.NewReader("text")); status != http.StatusOK || out.Path != "" || out.Error != "Only png, jpeg, gif and webp images can be pasted." {
		t.Errorf("what is no image: %d %+v", status, out)
	}
	_ = p.socket.CloseNow()
	if !p.agent.isClosed() {
		t.Fatal("the terminal did not end")
	}
	eventually(t, "a paste after the end is refused", func() bool {
		_, out := p.paste(p.name, p.token, strings.NewReader(png))
		return out.Path == "" && out.Error != ""
	})
}

// counted is an endless image that says how much of it was taken.
type counted struct{ sent atomic.Int64 }

func (c *counted) Read(b []byte) (int, error) {
	if c.sent.Load() > 20*executors.PasteLimit {
		return 0, io.EOF
	}
	c.sent.Add(int64(len(b)))
	return len(b), nil
}

// An image over the limit is refused without being read whole.
func TestAnImageOverTheLimitIsNotRead(t *testing.T) {
	p := newPasting(t)
	status, out := p.paste(p.name, p.token, bytes.NewReader(make([]byte, executors.PasteLimit+1)))
	if status != http.StatusRequestEntityTooLarge || out.Path != "" {
		t.Errorf("one byte over: %d %+v", status, out)
	}
	endless := &counted{}
	req, err := http.NewRequest(http.MethodPost, p.url+"/terminal/"+p.name+"/paste", endless)
	p.Must(err)
	req.Header.Set("Content-Type", "image/png")
	req.Header.Set("X-CSRF-TOKEN", p.token)
	if res, err := p.Client().Do(req); err == nil {
		_ = res.Body.Close()
		if res.StatusCode != http.StatusRequestEntityTooLarge {
			t.Errorf("an endless one: %d", res.StatusCode)
		}
	}
	// What the sockets hold comes on top of what the server reads.
	if sent := endless.sent.Load(); sent > 4*executors.PasteLimit {
		t.Errorf("%d bytes were taken", sent)
	}
	if got := p.laid(); len(got) != 0 {
		t.Errorf("laid %d images", len(got))
	}
}
