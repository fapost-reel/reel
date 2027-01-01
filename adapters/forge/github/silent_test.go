package github

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
)

// A list that is not whole says nothing of whether there is a pull request, so it must never read as none.
func TestAListThatIsNotWholeIsNotNone(t *testing.T) {
	t.Parallel()
	foreign := `{"number":1,"html_url":"https://github.com/owner/name/pull/1","head":{"ref":"other","repo":{"full_name":"owner/name"}}}`
	for name, body := range map[string]string{
		"null":                          "null",
		"a full page of other branches": "[" + strings.Repeat(foreign+",", 99) + foreign + "]",
	} {
		f, _ := client(t, func(w http.ResponseWriter, _ *http.Request) { io.WriteString(w, body) })
		if _, found, err := f.Find(context.Background(), repo, "first", "reel/x"); err == nil || found {
			t.Errorf("%s: Find %v %v", name, found, err)
		}
		if all, err := f.All(context.Background(), repo, "first", "reel/x"); err == nil {
			t.Errorf("%s: All %+v", name, all)
		}
	}
	// A short page with none of ours is a whole answer.
	f, _ := client(t, answer(http.StatusOK, "["+foreign+"]"))
	if all, err := f.All(context.Background(), repo, "first", "reel/x"); err != nil || len(all) != 0 {
		t.Errorf("%+v %v", all, err)
	}
}
