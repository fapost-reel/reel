package daemon

import (
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestEntryCodeWorksOnce(t *testing.T) {
	var passed atomic.Int64
	born := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	d := start(t, Options{now: func() time.Time { return born.Add(time.Duration(passed.Load())) }})
	refused := func(name, path string) {
		t.Helper()
		got := d.do(request{path: path})
		if got.status != http.StatusUnauthorized || tokenOf(got.header) != "" {
			t.Errorf("%s: %d with the token %q", name, got.status, tokenOf(got.header))
		}
		if !strings.Contains(got.body, "<!doctype html>") || !strings.Contains(got.body, "reel serve") {
			t.Errorf("%s: the page says %q", name, got.body)
		}
	}

	link := d.link()
	got := d.do(request{path: link.RequestURI()})
	if got.status != http.StatusSeeOther || got.header.Get("Location") != "/" {
		t.Fatalf("the first use: %d to %q", got.status, got.header.Get("Location"))
	}
	set := got.header.Get("Set-Cookie")
	for _, part := range []string{"reel_" + link.Port() + "=", "Path=/", "HttpOnly", "SameSite=Strict"} {
		if !strings.Contains(set, part) {
			t.Errorf("the cookie %q lacks %s", set, part)
		}
	}
	if d.do(request{path: "/", token: tokenOf(got.header)}).status != 200 {
		t.Error("the cookie does not open the page")
	}
	refused("a second use", link.RequestURI())
	refused("a code nobody issued", "/enter?code=guessed")
	refused("an empty code", "/enter?code=")

	early, late := d.link(), d.link()
	if early.RequestURI() == late.RequestURI() || early.RequestURI() == link.RequestURI() {
		t.Error("two links carry one code")
	}
	passed.Store(int64(29 * time.Second))
	if got := d.do(request{path: early.RequestURI()}); got.status != http.StatusSeeOther {
		t.Errorf("a code 29 seconds old: %d", got.status)
	}
	passed.Store(int64(30 * time.Second))
	refused("a code 30 seconds old", late.RequestURI())
}
