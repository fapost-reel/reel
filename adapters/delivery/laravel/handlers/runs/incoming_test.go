package runs_test

import (
	"net/http"
	"strconv"
	"testing"

	"github.com/fapost-reel/reel/adapters/delivery/laravel/reeltest"
	"github.com/fapost-reel/reel/domain/external"
	"github.com/fapost-reel/reel/domain/nodes"
)

// A notification opens only an address of this Mac, so Reel leads from there to the pull request it told of, and to
// nothing else.
func TestANotificationLeadsToItsPullRequest(t *testing.T) {
	e := reeltest.New(t)
	e.Serve(e.Deps())
	const pull = "https://github.com/owner/name/pull/7"
	last := func() (seq int64) {
		e.Must(e.Store.Read(e.Ctx, func(tx nodes.Tx) (err error) { seq, err = tx.LastEvent(); return err }))
		return seq
	}
	e.Must(e.Engine.IncomingRead(e.Ctx, e.Project.ID, external.IncomingSource{Kind: external.SourceForge, Name: "x"}))
	read := last()
	e.Must(e.Engine.RecordIncoming(e.Ctx, e.Project.ID, external.Incoming{Pull: pull, Number: 7, As: "olena", State: external.New, Since: e.Engine.Now()}))
	request := last()
	other := e.AddProject("other")

	e.Client().CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	get := func(project, event string) (int, string) {
		res, err := e.Client().Get(e.URL() + "/projects/" + project + "/requests/" + event)
		e.Must(err)
		res.Body.Close()
		return res.StatusCode, res.Header.Get("Location")
	}
	if status, to := get(e.Project.ID, strconv.FormatInt(request, 10)); status != http.StatusFound || to != pull {
		t.Errorf("%d to %q", status, to)
	}
	for name, c := range map[string][2]string{
		"of another project": {other.ID, strconv.FormatInt(request, 10)},
		"another event":      {e.Project.ID, strconv.FormatInt(read, 10)},
		"no such event":      {e.Project.ID, "99999"},
		"no number":          {e.Project.ID, "x"},
		"no project":         {"none", strconv.FormatInt(request, 10)},
	} {
		if status, to := get(c[0], c[1]); status != http.StatusNotFound || to != "" {
			t.Errorf("%s: %d to %q", name, status, to)
		}
	}
}
