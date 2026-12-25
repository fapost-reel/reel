package daemon

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// tools is what stands behind the tools socket here: one route, which says what reached it.
func tools() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST "+ToolPath+"{name}", func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		_, _ = io.WriteString(w, r.PathValue("name")+" "+r.Header.Get("X-Reel-Conversation")+" "+string(body))
	})
	return mux
}

func overSocket(path string) *http.Client {
	return &http.Client{Transport: &http.Transport{DisableKeepAlives: true, DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "unix", path)
	}}, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
}

// The tools socket leads to the tools alone: nothing on it gives a link, a code or a cookie of the
// page, and the command that does is not there.
func TestTheToolsSocketDoesNotLetIntoThePage(t *testing.T) {
	d := start(t, Options{Tools: tools})
	path := filepath.Join(d.dir, "tools.sock")
	if info, err := os.Stat(path); err != nil || info.Mode().Perm() != 0o600 || info.Mode()&fs.ModeSocket == 0 {
		t.Fatalf("%v %v", info, err)
	}
	client := overSocket(path)
	for _, c := range [][2]string{{"POST", "/open"}, {"GET", "/open"}, {"GET", "/"}, {"GET", "/enter?code=x"}, {"OPTIONS", "*"}, {"POST", "/tool/../open"}} {
		req, err := http.NewRequest(c[0], "http://reel"+strings.TrimPrefix(c[1], "*"), nil)
		if err != nil {
			t.Fatal(err)
		}
		if c[1] == "*" {
			req.URL.Opaque = "*"
		}
		res, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(res.Body)
		res.Body.Close()
		if res.StatusCode < 300 || strings.Contains(string(body), "code=") || len(res.Cookies()) != 0 {
			t.Errorf("%s %s: %d %q %v", c[0], c[1], res.StatusCode, body, res.Cookies())
		}
	}
	// The door's own socket is unchanged, and takes no tool.
	res, err := overSocket(filepath.Join(d.dir, "reel.sock")).Post("http://reel"+ToolPath+"queue", "application/json", strings.NewReader("{}"))
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusNotFound {
		t.Errorf("a tool on reel.sock: %d", res.StatusCode)
	}

	status, body, err := ConnectTools(d.dir).Call(context.Background(), "queue", http.Header{"X-Reel-Conversation": {"c-1"}}, []byte(`{"a":1}`))
	if err != nil || status != http.StatusOK || string(body) != `queue c-1 {"a":1}` {
		t.Errorf("%d %q %v", status, body, err)
	}
	if err := d.stop(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("the socket stayed: %v", err)
	}
	if _, _, err := ConnectTools(d.dir).Call(context.Background(), "queue", nil, nil); !errors.Is(err, ErrNotRunning) {
		t.Errorf("with no daemon: %v", err)
	}
}
