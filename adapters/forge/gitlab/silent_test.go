package gitlab

import (
	"io"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"strings"
	"testing"
)

// null is no list: it must not read as "there is no merge request".
func TestNullIsNotAnEmptyList(t *testing.T) {
	t.Parallel()
	f, real, _ := client(t)
	at, err := url.Parse(real.URL)
	if err != nil {
		t.Fatal(err)
	}
	to, body := httputil.NewSingleHostReverseProxy(at), "[]"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/merge_requests") {
			io.WriteString(w, body)
			return
		}
		to.ServeHTTP(w, r)
	}))
	t.Cleanup(server.Close)
	f.BaseURL = server.URL
	// The server of this test is reached: an empty list is an answer.
	if all, err := f.All(ctx, repo, "ada", "work"); err != nil || len(all) != 0 {
		t.Fatalf("%+v %v", all, err)
	}
	body = "null"
	if all, err := f.All(ctx, repo, "ada", "work"); err == nil {
		t.Errorf("All %+v", all)
	}
	if _, found, err := f.Find(ctx, repo, "ada", "work"); err == nil || found {
		t.Errorf("Find %v %v", found, err)
	}
}
