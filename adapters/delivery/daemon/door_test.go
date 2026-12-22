package daemon

import (
	"net/http"
	"strings"
	"testing"
)

func TestEveryPathNeedsTheToken(t *testing.T) {
	d := start(t, Options{})
	token := d.enter()
	ours := str(d.origin)
	code := d.link().RequestURI()
	for name, q := range map[string]request{
		"the page":                     {path: "/"},
		"a file":                       {path: "/build/app.js"},
		"the framework's health check": {path: "/up"},
		"a page that does not exist":   {path: "/no/such/page"},
		"a change":                     {method: "POST", path: "/autopilot", origin: ours},
		"a websocket":                  {path: "/app/key", upgrade: true, origin: ours},
		"the entry without a code":     {path: "/enter"},
		"below the entry":              {path: "/enter/x"},
		"the entry posted to":          {method: "POST", path: code, origin: ours},
		"the server as a whole":        {method: "OPTIONS", path: "*", origin: ours},
	} {
		for _, wrong := range []string{"", "guessed", token + "x"} {
			q.token = wrong
			got := d.do(q)
			if got.status != http.StatusUnauthorized {
				t.Errorf("%s with the token %q: %d", name, wrong, got.status)
			}
			if !strings.Contains(got.body, "reel serve") {
				t.Errorf("%s: the refusal does not say what to do: %q", name, got.body)
			}
		}
	}
	if n := d.app.reached.Load(); n != 0 {
		t.Errorf("%d requests without the token reached the application", n)
	}
	// With the token the same door lets through, a websocket too.
	if got := d.do(request{path: "/build/app.js", token: token}); got.status != 200 || got.body != "app /build/app.js" {
		t.Errorf("a file with the token: %d %q", got.status, got.body)
	}
	if got := d.do(request{path: "/app/key", upgrade: true, origin: ours, token: token}); got.status != 101 || got.echo != "echo hello\n" {
		t.Errorf("a websocket with the token: %d %q %q", got.status, got.body, got.echo)
	}
}

func TestForeignOriginAndHostAreRefused(t *testing.T) {
	d := start(t, Options{})
	token := d.enter()
	refused := func(name string, q request) {
		t.Helper()
		if got := d.do(q); got.status != http.StatusForbidden {
			t.Errorf("%s: %d, want 403", name, got.status)
		}
	}
	for _, host := range []string{"127.0.0.1:" + d.port, "localhost:" + d.port, "reel.localhost", "reel.localhost:1", "evil.test", "evil.test:" + d.port} {
		refused("the host "+host, request{path: "/", host: host, token: token})
		refused("the entry under the host "+host, request{path: d.link().RequestURI(), host: host})
	}
	for _, origin := range []string{"http://evil.test", "http://reel.localhost:1", "http://reel.localhost", "https://" + d.host, "http://127.0.0.1:" + d.port, d.origin + ".evil.test", "null", ""} {
		for _, q := range []request{{path: "/"}, {method: "POST", path: "/autopilot"}, {path: "/app/key", upgrade: true}} {
			q.origin, q.token = str(origin), token
			refused(q.method+" "+q.path+" from the origin "+origin, q)
		}
	}
	for _, method := range []string{"POST", "PUT", "PATCH", "DELETE", "OPTIONS"} {
		refused(method+" without an origin", request{method: method, path: "/autopilot", token: token})
	}
	refused("a websocket without an origin", request{path: "/app/key", upgrade: true, token: token})
	if n := d.app.reached.Load(); n != 0 {
		t.Errorf("%d foreign requests reached the application", n)
	}
	for name, q := range map[string]request{
		"a page without an origin": {path: "/", token: token},
		"a head without an origin": {method: "HEAD", path: "/", token: token},
		"our own change":           {method: "POST", path: "/autopilot", token: token, origin: str(d.origin)},
	} {
		if got := d.do(q); got.status != 200 {
			t.Errorf("%s: %d, want 200", name, got.status)
		}
	}
}

func TestPagesForbidForeignScripts(t *testing.T) {
	d := start(t, Options{})
	entry := d.do(request{path: d.link().RequestURI()})
	token := tokenOf(entry.header)
	const policy = "default-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data:; frame-ancestors 'none'; base-uri 'none'; object-src 'none'; form-action 'self'"
	for name, c := range map[string]struct {
		got      answer
		status   int
		unstored bool
	}{
		"the entry":   {entry, 303, true},
		"a used code": {d.do(request{path: "/enter?code=used"}), 401, true},
		"no token":    {d.do(request{path: "/"}), 401, true},
		"a stranger":  {d.do(request{path: "/", host: "evil.test"}), 403, true},
		"a page":      {d.do(request{path: "/", token: token}), 200, false},
	} {
		h := c.got.header
		if c.got.status != c.status {
			t.Errorf("%s: %d, want %d", name, c.got.status, c.status)
		}
		if h.Get("Content-Security-Policy") != policy || h.Get("X-Content-Type-Options") != "nosniff" || h.Get("Referrer-Policy") != "same-origin" {
			t.Errorf("%s: headers %v", name, h)
		}
		if (h.Get("Cache-Control") == "no-store") != c.unstored {
			t.Errorf("%s: Cache-Control %q", name, h.Get("Cache-Control"))
		}
	}
}
