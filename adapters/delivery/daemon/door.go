package daemon

import (
	"crypto/rand"
	"crypto/subtle"
	"io"
	"net/http"
	"strings"
	"time"
)

// The door stands in front of everything the daemon serves over HTTP, WebSockets included: the page
// will drive agents, so nothing behind it decides about access again.

// policy keeps a page to what the daemon itself serves, so that markup in an artifact cannot run.
const policy = "default-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data:; " +
	"frame-ancestors 'none'; base-uri 'none'; object-src 'none'; form-action 'self'"

const locked = `<!doctype html>
<meta charset="utf-8">
<title>Reel</title>
<p>This page is locked. Run <code>reel serve</code> to open Reel.</p>
`

type door struct {
	origin, host string
	// cookie is named after the port: a browser sends cookies to every port of a host, and two
	// daemons would put each other's browser out.
	cookie string
	// token is made at each start, or handed down by a follower or a parent, and lives only in memory
	// and in the browser's cookie.
	token string
	codes *codes
	next  http.Handler
}

// newDoor guards next for an origin of the form http://host.
func newDoor(origin, host string, next http.Handler, now func() time.Time) *door {
	_, port, _ := strings.Cut(host, ":")
	return &door{origin: origin, host: host, cookie: "reel_" + port, token: rand.Text(), codes: newCodes(now), next: next}
}

// ServeHTTP sets the headers on the writer itself and passes it on as it is: a wrapper would hide
// what a WebSocket upgrade takes the connection with.
func (d *door) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	h := w.Header()
	h.Set("Content-Security-Policy", policy)
	h.Set("X-Content-Type-Options", "nosniff")
	// Nothing for others, but the application needs it to lead back to the page a change came from.
	h.Set("Referrer-Policy", "same-origin")
	switch {
	// The exact host keeps out a name that somebody else's DNS points here.
	case r.Host != d.host || !d.fromUs(r):
		h.Set("Cache-Control", "no-store")
		http.Error(w, "Forbidden", http.StatusForbidden)
	// The one way in without the token.
	case r.Method == http.MethodGet && r.URL.Path == "/enter":
		d.enter(w, r)
	case !d.holdsToken(r):
		lock(w)
	default:
		d.next.ServeHTTP(w, r)
	}
}

// fromUs refuses a request of another origin, the port included. A browser names the origin on
// every change and every WebSocket, so one without it is refused too.
func (d *door) fromUs(r *http.Request) bool {
	origins := r.Header.Values("Origin")
	if len(origins) > 0 {
		return len(origins) == 1 && origins[0] == d.origin
	}
	read := r.Method == http.MethodGet || r.Method == http.MethodHead
	return read && len(r.Header.Values("Upgrade")) == 0
}

// holdsToken looks at every cookie of the name: another server on this host name may have set one
// that comes first.
func (d *door) holdsToken(r *http.Request) bool {
	for _, c := range r.CookiesNamed(d.cookie) {
		if subtle.ConstantTimeCompare([]byte(c.Value), []byte(d.token)) == 1 {
			return true
		}
	}
	return false
}

// enter swaps a one-time code for the cookie.
func (d *door) enter(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if !d.codes.redeem(r.URL.Query().Get("code")) {
		lock(w)
		return
	}
	http.SetCookie(w, &http.Cookie{Name: d.cookie, Value: d.token, Path: "/", HttpOnly: true, SameSite: http.SameSiteStrictMode})
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

// link is a one-time way in.
func (d *door) link() string { return d.origin + "/enter?code=" + d.codes.issue() }

func lock(w http.ResponseWriter) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(http.StatusUnauthorized)
	_, _ = io.WriteString(w, locked)
}
